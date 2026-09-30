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

	groupAccents = []string{"blue", "lavender", "mauve", "pink", "peach", "yellow", "teal", "sky"}

	groupChipClassesByAccent = map[string]string{
		"blue":     "bg-blue/15 text-blue",
		"lavender": "bg-lavender/15 text-lavender",
		"mauve":    "bg-mauve/15 text-mauve",
		"pink":     "bg-pink/15 text-pink",
		"peach":    "bg-peach/15 text-peach",
		"yellow":   "bg-yellow/15 text-yellow",
		"teal":     "bg-teal/15 text-teal",
		"sky":      "bg-sky/15 text-sky",
	}

	groupDotClassesByAccent = map[string]string{
		"blue":     "bg-blue",
		"lavender": "bg-lavender",
		"mauve":    "bg-mauve",
		"pink":     "bg-pink",
		"peach":    "bg-peach",
		"yellow":   "bg-yellow",
		"teal":     "bg-teal",
		"sky":      "bg-sky",
	}
)

func groupAccent(name string) string {
	sum := 0
	for _, r := range name {
		sum += int(r)
	}
	return groupAccents[sum%len(groupAccents)]
}

func groupChipClasses(name string) string {
	return groupChipClassesByAccent[groupAccent(name)]
}

func groupDotClasses(name string) string {
	return groupDotClassesByAccent[groupAccent(name)]
}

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
		return "Enabled"
	case "false":
		return "Disabled"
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
