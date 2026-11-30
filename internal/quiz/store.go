package quiz

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	// SessionTTL is how long a room survives without activity.
	SessionTTL     = time.Hour
	tokenLength    = 6
	tokenAlphabet  = "0123456789abcdefghjkmnpqrstvwxyz"
	sessionIDBytes = 16
	maxSessions    = 100
	tokenAttempts  = 10
	missLimit      = 30
	joinLimit      = 240
	answerLimit    = 30
	actionLimit    = 120
	createLimit    = 10
	missKeys       = 1024
)

// ErrRateLimited means a client made too many unknown-token lookups.
var ErrRateLimited = errors.New("rate limited")

// IsToken reports whether s has the join-token shape. It never consults the
// store, so callers can branch on it without creating a lookup oracle.
func IsToken(s string) bool {
	if len(s) != tokenLength {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune(tokenAlphabet, r) {
			return false
		}
	}
	return true
}

// Session wraps a Game. Callers must hold Mu around every Game call.
type Session struct {
	Mu      sync.Mutex
	ID      string
	Token   string
	Owner   string
	Created time.Time
	Active  time.Time
	Game    *Game
}

type Store struct {
	// Joins per session, answers per player, host actions per session and
	// creates per owner, all per minute.
	JoinLimit   *Limiter
	AnswerLimit *Limiter
	ActionLimit *Limiter
	CreateLimit *Limiter

	misses    *Limiter
	persister Persister
	mu        sync.Mutex
	byID      map[string]*Session
	byToken   map[string]*Session
	byPlayer  map[uuid.UUID]*Session
	players   map[uuid.UUID]*playerLock
}

type playerLock struct {
	mu   sync.Mutex
	refs int
}

func NewStore() *Store {
	return &Store{
		JoinLimit:   NewLimiter(joinLimit, time.Minute, maxSessions),
		AnswerLimit: NewLimiter(answerLimit, time.Minute, maxSessions*MaxPlayers),
		ActionLimit: NewLimiter(actionLimit, time.Minute, maxSessions),
		CreateLimit: NewLimiter(createLimit, time.Minute, missKeys),
		misses:      NewLimiter(missLimit, time.Minute, missKeys),
		byID:        map[string]*Session{},
		byToken:     map[string]*Session{},
		byPlayer:    map[uuid.UUID]*Session{},
		players:     map[uuid.UUID]*playerLock{},
	}
}

func (s *Store) Create(owner string, q Quiz, skin string, now time.Time) (*Session, error) {
	if err := Validate(q); err != nil {
		return nil, err
	}
	if skin != SkinNeutral && skin != SkinArcade {
		return nil, fmt.Errorf("%w: skin must be neutral or arcade", ErrInvalid)
	}
	idBytes := make([]byte, sessionIDBytes)
	if _, err := rand.Read(idBytes); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.byID) >= maxSessions {
		return nil, fmt.Errorf("%w: too many live sessions", ErrFull)
	}
	token, err := s.newToken()
	if err != nil {
		return nil, err
	}
	sess := &Session{
		ID:      hex.EncodeToString(idBytes),
		Token:   token,
		Owner:   owner,
		Created: now,
		Active:  now,
		Game:    NewGame(q, skin),
	}
	s.byID[sess.ID] = sess
	s.byToken[token] = sess
	return sess, nil
}

func (s *Store) newToken() (string, error) {
	b := make([]byte, tokenLength)
	for range tokenAttempts {
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		for i := range b {
			b[i] = tokenAlphabet[int(b[i])%len(tokenAlphabet)]
		}
		if _, taken := s.byToken[string(b)]; !taken {
			return string(b), nil
		}
	}
	return "", fmt.Errorf("%w: could not allocate join token", ErrFull)
}

func (s *Store) Get(id string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byID[id]
	return sess, ok
}

func (s *Store) ByToken(token string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byToken[token]
	return sess, ok
}

