// Levier — operator audit log HTTP surface.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/auditstore"
)

// AuditStore persists and lists operator actions.
type AuditStore interface {
	Append(ctx context.Context, entry auditstore.Entry) error
	List(ctx context.Context, filter auditstore.Filter) ([]auditstore.Entry, error)
}

// AdminAuditListResponse is GET /admin/audit.
type AdminAuditListResponse struct {
	Entries []auditstore.Entry `json:"entries"`
}

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	if s.cfg.Audit == nil {
		writeErrorCode(w, errs.CodeNotImplemented, "audit log is not configured", false)
		return
	}
	filter := auditstore.Filter{
		Action:     strings.TrimSpace(r.URL.Query().Get("action")),
		TargetType: strings.TrimSpace(r.URL.Query().Get("target_type")),
		TargetID:   strings.TrimSpace(r.URL.Query().Get("target_id")),
		Actor:      strings.TrimSpace(r.URL.Query().Get("actor")),
	}
	if value := strings.TrimSpace(r.URL.Query().Get("since")); value != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
			filter.Since = parsed
		} else if millis, err := strconv.ParseInt(value, 10, 64); err == nil {
			filter.Since = time.UnixMilli(millis).UTC()
		} else {
			writeErrorCode(w, errs.CodeBadRequest, "since must be RFC3339 or Unix milliseconds", false)
			return
		}
	}
	limit, err := queryAdminLimit(r.URL.Query().Get("limit"), 100, 500)
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	filter.Limit = limit

	entries, err := s.cfg.Audit.List(r.Context(), filter)
	if err != nil {
		writeErrorCode(w, errs.CodeInternal, "list audit log failed", true)
		return
	}
	if entries == nil {
		entries = []auditstore.Entry{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, AdminAuditListResponse{Entries: entries})
}
