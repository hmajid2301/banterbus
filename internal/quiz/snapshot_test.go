package quiz

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memPersister map[string][]byte

func (m memPersister) Save(_ context.Context, snap Snapshot, _ time.Duration) error {
	b, err := json.Marshal(snap)
	m[snap.ID] = b
	return err
}

func (m memPersister) Load(context.Context) ([]Snapshot, error) {
	var out []Snapshot
	for _, b := range m {
		var s Snapshot
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func snapshotQuiz() Quiz {
	q := func(id string) Question {
		return Question{
			ID: id, Prompt: "Lanes?", Options: [4]string{"4", "8", "16", "32"},
			Correct: ChoiceB, Explanation: "256 / 32 = 8",
		}
	}
	return Quiz{Version: quizVersion, Title: "SIMD", Questions: []Question{q("w1"), q("w2")}}
}

func TestStoreSurvivesRestart(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	disk := memPersister{}

	before := NewStore()
	before.SetPersister(disk)
	sess, err := before.Create("owner", snapshotQuiz(), SkinArcade, now)
	require.NoError(t, err)
	alice, bob := uuid.Must(uuid.NewV4()), uuid.Must(uuid.NewV4())
	require.NoError(t, before.Join(sess, alice, "alice"))
	require.NoError(t, before.Join(sess, bob, "bob"))
	sess.Mu.Lock()
	require.NoError(t, sess.Game.Apply(HostAction{Type: ActionOpen, QuestionID: "w1"}, now))
	_, err = sess.Game.Answer(alice, "w1", ChoiceB, now.Add(time.Second))
	require.NoError(t, err)
	_, err = sess.Game.Answer(bob, "w1", ChoiceA, now.Add(2*time.Second))
	require.NoError(t, err)
	require.NoError(t, sess.Game.Apply(HostAction{Type: ActionReveal, QuestionID: "w1"}, now))
	require.NoError(t, sess.Game.Apply(HostAction{Type: ActionLeaderboard, QuestionID: "w1"}, now))
	sess.Mu.Unlock()
	require.NoError(t, before.Persist(ctx, sess))

	after := NewStore()
	after.SetPersister(disk)
	n, err := after.Load(ctx, now)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	got, ok := after.Get(sess.ID)
	require.True(t, ok)
	byToken, ok := after.ByToken(sess.Token)
	require.True(t, ok)
	assert.Same(t, got, byToken)
	byPlayer, ok := after.ByPlayer(alice)
	require.True(t, ok)
	assert.Same(t, got, byPlayer)

	want := sess.Game.HostView(now)
	have := got.Game.HostView(now)
	want.Connected, have.Connected = 0, 0
	assert.Equal(t, want, have)
	assert.Equal(t, sess.Game.AudienceView(alice, now), got.Game.AudienceView(alice, now))
	assert.Equal(t, SkinArcade, got.Game.Skin())
	assert.Equal(t, sess.Game.Digest(), got.Game.Digest())

	got.Mu.Lock()
	defer got.Mu.Unlock()
	require.NoError(t, got.Game.Apply(HostAction{Type: ActionOpen, QuestionID: "w2"}, now))
	_, err = got.Game.Answer(bob, "w2", ChoiceB, now.Add(time.Second))
	require.NoError(t, err)
}

func TestRestoreSkipsExpiredAndDuplicate(t *testing.T) {
	now := time.Now()
	s := NewStore()
	sess, err := s.Create("owner", snapshotQuiz(), SkinNeutral, now)
	require.NoError(t, err)
	sess.Mu.Lock()
	live := sess.Snapshot()
	sess.Mu.Unlock()
	old := live
	old.ID, old.Token, old.Created, old.Active = "old", "zzzzzz", now.Add(-SessionTTL), now.Add(-SessionTTL)

	n, err := s.Restore([]Snapshot{live, old}, now)
	require.NoError(t, err)
	assert.Equal(t, 0, n)
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	now := time.Now()
	s := NewStore()
	snap := Snapshot{ID: "x", Token: "abcdef", Created: now, Quiz: snapshotQuiz(), Skin: SkinNeutral, Current: 5}
	n, err := s.Restore([]Snapshot{snap}, now)
	require.Error(t, err)
	assert.Equal(t, 0, n)
}

func TestExpireDropsIdleNotOld(t *testing.T) {
	now := time.Now()
	s := NewStore()
	busy, err := s.Create("owner", snapshotQuiz(), SkinNeutral, now.Add(-3*SessionTTL))
	require.NoError(t, err)
	busy.Active = now.Add(-SessionTTL / 2)
	idle, err := s.Create("owner", snapshotQuiz(), SkinNeutral, now.Add(-SessionTTL/2))
	require.NoError(t, err)
	idle.Active = now.Add(-SessionTTL)

	s.Expire(now)

	_, ok := s.Get(busy.ID)
	assert.True(t, ok)
	_, ok = s.Get(idle.ID)
	assert.False(t, ok)
}
