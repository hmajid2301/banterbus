package quiz

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
)

const (
	AnswerWindow  = 15 * time.Second
	MaxPlayers    = 200
	maxPoints     = 1000
	minPoints     = 500
	recentJoins   = 5
	hostStandings = 10
	winnerTop     = 3
)

type Phase string

const (
	PhaseWaiting     Phase = "waiting"
	PhaseOpen        Phase = "open"
	PhaseClosed      Phase = "closed"
	PhaseRevealed    Phase = "revealed"
	PhaseLeaderboard Phase = "leaderboard"
	PhaseWinner      Phase = "winner"
)

type ActionType string

const (
	ActionOpen        ActionType = "open"
	ActionReveal      ActionType = "reveal"
	ActionLeaderboard ActionType = "leaderboard"
	ActionWinner      ActionType = "winner"
)

type HostAction struct {
	Type       ActionType `json:"type"`
	QuestionID string     `json:"questionId,omitempty"`
}

type Receipt struct {
	QuestionID string `json:"questionId"`
	Choice     Choice `json:"choice"`
	Saved      bool   `json:"saved"`
}

// HostView is the projector state. SessionID and JoinURL are filled by the caller.
type HostView struct {
	SessionID       string     `json:"sessionId"`
	JoinURL         string     `json:"joinUrl"`
	Phase           Phase      `json:"phase"`
	QuestionID      *string    `json:"questionId"`
	ServerNow       int64      `json:"serverNow"`
	ClosesAt        *int64     `json:"closesAt"`
	Joined          int        `json:"joined"`
	Connected       int        `json:"connected"`
	RecentNicknames []string   `json:"recentNicknames"`
	AnsweredCount   int        `json:"answeredCount"`
	Counts          *[4]int    `json:"counts"`
	Standings       []Standing `json:"standings"`
	RoundsDone      []string   `json:"roundsDone"`
}

type AudienceQuestion struct {
	ID      string    `json:"id"`
	Number  int       `json:"number"`
	Total   int       `json:"total"`
	Prompt  string    `json:"prompt"`
	Options [4]string `json:"options"`
	Rule    string    `json:"rule,omitempty"`
}

type AudienceReveal struct {
	Correct     Choice   `json:"correct"`
	Explanation string   `json:"explanation"`
	RevealItems []string `json:"revealItems,omitempty"`
	Counts      [4]int   `json:"counts"`
}

// AudienceView is one player's view. Fields that could leak correctness are
// only set from reveal onward.
type AudienceView struct {
	Title           string            `json:"title"`
	Phase           Phase             `json:"phase"`
	ServerNow       int64             `json:"serverNow"`
	ClosesAt        *int64            `json:"closesAt"`
	Joined          int               `json:"joined"`
	RecentNicknames []string          `json:"recentNicknames"`
	Question        *AudienceQuestion `json:"question"`
	Reveal          *AudienceReveal   `json:"reveal"`
	IsPlayer        bool              `json:"isPlayer"`
	Nickname        string            `json:"nickname,omitempty"`
	MyChoice        *Choice           `json:"myChoice"`
	Earned          *int              `json:"earned"`
	Total           *int              `json:"total"`
	Rank            *int              `json:"rank"`
	Top             []Standing        `json:"top"`
}

type answer struct {
	choice  Choice
	seq     int
	elapsed time.Duration
}

type round struct {
	opened   time.Time
	revealed bool
	answers  map[uuid.UUID]answer
	counts   [4]int
}

type player struct {
	id        uuid.UUID
	nickname  string
	joinSeq   int
	total     int
	scoreSeq  int // acceptance sequence of the correct answer that produced total
	connected bool
	earned    map[string]int
}

type stage int

const (
	stageOpen stage = iota
	stageRevealed
	stageLeaderboard
)

type Game struct {
	quiz    Quiz
	digest  string
	skin    string
	players []*player
	byID    map[uuid.UUID]*player
	rounds  []*round
	current int // -1 while waiting
	stage   stage
	winner  bool
	seq     int
}

func NewGame(q Quiz, skin string) *Game {
	return &Game{
		quiz:    q,
		digest:  Digest(q),
		skin:    skin,
		byID:    map[uuid.UUID]*player{},
		rounds:  make([]*round, len(q.Questions)),
		current: -1,
	}
}

func (g *Game) Digest() string { return g.digest }
func (g *Game) Skin() string   { return g.skin }
func (g *Game) Quiz() Quiz     { return g.quiz }

func (g *Game) Players() []uuid.UUID {
	ids := make([]uuid.UUID, len(g.players))
	for i, p := range g.players {
		ids[i] = p.id
	}
	return ids
}

// Finished reports whether the winner has been shown (joins are closed).
func (g *Game) Finished() bool { return g.winner }

func (g *Game) HasPlayer(id uuid.UUID) bool {
	_, ok := g.byID[id]
	return ok
}

