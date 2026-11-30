// Package quiz implements a presenter-driven audience quiz, held in memory and persisted to Redis.
package quiz

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	ErrInvalid  = errors.New("invalid")
	ErrConflict = errors.New("conflict")
	ErrClosed   = errors.New("closed")
	ErrFull     = errors.New("full")
	ErrNotFound = errors.New("not found")
)

type Choice string

const (
	ChoiceA Choice = "A"
	ChoiceB Choice = "B"
	ChoiceC Choice = "C"
	ChoiceD Choice = "D"
)

var choices = [4]Choice{ChoiceA, ChoiceB, ChoiceC, ChoiceD}

func (c Choice) index() int {
	for i, v := range choices {
		if v == c {
			return i
		}
	}
	return -1
}

const (
	quizVersion           = 1
	maxQuestions          = 50
	maxTitle              = 120
	maxPrompt             = 500
	maxOption             = 200
	maxExplanation        = 1000
	maxRevealItems        = 32
	maxRevealItem         = 80
	maxNickname           = 24
	SkinNeutral    string = "neutral"
	SkinArcade     string = "arcade"
)

var questionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

type Question struct {
	ID          string    `json:"id"`
	Prompt      string    `json:"prompt"`
	Options     [4]string `json:"options"`
	Correct     Choice    `json:"correct"`
	Explanation string    `json:"explanation"`
	Rule        string    `json:"rule,omitempty"`
	RevealItems []string  `json:"revealItems,omitempty"`
}

type Quiz struct {
	Version   int        `json:"version"`
	Title     string     `json:"title"`
	Questions []Question `json:"questions"`
}

type Standing struct {
	Rank     int    `json:"rank"`
	Nickname string `json:"nickname"`
	Score    int    `json:"score"`
}

type RoundCounts struct {
	QuestionID string `json:"questionId"`
	Counts     [4]int `json:"counts"`
}

type Recording struct {
	Version    int           `json:"version"`
	QuizDigest string        `json:"quizDigest"`
	Standings  []Standing    `json:"standings"`
	Rounds     []RoundCounts `json:"rounds"`
}

// Validate checks an already-normalized quiz. The Slidev side trims strings;
// untrimmed input is rejected rather than silently changed so digests agree.
func Validate(q Quiz) error {
	if q.Version != quizVersion {
		return fmt.Errorf("%w: version must be 1", ErrInvalid)
	}
	if err := checkText("title", q.Title, maxTitle, true); err != nil {
		return err
	}
	if len(q.Questions) == 0 || len(q.Questions) > maxQuestions {
		return fmt.Errorf("%w: questions: need 1-%d", ErrInvalid, maxQuestions)
	}
	seen := make(map[string]bool, len(q.Questions))
	for i, question := range q.Questions {
		if err := validateQuestion(question, fmt.Sprintf("questions[%d]", i)); err != nil {
			return err
		}
		if seen[question.ID] {
			return fmt.Errorf("%w: questions[%d].id: duplicate %q", ErrInvalid, i, question.ID)
		}
		seen[question.ID] = true
	}
	return nil
}

func validateQuestion(q Question, path string) error {
	if !questionIDPattern.MatchString(q.ID) {
		return fmt.Errorf("%w: %s.id: must match %s", ErrInvalid, path, questionIDPattern)
	}
	if err := checkText(path+".prompt", q.Prompt, maxPrompt, true); err != nil {
		return err
	}
	for j, option := range q.Options {
		if err := checkText(fmt.Sprintf("%s.options[%d]", path, j), option, maxOption, true); err != nil {
			return err
		}
	}
	if q.Correct.index() < 0 {
		return fmt.Errorf("%w: %s.correct: must be A, B, C or D", ErrInvalid, path)
	}
	if err := checkText(path+".explanation", q.Explanation, maxExplanation, true); err != nil {
		return err
	}
	if err := checkText(path+".rule", q.Rule, maxExplanation, false); err != nil {
		return err
	}
	if len(q.RevealItems) > maxRevealItems {
		return fmt.Errorf("%w: %s.revealItems: at most %d", ErrInvalid, path, maxRevealItems)
	}
	for j, item := range q.RevealItems {
		if err := checkText(fmt.Sprintf("%s.revealItems[%d]", path, j), item, maxRevealItem, true); err != nil {
			return err
		}
	}
	return nil
}

// checkText rejects U+2028/U+2029 and control characters other than newline:
// encoding/json and JSON.stringify escape them differently, breaking digests.
func checkText(path, s string, maxRunes int, required bool) error {
	switch {
	case !utf8.ValidString(s):
		return fmt.Errorf("%w: %s: invalid UTF-8", ErrInvalid, path)
	case s != strings.TrimSpace(s):
		return fmt.Errorf("%w: %s: must be trimmed", ErrInvalid, path)
	case required && s == "":
		return fmt.Errorf("%w: %s: required", ErrInvalid, path)
	case utf8.RuneCountInString(s) > maxRunes:
		return fmt.Errorf("%w: %s: at most %d characters", ErrInvalid, path, maxRunes)
	case strings.ContainsAny(s, "\u2028\u2029"):
		return fmt.Errorf("%w: %s: line/paragraph separators not allowed", ErrInvalid, path)
	case strings.IndexFunc(s, func(r rune) bool { return r != '\n' && unicode.IsControl(r) }) >= 0:
		return fmt.Errorf("%w: %s: control characters not allowed", ErrInvalid, path)
	}
	return nil
}

// Digest is the hex SHA-256 of the quiz's JSON with struct field order and no
// HTML escaping, matching JSON.stringify over the same key order.
func Digest(q Quiz) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(q); err != nil {
		return ""
	}
	sum := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
	return hex.EncodeToString(sum[:])
}

// NormalizeNickname applies NFC + trim and enforces 1-24 code points without
// control characters.
func NormalizeNickname(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", fmt.Errorf("%w: nickname: invalid UTF-8", ErrInvalid)
	}
	nickname := strings.TrimSpace(norm.NFC.String(raw))
	n := utf8.RuneCountInString(nickname)
	if n == 0 || n > maxNickname {
		return "", fmt.Errorf("%w: nickname: need 1-%d characters", ErrInvalid, maxNickname)
	}
	if strings.IndexFunc(nickname, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%w: nickname: control characters not allowed", ErrInvalid)
	}
	return nickname, nil
}
