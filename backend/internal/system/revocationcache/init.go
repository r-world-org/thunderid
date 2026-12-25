// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package revocationcache maintains the Resource Server's in-memory snapshot of revoked tokens and
// answers revocation checks for the RS enforcement point. It is read-only: it syncs the deny list
// from a pluggable source on a configurable interval and never writes to it. The single-token
// revocation write path lives in internal/oauth/oauth2/revocation and must not be imported here.
package revocationcache

import (
	"context"
	"fmt"
	"time"
)

// sourceDB is the cfg.Source value selecting the operation-database sync source (the only one today).
const sourceDB = "db"

// defaultSyncInterval is used when cfg.SyncInterval is not a positive duration.
const defaultSyncInterval = time.Minute

// Initialize builds the RS revocation enforcer and its background syncer from cfg. When disabled it
// returns no-op implementations. Otherwise it selects the sync source from cfg.Source, performs a
// synchronous initial load of the deny-list snapshot, and returns the enforcer (consulted on the
// request hot path) together with the syncer (whose lifecycle the caller owns). An unsupported source
// or failed initial load returns an error: an empty deny list must never be used to authorize tokens.
func Initialize(cfg Config) (EnforcerInterface, Syncer, error) {
	if !cfg.Enabled {
		return noopEnforcer{}, noopSyncer{}, nil
	}

	source, err := selectSource(cfg.Source)
	if err != nil {
		return nil, nil, err
	}

	enforcer, syncer, err := initializeWithSource(cfg, source)
	if err != nil {
		return nil, nil, err
	}
	return enforcer, syncer, nil
}

// selectSource resolves cfg.Source to a syncSource. An empty value defaults to the database source.
func selectSource(source string) (syncSource, error) {
	switch source {
	case "", sourceDB:
		return newDBSource(), nil
	default:
		return nil, fmt.Errorf("%w: %q", errUnsupportedSource, source)
	}
}

// initializeWithSource wires the cache, enforcer, and syncer against the given source and performs a
// synchronous initial load. It is the seam the tests drive with a fake source. A failed initial load
// returns an error so callers cannot start serving requests with an empty deny list.
func initializeWithSource(cfg Config, source syncSource) (EnforcerInterface, Syncer, error) {
	interval := cfg.SyncInterval
	if interval <= 0 {
		interval = defaultSyncInterval
	}

	cache := newRevokedCache()
	s := newSyncer(source, cache, interval)
	if err := s.refresh(context.Background()); err != nil {
		return nil, nil, fmt.Errorf("failed to load initial revoked token snapshot: %w", err)
	}

	// Permit one missed polling cycle before failing closed. This tolerates a transient refresh
	// failure while bounding the age of any snapshot used for authorization to two sync intervals.
	return newEnforcerWithMaxAge(cache, interval*2), s, nil
}
