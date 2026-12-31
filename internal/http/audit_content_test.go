package http

import (
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"strings"
	"testing"

	"portlyn/internal/audit"
	"portlyn/internal/domain"
)

func TestTheAuditLogHasNoPINHash(t *testing.T) {
	h := newPeopleHub(t)
	sink := &recordingAuditSink{}
	h.audit = audit.NewLogger(sink)
	zone := addService(t, h.Server, restricted("Other")).DomainID
	pin := map[string]any{"access_mode": "authenticated"}
	body := map[string]any{
		"name": "Door", "domain_id": zone, "subdomain": "door", "path": "/", "target_url": "http://192.0.2.1:80", "tls_mode": "none",
		"access_policy": pin, "access_method": "pin", "access_method_config": map[string]any{"pin": "4711"},
	}
	var service, group struct {
		ID uint `json:"id"`
	}
	h.want(stdhttp.StatusCreated, "POST", "/services", body, h.admin, &service)
	h.want(stdhttp.StatusCreated, "POST", "/service-groups", map[string]any{
		"name": "Doors", "default_access_policy": pin, "access_method": "pin", "access_method_config": map[string]any{"pin": "4712"}, "service_ids": []uint{service.ID},
	}, h.admin, &group)
	h.want(stdhttp.StatusOK, "PATCH", fmt.Sprintf("/services/%d", service.ID), map[string]any{"access_message": "Ring twice"}, h.admin, nil)
	h.want(stdhttp.StatusOK, "PATCH", fmt.Sprintf("/service-groups/%d", group.ID), map[string]any{"description": "All"}, h.admin, nil)
	h.want(stdhttp.StatusOK, "PUT", "/services", body, h.admin, nil)

	seen := 0
	for _, event := range sink.events {
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "pin_hash") || strings.Contains(string(raw), "$2a$") {
			t.Errorf("%s %s has the hash", event.Action, event.ResourceType)
		}
		if strings.Contains(string(raw), "pin_configured") {
			seen++
		}
	}
	if seen != 5 {
		t.Errorf("%d events say that there is a PIN, not 5", seen)
	}
	if stored, err := h.services.GetByID(t.Context(), service.ID); err != nil || stored.AccessMethodConfig["pin_hash"] == nil {
		t.Errorf("the PIN is gone: %v %v", stored, err)
	}
}

func TestTheAuditLogNamesWhatHappensToAccounts(t *testing.T) {
	h := newPeopleHub(t)
	sink := &recordingAuditSink{}
	h.audit = audit.NewLogger(sink)
	user, _ := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	path := fmt.Sprintf("/users/%d", user.ID)

	h.want(stdhttp.StatusOK, "PATCH", path, map[string]any{"password": "correct horse"}, h.admin, nil)
	if got := sink.actions("password_changed"); len(got) != 1 || *got[0].ResourceID != user.ID || *got[0].UserID == user.ID {
		t.Errorf("password: %+v", got)
	}
	h.want(stdhttp.StatusOK, "PATCH", path, map[string]any{"email": "tom@example.com"}, h.admin, nil)
	if got := sink.actions("update"); len(got) != 1 || fmt.Sprint(got[0].Details) != "map[from:lena@example.com to:tom@example.com]" {
		t.Errorf("email: %+v", got)
	}
}

func TestSecondFactorsAreLoggedAndEndWithThePassword(t *testing.T) {
	h := newPeopleHub(t)
	sink := &recordingAuditSink{}
	h.audit = audit.NewLogger(sink)
	user, login := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	hash, err := cheapHash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Model(user).Update("password_hash", hash).Error; err != nil {
		t.Fatal(err)
	}
	var setup struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	h.want(stdhttp.StatusOK, "POST", "/me/mfa/setup", nil, login.Token, &setup)
	if err := h.db.Exec("UPDATE users SET mfa_enabled = ?, mfa_secret = mfa_pending_secret, mfa_recovery_codes = mfa_pending_recovery_codes WHERE id = ?", true, user.ID).Error; err != nil {
		t.Fatal(err)
	}

	password := func() string {
		var out struct {
			Token string `json:"mfa_token"`
		}
		h.want(stdhttp.StatusOK, "POST", "/auth/login", map[string]any{"email": user.Email, "password": "correct horse"}, "", &out)
		return out.Token
	}
	token := password()
	h.want(stdhttp.StatusUnauthorized, "POST", "/auth/verify-mfa", map[string]any{"mfa_token": token, "code": "nonsense"}, "", nil)
	if got := sink.actions("login_failed"); len(got) != 1 || got[0].UserID == nil || *got[0].UserID != user.ID {
		t.Errorf("wrong code: %+v", got)
	}
	before := len(sink.actions("login_succeeded"))
	h.want(stdhttp.StatusOK, "POST", "/auth/verify-mfa", map[string]any{"mfa_token": token, "code": setup.RecoveryCodes[0]}, "", nil)
	if got := sink.actions("login_succeeded"); len(got) != before+1 {
		t.Errorf("right code: %+v", got)
	}

	token = password()
	h.want(stdhttp.StatusOK, "PATCH", fmt.Sprintf("/users/%d", user.ID), map[string]any{"password": "battery staple"}, h.admin, nil)
	h.want(stdhttp.StatusUnauthorized, "POST", "/auth/verify-mfa", map[string]any{"mfa_token": token, "code": setup.RecoveryCodes[1]}, "", nil)
}
