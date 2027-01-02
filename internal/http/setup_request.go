package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdhttp "net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/setup"
)

var errInternalSetup = errors.New("an internal error occurred, the log of the hub has the details")

type setupAnswer struct {
	header stdhttp.Header
	status int
	body   bytes.Buffer
}

func (a *setupAnswer) Header() stdhttp.Header { return a.header }

func (a *setupAnswer) WriteHeader(status int) { a.status = status }

func (a *setupAnswer) Write(data []byte) (int, error) { return a.body.Write(data) }

func (a *setupAnswer) result() (map[string]any, error) {
	if a.status == stdhttp.StatusInternalServerError {
		return nil, errInternalSetup
	}
	if a.status >= 400 {
		var problem errorEnvelope
		if err := json.Unmarshal(a.body.Bytes(), &problem); err != nil || problem.Error.Message == "" {
			return nil, errInternalSetup
		}
		return nil, errors.New(problem.Error.Message)
	}
	out := map[string]any{}
	_ = json.Unmarshal(a.body.Bytes(), &out)
	return out, nil
}

func newSetupRequest(ctx context.Context, method string, body any) (*stdhttp.Request, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return stdhttp.NewRequestWithContext(ctx, method, "/", bytes.NewReader(data))
}

// takeSecrets settles references that could not be resolved: a secret the hub
// already has stays, any other is a problem.
func (r *setupRun) takeSecrets(kind *setupKind, name string, wanted, have map[string]any, path string) (map[string]any, bool) {
	out, ok := make(map[string]any, len(wanted)), true
	for key, value := range wanted {
		if source, where, isReference := setup.Reference(value); isReference {
			text := where + " is not set"
			if source == "file" {
				text = where + " does not exist"
			}
			if stored, has := have[key].(storedSecret); has {
				r.note(strings.TrimSpace(kind.word+" "+name) + ": " + text + ", the stored " + path + key + " stays")
				out[key] = stored
				continue
			}
			r.problem(kind, name, path+key+": "+text)
			ok = false
			continue
		}
		if fields, isMap := value.(map[string]any); isMap {
			stored, _ := have[key].(map[string]any)
			inner, fine := r.takeSecrets(kind, name, fields, stored, path+key+".")
			out[key], ok = inner, ok && fine
			continue
		}
		if list, isList := value.([]any); isList {
			items := make([]any, 0, len(list))
			for _, item := range list {
				if fields, isMap := item.(map[string]any); isMap {
					named := textOf(fields["name"])
					inner, fine := r.takeSecrets(kind, name, fields, namedItem(have[key], named), strings.TrimSuffix(path+key+"."+named, ".")+".")
					item, ok = inner, ok && fine
				}
				items = append(items, item)
			}
			value = items
		}
		out[key] = value
	}
	return out, ok
}

// namedItem finds the entry of a list by its name, headers for example.
func namedItem(list any, name string) map[string]any {
	items, _ := list.([]any)
	for _, item := range items {
		if fields, ok := item.(map[string]any); ok && name != "" && strings.EqualFold(textOf(fields["name"]), name) {
			return fields
		}
	}
	return nil
}

// openSecrets turns the settings of an entry into those of a request. What
// the hub cannot read back, like a PIN, is left out and stays as it is.
func openSecrets(value any) map[string]any {
	out := map[string]any{}
	fields, _ := value.(map[string]any)
	for key, item := range fields {
		if secret, ok := item.(storedSecret); ok {
			if secret.value == "" {
				continue
			}
			item = secret.value
		}
		if item != nil {
			out[key] = item
		}
	}
	return out
}

func (r *setupRun) addToRequest(kind *setupKind, field setupField, value any, have, body map[string]any, update bool) error {
	name := field.name
	for request, ref := range kind.rename {
		if ref.field == field.name {
			name = request
		}
	}
	switch {
	case field.ref != nil && isList(field.typ):
		resolve := r.idsOf
		if field.ref.section == setup.Users {
			resolve = func(_ string, value any) ([]uint, error) { return r.peopleOf(field.name, value) }
		}
		ids, err := resolve(field.ref.section, value)
		if err != nil {
			return wrapField(field.name, err)
		}
		body[name] = ids
	case field.ref != nil:
		text := textOf(value)
		if text == "" && value != nil && value != "" {
			return fmt.Errorf("%s must be a name", field.name)
		}
		if text == "" {
			if field.ref.section == setup.Domains {
				return errors.New("domain is missing")
			}
			switch {
			case !update:
			case kind.whole:
			case field.ref.section == setup.Nodes:
				body["clear_node_id"] = true
			default:
				body[name] = 0
			}
			return nil
		}
		id, err := r.idOf(field.ref.section, text)
		if err != nil {
			return err
		}
		body[name] = id
	case field.typ == reflect.TypeFor[accessPolicyRequest]():
		policy, err := r.policyRequest(value)
		if err != nil {
			return err
		}
		body[name] = policy
		if kind.section == setup.Services {
			body["auth_policy"] = authPolicyOf(policy)
		}
	case field.typ == reflect.TypeFor[map[string]string]():
		config := openSecrets(have[field.name])
		for key := range config {
			if secret, ok := have[field.name].(map[string]any)[key].(storedSecret); !ok || secret.value == "" {
				delete(config, key)
			}
		}
		for key, item := range openSecrets(value) {
			config[key] = item
		}
		body[name] = config
	case value == nil || isEmptyValue(value):
		if update || kind.defaults[field.name] != nil {
			body[name] = emptyOf(field.typ)
		}
	default:
		// The hub keeps a secret that is not sent.
		if _, stored := value.(storedSecret); stored {
			return nil
		}
		inner, err := r.innerRefs(value)
		if err != nil {
			return err
		}
		body[name] = inner
	}
	return nil
}

