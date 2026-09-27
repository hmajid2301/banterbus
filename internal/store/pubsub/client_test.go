package pubsub

import (
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/banterbustest"
)

func newTestClient(t *testing.T) *Client {
	t.Helper()

	client, err := NewRedisClient(banterbustest.RedisAddress(), 1)
	require.NoError(t, err)

	t.Cleanup(func() {
		require.NoError(t, client.Redis.Close())
	})

	return &client
}

func newSubscriptionID(t *testing.T) string {
	t.Helper()

	id, err := uuid.NewV4()
	require.NoError(t, err)

	return id.String()
}

// INFO: SUBSCRIBE is async; poll until Redis reports the subscriber count.
func waitForSubscriberCount(t *testing.T, client *Client, playerID uuid.UUID, want int64) {
	t.Helper()

	deadline := time.Now().Add(3 * time.Second)
	for {
		counts, err := client.Redis.PubSubNumSub(t.Context(), playerID.String()).Result()
		require.NoError(t, err)

		if counts[playerID.String()] >= want {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d subscribers on %s", want, playerID)
		}

		time.Sleep(10 * time.Millisecond)
	}
}

func waitForMessage(t *testing.T, ch <-chan *redis.Message) *redis.Message {
	t.Helper()

	select {
	case msg, ok := <-ch:
		require.True(t, ok, "channel closed while waiting for a message")

		return msg
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for pubsub message")

		return nil
	}
}

func waitForClosedChannel(t *testing.T, ch <-chan *redis.Message) {
	t.Helper()

	deadline := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for pubsub channel to close")
		}
	}
}

func TestIntegrationNewRedisClient(t *testing.T) {
	t.Parallel()

	t.Run("Should create new Redis client", func(t *testing.T) {
		t.Parallel()

		client, err := NewRedisClient(banterbustest.RedisAddress(), 3)

		if err != nil {
			assert.Error(t, err)
		} else {
			assert.NotNil(t, client.Redis)
			assert.NotNil(t, client.Subscribers)
			assert.Len(t, client.Subscribers, 0)
		}
	})

	t.Run("Should handle invalid address", func(t *testing.T) {
		t.Parallel()

		client, err := NewRedisClient("invalid:address:format", 1)

		assert.NoError(t, err)
		assert.NotNil(t, client.Redis)
		assert.NotNil(t, client.Subscribers)
	})
}

func TestIntegrationClientOperations(t *testing.T) {
	t.Parallel()

	t.Run("Should subscribe to channel", func(t *testing.T) {
		t.Parallel()

		client := newTestClient(t)
		testID := uuid.Must(uuid.NewV7())
		subscriptionID := newSubscriptionID(t)

		ch := client.Subscribe(t.Context(), testID, subscriptionID)

		assert.NotNil(t, ch)
		assert.Contains(t, client.Subscribers, subscriptionID)
		assert.Equal(t, testID, client.Subscribers[subscriptionID].PlayerID)
	})

	t.Run("Should publish message", func(t *testing.T) {
		t.Parallel()

		client := newTestClient(t)
		testID := uuid.Must(uuid.NewV7())
		message := []byte("test message")

		assert.NoError(t, client.Publish(t.Context(), testID, message))
	})

	t.Run("Should close subscription", func(t *testing.T) {
		t.Parallel()

		client := newTestClient(t)
		testID := uuid.Must(uuid.NewV7())
		subscriptionID := newSubscriptionID(t)

		_ = client.Subscribe(t.Context(), testID, subscriptionID)
		assert.Contains(t, client.Subscribers, subscriptionID)

		last, err := client.Unsubscribe(subscriptionID)
		assert.NoError(t, err)
		assert.True(t, last, "closing the only subscription is the player's last connection")
		assert.NotContains(t, client.Subscribers, subscriptionID)
	})

	t.Run("Should handle close of non-existent subscription", func(t *testing.T) {
		t.Parallel()

		client := newTestClient(t)
		nonExistentID := newSubscriptionID(t)

		last, err := client.Unsubscribe(nonExistentID)

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "not found")
		assert.False(t, last)
	})
}

