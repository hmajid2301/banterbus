package sections_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/stretchr/testify/require"
	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/views/sections"
)

// Feedback must target only the still-active round, never replace #page after
// a transition has already removed that round's DOM node.
func TestFeedbackTargetsOnlyItsRound(t *testing.T) {
	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)
	id := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))
	for _, phase := range []string{"question", "voting"} {
		t.Run(phase, func(t *testing.T) {
			var initial, feedback templ.Component
			if phase == "question" {
				state := service.QuestionState{GameStateID: id, RoundType: service.RoundTypeFreeForm, Round: 2}
				initial = sections.Question(state, service.PlayerWithRole{}, false)
				feedback = sections.QuestionFeedback(state, service.PlayerWithRole{}, false)
			} else {
				state := service.VotingState{GameStateID: id, RoundType: service.RoundTypeFreeForm, Round: 2}
				initial = sections.Voting(state, service.PlayerWithVoting{})
				feedback = sections.VotingFeedback(state, service.PlayerWithVoting{})
			}
			var initialHTML, feedbackHTML bytes.Buffer
			require.NoError(t, initial.Render(ctx, &initialHTML))
			require.NoError(t, feedback.Render(ctx, &feedbackHTML))
			target := phase + "-0193a62a-4dff-774c-850a-b1fe78e2a8d1-free_form-2"
			require.Contains(t, initialHTML.String(), `id="`+target+`"`)
			require.Contains(t, feedbackHTML.String(), `hx-swap-oob="outerHTML:#`+target+`"`)
			require.False(t, strings.Contains(feedbackHTML.String(), "innerHTML:#page"))
		})
	}
}
