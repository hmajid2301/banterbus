package quiz

import (
	"fmt"
	"time"

	"github.com/gofrs/uuid/v5"
)

// Snapshot is the persisted form of a Session, so live rooms survive a restart.
type Snapshot struct {
	ID      string       `json:"id"`
	Token   string       `json:"token"`
	Owner   string       `json:"owner"`
	Created time.Time    `json:"created"`
	Active  time.Time    `json:"active"`
	Quiz    Quiz         `json:"quiz"`
	Skin    string       `json:"skin"`
	Players []playerSnap `json:"players"`
	Rounds  []*roundSnap `json:"rounds"`
	Current int          `json:"current"`
	Stage   int          `json:"stage"`
	Winner  bool         `json:"winner"`
	Seq     int          `json:"seq"`
}

type playerSnap struct {
	ID       uuid.UUID      `json:"id"`
	Nickname string         `json:"nickname"`
	Total    int            `json:"total"`
	ScoreSeq int            `json:"scoreSeq"`
	Earned   map[string]int `json:"earned"`
}

type answerSnap struct {
	Player  uuid.UUID     `json:"player"`
	Choice  Choice        `json:"choice"`
	Seq     int           `json:"seq"`
	Elapsed time.Duration `json:"elapsed"`
}

type roundSnap struct {
	Opened   time.Time    `json:"opened"`
	Revealed bool         `json:"revealed"`
	Answers  []answerSnap `json:"answers"`
	Counts   [4]int       `json:"counts"`
}

// Snapshot captures the session. Callers must hold sess.Mu.
func (sess *Session) Snapshot() Snapshot {
	g := sess.Game
	s := Snapshot{
		ID: sess.ID, Token: sess.Token, Owner: sess.Owner, Created: sess.Created, Active: sess.Active,
		Quiz: g.quiz, Skin: g.skin, Current: g.current, Stage: int(g.stage), Winner: g.winner, Seq: g.seq,
		Players: make([]playerSnap, len(g.players)),
		Rounds:  make([]*roundSnap, len(g.rounds)),
	}
	for i, p := range g.players {
		s.Players[i] = playerSnap{
			ID:       p.id,
			Nickname: p.nickname,
			Total:    p.total,
			ScoreSeq: p.scoreSeq,
			Earned:   p.earned,
		}
	}
	for i, r := range g.rounds {
		if r == nil {
			continue
		}
		rs := &roundSnap{
			Opened:   r.opened,
			Revealed: r.revealed,
			Counts:   r.counts,
			Answers:  make([]answerSnap, 0, len(r.answers)),
		}
		for id, a := range r.answers {
			rs.Answers = append(rs.Answers, answerSnap{Player: id, Choice: a.choice, Seq: a.seq, Elapsed: a.elapsed})
		}
		s.Rounds[i] = rs
	}
	return s
}

func (s Snapshot) session() (*Session, error) {
	if err := Validate(s.Quiz); err != nil {
		return nil, err
	}
	if len(s.Rounds) != len(s.Quiz.Questions) || s.Current < -1 || s.Current >= len(s.Quiz.Questions) ||
		!IsToken(s.Token) || s.ID == "" {
		return nil, fmt.Errorf("%w: corrupt snapshot", ErrInvalid)
	}
	g := NewGame(s.Quiz, s.Skin)
	g.current, g.stage, g.winner, g.seq = s.Current, stage(s.Stage), s.Winner, s.Seq
	for i, ps := range s.Players {
		earned := ps.Earned
		if earned == nil {
			earned = map[string]int{}
		}
		p := &player{
			id:       ps.ID,
			nickname: ps.Nickname,
			joinSeq:  i,
			total:    ps.Total,
			scoreSeq: ps.ScoreSeq,
			earned:   earned,
		}
		g.players = append(g.players, p)
		g.byID[p.id] = p
	}
	for i, rs := range s.Rounds {
		if rs == nil {
			continue
		}
		r := &round{opened: rs.Opened, revealed: rs.Revealed, counts: rs.Counts, answers: map[uuid.UUID]answer{}}
		for _, a := range rs.Answers {
			if _, ok := g.byID[a.Player]; ok {
				r.answers[a.Player] = answer{choice: a.Choice, seq: a.Seq, elapsed: a.Elapsed}
			}
		}
		g.rounds[i] = r
	}
	if g.current >= 0 && g.rounds[g.current] == nil {
		return nil, fmt.Errorf("%w: corrupt snapshot", ErrInvalid)
	}
	active := s.Active
	if active.IsZero() {
		active = s.Created
	}
	return &Session{ID: s.ID, Token: s.Token, Owner: s.Owner, Created: s.Created, Active: active, Game: g}, nil
}

// Restore adds sessions from snapshots, skipping expired or invalid ones.
// Players start disconnected and are marked connected when their socket returns.
func (s *Store) Restore(snaps []Snapshot, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	restored := 0
	var errs []error
	for _, snap := range snaps {
		active := snap.Active
		if active.IsZero() {
			active = snap.Created
		}
		if now.Sub(active) >= SessionTTL || len(s.byID) >= maxSessions {
			continue
		}
		if _, taken := s.byID[snap.ID]; taken {
			continue
		}
		if _, taken := s.byToken[snap.Token]; taken {
			continue
		}
		sess, err := snap.session()
		if err != nil {
			errs = append(errs, fmt.Errorf("session %s: %w", snap.ID, err))
			continue
		}
		s.byID[sess.ID] = sess
		s.byToken[sess.Token] = sess
		for _, id := range sess.Game.Players() {
			s.byPlayer[id] = sess
		}
		restored++
	}
	if len(errs) > 0 {
		return restored, fmt.Errorf("restore: %v", errs)
	}
	return restored, nil
}
