package sections_test

import (
	"bytes"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/stretchr/testify/require"
	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/views/sections"
)

// Catches ranking by array position (or counting tied scores twice), and rendering
// another player's placement instead of the recipient's.
func TestWinnerPlacement(t *testing.T) {
	internal.InitializeLocales()
	players := []service.PlayerWithScoring{
		{ID: uuid.Must(uuid.NewV4()), Nickname: "First", Score: 300},
		{ID: uuid.Must(uuid.NewV4()), Nickname: "Also first", Score: 300},
		{ID: uuid.Must(uuid.NewV4()), Nickname: "Second", Score: 200},
		{ID: uuid.Must(uuid.NewV4()), Nickname: "Third", Score: 100},
		{ID: uuid.Must(uuid.NewV4()), Nickname: "Fourth", Score: 0},
	}
	for _, tc := range []struct {
		locale string
		player int
		want   string
	}{
		{"en-GB", 0, "You placed 1st of 5"},
		{"en-GB", 1, "You placed 1st of 5"},
		{"en-GB", 2, "You placed 2nd of 5"},
		{"en-GB", 3, "You placed 3rd of 5"},
		{"en-GB", 4, "You placed 4th of 5"},
		{"de-DE", 2, "Du belegst Platz 2 von 5"},
		{"pt-PT", 2, "Ficaste em 2.º lugar de 5"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			ctx, err := ctxi18n.WithLocale(t.Context(), tc.locale)
			require.NoError(t, err)
			var out bytes.Buffer
			require.NoError(
				t,
				sections.Winner(service.WinnerState{Players: players}, 300, players[tc.player].ID).Render(ctx, &out),
			)
			require.Contains(t, out.String(), tc.want)
			require.Contains(t, out.String(), `action="/play-again"`)
			require.Contains(t, out.String(), "shadow-custom-border")
		})
	}
}
