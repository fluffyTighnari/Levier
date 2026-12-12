// Levier — Runtime workspace terminal.
//
// The browser terminal is an admin-only WebSocket that bridges xterm.js to a
// Docker exec session inside the Runtime's workspace container. The console
// proxy injects the admin credential; the browser never sees it.
//
// Copyright 2026 The Levier Authors.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/net/websocket"

	"github.com/fluffyTighnari/levier/internal/platform/errs"
	"github.com/fluffyTighnari/levier/internal/state/runtimestore"
)

type terminalFrame struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

func (s *Server) handleAdminRuntimeTerminal(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeErrorCode(w, errs.CodeUnauthorized, "admin token is required", false)
		return
	}
	containers, ok := s.runtimeContainer()
	if !ok || !containers.Enabled() {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime containers are not configured", false)
		return
	}
	store, ok := s.runtimeStore()
	if !ok {
		writeErrorCode(w, errs.CodeNotImplemented, "runtime store is not configured", false)
		return
	}
	runtime, err := store.GetRuntime(r.Context(), r.PathValue("name"))
	if err != nil {
		writeRuntimeError(w, err)
		return
	}
	if runtime.ExecutionKind != runtimestore.ExecutionContainer {
		writeErrorCode(w, errs.CodeBadRequest, "runtime is not container-backed", false)
		return
	}
	cols := queryInt(r, "cols", 100)
	rows := queryInt(r, "rows", 30)
	wsServer := websocket.Server{
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
	}
	wsServer.Handler = func(conn *websocket.Conn) {
		s.serveRuntimeTerminal(r.Context(), conn, runtime, containers, cols, rows)
	}
	wsServer.ServeHTTP(w, r)
}

func (s *Server) serveRuntimeTerminal(
	ctx context.Context,
	conn *websocket.Conn,
	runtime runtimestore.Runtime,
	containers RuntimeContainerManager,
	cols, rows int,
) {
	session, err := containers.Terminal(ctx, runtime, cols, rows)
	if err != nil {
		_ = sendTerminal(conn, terminalFrame{Type: "error", Data: err.Error()})
		return
	}
	defer session.Close()

	done := make(chan struct{})
	go func() {
		defer close(done)
		buffer := make([]byte, 4096)
		for {
			n, readErr := session.Read(buffer)
			if n > 0 {
				if err := sendTerminal(conn, terminalFrame{Type: "output", Data: string(buffer[:n])}); err != nil {
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	for {
		var raw string
		if err := websocket.Message.Receive(conn, &raw); err != nil {
			break
		}
		var frame terminalFrame
		if err := json.Unmarshal([]byte(raw), &frame); err != nil {
			continue
		}
		switch frame.Type {
		case "input":
			_ = containers.TouchWorkspace(ctx, runtime.RuntimeName)
			if _, err := session.Write([]byte(frame.Data)); err != nil {
				return
			}
		case "resize":
			if frame.Cols > 0 && frame.Rows > 0 {
				_ = session.Resize(ctx, frame.Cols, frame.Rows)
			}
		}
	}
	_ = session.Close()
	<-done
}

func sendTerminal(conn *websocket.Conn, frame terminalFrame) error {
	encoded, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	return websocket.Message.Send(conn, string(encoded))
}

func queryInt(r *http.Request, key string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 1000 {
		return fallback
	}
	return value
}
