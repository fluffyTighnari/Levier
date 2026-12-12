// Levier — internal/state/register
//
// App/Runtime routing pairs.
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

	"github.com/fluffyTighnari/levier/internal/platform/id"
	"github.com/fluffyTighnari/levier/internal/state/runstore"
)

// ErrAppRuntimePairNotFound reports a missing pair.
var ErrAppRuntimePairNotFound = errors.New("register: app runtime pair not found")

// AppRuntimePair is one candidate Runtime for an App.
type AppRuntimePair struct {
	PairID      string    `json:"pair_id"`
	AppID       string    `json:"app_id"`
	AppName     string    `json:"app_name"`
	TenantID    string    `json:"tenant_id"`
	RuntimeName string    `json:"runtime_name"`
	Weight      int       `json:"weight"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

const appRuntimePairColumns = `
	p.pair_id, p.app_id, a.name, p.tenant_id, p.runtime_name, p.weight,
	p.enabled, p.created_at, p.updated_at`

// UpsertAppRuntimePair creates or updates one App/Runtime candidate.
func (r *Registry) UpsertAppRuntimePair(ctx context.Context, appID, runtimeName string, weight int) (AppRuntimePair, error) {
	if r == nil || r.pool == nil {
		return AppRuntimePair{}, fmt.Errorf("register: postgres pool is nil")
	}
	appID = strings.TrimSpace(appID)
	runtimeName = strings.TrimSpace(runtimeName)
	if appID == "" {
		return AppRuntimePair{}, runstore.ErrAppNotFound
	}
	if runtimeName == "" {
		return AppRuntimePair{}, fmt.Errorf("register: runtime_name is required")
	}
	if weight <= 0 {
		weight = 1
	}
	app, err := r.GetApp(ctx, appID)
	if errors.Is(err, runstore.ErrAppNotFound) {
		return AppRuntimePair{}, runstore.ErrAppNotFound
	}
	if err != nil {
		return AppRuntimePair{}, err
	}
	pair, err := scanAppRuntimePair(r.pool.QueryRow(ctx, `
		WITH upsert AS (
			INSERT INTO app_runtime_pairs
				(pair_id, app_id, tenant_id, runtime_name, weight, enabled, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, TRUE, now(), now())
			ON CONFLICT (app_id, runtime_name) DO UPDATE SET
				weight = EXCLUDED.weight,
				enabled = TRUE,
				updated_at = now()
			RETURNING pair_id, app_id, tenant_id, runtime_name, weight, enabled, created_at, updated_at
		)
		SELECT u.pair_id, u.app_id, a.name, u.tenant_id, u.runtime_name,
		       u.weight, u.enabled, u.created_at, u.updated_at
		FROM upsert u
		JOIN apps a ON a.app_id = u.app_id
	`, "pair_"+id.New(), appID, app.TenantID, runtimeName, weight))
	if err != nil {
		return AppRuntimePair{}, fmt.Errorf("upsert app runtime pair: %w", err)
	}
	return pair, nil
}

// ListAppRuntimePairs returns pairs, optionally scoped to one App.
func (r *Registry) ListAppRuntimePairs(ctx context.Context, appID string) ([]AppRuntimePair, error) {
	if r == nil || r.pool == nil {
		return nil, fmt.Errorf("register: postgres pool is nil")
	}
	appID = strings.TrimSpace(appID)
	var rows pgx.Rows
	var err error
	if appID == "" {
		rows, err = r.pool.Query(ctx, `
			SELECT `+appRuntimePairColumns+`
			FROM app_runtime_pairs p
			JOIN apps a ON a.app_id = p.app_id
			ORDER BY a.name, p.runtime_name
		`)
	} else {
		rows, err = r.pool.Query(ctx, `
			SELECT `+appRuntimePairColumns+`
			FROM app_runtime_pairs p
			JOIN apps a ON a.app_id = p.app_id
			WHERE p.app_id = $1
			ORDER BY p.runtime_name
		`, appID)
	}
	if err != nil {
		return nil, fmt.Errorf("list app runtime pairs: %w", err)
	}
	defer rows.Close()
	pairs := make([]AppRuntimePair, 0)
	for rows.Next() {
		pair, err := scanAppRuntimePair(rows)
		if err != nil {
			return nil, err
		}
		pairs = append(pairs, pair)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate app runtime pairs: %w", err)
	}
	return pairs, nil
}

// UpdateAppRuntimePair updates the weight and/or enabled state of one pair.
// Nil fields are left unchanged.
func (r *Registry) UpdateAppRuntimePair(ctx context.Context, pairID string, weight *int, enabled *bool) (AppRuntimePair, error) {
	if r == nil || r.pool == nil {
		return AppRuntimePair{}, fmt.Errorf("register: postgres pool is nil")
	}
	pairID = strings.TrimSpace(pairID)
	if pairID == "" {
		return AppRuntimePair{}, ErrAppRuntimePairNotFound
	}
	if weight != nil && *weight <= 0 {
		normalized := 1
		weight = &normalized
	}
	pair, err := scanAppRuntimePair(r.pool.QueryRow(ctx, `
		WITH updated AS (
			UPDATE app_runtime_pairs
			SET weight = COALESCE($2::int, weight),
			    enabled = COALESCE($3::boolean, enabled),
			    updated_at = now()
			WHERE pair_id = $1
			RETURNING pair_id, app_id, tenant_id, runtime_name, weight, enabled, created_at, updated_at
		)
		SELECT u.pair_id, u.app_id, a.name, u.tenant_id, u.runtime_name,
		       u.weight, u.enabled, u.created_at, u.updated_at
		FROM updated u
		JOIN apps a ON a.app_id = u.app_id
	`, pairID, weight, enabled))
	if errors.Is(err, pgx.ErrNoRows) {
		return AppRuntimePair{}, ErrAppRuntimePairNotFound
	}
	if err != nil {
		return AppRuntimePair{}, fmt.Errorf("update app runtime pair: %w", err)
	}
	return pair, nil
}

// GetAppRuntimePair returns one pair by id.
func (r *Registry) GetAppRuntimePair(ctx context.Context, pairID string) (AppRuntimePair, error) {
	if r == nil || r.pool == nil {
		return AppRuntimePair{}, fmt.Errorf("register: postgres pool is nil")
	}
	pair, err := scanAppRuntimePair(r.pool.QueryRow(ctx, `
		SELECT `+appRuntimePairColumns+`
		FROM app_runtime_pairs p
		JOIN apps a ON a.app_id = p.app_id
		WHERE p.pair_id = $1
	`, strings.TrimSpace(pairID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return AppRuntimePair{}, ErrAppRuntimePairNotFound
	}
	if err != nil {
		return AppRuntimePair{}, fmt.Errorf("get app runtime pair: %w", err)
	}
	return pair, nil
}

// DeleteAppRuntimePair removes one pair.
func (r *Registry) DeleteAppRuntimePair(ctx context.Context, pairID string) error {
	if r == nil || r.pool == nil {
		return fmt.Errorf("register: postgres pool is nil")
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM app_runtime_pairs WHERE pair_id = $1`, strings.TrimSpace(pairID))
	if err != nil {
		return fmt.Errorf("delete app runtime pair: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrAppRuntimePairNotFound
	}
	return nil
}

func scanAppRuntimePair(row pgx.Row) (AppRuntimePair, error) {
	var pair AppRuntimePair
	if err := row.Scan(
		&pair.PairID, &pair.AppID, &pair.AppName, &pair.TenantID,
		&pair.RuntimeName, &pair.Weight, &pair.Enabled,
		&pair.CreatedAt, &pair.UpdatedAt,
	); err != nil {
		return AppRuntimePair{}, err
	}
	return pair, nil
}
