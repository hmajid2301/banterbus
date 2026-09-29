package pubsub

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublishFailsWithinTimeoutWhenRedisStalls(t *testing.T) {
	t.Parallel()

	address := stallTCP(t)

	client, err := NewRedisClient(address, 1)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Redis.Close() })

	playerID := uuid.Must(uuid.NewV4())

	start := time.Now()
	done := make(chan error, 1)
	go func() {
		done <- client.Redis.Publish(context.Background(), playerID.String(), []byte("hello")).Err()
	}()

	select {
	case publishErr := <-done:
		elapsed := time.Since(start)
		require.Error(t, publishErr, "publish to a stalled Redis must fail")
		assert.Less(t, elapsed, 4*time.Second,
			"publish to a stalled Redis must fail fast, took %s", elapsed)
	case <-time.After(15 * time.Second):
		t.Fatal("publish to a stalled Redis did not return within 15s")
	}
}

func stallTCP(t *testing.T) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	var (
		mu    sync.Mutex
		conns []net.Conn
	)

	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}

			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()

	t.Cleanup(func() {
		_ = listener.Close()

		mu.Lock()
		defer mu.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
	})

	return listener.Addr().String()
}
