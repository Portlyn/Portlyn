package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdhttp "net/http"
	"reflect"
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
	if a.status >= 500 {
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
		out[key] = value
	}
	return out, ok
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
	case field.ref != nil && field.typ.Kind() == reflect.Slice:
		ids, err := r.idsOf(field.ref.section, value)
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
		body[name] = value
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
	fields, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("the access policy must be names with values")
	}
	out := map[string]any{}
	for key, item := range fields {
		section, isReference := setupPolicyRefs[key]
		if !isReference {
			out[key] = item
			continue
		}
		ids, err := r.idsOf(section, item)
		if err != nil {
			return nil, wrapField(key, err)
		}
		out[key] = ids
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
		if len(groups) == 0 && len(roles) == 1 && roles[0] == domain.RoleAdmin {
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
		}
	}
	return out
}
