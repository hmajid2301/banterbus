package pubsub

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
)

// INFO: One live PubSub subscription; one per WebSocket connection.
type Subscription struct {
	PlayerID uuid.UUID
	PubSub   *redis.PubSub
}

type Client struct {
	Redis       *redis.Client
	Subscribers map[string]Subscription
	mu          sync.RWMutex // INFO: Protects Subscribers and playerSubs.
	playerSubs  map[string]map[string]struct{}
}

// ponytail: socket-level bounds on the shared client. 1s is below the shortest
// configured screen timer (ALL_READY_TO_NEXT_SCREEN_FOR = 2s) and ~15x under
// the shortest wired phase (SHOW_REVEAL_SCREEN_FOR = 15s), so a stalled Redis
// fails the op inside the phase instead of pinning the state machine. PubSub
// Receive reads with timeout 0, so blocking subscriptions are unaffected by
// ReadTimeout.
const (
	redisDialTimeout  = time.Second
	redisReadTimeout  = time.Second
	redisWriteTimeout = time.Second
)

func NewRedisClient(address string, retries int) (Client, error) {
	r := redis.NewClient(&redis.Options{
		Addr:         address,
		Password:     "",
		DB:           0,
		MaxRetries:   retries,
		DialTimeout:  redisDialTimeout,
		ReadTimeout:  redisReadTimeout,
		WriteTimeout: redisWriteTimeout,
	})

	if err := redisotel.InstrumentTracing(r); err != nil {
		return Client{}, err
	}

	return Client{
		Redis:       r,
		Subscribers: map[string]Subscription{},
		playerSubs:  map[string]map[string]struct{}{},
	}, nil
}

// INFO: One subscription per connection; Redis fans out to every tab of a player.
func (c *Client) Subscribe(ctx context.Context, playerID uuid.UUID, subscriptionID string) <-chan *redis.Message {
	playerIDStr := playerID.String()

	c.mu.Lock()
	defer c.mu.Unlock()

	s := c.Redis.Subscribe(ctx, playerIDStr)
	c.Subscribers[subscriptionID] = Subscription{PlayerID: playerID, PubSub: s}

	if c.playerSubs[playerIDStr] == nil {
		c.playerSubs[playerIDStr] = make(map[string]struct{})
	}
	c.playerSubs[playerIDStr][subscriptionID] = struct{}{}

	return s.Channel()
}

func (c *Client) Publish(ctx context.Context, id uuid.UUID, msg []byte) error {
	const maxRetries = 3
	const retryDelay = 50 * time.Millisecond

	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		cmd := c.Redis.Publish(ctx, id.String(), msg)
		err := cmd.Err()

		if err == nil {
			if attempt > 0 {
				slog.DebugContext(ctx, "pubsub publish succeeded after retry",
					"player_id", id.String(),
					"attempt", attempt+1)
			}
			return nil
		}

		lastErr = err

		// Check if error is retryable (network timeout, connection issues)
		if !isRetryableRedisError(err) {
			slog.ErrorContext(ctx, "non-retryable pubsub publish error",
				"player_id", id.String(),
				"error", err)
			return err
		}

		// Don't retry on context cancellation
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if attempt < maxRetries {
			slog.WarnContext(ctx, "pubsub publish failed, retrying",
				"player_id", id.String(),
				"attempt", attempt+1,
				"max_retries", maxRetries,
				"error", err)

			time.Sleep(retryDelay * time.Duration(attempt+1))
		}
	}

	slog.ErrorContext(ctx, "pubsub publish failed after all retries",
		"player_id", id.String(),
		"max_retries", maxRetries,
		"error", lastErr)

	return lastErr
}

// isRetryableRedisError determines if a Redis error is worth retrying
func isRetryableRedisError(err error) bool {
	if err == nil {
		return false
	}

	// Check for network timeout errors
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}

	// Check for common retryable Redis errors
	errStr := err.Error()
	retryablePatterns := []string{
		"connection refused",
		"broken pipe",
		"connection reset",
		"i/o timeout",
		"network is unreachable",
		"temporary failure",
	}

	for _, pattern := range retryablePatterns {
		if strings.Contains(strings.ToLower(errStr), pattern) {
			return true
		}
	}

	return false
}

// INFO: Closes only this subscription and reports whether it was the player's last.
func (c *Client) Unsubscribe(subscriptionID string) (bool, error) {
	c.mu.Lock()
	subscription, ok := c.Subscribers[subscriptionID]
	if !ok {
		c.mu.Unlock()
		return false, fmt.Errorf("subscription %s not found", subscriptionID)
	}

	delete(c.Subscribers, subscriptionID)

	playerIDStr := subscription.PlayerID.String()
	delete(c.playerSubs[playerIDStr], subscriptionID)

	lastForPlayer := len(c.playerSubs[playerIDStr]) == 0
	if lastForPlayer {
		delete(c.playerSubs, playerIDStr)
	}
	c.mu.Unlock()

	var closeErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				closeErr = fmt.Errorf("panic during pubsub close: %v", r)
				slog.Error("PubSub close panic recovered", "error", r)
			}
		}()
		closeErr = subscription.PubSub.Close()
	}()

	return lastForPlayer, closeErr
}
