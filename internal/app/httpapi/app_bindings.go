// Levier — operator App → Runtime binding surface.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/register"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

const (
	consoleTokenHeader = "X-Console-Token"
	consoleActorHeader = "X-Console-Actor"
)

// AppBindingGetter is the narrow binding lookup used by run creation.
type AppBindingGetter interface {
	GetAppBinding(ctx context.Context, appID string) (register.AppBinding, error)
}

// AppBindingStore is the optional App default-Runtime binding subset.
type AppBindingStore interface {
	GetAppBinding(ctx context.Context, appID string) (register.AppBinding, error)
	UpsertAppBinding(ctx context.Context, appID, runtimeName, actorIP, actorNickname string) (register.AppBinding, error)
	DeleteAppBinding(ctx context.Context, appID string) error
	ListAppBindings(ctx context.Context, tenantID string) ([]register.AppBinding, error)
}

// AdminAppBindingRequest is the PUT /admin/apps/{app_id}/binding body.
type AdminAppBindingRequest struct {
	RuntimeName string `json:"runtime_name"`
}

// AdminAppBindingView is the operator projection of one binding.
type AdminAppBindingView struct {
	AppID             string    `json:"app_id"`
	AppName           string    `json:"app_name"`
	TenantID          string    `json:"tenant_id"`
	RuntimeName       string    `json:"runtime_name"`
	UpdatedAt         time.Time `json:"updated_at"`
	UpdatedByIP       string    `json:"updated_by_ip,omitempty"`
	UpdatedByNickname string    `json:"updated_by_nickname,omitempty"`
	Warning           string    `json:"warning,omitempty"`
}

// AdminAppBindingListResponse is the binding inventory.
type AdminAppBindingListResponse struct {
	Bindings []AdminAppBindingView `json:"bindings"`
}

func (s *Server) bindingStore() (AppBindingStore, bool) {
	store, ok := s.apps.(AppBindingStore)
	return store, ok
}

func (s *Server) handleAdminGetAppBinding(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.bindingStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "app bindings are not configured", false)
		return
	}
	binding, err := store.GetAppBinding(r.Context(), r.PathValue("app_id"))
	switch {
	case errors.Is(err, register.ErrAppBindingNotFound), errors.Is(err, runstore.ErrAppNotFound):
		writeErrorCode(w, errs.CodeAppNotFound, "app binding not found", false)
		return
	case err != nil:
		writeErrorCode(w, errs.CodeInternal, "get app binding failed", true)
		return
	}
	writeJSON(w, http.StatusOK, adminAppBindingView(binding))
}

func (s *Server) handleAdminUpsertAppBinding(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.bindingStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "app bindings are not configured", false)
		return
	}
	var request AdminAppBindingRequest
	if _, ok := s.readJSONBody(w, r, &request, true); !ok {
		return
	}
	runtimeName := strings.TrimSpace(request.RuntimeName)
	if runtimeName == "" {
		writeErrorCode(w, errs.CodeBadRequest, "runtime_name is required", false)
		return
	}
	actorIP, actorNickname := s.bindingActor(r)
	binding, err := store.UpsertAppBinding(r.Context(), r.PathValue("app_id"), runtimeName, actorIP, actorNickname)
	switch {
	case errors.Is(err, runstore.ErrAppNotFound):
		writeErrorCode(w, errs.CodeAppNotFound, "app not found", false)
		return
	case err != nil:
		writeErrorCode(w, errs.CodeInternal, "upsert app binding failed", true)
		return
	}
	view := adminAppBindingView(binding)
	if online, known := s.runtimeOnline(r.Context(), runtimeName); known && !online {
		view.Warning = fmt.Sprintf(
			"runtime %q is not connected; the binding will be used when it comes online",
			runtimeName,
		)
	}
	s.logAdminAction(r, "app.binding.upsert", "app_id", binding.AppID, "runtime", runtimeName)
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleAdminDeleteAppBinding(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.bindingStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "app bindings are not configured", false)
		return
	}
	err := store.DeleteAppBinding(r.Context(), r.PathValue("app_id"))
	switch {
	case errors.Is(err, register.ErrAppBindingNotFound):
		writeErrorCode(w, errs.CodeAppNotFound, "app binding not found", false)
		return
	case err != nil:
		writeErrorCode(w, errs.CodeInternal, "delete app binding failed", true)
		return
	}
	s.logAdminAction(r, "app.binding.delete", "app_id", r.PathValue("app_id"))
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleAdminListAppBindings(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	store, ok := s.bindingStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "app bindings are not configured", false)
		return
	}
	bindings, err := store.ListAppBindings(r.Context(), strings.TrimSpace(r.URL.Query().Get("tenant_id")))
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list app bindings failed", true)
		return
	}
	views := make([]AdminAppBindingView, 0, len(bindings))
	for _, binding := range bindings {
		views = append(views, adminAppBindingView(binding))
	}
	writeJSON(w, http.StatusOK, AdminAppBindingListResponse{Bindings: views})
}

func (s *Server) runtimeOnline(ctx context.Context, runtimeName string) (online, known bool) {
	if s.cfg.Daemons != nil {
		for _, daemon := range s.cfg.Daemons.List() {
			if daemon.RuntimeName == runtimeName {
				return true, true
			}
		}
		return false, true
	}
	if s.cfg.Presence != nil {
		runtimes, err := s.cfg.Presence.Runtimes(ctx)
		if err != nil {
			return false, false
		}
		for _, runtime := range runtimes {
			if runtime.RuntimeName == runtimeName {
				return true, true
			}
		}
		return false, true
	}
	return false, false
}

func adminAppBindingView(binding register.AppBinding) AdminAppBindingView {
	return AdminAppBindingView{
		AppID:             binding.AppID,
		AppName:           binding.AppName,
		TenantID:          binding.TenantID,
		RuntimeName:       binding.RuntimeName,
		UpdatedAt:         binding.UpdatedAt,
		UpdatedByIP:       binding.UpdatedByIP,
		UpdatedByNickname: binding.UpdatedByNickname,
	}
}

// bindingActor returns the source address and, only behind a trusted console,
// the actor nickname chosen by the console. Browser headers are not trusted
// directly.
func (s *Server) bindingActor(r *http.Request) (string, string) {
	ip := remoteIP(r.RemoteAddr)
	nickname := ""
	if s.isConsoleTrusted(r) {
		if forwarded := firstForwardedIP(r.Header.Get("X-Forwarded-For")); forwarded != "" {
			ip = forwarded
		}
		nickname = strings.TrimSpace(r.Header.Get(consoleActorHeader))
	}
	return ip, nickname
}

func (s *Server) isConsoleTrusted(r *http.Request) bool {
	return matchesToken(r.Header.Get(consoleTokenHeader), s.cfg.ConsoleToken)
}

func remoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(strings.TrimSpace(remoteAddr), "[]")
}

func firstForwardedIP(value string) string {
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			return strings.Trim(part, "[]")
		}
	}
	return ""
}
