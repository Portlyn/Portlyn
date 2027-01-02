package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"

	"portlyn/internal/store"
)

// referencesExist answers a request that names something that is not there.
func (s *Server) referencesExist(w stdhttp.ResponseWriter, r *stdhttp.Request, nodeID *uint, serviceGroupIDs, serviceIDs []uint) bool {
	exists := func(name string, id uint, find func(context.Context, uint) error) bool {
		err := find(r.Context(), id)
		switch {
		case err == nil:
			return true
		case errors.Is(err, store.ErrNotFound):
			writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("%s %d not found", name, id))
		default:
			s.internalError(w, err)
		}
		return false
	}
	if nodeID != nil && !exists("node", *nodeID, func(ctx context.Context, id uint) error { _, err := s.nodes.GetByID(ctx, id); return err }) {
		return false
	}
	for _, id := range serviceGroupIDs {
		if !exists("service group", id, func(ctx context.Context, id uint) error { _, err := s.serviceGroups.GetByID(ctx, id); return err }) {
			return false
		}
	}
	for _, id := range serviceIDs {
		if !exists("service", id, func(ctx context.Context, id uint) error { _, err := s.services.GetByID(ctx, id); return err }) {
			return false
		}
	}
	return true
}
