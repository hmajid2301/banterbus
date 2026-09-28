package db_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sync"

	"gitlab.com/hmajid2301/banterbus/internal/banterbustest"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

func newLockTestStore(t *testing.T) (*db.DB, *pgxpool.Pool) {
	t.Helper()

	pool := banterbustest.NewDB(t)
	return db.NewDB(pool, 3, 100*time.Millisecond), pool
}

// TestIntegrationGameLockNoPermanentSkip proves a released lock can be
// re-acquired. Before the lock was pinned to one connection, release could run
// on a different pooled session and silently leave the lock held forever, so a
// later sweeper would always see acquired=false and skip the game.
func TestIntegrationGameLockNoPermanentSkip(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store, _ := newLockTestStore(t)
	key := uuid.Must(uuid.NewV7()).String()

	first, acquired, err := store.AcquireGameLock(ctx, key)
	require.NoError(t, err)
	require.True(t, acquired, "first sweeper should acquire the lock")

	_, acquired, err = store.AcquireGameLock(ctx, key)
	require.NoError(t, err)
	assert.False(t, acquired, "second sweeper must not steal a held lock")

	require.NoError(t, first(ctx))

	third, acquired, err := store.AcquireGameLock(ctx, key)
	require.NoError(t, err)
	require.True(t, acquired, "lock must be re-acquirable after release")
	require.NoError(t, third(ctx))
}

// TestIntegrationGameLockReleaseLeavesNoSessionLock proves release runs on the
// acquiring session: once released, no advisory lock for the key remains in
// pg_locks, so the pooled connection is not stained.
func TestIntegrationGameLockReleaseLeavesNoSessionLock(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store, pool := newLockTestStore(t)
	key := uuid.Must(uuid.NewV7()).String()

	release, acquired, err := store.AcquireGameLock(ctx, key)
	require.NoError(t, err)
	require.True(t, acquired)

	assert.Equal(t, 1, countAdvisoryLocks(t, pool, key), "lock should be held on one session")

	require.NoError(t, release(ctx))

	assert.Equal(t, 0, countAdvisoryLocks(t, pool, key), "release must leave no advisory lock behind")
}

func countAdvisoryLocks(t *testing.T, pool *pgxpool.Pool, key string) int {
	t.Helper()

	var count int
	err := pool.QueryRow(
		t.Context(),
		`SELECT COUNT(*) FROM pg_locks
		 WHERE locktype = 'advisory' AND objsubid = 1
		   AND objid::bigint = hashtext($1::text)::bigint & 4294967295`,
		key,
	).Scan(&count)
	require.NoError(t, err)
	return count
}

// TestIntegrationGameLockReleaseSurvivesConcurrentPoolUse is the concurrency
// variant of TestIntegrationGameLockReleaseLeavesNoSessionLock: other pool
// borrowers hold every idle connection (including the acquiring session) while
// the lock is released. A pool-routed release (the pre-pinning bug) then lands
// on a different session and silently leaks the lock — the isolated test cannot
// catch that because an idle pool deterministically hands back the acquiring
// connection.
func TestIntegrationGameLockReleaseSurvivesConcurrentPoolUse(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	store, pool := newLockTestStore(t)
	key := uuid.Must(uuid.NewV7()).String()

	release, acquired, err := store.AcquireGameLock(ctx, key)
	require.NoError(t, err)
	require.True(t, acquired)
	assert.Equal(t, 1, countAdvisoryLocks(t, pool, key), "lock should be held on one session")

	// Borrow every idle pooled connection before releasing. Borrowers must stay
	// below the pool's MaxConns (default max(4, NumCPU)) so the release itself
	// never blocks waiting for a connection.
	const borrowers = 3
	ready := make(chan struct{})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(borrowers)
	for range borrowers {
		go func() {
			defer wg.Done()
			conn, err := pool.Acquire(ctx)
			if err != nil {
				return
			}
			defer conn.Release()
			ready <- struct{}{}
			<-stop
		}()
	}
	for range borrowers {
		<-ready
	}

	require.NoError(t, release(ctx))
	close(stop)
	wg.Wait()

	assert.Equal(t, 0, countAdvisoryLocks(t, pool, key),
		"release must drop the lock even when the acquiring session is in use elsewhere")
}
