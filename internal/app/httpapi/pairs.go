// Levier — App/Runtime pair routing surface.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/fluffyTighnari/levier/internal/ops/probe"
	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// RuntimePairStore is the App/Runtime routing pair subset.
type RuntimePairStore interface {
	UpsertAppRuntimePair(ctx context.Context, appID, runtimeName string, weight int) (register.AppRuntimePair, error)
	UpdateAppRuntimePair(ctx context.Context, pairID string, weight *int, enabled *bool) (register.AppRuntimePair, error)
	ListAppRuntimePairs(ctx context.Context, appID string) ([]register.AppRuntimePair, error)
	GetAppRuntimePair(ctx context.Context, pairID string) (register.AppRuntimePair, error)
	DeleteAppRuntimePair(ctx context.Context, pairID string) error
}

// AdminRuntimePairListResponse is GET /admin/pairs.
type AdminRuntimePairListResponse struct {
	Pairs []register.AppRuntimePair `json:"pairs"`
}

// AdminRuntimePairUpsertRequest is POST /admin/pairs.
type AdminRuntimePairUpsertRequest struct {
	AppID       string `json:"app_id"`
	RuntimeName string `json:"runtime_name"`
	Weight      int    `json:"weight,omitempty"`
}

// AdminRuntimePairUpdateRequest is PUT /admin/pairs/{pair_id}.
type AdminRuntimePairUpdateRequest struct {
	Weight  *int  `json:"weight,omitempty"`
	Enabled *bool `json:"enabled,omitempty"`
}

func (s *Server) pairStore() (RuntimePairStore, bool) {
	store, ok := s.apps.(RuntimePairStore)
	return store, ok
}

func (s *Server) handleAdminListRuntimePairs(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.pairStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime pairs are not configured", false)
		return
	}
	pairs, err := store.ListAppRuntimePairs(r.Context(), strings.TrimSpace(r.URL.Query().Get("app_id")))
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list runtime pairs failed", true)
		return
	}
	writeJSON(w, http.StatusOK, AdminRuntimePairListResponse{Pairs: pairs})
}

func (s *Server) handleAdminUpsertRuntimePair(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.pairStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime pairs are not configured", false)
		return
	}
	var request AdminRuntimePairUpsertRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	pair, err := store.UpsertAppRuntimePair(r.Context(),
		strings.TrimSpace(request.AppID), strings.TrimSpace(request.RuntimeName), request.Weight)
	if err != nil {
		writeRuntimePairError(w, err)
		return
	}
	s.logAdminAction(r, "runtime_pair.upsert", "app_id", pair.AppID, "runtime", pair.RuntimeName)
	writeJSON(w, http.StatusOK, pair)
}

func (s *Server) handleAdminUpdateRuntimePair(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.pairStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime pairs are not configured", false)
		return
	}
	var request AdminRuntimePairUpdateRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	pair, err := store.UpdateAppRuntimePair(r.Context(), r.PathValue("pair_id"), request.Weight, request.Enabled)
	if err != nil {
		writeRuntimePairError(w, err)
		return
	}
	attrs := []any{"pair_id", pair.PairID, "app_id", pair.AppID, "runtime", pair.RuntimeName}
	if request.Weight != nil {
		attrs = append(attrs, "weight", *request.Weight)
	}
	if request.Enabled != nil {
		attrs = append(attrs, "enabled", *request.Enabled)
	}
	s.logAdminAction(r, "runtime_pair.update", attrs...)
	writeJSON(w, http.StatusOK, pair)
}

func (s *Server) handleAdminDeleteRuntimePair(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.pairStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime pairs are not configured", false)
		return
	}
	if err := store.DeleteAppRuntimePair(r.Context(), r.PathValue("pair_id")); err != nil {
		writeRuntimePairError(w, err)
		return
	}
	s.logAdminAction(r, "runtime_pair.delete", "pair_id", r.PathValue("pair_id"))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleAdminProbeRuntimePair(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	if s.cfg.Probes == nil {
		writeErrorCode(w, errs.CodeNotImplemented, "connectivity probes are not configured", false)
		return
	}
	store, ok := s.pairStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime pairs are not configured", false)
		return
	}
	pair, err := store.GetAppRuntimePair(r.Context(), r.PathValue("pair_id"))
	if err != nil {
		writeRuntimePairError(w, err)
		return
	}
	result := s.cfg.Probes.Run(r.Context(), probe.Request{
		AppID: pair.AppID, RuntimeName: pair.RuntimeName,
	})
	s.logAdminAction(r, "runtime_pair.probe",
		"app_id", pair.AppID, "runtime", pair.RuntimeName, "ok", result.OK)
	writeJSON(w, http.StatusOK, result)
}

func writeRuntimePairError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, register.ErrAppRuntimePairNotFound):
		writeErrorCode(w, errs.CodeRuntimePairNotFound, "runtime pair not found", false)
	case errors.Is(err, runstore.ErrAppNotFound):
		writeErrorCode(w, errs.CodeAppNotFound, "app not found", false)
	default:
		writeErrorCode(w, errs.CodeInternal, "runtime pair operation failed", true)
	}
}