// Lookup resolves a join token for a client (IP). A client that recently made
// too many unknown-token lookups is refused even for valid tokens.
func (s *Store) Lookup(token, client string, now time.Time) (*Session, error) {
	if s.misses.Blocked(client, now) {
		return nil, ErrRateLimited
	}
	sess, ok := s.ByToken(token)
	if !ok {
		s.misses.Allow(client, now)
		return nil, ErrNotFound
	}
	return sess, nil
}

func (s *Store) ByPlayer(id uuid.UUID) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.byPlayer[id]
	return sess, ok
}

// Join atomically adds a player and moves their binding to a live session.
func (s *Store) Join(sess *Session, id uuid.UUID, nickname string) error {
	unlock := s.lockPlayer(id)
	defer unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byID[sess.ID] != sess {
		return ErrNotFound
	}
	sess.Mu.Lock()
	defer sess.Mu.Unlock()
	if err := sess.Game.Join(id, nickname); err != nil {
		return err
	}
	sess.Game.SetConnected(id, true)
	s.byPlayer[id] = sess
	return nil
}

// WithPlayerSession orders deliveries against each other and session switches.
// The callback must not join or deliver again for the same player.
func (s *Store) WithPlayerSession(id uuid.UUID, fn func(*Session) error) error {
	unlock := s.lockPlayer(id)
	defer unlock()
	sess, ok := s.ByPlayer(id)
	if !ok {
		return ErrNotFound
	}
	return fn(sess)
}

func (s *Store) lockPlayer(id uuid.UUID) func() {
	s.mu.Lock()
	lock := s.players[id]
	if lock == nil {
		lock = &playerLock{}
		s.players[id] = lock
	}
	lock.refs++
	s.mu.Unlock()
	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		s.mu.Lock()
		defer s.mu.Unlock()
		lock.refs--
		if lock.refs == 0 {
			delete(s.players, id)
		}
	}
}

// Expire drops sessions idle for SessionTTL.
func (s *Store) Expire(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.byID {
		sess.Mu.Lock()
		idle := now.Sub(sess.Active)
		sess.Mu.Unlock()
		if idle < SessionTTL {
			continue
		}
		delete(s.byID, id)
		delete(s.byToken, sess.Token)
		for pid, ps := range s.byPlayer {
			if ps == sess {
				delete(s.byPlayer, pid)
			}
		}
	}
}

// ClientIP returns the caller's IP. X-Forwarded-For is trusted only when the
// direct peer is loopback (the local reverse proxy); its last entry is the
// address that proxy saw.
func ClientIP(remoteAddr, forwardedFor string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() || forwardedFor == "" {
		return host
	}
	parts := strings.Split(forwardedFor, ",")
	if last := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(last) != nil {
		return last
	}
	return host
}

// Limiter is a fixed-window counter keyed by string, bounded in size.
type Limiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	maxKey int
	hits   map[string]*windowCount
}

type windowCount struct {
	start time.Time
	n     int
}

func NewLimiter(limit int, window time.Duration, maxKeys int) *Limiter {
	return &Limiter{limit: limit, window: window, maxKey: maxKeys, hits: map[string]*windowCount{}}
}

func (l *Limiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.hits[key]
	if !ok || now.Sub(w.start) >= l.window {
		if !ok && len(l.hits) >= l.maxKey {
			l.prune(now)
			if len(l.hits) >= l.maxKey {
				return false
			}
		}
		l.hits[key] = &windowCount{start: now, n: 1}
		return true
	}
	if w.n >= l.limit {
		return false
	}
	w.n++
	return true
}

// Blocked reports whether key has used its allowance without recording a hit.
func (l *Limiter) Blocked(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.hits[key]
	return ok && now.Sub(w.start) < l.window && w.n >= l.limit
}

func (l *Limiter) prune(now time.Time) {
	for k, w := range l.hits {
		if now.Sub(w.start) >= l.window {
			delete(l.hits, k)
		}
	}
}
