// Levier — platform log ring endpoint.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/platform/observe"
)

// AdminLogListResponse is the operator log ring slice.
type AdminLogListResponse struct {
	Logs []observe.LogEntry `json:"logs"`
}

func (s *Server) handleAdminLogs(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	if s.cfg.Logs == nil {
		writeErrorCode(w, errs.CodeNotImplemented, "platform log ring is not configured", false)
		return
	}

	filter := observe.LogFilter{}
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
	if value := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("level"))); value != "" {
		switch value {
		case "debug", "info", "warn", "error":
			filter.Level = value
		case "warning":
			filter.Level = "warn"
		default:
			writeErrorCode(w, errs.CodeBadRequest, "level must be debug, info, warn, or error", false)
			return
		}
	}
	filter.RunID = strings.TrimSpace(r.URL.Query().Get("run_id"))
	limit, err := queryAdminLimit(r.URL.Query().Get("limit"), 200, 1000)
	if err != nil {
		writeErrorCode(w, errs.CodeBadRequest, err.Error(), false)
		return
	}
	filter.Limit = limit

	logs := s.cfg.Logs.List(filter)
	if logs == nil {
		logs = []observe.LogEntry{}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, AdminLogListResponse{Logs: logs})
}
