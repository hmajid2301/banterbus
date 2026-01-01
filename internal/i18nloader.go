package internal

import (
	"sync"

	"github.com/invopop/ctxi18n"
	"github.com/invopop/ctxi18n/i18n"
	"gitlab.com/hmajid2301/banterbus/internal/views"
)

var (
	loadI18nOnce sync.Once
)

// InitializeLocales ensures i18n is loaded exactly once in a thread-safe manner.
// This should be called from test setup functions to prevent race conditions.
func InitializeLocales() {
	loadI18nOnce.Do(func() {
		ctxi18n.LoadWithDefault(views.Locales, "en-GB")
	})
}

// LoadLocales loads i18n with specified default locale and returns error.
// This should be called from main.go where error handling is needed.
func LoadLocales(defaultLocale i18n.Code) error {
	var err error
	loadI18nOnce.Do(func() {
		err = ctxi18n.LoadWithDefault(views.Locales, defaultLocale)
	})
	return err
}
