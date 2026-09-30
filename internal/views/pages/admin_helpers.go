package pages

import (
	"strings"

	"gitlab.com/hmajid2301/banterbus/internal/service"
)

var (
	roundTypes     = []string{"free_form", "multiple_choice", "most_likely"}
	locales        = []string{"en-GB", "de-DE", "pt-PT"}
	enabledOptions = []string{"all", "true", "false"}
)

// humanize turns snake_case identifiers into display labels.
func humanize(value string) string {
	if value == "" {
		return ""
	}
	replaced := strings.ReplaceAll(value, "_", " ")
	return strings.ToUpper(replaced[:1]) + replaced[1:]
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
