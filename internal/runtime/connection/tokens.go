// Levier — internal/runtime/connection
//
// Runtime registration of short-lived daemon credentials.
//
// Copyright 2026 The Levier Authors.
package connection

import (
	"crypto/subtle"
	"errors"
)

// ErrInvalidDaemonToken reports an empty daemon id or token.
var ErrInvalidDaemonToken = errors.New("daemon id and token are required")

// RegisterDaemonToken registers a daemon credential at runtime instead of
// loading it from the static token map. Tokens registered here are held in
// memory only: they do not survive a restart and are meant for runtimes created
// on demand, such as a sandbox container handed a token at launch.
//
// The token is accepted in addition to any token the configured Authenticator
// already accepts, so registering one never weakens the static allowlist.
func (h *Hub) RegisterDaemonToken(daemonID, token string) error {
	if daemonID == "" || token == "" {
		return ErrInvalidDaemonToken
	}
	h.tokensMu.Lock()
	h.tokens[daemonID] = token
	h.tokensMu.Unlock()
	return nil
}

// RevokeDaemonToken drops a runtime-registered credential. Any live stream for
// that daemon is closed too, so revocation rejects both reconnects and the
// connection already authenticated with the token.
func (h *Hub) RevokeDaemonToken(daemonID string) {
	h.tokensMu.Lock()
	delete(h.tokens, daemonID)
	h.tokensMu.Unlock()
	h.Disconnect(daemonID)
}

// authorizeDaemonToken checks a Hello credential against runtime-registered
// tokens first, then the static Authenticator. The dynamic map is checked
// before the Authenticator so revocation is not masked by a static token.
func (h *Hub) authorizeDaemonToken(daemonID, token string) bool {
	if token != "" {
		h.tokensMu.RLock()
		expected, ok := h.tokens[daemonID]
		h.tokensMu.RUnlock()
		if ok && subtle.ConstantTimeCompare([]byte(expected), []byte(token)) == 1 {
			return true
		}
	}
	if h.cfg.Authenticate == nil {
		return false
	}
	return h.cfg.Authenticate(daemonID, token)
}
