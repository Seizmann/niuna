// Package db owns the Postgres connection pool. The Go backend is the
// only component that talks to the database (Supabase Postgres, RLS
// deny-all safety net; see supabase/migrations). No ORM: SQL stays
// explicit in the packages that use it.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool wraps a pgx connection pool.
type Pool struct {
	*pgxpool.Pool
}

// Connect creates a pool for the given DATABASE_URL. It does not require
// the database to be reachable yet; readiness is reported by Ping so the
// process can start and answer /healthz while the database recovers.
func Connect(ctx context.Context, databaseURL string, maxConns int32) (*Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// Parse errors can echo parts of the URL; keep credentials out.
		return nil, fmt.Errorf("parse DATABASE_URL: invalid connection string")
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = 0
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	// Production DATABASE_URL is Supabase's transaction-mode pooler,
	// which does not support server-side prepared statements; pgx's
	// default statement caching would fail there even though it works
	// against a direct Postgres connection in CI. The simple query
	// protocol avoids prepared statements entirely. Note the trade-off:
	// under simple protocol a raw []byte argument is sent as a bytea
	// hex literal, so jsonb writes must pass string + an explicit
	// ::jsonb cast (see jobs.Enqueue).
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}
	return &Pool{Pool: pool}, nil
}

// Ping checks database reachability with a short timeout, for /readyz.
func (p *Pool) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return p.Pool.Ping(ctx)
}
