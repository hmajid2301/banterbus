package db_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

// TestIntegrationStatementTimeoutBoundsSlowQuery proves the pool's
// statement_timeout cancels a query that would otherwise run to completion, so
// a slow or lock-blocked Postgres cannot pin a state machine. pg_sleep(5) only
// returns the query_canceled SQLSTATE when the server-side timeout fires.
func TestIntegrationStatementTimeoutBoundsSlowQuery(t *testing.T) {
	t.Parallel()

	pool, err := db.NewPool(t.Context(), testDatabaseURI())
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	start := time.Now()
	_, err = pool.Exec(t.Context(), "SELECT pg_sleep(5)")
	elapsed := time.Since(start)

	require.Error(t, err, "slow query must be cancelled by statement_timeout")

	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	assert.Equal(t, "57014", pgErr.Code, "expected query_canceled from statement_timeout")
	assert.Less(t, elapsed, 3*time.Second, "slow query must be cancelled fast, took %s", elapsed)
}

func testDatabaseURI() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%s/postgres?sslmode=disable",
		envOrDefault("BANTERBUS_DB_USER", "postgres"),
		envOrDefault("BANTERBUS_DB_PASSWORD", "postgres"),
		envOrDefault("BANTERBUS_DB_HOST", "localhost"),
		envOrDefault("BANTERBUS_DB_PORT", "5432"),
	)
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}
