package pages

import (
	"strings"
	"unicode"

	"gitlab.com/hmajid2301/banterbus/internal/service"
)

var (
	roundTypes     = service.RoundTypes()
	locales        = service.SupportedLocales()
	enabledOptions = []string{"all", "true", "false"}
)

// humanize turns snake_case identifiers into display labels.
func humanize(value string) string {
	if value == "" {
		return ""
	}
	replaced := strings.ReplaceAll(value, "_", " ")
	runes := []rune(replaced)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func enabledLabel(value string) string {
	switch value {
	case "all":
		return "Any"
	case "true":
		return "Yes"
	case "false":
		return "No"
	default:
		return value
	}
}

func translationFor(question service.QuestionDetail, locale string) string {
	for _, translation := range question.Translations {
		if translation.Locale == locale {
			return translation.Text
		}
	}
	return ""
}
