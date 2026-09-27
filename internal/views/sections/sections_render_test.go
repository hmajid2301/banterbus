package sections_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/views/sections"
)

func renderCtx(t *testing.T) context.Context {
	t.Helper()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)

	return ctx
}

func renderComponent(t *testing.T, ctx context.Context, component templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, component.Render(ctx, &buf))

	return buf.String()
}

// TestScoreScreenCopy pins the escaped-fibber wording to the state that selects
// it. Scoring awards FibberEvadeCapture to a fibber who survives, so the screen
// must never claim that nobody scored.
func TestScoreScreenCopy(t *testing.T) {
	t.Parallel()

	ctx := renderCtx(t)
	deadline := 15 * time.Second

	t.Run("fibber escaped says the fibber scored", func(t *testing.T) {
		t.Parallel()

		html := renderComponent(t, ctx, sections.Score(service.ScoreState{
			RoundNumber:  1,
			TotalRounds:  3,
			RoundType:    service.RoundTypeFreeForm,
			FibberCaught: false,
			Deadline:     deadline,
		}, service.PlayerWithScoring{}, 0))

		assert.Contains(t, html, "The fibber got away and scored points!")
		assert.NotContains(t, html, "nobody scored")
	})

	t.Run("fibber caught says the fibber was caught", func(t *testing.T) {
		t.Parallel()

		html := renderComponent(t, ctx, sections.Score(service.ScoreState{
			RoundNumber:  1,
			TotalRounds:  3,
			RoundType:    service.RoundTypeFreeForm,
			FibberCaught: true,
			Deadline:     deadline,
		}, service.PlayerWithScoring{}, 0))

		assert.Contains(t, html, "The fibber was caught!")
		assert.NotContains(t, html, "scored points")
	})
}

// TestVoteCardAccessibility covers the vote card's accessible name and
// description: the name is the nickname and the vote marker, answer and tally
// all stay reachable through the description. It also pins the button to
// phrasing content, so no block element is nested inside it.
func TestVoteCardAccessibility(t *testing.T) {
	t.Parallel()

	ctx := renderCtx(t)

	voterID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))
	candidateID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d2"))

	currentPlayer := service.PlayerWithVoting{
		ID:         voterID,
		Nickname:   "Voter",
		VotedForID: candidateID,
	}
	candidate := service.PlayerWithVoting{
		ID:       candidateID,
		Nickname: "Candidate",
		Answer:   "the answer text",
		Votes:    3,
	}

	html := renderComponent(t, ctx, sections.Voting(service.VotingState{
		Round:     1,
		RoundType: service.RoundTypeFreeForm,
		Deadline:  10 * time.Second,
		Players:   []service.PlayerWithVoting{currentPlayer, candidate},
	}, currentPlayer))

	assert.Contains(t, html, `aria-labelledby="vote-nickname-`+candidateID.String()+`"`)
	assert.Contains(
		t,
		html,
		`aria-describedby="vote-yours-`+candidateID.String()+
			` vote-answer-`+candidateID.String()+
			` player-votes-`+candidateID.String()+`"`,
	)

	// Inspect only the votable card's button, from its accessible name to the
	// end of the element.
	anchor := strings.Index(html, `aria-labelledby="vote-nickname-`+candidateID.String()+`"`)
	require.NotEqual(t, -1, anchor, "vote card button missing from output: %s", html)

	end := strings.Index(html[anchor:], "</button>")
	require.NotEqual(t, -1, end, "unterminated vote card button: %s", html)
	buttonHTML := html[anchor : anchor+end]

	assert.Contains(t, buttonHTML, `id="vote-yours-`+candidateID.String()+`"`)
	assert.Contains(t, buttonHTML, `id="vote-nickname-`+candidateID.String()+`"`)
	assert.Contains(t, buttonHTML, `id="vote-answer-`+candidateID.String()+`"`)
	assert.Contains(t, buttonHTML, `id="player-votes-`+candidateID.String()+`"`)
	assert.Contains(t, buttonHTML, "Answer:")
	assert.Contains(t, buttonHTML, "Votes: 3")
	assert.Contains(t, buttonHTML, "Your vote")

	// A button takes phrasing content, so it must not contain a <p>.
	assert.NotRegexp(t, `<p[ >]`, buttonHTML)
}