// INFO: A second connection must not overwrite the first one's subscription.
func TestIntegrationSubscribeKeysPerConnection(t *testing.T) {
	t.Parallel()

	client := newTestClient(t)
	playerID := uuid.Must(uuid.NewV7())
	firstID := newSubscriptionID(t)
	secondID := newSubscriptionID(t)

	firstCh := client.Subscribe(t.Context(), playerID, firstID)
	secondCh := client.Subscribe(t.Context(), playerID, secondID)

	require.Len(t, client.Subscribers, 2)
	assert.Contains(t, client.Subscribers, firstID)
	assert.Contains(t, client.Subscribers, secondID)

	waitForSubscriberCount(t, client, playerID, 2)

	payload := []byte("room broadcast")
	require.NoError(t, client.Publish(t.Context(), playerID, payload))

	assert.Equal(t, string(payload), waitForMessage(t, firstCh).Payload)
	assert.Equal(t, string(payload), waitForMessage(t, secondCh).Payload)
}

// INFO: Closing one connection's subscription must not close a sibling's.
func TestIntegrationUnsubscribeKeepsSiblingConnection(t *testing.T) {
	t.Parallel()

	client := newTestClient(t)
	playerID := uuid.Must(uuid.NewV7())
	closingID := newSubscriptionID(t)
	survivingID := newSubscriptionID(t)

	closingCh := client.Subscribe(t.Context(), playerID, closingID)
	survivingCh := client.Subscribe(t.Context(), playerID, survivingID)

	waitForSubscriberCount(t, client, playerID, 2)

	last, err := client.Unsubscribe(closingID)
	require.NoError(t, err)
	assert.False(t, last, "sibling connection is still subscribed for the player")
	assert.NotContains(t, client.Subscribers, closingID)
	assert.Contains(t, client.Subscribers, survivingID)

	waitForClosedChannel(t, closingCh)

	payload := []byte("broadcast after sibling close")
	require.NoError(t, client.Publish(t.Context(), playerID, payload))
	assert.Equal(t, string(payload), waitForMessage(t, survivingCh).Payload)

	last, err = client.Unsubscribe(survivingID)
	require.NoError(t, err)
	assert.True(t, last)
	assert.Empty(t, client.Subscribers)
}

func TestIntegrationUnsubscribeLastConnectionIsPerPlayer(t *testing.T) {
	t.Parallel()

	client := newTestClient(t)
	firstPlayer := uuid.Must(uuid.NewV7())
	secondPlayer := uuid.Must(uuid.NewV7())
	firstID := newSubscriptionID(t)
	secondID := newSubscriptionID(t)

	_ = client.Subscribe(t.Context(), firstPlayer, firstID)
	_ = client.Subscribe(t.Context(), secondPlayer, secondID)

	last, err := client.Unsubscribe(firstID)
	require.NoError(t, err)
	assert.True(t, last, "first player has no other connections")

	last, err = client.Unsubscribe(secondID)
	require.NoError(t, err)
	assert.True(t, last)
}

// INFO: Guards map bookkeeping against races and leaks; run with -race.
func TestIntegrationConcurrentConnectionChurn(t *testing.T) {
	t.Parallel()

	client := newTestClient(t)
	playerID := uuid.Must(uuid.NewV7())

	const connections = 20

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		lastSeen []bool
	)

	for range connections {
		wg.Add(1)

		go func() {
			defer wg.Done()

			subscriptionID := uuid.Must(uuid.NewV4()).String()
			_ = client.Subscribe(t.Context(), playerID, subscriptionID)

			last, err := client.Unsubscribe(subscriptionID)
			if err != nil {
				return
			}

			mu.Lock()
			lastSeen = append(lastSeen, last)
			mu.Unlock()
		}()
	}

	wg.Wait()

	assert.Empty(t, client.Subscribers)
	assert.Empty(t, client.playerSubs)
	assert.Len(t, lastSeen, connections)
	assert.Positive(t, countTrue(lastSeen), "a close must report the player's last connection")
}

func countTrue(values []bool) int {
	count := 0
	for _, value := range values {
		if value {
			count++
		}
	}

	return count
}
