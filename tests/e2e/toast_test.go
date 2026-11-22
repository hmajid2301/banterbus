package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EKeyedToastReplacementSurvivesDismissal(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		keyed bool
	}{
		{"auto expiry", true},
		{"manual exit animation", true},
		{"pending manual dismissal", true},
		// An identical unkeyed toast must refresh the same way.
		{"auto expiry", false},
		{"manual exit animation", false},
	} {
		mode := tc.mode
		original, replacement := `"Original toast", "info"`, `"Replacement toast", "success"`
		if !tc.keyed {
			original, replacement = `"Same toast", "failure"`, `"Same toast", "failure"`
		}
		opts := `{key: "toast-regression", timeout: 1000}`
		if !tc.keyed {
			opts = `{timeout: 1000}`
		}
		t.Run(fmt.Sprintf("%s/keyed=%t", mode, tc.keyed), func(t *testing.T) {
			pages, err := setupTest(t, 1)
			require.NoError(t, err)
			page := pages[0]
			require.NoError(t, page.Clock().Install(playwright.ClockInstallOptions{Time: "2026-01-01T00:00:00Z"}))
			require.NoError(t, page.Clock().PauseAt("2026-01-01T00:00:01Z"))

			_, err = page.Evaluate(fmt.Sprintf(`window.toast(%s, %s)`, original, opts))
			require.NoError(t, err)
			require.NoError(t, page.Clock().RunFor(60))
			first := page.GetByRole("alert").Filter(playwright.LocatorFilterOptions{HasText: textOf(original)})
			require.NoError(t, expect.Locator(first).ToBeVisible())
			if mode == "auto expiry" {
				require.NoError(t, page.Clock().RunFor(1040))
			} else {
				err = first.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close notification"}).
					Click()
				require.NoError(t, err)
				if mode == "manual exit animation" {
					require.NoError(t, page.Clock().RunFor(100))
				}
			}

			_, err = page.Evaluate(fmt.Sprintf(`window.toast(%s, %s)`, replacement, opts))
			require.NoError(t, err)
			// Cross the old dismissal's 300ms removal callback, but not the new expiry.
			require.NoError(t, page.Clock().RunFor(500))
			second := page.GetByRole("alert").Filter(playwright.LocatorFilterOptions{HasText: textOf(replacement)})
			require.NoError(t, expect.Locator(second).ToHaveCount(1))
			require.NoError(t, expect.Locator(second).ToBeVisible())
			require.NoError(t, page.Clock().RunFor(499))
			require.NoError(t, expect.Locator(second).ToBeVisible())
			// The replacement still auto-dismisses after its own lifetime and animation.
			require.NoError(t, page.Clock().RunFor(301))
			require.NoError(t, expect.Locator(second).ToHaveCount(0))
		})
	}
}

// textOf returns the message from a `"message", "type"` JS argument pair.
func textOf(args string) string {
	return strings.Trim(strings.SplitN(args, ",", 2)[0], `"`)
}