// TestLobbyStartButtonState pins the host's start control: it is always present,
// disabled with a separate waiting status until every player is ready, and
// enabled once they are. It extracts the button tag itself, so it does not
// depend on attribute ordering.
func TestLobbyStartButtonState(t *testing.T) {
	t.Parallel()

	ctx := renderCtx(t)

	host := service.LobbyPlayer{
		ID:       uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1")),
		Nickname: "Host",
		IsHost:   true,
	}
	other := service.LobbyPlayer{
		ID:       uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d2")),
		Nickname: "Other",
	}

	startButtonTag := func(t *testing.T, html string) string {
		t.Helper()

		idx := strings.Index(html, `data-testid="start-game-button"`)
		require.NotEqual(t, -1, idx, "start button missing from output: %s", html)

		start := strings.LastIndex(html[:idx], "<button")
		require.NotEqual(t, -1, start)

		end := strings.Index(html[idx:], ">")
		require.NotEqual(t, -1, end)

		return html[start : idx+end]
	}

	t.Run("disabled with a waiting status until every player is ready", func(t *testing.T) {
		t.Parallel()

		players := []service.LobbyPlayer{host, other}
		html := renderComponent(t, ctx, sections.Lobby("ROOM1", players, host, templ.Raw("")))

		tag := startButtonTag(t, html)
		assert.Contains(t, tag, "disabled")
		assert.Contains(t, tag, "Start Game")
		assert.Contains(t, html, `data-testid="start-game-waiting"`)
		assert.Contains(t, html, "Waiting for all players")
	})

	t.Run("enabled once every player is ready", func(t *testing.T) {
		t.Parallel()

		hostReady := host
		hostReady.IsReady = true
		otherReady := other
		otherReady.IsReady = true

		players := []service.LobbyPlayer{hostReady, otherReady}
		html := renderComponent(t, ctx, sections.Lobby("ROOM1", players, hostReady, templ.Raw("")))

		tag := startButtonTag(t, html)
		assert.NotContains(t, tag, "disabled")
		assert.NotContains(t, html, `data-testid="start-game-waiting"`)
	})
}

// TestVoteCountsPhrasingContent covers the live tally OOB swap. VoteCounts
// replaces #player-votes-<id> by outerHTML inside the votable card's <button>,
// which only accepts phrasing content, so the swapped element must not be a <p>.
func TestVoteCountsPhrasingContent(t *testing.T) {
	t.Parallel()

	ctx := renderCtx(t)

	candidateID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d2"))

	html := renderComponent(t, ctx, sections.VoteCounts(service.VotingState{
		Round:     1,
		RoundType: service.RoundTypeFreeForm,
		Deadline:  10 * time.Second,
		Players: []service.PlayerWithVoting{
			{ID: candidateID, Nickname: "Candidate", Votes: 3},
		},
	}))

	anchor := strings.Index(html, `id="player-votes-`+candidateID.String()+`"`)
	require.NotEqual(t, -1, anchor, "vote tally missing from output: %s", html)

	start := strings.LastIndex(html[:anchor], "<")
	require.NotEqual(t, -1, start)

	end := strings.Index(html[anchor:], ">")
	require.NotEqual(t, -1, end)

	tag := html[start : anchor+end+1]

	assert.Regexp(t, `^<span[ >]`, tag, "OOB tally must be phrasing content, got %s", tag)
	assert.Contains(t, tag, "block", "tally must stay a block box when swapped over a <p>")
	assert.NotRegexp(t, `<p[ >]`, html)
}
