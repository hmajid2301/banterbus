package e2e

import (
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EKeyedToastReplacementSurvivesDismissal(t *testing.T) {
	for _, mode := range []string{"auto expiry", "manual exit animation", "pending manual dismissal"} {
		t.Run(mode, func(t *testing.T) {
			pages, err := setupTest(t, 1)
			require.NoError(t, err)
			page := pages[0]
			require.NoError(t, page.Clock().Install(playwright.ClockInstallOptions{Time: "2026-01-01T00:00:00Z"}))
			require.NoError(t, page.Clock().PauseAt("2026-01-01T00:00:01Z"))

			_, err = page.Evaluate(`window.toast("Original toast", "info", {key: "toast-regression", timeout: 1000})`)
			require.NoError(t, err)
			require.NoError(t, page.Clock().RunFor(60))
			original := page.GetByRole("alert").Filter(playwright.LocatorFilterOptions{HasText: "Original toast"})
			require.NoError(t, expect.Locator(original).ToBeVisible())
			if mode == "auto expiry" {
				require.NoError(t, page.Clock().RunFor(1040))
			} else {
				err = original.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Close notification"}).
					Click()
				require.NoError(t, err)
				if mode == "manual exit animation" {
					require.NoError(t, page.Clock().RunFor(100))
				}
			}

			_, err = page.Evaluate(
				`window.toast("Replacement toast", "success", {key: "toast-regression", timeout: 1000})`,
			)
			require.NoError(t, err)
			// Cross the old dismissal's 300ms removal callback, but not the new expiry.
			require.NoError(t, page.Clock().RunFor(500))
			replacement := page.GetByRole("alert").Filter(playwright.LocatorFilterOptions{HasText: "Replacement toast"})
			require.NoError(t, expect.Locator(replacement).ToHaveCount(1))
			require.NoError(t, expect.Locator(replacement).ToBeVisible())
			require.NoError(t, page.Clock().RunFor(499))
			require.NoError(t, expect.Locator(replacement).ToBeVisible())
			// The replacement still auto-dismisses after its own lifetime and animation.
			require.NoError(t, page.Clock().RunFor(301))
			require.NoError(t, expect.Locator(replacement).ToHaveCount(0))
		})
	}
}
