package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const persistTimeout = 2 * time.Second

// Persister stores session snapshots outside the process.
type Persister interface {
	Save(ctx context.Context, snap Snapshot, ttl time.Duration) error
	Load(ctx context.Context) ([]Snapshot, error)
}

// SetPersister makes the store write every change through p.
func (s *Store) SetPersister(p Persister) { s.persister = p }

// Persist writes the session's current state. Holding sess.Mu across the
// write keeps writes in the same order as the changes they record.
func (s *Store) Persist(ctx context.Context, sess *Session) error {
	if s.persister == nil {
		return nil
	}
	sess.Mu.Lock()
	defer sess.Mu.Unlock()
	ttl := SessionTTL - time.Since(sess.Created)
	if ttl <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), persistTimeout)
	defer cancel()
	return s.persister.Save(ctx, sess.Snapshot(), ttl)
}

// Load restores persisted sessions into the store.
func (s *Store) Load(ctx context.Context, now time.Time) (int, error) {
	if s.persister == nil {
		return 0, nil
	}
	snaps, err := s.persister.Load(ctx)
	n, restoreErr := s.Restore(snaps, now)
	return n, errors.Join(err, restoreErr)
}

const redisKeyPrefix = "quiz:session:"

type RedisPersister struct {
	Client redis.UniversalClient
}

func (r RedisPersister) Save(ctx context.Context, snap Snapshot, ttl time.Duration) error {
	b, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	return r.Client.Set(ctx, redisKeyPrefix+snap.ID, b, ttl).Err()
}

func (r RedisPersister) Load(ctx context.Context) ([]Snapshot, error) {
	var (
		out  []Snapshot
		errs []error
	)
	iter := r.Client.Scan(ctx, 0, redisKeyPrefix+"*", 100).Iterator()
	for iter.Next(ctx) {
		b, err := r.Client.Get(ctx, iter.Val()).Bytes()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		var snap Snapshot
		if err := json.Unmarshal(b, &snap); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", iter.Val(), err))
			continue
		}
		out = append(out, snap)
	}
	return out, errors.Join(append(errs, iter.Err())...)
}
