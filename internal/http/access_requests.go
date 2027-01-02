package http

import (
	"errors"
	stdhttp "net/http"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/setup"
	"portlyn/internal/store"
)

type askForAccessRequest struct {
	ServiceID uint `json:"service_id" validate:"required,gt=0"`
}

type ownAccessRequest struct {
	ServiceID uint   `json:"service_id"`
	Status    string `json:"status"`
}

type accessRequestResponse struct {
	ID          uint      `json:"id"`
	UserID      uint      `json:"user_id"`
	UserName    string    `json:"user_name"`
	UserEmail   string    `json:"user_email"`
	ServiceID   uint      `json:"service_id"`
	ServiceName string    `json:"service_name"`
	CreatedAt   time.Time `json:"created_at"`
}

const (
	requestOpen    = "open"
	requestRefused = "refused"
	requestAllowed = "allowed"
)

func ownRequest(item domain.AccessRequest) ownAccessRequest {
	if item.RefusedAt != nil {
		return ownAccessRequest{ServiceID: item.ServiceID, Status: requestRefused}
	}
	return ownAccessRequest{ServiceID: item.ServiceID, Status: requestOpen}
}

func (s *Server) handleListOwnAccessRequests(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	user, _ := auth.UserFromContext(r.Context())
	items, err := s.accessRequests.ListByUser(r.Context(), user.ID, time.Now())
	if err != nil {
		s.internalError(w, err)
		return
	}
	response := make([]ownAccessRequest, 0, len(items))
	for _, item := range items {
		response = append(response, ownRequest(item))
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) handleAskForAccess(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req askForAccessRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	groupIDs, _ := auth.GroupIDsFromContext(r.Context())
	providers := s.auth.ConnectedProviders(r.Context(), user.ID)
	service, err := s.services.GetByID(r.Context(), req.ServiceID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	if service.Enabled && viewerCanAccessService(user, groupIDs, providers, *service) {
		writeJSON(w, stdhttp.StatusOK, ownAccessRequest{ServiceID: service.ID, Status: requestAllowed})
		return
	}
	if !service.Enabled || !canBeLetIn(user, providers, *service) {
		writeError(w, stdhttp.StatusConflict, "not_requestable", "access to this service cannot be requested")
		return
	}
	item, created, err := s.accessRequests.Ask(r.Context(), user.ID, service.ID, time.Now())
	if errors.Is(err, store.ErrTooManyRequests) {
		if err = s.dropSettledRequests(r, user, groupIDs, providers); err == nil {
			item, created, err = s.accessRequests.Ask(r.Context(), user.ID, service.ID, time.Now())
		}
	}
	if errors.Is(err, store.ErrTooManyRequests) {
		writeError(w, stdhttp.StatusTooManyRequests, "too_many_access_requests", "wait until your other requests are answered")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	if created {
		s.logAccessRequest(r, "access_requested", user, service)
	}
	writeJSON(w, stdhttp.StatusOK, ownRequest(*item))
}

// dropSettledRequests removes open requests that no admin sees any more. They
// would count against the limit forever.
func (s *Server) dropSettledRequests(r *stdhttp.Request, user *domain.User, groupIDs, providers []uint) error {
	items, err := s.accessRequests.ListByUser(r.Context(), user.ID, time.Now())
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.RefusedAt != nil {
			continue
		}
		service, err := s.services.GetByID(r.Context(), item.ServiceID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err == nil && !viewerCanAccessService(user, groupIDs, providers, *service) && canBeLetIn(user, providers, *service) {
			continue
		}
		if err := s.accessRequests.Delete(r.Context(), item.ID); err != nil {
			return err
		}
	}
	return nil
}

// canBeLetIn is false when naming the user in the service would not be enough.
func canBeLetIn(user *domain.User, providers []uint, item domain.Service) bool {
	if !limitedToPeople(item) {
		return false
	}
	item.AllowedUsers = append(domain.JSONUintSlice{user.ID}, item.AllowedUsers...)
	return viewerCanAccessService(user, nil, providers, item)
}

// handleListAccessRequests leaves out what has been settled in another way.
func (s *Server) handleListAccessRequests(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.accessRequests.ListOpen(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	response := make([]accessRequestResponse, 0, len(items))
	for _, item := range items {
		user, service, err := s.partiesOf(r, item)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			s.internalError(w, err)
			return
		}
		groupIDs, err := s.groups.ListGroupIDsForUser(r.Context(), user.ID)
		if err != nil {
			s.internalError(w, err)
			return
		}
		providers := s.auth.ConnectedProviders(r.Context(), user.ID)
		if !user.Active || viewerCanAccessService(user, groupIDs, providers, *service) || !canBeLetIn(user, providers, *service) {
			continue
		}
		response = append(response, accessRequestResponse{
			ID: item.ID, UserID: user.ID, UserName: user.DisplayName, UserEmail: user.Email,
			ServiceID: service.ID, ServiceName: service.Name, CreatedAt: item.CreatedAt,
		})
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) handleAllowAccessRequest(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, user, service, ok := s.loadAccessRequest(w, r)
	if !ok {
		return
	}
	if limitedToPeople(*service) {
		if s.refuseLockedAs(w, r, setup.Services, service.ID, service.Name) {
			return
		}
		if err := s.setServicePerson(r, service, user, true); err != nil {
			s.handleStoreError(w, err)
			return
		}
	}
	if err := s.accessRequests.Delete(r.Context(), item.ID); err != nil {
		s.internalError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleRefuseAccessRequest(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, user, service, ok := s.loadAccessRequest(w, r)
	if !ok {
		return
	}
	if err := s.accessRequests.Refuse(r.Context(), item.ID, time.Now()); err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.logAccessRequest(r, "access_refused", user, service)
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) loadAccessRequest(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.AccessRequest, *domain.User, *domain.Service, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, nil, nil, false
	}
	item, err := s.accessRequests.GetOpen(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, nil, nil, false
	}
	user, service, err := s.partiesOf(r, *item)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, nil, nil, false
	}
	return item, user, service, true
}

func (s *Server) partiesOf(r *stdhttp.Request, item domain.AccessRequest) (*domain.User, *domain.Service, error) {
	user, err := s.users.GetByID(r.Context(), item.UserID)
	if err != nil {
		return nil, nil, err
	}
	service, err := s.services.GetByID(r.Context(), item.ServiceID)
	return user, service, err
}

func (s *Server) logAccessRequest(r *stdhttp.Request, action string, user *domain.User, service *domain.Service) {
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "service", &service.ID, map[string]any{
		"user_id": user.ID, "email": user.Email, "service": service.Name,
	})
}
