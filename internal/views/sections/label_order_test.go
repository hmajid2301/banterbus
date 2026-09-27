package sections_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/invopop/ctxi18n"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/views"
	"gitlab.com/hmajid2301/banterbus/internal/views/components"
	"gitlab.com/hmajid2301/banterbus/internal/views/sections"
)

// The round label must read "Round N / 3" before the round type everywhere, so
// score, reveal and question/voting screens do not drift apart again.
func TestRoundLabelOrder(t *testing.T) {
	t.Parallel()

	require.NoError(t, ctxi18n.LoadWithDefault(views.Locales, "en-GB"))
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)

	render := func(component templ.Component) string {
		t.Helper()
		var buf bytes.Buffer
		require.NoError(t, component.Render(ctx, &buf))
		return buf.String()
	}

	roundType := service.RoundTypeFreeForm
	componentsUnderTest := map[string]templ.Component{
		"RoundHeader": components.RoundHeader(components.RoundHeaderProps{
			RoundType: roundType,
			Round:     1,
			Deadline:  10 * time.Second,
		}),
		"Reveal": sections.Reveal(service.RevealRoleState{
			RoundType: roundType,
			Round:     1,
		}),
		"Score": sections.Score(service.ScoreState{
			RoundType:   roundType,
			RoundNumber: 1,
		}, service.PlayerWithScoring{}, 0),
	}

	for name, component := range componentsUnderTest {
		t.Run(name, func(t *testing.T) {
			out := render(component)

			roundIndex := strings.Index(out, "Round 1 / 3")
			typeIndex := strings.Index(out, "Free Form")

			require.NotEqual(t, -1, roundIndex, "%s must render the round number", name)
			require.NotEqual(t, -1, typeIndex, "%s must render the round type", name)
			require.Less(t, roundIndex, typeIndex, "%s must render the round number before the round type", name)
		})
	}
}
