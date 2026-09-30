package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"gitlab.com/hmajid2301/banterbus/internal/service"
)

func TestAdminQuestionsTableHandler(t *testing.T) {
	t.Parallel()

	srv := newQuestionTestServer(stubServicer{
		getQuestions: func(
			context.Context, service.GetQuestionFilters, int32, int32,
		) ([]service.Question, error) {
			return []service.Question{{
				ID:        "q1",
				Text:      "why do cats purr",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			}}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/questions/list?enabled=all", nil)
	rec := httptest.NewRecorder()
	srv.adminQuestionsTableHandler(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "why do cats purr")
	assert.Contains(t, rec.Body.String(), "cat")
}
