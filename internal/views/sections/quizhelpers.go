package sections

import (
	"encoding/json"
	"fmt"
	"strconv"

	"gitlab.com/hmajid2301/banterbus/internal/quiz"
)

const quizTimerInit = `const id = setInterval(() => {
	left = Math.max(0, Math.ceil((end - Date.now()) / 1000));
	if (left <= 0) clearInterval(id);
}, 250)`

var quizLetters = [4]string{"A", "B", "C", "D"}

func quizLetter(i int) string { return quizLetters[i] }

func quizSkinClass(skin string) string {
	if skin == quiz.SkinArcade {
		return "quiz-arcade"
	}
	return "quiz-neutral"
}

func quizMillisLeft(v quiz.AudienceView) int64 {
	if v.ClosesAt == nil {
		return 0
	}
	return max(0, min(*v.ClosesAt-v.ServerNow, quiz.AnswerWindow.Milliseconds()))
}

func quizSecondsLeft(v quiz.AudienceView) int {
	const msPerSecond = 1000
	return int((quizMillisLeft(v) + msPerSecond - 1) / msPerSecond)
}

// quizTimerData counts down from the server-reported remaining time, so the
// phone clock's absolute value does not matter.
func quizTimerData(v quiz.AudienceView) string {
	return fmt.Sprintf("{ left: %d, end: Date.now() + %d }", quizSecondsLeft(v), quizMillisLeft(v))
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func quizAnswerVals(questionID string) string {
	return toJSON(map[string]string{"message_type": "quiz_answer", "question_id": questionID})
}

func quizChose(v quiz.AudienceView, i int) bool {
	return v.MyChoice != nil && *v.MyChoice == quiz.Choice(quizLetters[i])
}

func quizResult(v quiz.AudienceView) string {
	switch {
	case v.MyChoice == nil:
		return "No answer"
	case *v.MyChoice == v.Reveal.Correct:
		return "Correct"
	default:
		return "Wrong"
	}
}

func quizCorrectText(v quiz.AudienceView) string {
	for i, letter := range quizLetters {
		if quiz.Choice(letter) == v.Reveal.Correct {
			return v.Question.Options[i]
		}
	}
	return ""
}

func quizInt(p *int) string {
	if p == nil {
		return "-"
	}
	return strconv.Itoa(*p)
}

func quizEarned(v quiz.AudienceView) string {
	if v.Earned == nil {
		return "0"
	}
	return "+" + strconv.Itoa(*v.Earned)
}

func quizPlural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func quizStatus(v quiz.AudienceView) string {
	switch v.Phase {
	case quiz.PhaseWaiting:
		return "Joined. Waiting for the presenter."
	case quiz.PhaseOpen:
		if v.MyChoice != nil {
			return "Answer " + string(*v.MyChoice) + " locked."
		}
		return fmt.Sprintf("Question %d is open.", v.Question.Number)
	case quiz.PhaseClosed:
		return "Time's up."
	case quiz.PhaseRevealed:
		return fmt.Sprintf("%s. %s points.", quizResult(v), quizEarned(v))
	case quiz.PhaseLeaderboard:
		return "Leaderboard. You are rank " + quizInt(v.Rank) + "."
	case quiz.PhaseWinner:
		return "Final results. You placed " + quizInt(v.Rank) + "."
	default:
		return ""
	}
}
