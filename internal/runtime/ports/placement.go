// Levier - Runtime placement and connection boundaries.
//
// Copyright 2026 The Levier Authors.
package ports

import (
	"time"

	runtimev1 "github.com/fluffyTighnari/levier/gen/middleware/runtime/v1"
)

// RuntimePlacement selects and reserves a Runtime connection.
type RuntimePlacement interface {
	PickHealthy(runtimeType runtimev1.RuntimeType, runtimeName string, labels map[string]string, requiredCapabilities []string) (string, bool)
	// AdvertisedCapabilities returns what the daemon advertised when it
	// connected. It is consulted after a pick, so the caller can shape the
	// task for one specific daemon.
	AdvertisedCapabilities(daemonID string) map[string]string
	Reserve(daemonID, reservationID string, ttl time.Duration) bool
	Release(daemonID, reservationID string)
	Disconnect(daemonID string)
}
