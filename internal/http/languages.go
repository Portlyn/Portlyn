package http

import (
	"context"
	stdhttp "net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/locale"
)

func (s *Server) handleSetMyLanguage(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var request struct {
		Language string `json:"language" validate:"required"`
	}
	if !s.decodeAndValidate(w, r, &request) {
		return
	}
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing auth context")
		return
	}
	if !locale.Known(request.Language) {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "this language is not available")
		return
	}
	if err := s.users.UpdateColumns(r.Context(), user.ID, map[string]any{"language": request.Language}); err != nil {
		s.internalError(w, err)
		return
	}
	s.auth.InvalidateUser(user.ID)
	w.WriteHeader(stdhttp.StatusNoContent)
}

// withFreshLanguage reads the language past the session cache. Another hub may have saved it a
// moment ago, and the browser would go back to the old one.
func (s *Server) withFreshLanguage(ctx context.Context, user *domain.User) *domain.User {
	stored, err := s.users.GetByID(ctx, user.ID)
	if err != nil {
		return user
	}
	fresh := *user
	fresh.Language = stored.Language
	return &fresh
}

// languageOf is for messages to people whose own language is not known yet. They
// come in the language of whoever sends them.
func (s *Server) languageOf(r *stdhttp.Request) string {
	if user, ok := auth.UserFromContext(r.Context()); ok && user.Language != "" {
		return user.Language
	}
	return locale.Of(r)
}

// cleanAuthTexts leaves out empty texts, the pages then fall back to the text for all languages.
func cleanAuthTexts(sent domain.AuthTexts) (domain.AuthTexts, string) {
	kept := domain.AuthTexts{}
	for language, fields := range sent {
		if !locale.Known(language) {
			return nil, "auth_texts has a language that is not available"
		}
		for field, text := range fields {
			if !slices.Contains(domain.AuthTextFields, field) {
				return nil, "auth_texts has an unknown field"
			}
			text = strings.TrimSpace(text)
			if utf8.RuneCountInString(text) > 255 {
				return nil, "texts of the sign-in page can have up to 255 characters"
			}
			if text == "" {
				continue
			}
			if kept[language] == nil {
				kept[language] = map[string]string{}
			}
			kept[language][field] = text
		}
	}
	return kept, ""
}
