package http

import (
	"errors"
	stdhttp "net/http"
	"slices"
	"time"

	"portlyn/internal/access"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// accessThrough tells why a user gets into a service, or nothing when it stays
// closed. A certificate, a PIN and a code by email count as at hand. Networks,
// hours and access rules depend on the visit and do not count.
func accessThrough(user *domain.User, groupIDs, providers []uint, terms access.Terms) string {
	if user == nil {
		return ""
	}
	person := access.Person{User: user, GroupIDs: groupIDs, Providers: providers}
	decision := terms.Decide(access.Proofs{
		Certificate: func() access.Certificate {
			return access.Certificate{Valid: terms.CertificateDemand() != domain.ClientCertAccepted, Person: person}
		},
		Entered: func() bool {
			return terms.Method != domain.AccessMethodEmailCode || validateRouteEmailDomain(user.Email, terms.Config) == nil
		},
		Account: func() (access.Person, bool) { return person, true },
	})
	if decision.Allowed() && terms.Policy.AccessMode == domain.AccessModeRestricted {
		return terms.Policy.AccessThrough(user, groupIDs)
	}
	return decision.Way
}

func viewerCanAccessService(user *domain.User, groupIDs, providers []uint, item domain.Service) bool {
	terms, _ := access.Of(item)
	return accessThrough(user, groupIDs, providers, terms) != ""
}

// canOpenNow also knows about a lockdown.
func (s *Server) canOpenNow(user *domain.User, groupIDs, providers []uint, item domain.Service) bool {
	terms, _ := s.termsNow(item)
	return accessThrough(user, groupIDs, providers, terms) != ""
}

// limitedToPeople is true for services where naming one more person makes a difference.
func limitedToPeople(item domain.Service) bool {
	terms, _ := access.Of(item)
	return terms.LimitedToPeople()
}

type userServiceResponse struct {
	ID           uint     `json:"id"`
	Name         string   `json:"name"`
	Hostname     string   `json:"hostname"`
	Path         string   `json:"path"`
	TargetURL    string   `json:"target_url"`
	Enabled      bool     `json:"enabled"`
	Through      string   `json:"through"`
	Groups       []string `json:"groups"`
	ServiceGroup string   `json:"service_group"`
	Direct       bool     `json:"direct"`
	CanBeDirect  bool     `json:"can_be_direct"`
}

func (s *Server) handleListUserServices(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	user, ok := s.loadUser(w, r)
	if !ok {
		return
	}
	services, err := s.services.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	groupIDs, err := s.groups.ListGroupIDsForUser(r.Context(), user.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	groups, err := s.groups.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	providers := s.auth.ConnectedProviders(r.Context(), user.ID)
	response := make([]userServiceResponse, 0, len(services))
	for _, item := range services {
		terms, inherited := access.Of(item)
		entry := userServiceResponse{
			ID: item.ID, Name: item.Name, Hostname: domain.ServiceHost(item), Path: item.Path, TargetURL: item.TargetURL, Enabled: item.Enabled,
			Through:     accessThrough(user, groupIDs, providers, terms),
			Groups:      []string{},
			Direct:      slices.Contains(item.AllowedUsers, user.ID),
			CanBeDirect: terms.LimitedToPeople(),
		}
		if inherited != nil {
			entry.ServiceGroup = inherited.Name
		}
		for _, group := range groups {
			if slices.Contains(groupIDs, group.ID) && slices.Contains(terms.Policy.AllowedGroups, group.ID) {
				entry.Groups = append(entry.Groups, group.Name)
			}
		}
		response = append(response, entry)
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) handleAddServicePerson(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, user, ok := s.loadServicePerson(w, r)
	if !ok {
		return
	}
	if !limitedToPeople(*item) {
		writeError(w, stdhttp.StatusConflict, "not_limited", "this service is not limited to some people")
		return
	}
	if err := s.setServicePerson(r, item, user, true); err != nil {
		s.handleStoreError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleRemoveServicePerson(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, user, ok := s.loadServicePerson(w, r)
	if !ok {
		return
	}
	if err := s.setServicePerson(r, item, user, false); err != nil {
		s.handleStoreError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) loadServicePerson(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Service, *domain.User, bool) {
	item, ok := s.loadService(w, r)
	if !ok {
		return nil, nil, false
	}
	userID, ok := s.parseIDParam(w, r, "userId")
	if !ok {
		return nil, nil, false
	}
	user, err := s.users.GetByID(r.Context(), userID)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, nil, false
	}
	return item, user, true
}

func (s *Server) setServicePerson(r *stdhttp.Request, item *domain.Service, user *domain.User, allowed bool) error {
	changed, err := s.services.SetPerson(r.Context(), item.ID, user.ID, allowed)
	if err != nil {
		return err
	}
	if changed {
		action := "access_removed"
		if allowed {
			action = "access_granted"
		}
		_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "service", &item.ID, map[string]any{"user_id": user.ID, "email": user.Email, "service": item.Name})
	}
	return s.proxy.InvalidateHost(r.Context(), domain.ServiceHost(*item))
}

// knownUsers drops everybody who does not exist, so that a later account cannot
// inherit access.
func (s *Server) knownUsers(r *stdhttp.Request, ids []uint) domain.JSONUintSlice {
	return slices.DeleteFunc(uniqueIDs(ids), func(id uint) bool {
		_, err := s.users.GetByID(r.Context(), id)
		return errors.Is(err, store.ErrNotFound)
	})
}

// endHandedOut ends API tokens and invitations an account made for others. An
// admin who becomes a viewer only loses what gives admin rights.
func (s *Server) endHandedOut(r *stdhttp.Request, userID uint, demoted bool) error {
	return s.users.WithdrawGrants(r.Context(), userID, demoted, time.Now())
}