// SetConnected records socket presence; it never removes a player.
func (g *Game) SetConnected(id uuid.UUID, connected bool) {
	if p, ok := g.byID[id]; ok {
		p.connected = connected
	}
}

// Join adds a player, or is a no-op for an existing one (resume).
func (g *Game) Join(id uuid.UUID, nickname string) error {
	if _, ok := g.byID[id]; ok {
		return nil
	}
	if g.winner {
		return fmt.Errorf("%w: quiz has finished", ErrClosed)
	}
	if len(g.players) >= MaxPlayers {
		return fmt.Errorf("%w: room is full", ErrFull)
	}
	name, err := NormalizeNickname(nickname)
	if err != nil {
		return err
	}
	p := &player{id: id, nickname: name, joinSeq: len(g.players), connected: true, earned: map[string]int{}}
	g.players = append(g.players, p)
	g.byID[id] = p
	return nil
}

func (g *Game) Answer(id uuid.UUID, questionID string, choice Choice, now time.Time) (Receipt, error) {
	if _, ok := g.byID[id]; !ok {
		return Receipt{}, fmt.Errorf("%w: not a player", ErrNotFound)
	}
	if choice.index() < 0 {
		return Receipt{}, fmt.Errorf("%w: choice", ErrInvalid)
	}
	if g.current < 0 || g.quiz.Questions[g.current].ID != questionID {
		return Receipt{}, fmt.Errorf("%w: question is not open", ErrClosed)
	}
	r := g.rounds[g.current]
	if prev, ok := r.answers[id]; ok {
		if prev.choice != choice {
			return Receipt{}, fmt.Errorf("%w: answer already locked", ErrConflict)
		}
		return Receipt{QuestionID: questionID, Choice: choice, Saved: true}, nil
	}
	elapsed := now.Sub(r.opened)
	if r.revealed || elapsed > AnswerWindow {
		return Receipt{}, fmt.Errorf("%w: time is up", ErrClosed)
	}
	g.seq++
	r.answers[id] = answer{choice: choice, seq: g.seq, elapsed: max(elapsed, 0)}
	return Receipt{QuestionID: questionID, Choice: choice, Saved: true}, nil
}

func points(elapsed time.Duration) int {
	ratio := math.Min(math.Max(float64(elapsed)/float64(AnswerWindow), 0), 1)
	return int(math.Round(maxPoints - (maxPoints-minPoints)*ratio))
}

// Apply performs a host transition. Duplicate or backward actions are no-ops;
// skipped prerequisites return ErrConflict.
func (g *Game) Apply(a HostAction, now time.Time) error {
	if a.Type == ActionWinner {
		return g.applyWinner()
	}
	k := slices.IndexFunc(g.quiz.Questions, func(q Question) bool { return q.ID == a.QuestionID })
	if k < 0 {
		return fmt.Errorf("%w: unknown question %q", ErrInvalid, a.QuestionID)
	}
	if g.winner || k < g.current {
		return nil
	}
	switch a.Type {
	case ActionOpen:
		return g.applyOpen(k, now)
	case ActionReveal:
		return g.advance(k, stageRevealed)
	case ActionLeaderboard:
		return g.advance(k, stageLeaderboard)
	default:
		return fmt.Errorf("%w: unknown action %q", ErrInvalid, a.Type)
	}
}

func (g *Game) applyOpen(k int, now time.Time) error {
	if k == g.current {
		return nil
	}
	if k != g.current+1 || (g.current >= 0 && g.stage != stageLeaderboard) {
		return fmt.Errorf("%w: previous round not finished", ErrConflict)
	}
	g.current = k
	g.stage = stageOpen
	g.rounds[k] = &round{opened: now, answers: map[uuid.UUID]answer{}}
	return nil
}

func (g *Game) advance(k int, to stage) error {
	if k != g.current {
		return fmt.Errorf("%w: question not open", ErrConflict)
	}
	if g.stage >= to {
		return nil
	}
	if g.stage != to-1 {
		return fmt.Errorf("%w: skipped step", ErrConflict)
	}
	if to == stageRevealed {
		g.settle(k)
	}
	g.stage = to
	return nil
}

func (g *Game) settle(k int) {
	r := g.rounds[k]
	q := g.quiz.Questions[k]
	r.revealed = true
	for id, a := range r.answers {
		r.counts[a.choice.index()]++
		p := g.byID[id]
		if a.choice != q.Correct {
			p.earned[q.ID] = 0
			continue
		}
		pts := points(a.elapsed)
		p.earned[q.ID] = pts
		p.total += pts
		p.scoreSeq = a.seq
	}
	for _, p := range g.players {
		if _, ok := p.earned[q.ID]; !ok {
			p.earned[q.ID] = 0
		}
	}
}

func (g *Game) applyWinner() error {
	if g.winner {
		return nil
	}
	if g.current != len(g.quiz.Questions)-1 || g.stage != stageLeaderboard {
		return fmt.Errorf("%w: final leaderboard not shown", ErrConflict)
	}
	g.winner = true
	return nil
}