func wrapField(name string, err error) error {
	var missing *missingNameError
	if errors.As(err, &missing) {
		return err
	}
	return fmt.Errorf("%s: %w", name, err)
}

func (r *setupRun) idOf(section, name string) (uint, error) {
	id, known := r.ids[section][nameKey(section, name)]
	if !known || id == 0 {
		return 0, &missingNameError{word: setupKindOf(section).word, name: name, twice: known}
	}
	return id, nil
}

func (r *setupRun) idsOf(section string, value any) ([]uint, error) {
	names, err := textList(value)
	if err != nil {
		return nil, err
	}
	out := make([]uint, 0, len(names))
	for _, name := range names {
		id, err := r.idOf(section, name)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func (r *setupRun) policyRequest(value any) (map[string]any, error) {
	if _, ok := value.(map[string]any); !ok {
		return nil, errors.New("the access policy must be names with values")
	}
	out, err := r.innerRefs(value)
	if err != nil {
		return nil, err
	}
	return out.(map[string]any), nil
}

// innerRefs puts in the numbers of what the fields inside of a value name.
func (r *setupRun) innerRefs(value any) (any, error) {
	switch typed := value.(type) {
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			inner, err := r.innerRefs(item)
			if err != nil {
				return nil, err
			}
			out = append(out, inner)
		}
		return out, nil
	case map[string]any:
		out := map[string]any{}
		for key, item := range typed {
			name, inner, err := r.innerRef(key, item)
			if err != nil {
				return nil, err
			}
			out[name] = inner
		}
		return out, nil
	}
	return value, nil
}

func (r *setupRun) innerRef(key string, value any) (string, any, error) {
	if slices.Contains(setupInnerSkip, key) {
		return "", nil, fmt.Errorf("unknown field %q", key)
	}
	for name, ref := range setupInnerRefs {
		switch {
		case ref.field == key && ref.section == setup.Users:
			ids, err := r.peopleOf("allowed_users", value)
			return name, ids, wrapInner(key, err)
		case ref.field == key && ref.section == setup.Nodes && isEmptyValue(value):
			return name, nil, nil
		case ref.field == key && strings.HasSuffix(name, "_id"):
			id, err := r.idOf(ref.section, textOf(value))
			return name, id, err
		case ref.field == key:
			ids, err := r.idsOf(ref.section, value)
			return name, ids, wrapInner(key, err)
		case name == key:
			return "", nil, fmt.Errorf("unknown field %q", key)
		}
	}
	inner, err := r.innerRefs(value)
	return key, inner, err
}

func wrapInner(name string, err error) error {
	if err == nil {
		return nil
	}
	return wrapField(name, err)
}

func isList(typ reflect.Type) bool {
	return typ.Kind() == reflect.Slice || (typ.Kind() == reflect.Pointer && typ.Elem().Kind() == reflect.Slice)
}

// peopleOf leaves out who has no account yet, that only keeps somebody out.
func (r *setupRun) peopleOf(field string, value any) ([]uint, error) {
	emails, err := textList(value)
	if err != nil {
		return nil, err
	}
	out := make([]uint, 0, len(emails))
	for _, email := range emails {
		if id := r.ids[setup.Users][nameKey(setup.Users, email)]; id != 0 {
			out = append(out, id)
		} else {
			r.note(fmt.Sprintf("%s: %s is not a user yet", field, email))
		}
	}
	return out, nil
}

// authPolicyOf fills the field that hubs before access policies went by.
func authPolicyOf(policy map[string]any) string {
	switch policy["access_mode"] {
	case domain.AccessModePublic:
		return domain.AuthPolicyPublic
	case domain.AccessModeRestricted:
		roles, _ := textList(policy["allowed_roles"])
		groups, _ := policy["allowed_groups"].([]uint)
		people, _ := policy["allowed_users"].([]uint)
		if len(groups) == 0 && len(people) == 0 && len(roles) == 1 && roles[0] == domain.RoleAdmin {
			return domain.AuthPolicyAdminOnly
		}
	}
	return domain.AuthPolicyAuthenticated
}

func emptyOf(typ reflect.Type) any {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() == reflect.Slice {
		return []any{}
	}
	if typ.Kind() == reflect.Map {
		return map[string]any{}
	}
	return reflect.Zero(typ).Interface()
}

func setupEntryKey(section string, id uint) string {
	return section + "/" + strconv.FormatUint(uint64(id), 10)
}

func changedSecrets(wanted, have map[string]any, path string) []string {
	var out []string
	for key, value := range have {
		switch stored := value.(type) {
		case storedSecret:
			if !sameValue(stored, wanted[key]) {
				out = append(out, path+key)
			}
		case map[string]any:
			fields, _ := wanted[key].(map[string]any)
			out = append(out, changedSecrets(fields, stored, path+key+".")...)
		case []any:
			for _, item := range stored {
				if fields, ok := item.(map[string]any); ok {
					if name := textOf(fields["name"]); name != "" {
						out = append(out, changedSecrets(namedItem(wanted[key], name), fields, path+key+"."+name+".")...)
					}
				}
			}
		}
	}
	return out
}
