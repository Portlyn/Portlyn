package http

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

// textError is about text that no database column and no list should get. It
// does not repeat the text, which can be a secret.
type textError struct{ field, problem string }

func (e textError) Error() string { return e.field + " " + e.problem }

var nameFields = []string{"name", "display_name", "username"}

// checkText walks through a JSON document. PostgreSQL refuses NUL, and other
// control characters garble logs and lists.
func checkText(decoder *json.Decoder, field string) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch value := token.(type) {
	case string:
		return checkString(field, value)
	case json.Delim:
		for decoder.More() {
			inside := field
			if value == '{' {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				inside, _ = key.(string)
				if strings.ContainsFunc(inside, unicode.IsControl) {
					return textError{"a field name", "must not contain control characters"}
				}
			}
			if err := checkText(decoder, inside); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
	}
	return err
}

func checkString(field, value string) error {
	isName := slices.Contains(nameFields, strings.ToLower(field))
	if strings.ContainsFunc(value, func(r rune) bool { return unicode.IsControl(r) && (isName || !strings.ContainsRune("\n\r\t", r)) }) {
		return textError{field, "must not contain control characters"}
	}
	if isName && value != "" && strings.TrimSpace(value) == "" {
		return textError{field, "must not be empty"}
	}
	return nil
}