// ranked returns players by total desc, then earliest scoring answer, then join order.
func (g *Game) ranked() []*player {
	out := slices.Clone(g.players)
	slices.SortStableFunc(out, func(a, b *player) int {
		if a.total != b.total {
			return b.total - a.total
		}
		if a.total > 0 && a.scoreSeq != b.scoreSeq {
			return a.scoreSeq - b.scoreSeq
		}
		return a.joinSeq - b.joinSeq
	})
	return out
}

func standings(ps []*player, limit int) []Standing {
	n := min(len(ps), limit)
	out := make([]Standing, n)
	for i := range n {
		out[i] = Standing{Rank: i + 1, Nickname: ps[i].nickname, Score: ps[i].total}
	}
	return out
}

func (g *Game) phase(now time.Time) Phase {
	switch {
	case g.winner:
		return PhaseWinner
	case g.current < 0:
		return PhaseWaiting
	case g.stage == stageLeaderboard:
		return PhaseLeaderboard
	case g.stage == stageRevealed:
		return PhaseRevealed
	case now.Sub(g.rounds[g.current].opened) > AnswerWindow:
		return PhaseClosed
	default:
		return PhaseOpen
	}
}

func (g *Game) closesAt() *int64 {
	if g.current < 0 || g.winner || g.stage != stageOpen {
		return nil
	}
	at := g.rounds[g.current].opened.Add(AnswerWindow).UnixMilli()
	return &at
}

func (g *Game) recent() []string {
	start := max(len(g.players)-recentJoins, 0)
	out := make([]string, 0, recentJoins)
	for _, p := range g.players[start:] {
		out = append(out, p.nickname)
	}
	return out
}

func (g *Game) roundsDone() []string {
	out := []string{}
	for i, r := range g.rounds {
		if r != nil && r.revealed {
			out = append(out, g.quiz.Questions[i].ID)
		}
	}
	return out
}

func (g *Game) HostView(now time.Time) HostView {
	v := HostView{
		Phase:           g.phase(now),
		ServerNow:       now.UnixMilli(),
		ClosesAt:        g.closesAt(),
		Joined:          len(g.players),
		RecentNicknames: g.recent(),
		RoundsDone:      g.roundsDone(),
	}
	for _, p := range g.players {
		if p.connected {
			v.Connected++
		}
	}
	if g.current >= 0 {
		id := g.quiz.Questions[g.current].ID
		v.QuestionID = &id
		r := g.rounds[g.current]
		v.AnsweredCount = len(r.answers)
		if r.revealed {
			counts := r.counts
			v.Counts = &counts
			v.Standings = standings(g.ranked(), hostStandings)
		}
	}
	return v
}

func (g *Game) AudienceView(id uuid.UUID, now time.Time) AudienceView {
	v := AudienceView{
		Title:           g.quiz.Title,
		Phase:           g.phase(now),
		ServerNow:       now.UnixMilli(),
		ClosesAt:        g.closesAt(),
		Joined:          len(g.players),
		RecentNicknames: g.recent(),
	}
	p, isPlayer := g.byID[id]
	if isPlayer {
		v.IsPlayer = true
		v.Nickname = p.nickname
		total := p.total
		v.Total = &total
	}
	if g.current >= 0 && !g.winner {
		q := g.quiz.Questions[g.current]
		r := g.rounds[g.current]
		v.Question = &AudienceQuestion{
			ID: q.ID, Number: g.current + 1, Total: len(g.quiz.Questions),
			Prompt: q.Prompt, Options: q.Options, Rule: q.Rule,
		}
		if isPlayer {
			if a, ok := r.answers[id]; ok {
				c := a.choice
				v.MyChoice = &c
			}
		}
		if r.revealed {
			v.Reveal = &AudienceReveal{
				Correct: q.Correct, Explanation: q.Explanation,
				RevealItems: q.RevealItems, Counts: r.counts,
			}
			if isPlayer {
				earned := p.earned[q.ID]
				v.Earned = &earned
			}
		}
	}
	revealedSome := g.current >= 0 && g.stage >= stageRevealed
	if isPlayer && (revealedSome || g.winner) {
		ranked := g.ranked()
		rank := slices.Index(ranked, p) + 1
		v.Rank = &rank
	}
	if g.winner {
		v.Top = standings(g.ranked(), winnerTop)
	}
	return v
}

// Recording returns the public result once the winner is shown with players.
func (g *Game) Recording() (Recording, bool) {
	if !g.winner || len(g.players) == 0 {
		return Recording{}, false
	}
	rounds := make([]RoundCounts, len(g.quiz.Questions))
	for i, q := range g.quiz.Questions {
		rounds[i] = RoundCounts{QuestionID: q.ID, Counts: g.rounds[i].counts}
	}
	return Recording{
		Version:    quizVersion,
		QuizDigest: g.digest,
		Standings:  standings(g.ranked(), MaxPlayers),
		Rounds:     rounds,
	}, true
}
