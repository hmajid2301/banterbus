package e2e

import (
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func focusedLabel(page playwright.Page) (string, error) {
	v, err := page.Evaluate(`(() => {
		const el = document.activeElement;
		return el ? (el.getAttribute("aria-label") || el.textContent.trim()) : "";
	})()`)
	if err != nil {
		return "", err
	}
	s, _ := v.(string)
	return s, nil
}

func TestE2EFocus(t *testing.T) {
	t.Run("Should move focus into the rules dialog and back to its trigger", func(t *testing.T) {
		pages, err := setupTest(t, 2)
		require.NoError(t, err)
		require.NoError(t, joinRoom(pages[0], pages[1:]))
		host := pages[0]

		trigger := host.GetByRole("button", playwright.PageGetByRoleOptions{Name: "How to play"})
		require.NoError(t, trigger.Click())
		dialog := host.GetByRole("dialog")
		require.NoError(t, expect.Locator(dialog).ToBeVisible())
		require.NoError(t, expect.Locator(dialog.Locator(":focus")).ToHaveCount(1))

		require.NoError(t, host.Keyboard().Press("Escape"))
		require.NoError(t, expect.Locator(dialog).ToBeHidden())
		require.NoError(t, expect.Locator(trigger).ToBeFocused())
	})

	t.Run("Should keep focus on the action after a feedback re-render", func(t *testing.T) {
		pages, err := setupTest(t, 3)
		require.NoError(t, err)
		_, err = startGame(pages[0], pages[1:])
		require.NoError(t, err)
		player := pages[0]

		input := player.Locator(`#submit_answer_form input[name="answer"]`)
		require.NoError(t, input.Fill("focus answer"))
		submit := player.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Submit Answer"})
		require.NoError(t, submit.Focus())
		require.NoError(t, player.Keyboard().Press("Enter"))

		update := player.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Update Answer"})
		require.NoError(t, expect.Locator(update).ToBeVisible())
		require.NoError(t, expect.Locator(update).ToBeFocused())

		ready := player.GetByRole(
			"button",
			playwright.PageGetByRoleOptions{Name: "I'm ready", Exact: playwright.Bool(true)},
		)
		require.NoError(t, ready.Focus())
		require.NoError(t, player.Keyboard().Press("Enter"))
		unready := player.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Wait, I'm not ready"})
		require.NoError(t, expect.Locator(unready).ToBeVisible())
		require.NoError(t, expect.Locator(unready).ToBeFocused())
	})
}
