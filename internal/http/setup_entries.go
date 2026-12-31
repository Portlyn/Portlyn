package http

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	stdhttp "net/http"
	"reflect"
	"slices"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/setup"
)

type missingNameError struct {
	word, name string
	twice      bool
}

func (e *missingNameError) Error() string {
	if e.twice {
		return fmt.Sprintf("there is more than one %s called %q", e.word, e.name)
	}
	return fmt.Sprintf("%s %q does not exist", e.word, e.name)
}

func (r *setupRun) applySettings() {
	if len(r.file.Settings) == 0 {
		return
	}
	left := map[string]any{}
	kind := &setupKind{word: "settings"}
	fields, _ := r.takeSecrets(kind, "", r.file.Settings, r.before.settings, "")
	for name, value := range fields {
		left[name] = value
	}
	// The provider that replaces the passwords may only come with this file.
	if off, _ := left["local_login_disabled"].(bool); off && !r.before.stored.LocalLoginDisabled {
		delete(left, "local_login_disabled")
		r.passwordsOff = true
	}
	for _, group := range setupSettings {
		body := map[string]any{}
		for _, field := range requestFields(reflect.TypeOf(group.request), func(*setupField) bool { return true }) {
			name := group.name(field.name)
			value, given := left[name]
			delete(left, name)
			if !given || sameValue(r.before.settings[name], value) {
				continue
			}
			if value == nil {
				value = emptyOf(field.typ)
			}
			body[field.name] = value
			if _, secret := r.before.settings[name].(storedSecret); secret || slices.Contains(secretSettings, name) {
				r.secrets[setup.Settings] = append(r.secrets[setup.Settings], name)
			}
		}
		if len(body) == 0 {
			continue
		}
		if _, err := r.call(group.handler, stdhttp.MethodPatch, nil, body); err != nil {
			r.problem(kind, "", err.Error())
		} else if group.live != nil {
			r.live = append(r.live, func(ctx context.Context, s *Server) error { return group.live(ctx, s, r, body) })
		}
	}
	for name := range left {
		r.problem(kind, "", fmt.Sprintf("unknown field %q", name))
	}
}

func (r *setupRun) turnPasswordsOff() {
	if _, err := r.call(setupSettings[0].handler, stdhttp.MethodPatch, nil, map[string]any{"local_login_disabled": true}); err != nil {
		r.problem(&setupKind{word: "settings"}, "", err.Error())
	}
}

var secretSettings = []string{"smtp_password", "crowdsec_api_key"}

func (r *setupRun) applySection(kind *setupKind) error {
	pending := r.file.Entries[kind.section]
	for len(pending) > 0 {
		var later []setup.Entry
		var reasons []string
		for _, entry := range pending {
			err := r.applyEntry(kind, entry)
			var missing *missingNameError
			switch {
			case err == nil:
			case errors.As(err, &missing) && !missing.twice:
				later, reasons = append(later, entry), append(reasons, err.Error())
			case errors.Is(err, errInternalSetup):
				return fmt.Errorf("%s %s: %w", kind.word, textOf(entry[kind.key]), err)
			default:
				r.problem(kind, textOf(entry[kind.key]), err.Error())
			}
		}
		if len(later) == len(pending) {
			for i, entry := range later {
				r.problem(kind, textOf(entry[kind.key]), reasons[i])
			}
			return nil
		}
		pending = later
	}
	return nil
}

