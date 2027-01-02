package domain

import (
	"database/sql/driver"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

const (
	WWWToBare = "to_bare"
	WWWToWWW  = "to_www"
)

// HeaderPlaceholders are filled in for every request.
var HeaderPlaceholders = []string{"{host}", "{client_ip}", "{user_email}"}

// ServiceDelivery is how a service is handed to visitors. The zero value is a
// plain proxy. Its JSON leaves out the values of secret headers, StoredDelivery
// keeps them.
type ServiceDelivery struct {
	Maintenance Maintenance `json:"maintenance"`
	// Redirect sends visitors to the target address instead of proxying it.
	Redirect        *ServiceRedirect `json:"redirect"`
	RequestHeaders  []HeaderRule     `json:"request_headers"`
	ResponseHeaders []HeaderRule     `json:"response_headers"`
	SecurityHeaders bool             `json:"security_headers"`
	// KeepPath hands the path of the service on to the app.
	KeepPath      bool `json:"keep_path"`
	AnswerSeconds int  `json:"answer_seconds"`
	UploadMB      int  `json:"upload_mb"`
	Compress      bool `json:"compress"`
	HTTP2         bool `json:"http2"`
}

// StoredDelivery is the complete form for the database and the route cache.
type StoredDelivery ServiceDelivery

type Maintenance struct {
	On bool `json:"on"`
	// WhenDown shows the same page while the target does not answer.
	WhenDown bool       `json:"when_down"`
	Text     string     `json:"text"`
	Until    *time.Time `json:"until"`
	Timezone string     `json:"timezone"`
	Networks []string   `json:"networks"`
}

type ServiceRedirect struct {
	KeepPath  bool `json:"keep_path"`
	Permanent bool `json:"permanent"`
}

type HeaderRule struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Remove bool   `json:"remove"`
	// Hidden stands for a secret value that is not shown.
	Hidden bool `json:"hidden,omitempty"`
}

// Resting is set for services whose app visitors do not reach right now.
func (s Service) Resting() string {
	switch {
	case !s.Enabled:
		return "paused"
	case s.Delivery.Maintenance.On:
		return "maintenance"
	case s.Delivery.Redirect != nil:
		return "redirect"
	}
	return ""
}

// Secret is true for values that are better not shown.
func (r HeaderRule) Secret() bool {
	if r.Value == "" || slices.Contains(HeaderPlaceholders, r.Value) {
		return false
	}
	name := strings.ToLower(r.Name)
	for _, word := range []string{"auth", "cookie", "token", "secret", "password", "key", "credential"} {
		if strings.Contains(name, word) {
			return true
		}
	}
	return false
}

func (d ServiceDelivery) MarshalJSON() ([]byte, error) {
	shown := StoredDelivery(d)
	shown.RequestHeaders = make([]HeaderRule, 0, len(d.RequestHeaders))
	for _, rule := range d.RequestHeaders {
		if rule.Secret() {
			rule.Value, rule.Hidden = "", true
		}
		shown.RequestHeaders = append(shown.RequestHeaders, rule)
	}
	shown.ResponseHeaders = append([]HeaderRule{}, d.ResponseHeaders...)
	shown.Maintenance.Networks = append([]string{}, d.Maintenance.Networks...)
	return json.Marshal(shown)
}

// KeepSecrets fills in the values that were hidden from whoever sent the rules.
func (d *ServiceDelivery) KeepSecrets(before ServiceDelivery) {
	for i := range d.RequestHeaders {
		rule := &d.RequestHeaders[i]
		if rule.Hidden && rule.Value == "" {
			for _, old := range before.RequestHeaders {
				if strings.EqualFold(old.Name, rule.Name) {
					rule.Value = old.Value
				}
			}
		}
		rule.Hidden = false
	}
}

func (d ServiceDelivery) Value() (driver.Value, error) {
	bytes, err := json.Marshal(StoredDelivery(d))
	if err != nil {
		return nil, err
	}
	return string(bytes), nil
}

func (d *ServiceDelivery) Scan(value any) error {
	*d = ServiceDelivery{}
	if value == nil {
		return nil
	}
	return scanJSONObjectValue(value, (*StoredDelivery)(d))
}
