// Levier — internal/state/register
//
// Per-App default Runtime bindings.
//
// Copyright 2026 The Levier Authors.
package register

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// ErrAppBindingNotFound reports a missing App default-Runtime binding.
var ErrAppBindingNotFound = errors.New("register: app binding not found")

// AppBinding is one App's default Runtime.
type AppBinding struct {
	AppID             string    `json:"app_id"`
	AppName           string    `json:"app_name"`
	TenantID          string    `json:"tenant_id"`
	RuntimeName       string    `json:"runtime_name"`
	UpdatedAt         time.Time `json:"updated_at"`
	UpdatedByIP       string    `json:"updated_by_ip,omitempty"`
	UpdatedByNickname string    `json:"updated_by_nickname,omitempty"`
}

const appBindingColumns = `
	b.app_id, a.name, b.tenant_id, b.runtime_name, b.updated_at, b.updated_by_ip, b.updated_by_nickname`

// GetAppBinding returns the default Runtime bound to one App.
func (r *Registry) GetAppBinding(ctx context.Context, appID string) (AppBinding, error) {
	if r == nil || r.pool == nil {
		return AppBinding{}, fmt.Errorf("register: postgres pool is nil")
	}
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return AppBinding{}, fmt.Errorf("%w: app_id is required", ErrAppBindingNotFound)
	}
	binding, err := scanAppBinding(r.pool.QueryRow(ctx, `
		SELECT `+appBindingColumns+`
		FROM app_bindings b
		JOIN apps a ON a.app_id = b.app_id
		WHERE b.app_id = $1
	`, appID))
	if errors.Is(err, pgx.ErrNoRows) {
		return AppBinding{}, ErrAppBindingNotFound
	}
	if err != nil {
		return AppBinding{}, fmt.Errorf("get app binding: %w", err)
	}
	return binding, nil
}

// UpsertAppBinding creates or replaces one App's default Runtime.
func (r *Registry) UpsertAppBinding(
	ctx context.Context,
	appID, runtimeName, actorIP, actorNickname string,
) (AppBinding, error) {
	if r == nil || r.pool == nil {
		return AppBinding{}, fmt.Errorf("register: postgres pool is nil")
	}
	appID = strings.TrimSpace(appID)
	runtimeName = strings.TrimSpace(runtimeName)
	if appID == "" {
		return AppBinding{}, runstore.ErrAppNotFound
	}
	if runtimeName == "" {
		return AppBinding{}, fmt.Errorf("register: runtime_name is required")
	}
	app, err := r.GetApp(ctx, appID)
	if errors.Is(err, runstore.ErrAppNotFound) {
		return AppBinding{}, runstore.ErrAppNotFound
	}
	if err != nil {
		return AppBinding{}, err
	}
	now := time.Now().UTC()
	binding, err := scanAppBinding(r.pool.QueryRow(ctx, `
		INSERT INTO app_bindings
			(app_id, tenant_id, runtime_name, updated_at, updated_by_ip, updated_by_nickname)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (app_id) DO UPDATE
		SET tenant_id = EXCLUDED.tenant_id,
		    runtime_name = EXCLUDED.runtime_name,
		    updated_at = EXCLUDED.updated_at,
		    updated_by_ip = EXCLUDED.updated_by_ip,
		    updated_by_nickname = EXCLUDED.updated_by_nickname
		RETURNING
			app_id,
			(SELECT name FROM apps WHERE app_id = $1),
			tenant_id,
			runtime_name,
			updated_at,
			updated_by_ip,
			updated_by_nickname
	`, appID, app.TenantID, runtimeName, now,
		strings.TrimSpace(actorIP), strings.TrimSpace(actorNickname)))
	if err != nil {
		return AppBinding{}, fmt.Errorf("upsert app binding: %w", err)
	}
	return binding, nil
}

// DeleteAppBinding removes one App's default Runtime.
func (r *Registry) DeleteAppBinding(ctx context.Context, appID string) error {
	if r == nil || r.pool == nil {
		return fmt.Errorf("register: postgres pool is nil")
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM app_bindings WHERE app_id = $1`, strings.TrimSpace(appID))
	if err != nil {
		return fmt.Errorf("delete app binding: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrAppBindingNotFound
	}
	return nil
}

// ListAppBindings lists bindings, optionally restricted to one tenant.
func (r *Registry) ListAppBindings(ctx context.Context, tenantID string) ([]AppBinding, error) {
	if r == nil || r.pool == nil {
		return nil, fmt.Errorf("register: postgres pool is nil")
	}
	tenantID = strings.TrimSpace(tenantID)
	rows, err := r.pool.Query(ctx, `
		SELECT `+appBindingColumns+`
		FROM app_bindings b
		JOIN apps a ON a.app_id = b.app_id
		WHERE ($1 = '' OR b.tenant_id = $1)
		ORDER BY a.name, b.app_id
	`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list app bindings: %w", err)
	}
	defer rows.Close()
	bindings := make([]AppBinding, 0)
	for rows.Next() {
		binding, err := scanAppBinding(rows)
		if err != nil {
			return nil, fmt.Errorf("list app bindings: scan: %w", err)
		}
		bindings = append(bindings, binding)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list app bindings: rows: %w", err)
	}
	return bindings, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAppBinding(row rowScanner) (AppBinding, error) {
	var binding AppBinding
	err := row.Scan(
		&binding.AppID,
		&binding.AppName,
		&binding.TenantID,
		&binding.RuntimeName,
		&binding.UpdatedAt,
		&binding.UpdatedByIP,
		&binding.UpdatedByNickname,
	)
	return binding, err
}