func (r *setupRun) applyEntry(kind *setupKind, entry setup.Entry) error {
	wanted, err := kind.complete(entry)
	if err != nil {
		return err
	}
	name := textOf(wanted[kind.key])
	if name == "" {
		return fmt.Errorf("an entry has no %s", kind.key)
	}
	identity := setupAddress(kind.section, wanted)
	if identity == "" {
		identity = nameKey(kind.section, name)
		if id, known := r.ids[kind.section][identity]; known && id == 0 {
			return &missingNameError{word: kind.word, name: name, twice: true}
		}
	}
	identity = kind.section + "/" + identity
	if r.listed[identity] {
		return errors.New("is in the file twice")
	}
	current := r.find(kind, wanted)
	var have map[string]any
	if current != nil {
		if have = current.fields; r.seen[kind.section][current.id] {
			return errors.New("is in the file twice")
		}
		if current.foreign && kind.section != setup.Users {
			if kind.section == setup.Services {
				return errSetByLabels
			}
			return errors.New("cannot be changed by a file")
		}
	}
	if kind.section == setup.Services {
		r.followContainer(name, wanted, have)
	}
	if kind.section == setup.Users && current != nil {
		delete(wanted, "password")
	}
	if kind.section == setup.Users && current == nil && !r.mayCreateUser(wanted) {
		r.note(fmt.Sprintf("user %s is left out until the hub has its first admin", name))
		return nil
	}
	wanted, ok := r.takeSecrets(kind, name, wanted, have, "")
	if !ok {
		return nil
	}
	if kind.section == setup.Users && current == nil && isEmptyValue(wanted["password"]) {
		wanted["password"] = rand.Text()
		r.note(fmt.Sprintf("user %s has no password yet, set one on the users page", name))
	}
	body := map[string]any{}
	fields := kind.fields()
	differs := func(field setupField) bool {
		return current == nil || !sameValue(have[field.name], wanted[field.name])
	}
	whole := kind.whole && slices.ContainsFunc(fields, differs)
	for _, field := range fields {
		if !whole && !differs(field) {
			continue
		}
		if err := r.addToRequest(kind, field, wanted[field.name], have, body, current != nil); err != nil {
			return err
		}
	}
	// The API clears the settings of a method when it gets only the method.
	if _, method := body["access_method"]; method || body["access_method_config"] != nil {
		body["access_method"] = textOf(wanted["access_method"])
		config := openSecrets(wanted["access_method_config"])
		if config[domain.ClientCertKey] == nil {
			config[domain.ClientCertKey] = ""
		}
		if body["access_method_config"], err = r.innerRefs(config); err != nil {
			return err
		}
	}
	if kind.section == setup.Services {
		if err := r.serviceRequest(wanted, have, body, current != nil); err != nil {
			return err
		}
	}
	if kind.section == setup.ClientAuthorities {
		delete(body, "name")
	}
	if err := r.send(kind, name, current, wanted, body); err != nil {
		return err
	}
	if kind.section == setup.Services && current != nil {
		if err := r.linkContainer(current.id, wanted, have); err != nil {
			return err
		}
	}
	r.listed[identity] = true
	return nil
}

// mayCreateUser leaves the first admin to the setup link. An account from a file
// would close it and could be all there is.
func (r *setupRun) mayCreateUser(wanted map[string]any) bool {
	users := r.before.items[setup.Users]
	hasAdmin := slices.ContainsFunc(users, func(user setupItem) bool {
		return user.fields["role"] == domain.RoleAdmin && user.fields["active"] == true
	})
	return hasAdmin || (len(users) > 0 && wanted["role"] != domain.RoleAdmin)
}

func (r *setupRun) send(kind *setupKind, name string, current *setupItem, wanted, body map[string]any) error {
	members, changesMembers := body["members"]
	labels, changesLabels := body[dockerLabels]
	delete(body, "members")
	delete(body, dockerLabels)
	var id uint
	if current != nil {
		id = current.id
		if len(body) > 0 {
			if _, err := r.call(kind.update, stdhttp.MethodPatch, map[string]uint{"id": id}, body); err != nil {
				return err
			}
		}
	} else {
		after := map[string]any{}
		for _, field := range kind.later {
			if value, ok := body[field.name]; ok {
				delete(body, field.name)
				if !sameValue(value, kind.defaults[field.name]) {
					after[field.name] = value
				}
			}
		}
		if kind.section == setup.Nodes {
			body["status"] = domain.NodeStatusUnknown
		}
		created, err := r.call(kind.create, stdhttp.MethodPost, nil, body)
		if err != nil {
			return err
		}
		if webhook, ok := created["webhook"].(map[string]any); ok {
			created = webhook
		}
		number, _ := created["id"].(float64)
		if id = uint(number); id == 0 {
			return errInternalSetup
		}
		if len(after) > 0 {
			if _, err := r.call(kind.update, stdhttp.MethodPatch, map[string]uint{"id": id}, after); err != nil {
				return err
			}
		}
	}
	r.learn(kind, name, id)
	r.seen[kind.section][id] = true
	if current != nil {
		r.secrets[setupEntryKey(kind.section, id)] = changedSecrets(wanted, current.fields, "")
	}
	if changesLabels {
		allowed, ok := labels.(bool)
		if !ok {
			return errors.New(dockerLabels + " must be true or false")
		}
		return r.s.containers.store.AllowLabels(r.ctx, id, allowed)
	}
	if changesMembers {
		return r.setMembers(name, id, current, members)
	}
	return nil
}

