package http

import (
	"fmt"
	stdhttp "net/http"
	"testing"

	"portlyn/internal/domain"
)

func TestWebhooksHaveDifferentNames(t *testing.T) {
	h := &hub{Server: newSetupTestServer(t), t: t}
	_, login := addUser(t, h.Server, "root@example.com", domain.RoleAdmin)
	create := func(want int, name string) uint {
		var body struct {
			Webhook domain.AuditWebhook `json:"webhook"`
		}
		h.want(want, stdhttp.MethodPost, "/audit-webhooks", map[string]any{"name": name, "url": "https://8.8.8.8/" + fmt.Sprint(want)}, login.Token, &body)
		return body.Webhook.ID
	}
	create(stdhttp.StatusCreated, "Chat")
	create(stdhttp.StatusConflict, " chat")
	other := create(stdhttp.StatusCreated, "Pager")
	path := fmt.Sprintf("/audit-webhooks/%d", other)
	h.want(stdhttp.StatusConflict, stdhttp.MethodPatch, path, map[string]any{"name": "Chat"}, login.Token, nil)
	h.want(stdhttp.StatusOK, stdhttp.MethodPatch, path, map[string]any{"name": "Pager", "active": false}, login.Token, nil)
}
