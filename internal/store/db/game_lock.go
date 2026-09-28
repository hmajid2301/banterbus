package db

import "context"

// GameLockRelease releases a game advisory lock and returns the pinned
// connection it was held on back to the pool. It must be called exactly once
// for every successful AcquireGameLock.
type GameLockRelease func(ctx context.Context) error

// AcquireGameLock pins a single pooled connection and takes the session-scoped
// advisory lock for gameStateID on it. Advisory locks belong to a session, so
// the unlock MUST run on the same connection that acquired it; running it on
// another pooled connection is a silent no-op and leaks the lock until that
// connection is recycled. Returning a release closure that captures the pinned
// connection makes acquire and release share a session by construction.
//
// The returned release is non-nil only when acquired is true. If the lock is
// already held elsewhere, the connection is returned to the pool and acquired
// is false.
func (db *DB) AcquireGameLock(ctx context.Context, gameStateID string) (GameLockRelease, bool, error) {
	conn, err := db.pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}

	queries := New(conn)
	acquired, err := queries.TryAcquireGameLock(ctx, gameStateID)
	if err != nil {
		conn.Release()
		return nil, false, err
	}

	if !acquired {
		conn.Release()
		return nil, false, nil
	}

	release := func(ctx context.Context) error {
		defer conn.Release()

		// INFO: the caller's context may already be cancelled (e.g. shutdown).
		// The session lock must still be dropped before the connection is
		// returned to the pool, otherwise the next borrower inherits it.
		return queries.ReleaseGameLock(context.WithoutCancel(ctx), gameStateID)
	}

	return release, true, nil
}