func (r *setupRun) setMembers(group string, id uint, current *setupItem, members any) error {
	wanted, err := textList(members)
	if err != nil {
		return fmt.Errorf("members: %w", err)
	}
	have := []string{}
	if current != nil {
		have, _ = textList(current.fields["members"])
	}
	for _, email := range wanted {
		user := r.ids[setup.Users][nameKey(setup.Users, email)]
		if user == 0 {
			r.note(fmt.Sprintf("group %s: %s is not a user yet", group, email))
			continue
		}
		if slices.Contains(have, nameKey(setup.Users, email)) {
			continue
		}
		if _, err := r.call(func(s *Server) stdhttp.HandlerFunc { return s.handleAddGroupMember }, stdhttp.MethodPost,
			map[string]uint{"id": id}, map[string]any{"user_id": user}); err != nil {
			return err
		}
	}
	for _, email := range have {
		if slices.ContainsFunc(wanted, func(item string) bool { return nameKey(setup.Users, item) == email }) {
			continue
		}
		if _, err := r.call(func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteGroupMember }, stdhttp.MethodDelete,
			map[string]uint{"id": id, "userId": r.ids[setup.Users][email]}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (r *setupRun) note(text string) {
	if !slices.Contains(r.result.Notes, text) {
		r.result.Notes = append(r.result.Notes, text)
	}
}

// complete fills in the defaults, because a field that is not in the file has
// its default.
func (k *setupKind) complete(entry setup.Entry) (map[string]any, error) {
	out := map[string]any{}
	fields := k.fields()
	for name := range entry {
		if !slices.ContainsFunc(fields, func(field setupField) bool { return field.name == name }) {
			return nil, fmt.Errorf("unknown field %q", name)
		}
	}
	for _, field := range fields {
		value := entry[field.name]
		if value == nil {
			value = k.defaults[field.name]
		}
		if value != nil {
			out[field.name] = value
		}
	}
	if k.tidy != nil {
		if err := k.tidy(out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// find looks for the entry that is meant. Services are known by their address
// first and ports by their number, so that both can be renamed.
func (r *setupRun) find(kind *setupKind, wanted map[string]any) *setupItem {
	items := r.before.items[kind.section]
	if address := setupAddress(kind.section, wanted); address != "" {
		for i := range items {
			if setupAddress(kind.section, items[i].fields) == address {
				return &items[i]
			}
		}
	}
	id := r.ids[kind.section][nameKey(kind.section, textOf(wanted[kind.key]))]
	for i := range items {
		// Labels only keep the address, others can have the name as well.
		if items[i].foreign && kind.section == setup.Services {
			continue
		}
		// The one with this name may be meant by another entry with its address.
		if items[i].id == id && !r.claimed(kind, &items[i]) {
			return &items[i]
		}
	}
	return nil
}

func (r *setupRun) claimed(kind *setupKind, item *setupItem) bool {
	address := setupAddress(kind.section, item.fields)
	return address != "" && slices.ContainsFunc(r.file.Entries[kind.section], func(entry setup.Entry) bool {
		other, err := kind.complete(entry)
		return err == nil && setupAddress(kind.section, other) == address
	})
}

func setupAddress(section string, fields map[string]any) string {
	switch section {
	case setup.Services:
		subdomain, err := domain.NormalizeSubdomain(textOf(fields["subdomain"]))
		if err != nil {
			return ""
		}
		return strings.ToLower(textOf(fields["domain"])) + "|" + subdomain + "|" + textOf(fields["path"])
	case setup.Ports:
		return fmt.Sprint(fields["protocol"], "|", fields["listen_port"], "|", strings.ToLower(textOf(fields["hostname"])))
	case setup.ClientAuthorities:
		return textOf(fields["certificate_pem"])
	}
	return ""
}

func textOf(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func textList(value any) ([]string, error) {
	if value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, errors.New("must be a list of names")
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text := textOf(item)
		if text == "" {
			return nil, errors.New("must be a list of names")
		}
		out = append(out, text)
	}
	return out, nil
}
