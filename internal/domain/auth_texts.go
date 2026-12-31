package domain

import (
	"database/sql/driver"
	"encoding/json"
)

// AuthTexts are the own texts of the sign-in page by language and field.
type AuthTexts map[string]map[string]string

// AuthTextFields are the texts of AppSettings that can differ by language.
var AuthTextFields = []string{
	"login_title", "login_subtitle", "login_password_label", "login_oidc_label", "login_otp_request_label", "login_otp_verify_label",
	"route_login_title", "route_login_subtitle", "route_continue_label", "route_oidc_label", "route_pin_label", "route_email_send_label", "route_email_verify_label",
	"forbidden_title", "forbidden_subtitle", "forbidden_retry_label",
}

func (t AuthTexts) Value() (driver.Value, error) {
	if len(t) == 0 {
		return "{}", nil
	}
	raw, err := json.Marshal(t)
	return string(raw), err
}

func (t *AuthTexts) Scan(value any) error {
	*t = AuthTexts{}
	if value == nil {
		return nil
	}
	return scanJSONValue(value, t)
}
