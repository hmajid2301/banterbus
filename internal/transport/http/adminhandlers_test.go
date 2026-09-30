package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gitlab.com/hmajid2301/banterbus/internal/service"
)

func questionTexts(count int) []string {
	texts := make([]string, 0, count)
	for i := range count {
		texts = append(texts, "question "+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	return texts
}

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

func TestAdminQuestionsTableHandlerPaginates(t *testing.T) {
	t.Parallel()

	var gotLimit, gotPage int32
	srv := newQuestionTestServer(stubServicer{
		getQuestions: func(
			_ context.Context, _ service.GetQuestionFilters, limit int32, page int32,
		) ([]service.Question, error) {
			gotLimit, gotPage = limit, page
			questions := make([]service.Question, 0, limit)
			texts := questionTexts(int(limit))
			for i, text := range texts {
				questions = append(questions, service.Question{
					ID:        "q" + string(rune('a'+i)),
					Text:      text,
					GroupName: "cat",
					Locale:    "en-GB",
					RoundType: "free_form",
					Enabled:   true,
				})
			}
			return questions, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/questions/list?page=2", nil)
	rec := httptest.NewRecorder()
	srv.adminQuestionsTableHandler(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, int32(adminPageSize+1), gotLimit)
	assert.Equal(t, int32(2), gotPage)

	body := rec.Body.String()
	assert.NotContains(t, body, questionTexts(adminPageSize + 1)[adminPageSize])
	assert.Contains(t, body, "list?page=1")
	assert.Contains(t, body, "list?page=3")
}

func TestAdminDeleteQuestionHandlerStepsBackOnEmptyPage(t *testing.T) {
	t.Parallel()

	var gotPage int32
	srv := newQuestionTestServer(stubServicer{
		deleteQuestion: func(context.Context, uuid.UUID) (service.DeleteQuestionResult, error) {
			return service.DeleteQuestionResult{}, nil
		},
		getQuestions: func(
			_ context.Context, _ service.GetQuestionFilters, _ int32, page int32,
		) ([]service.Question, error) {
			gotPage = page
			if page > 1 {
				return nil, nil
			}
			return []service.Question{{
				ID:        "q1",
				Text:      "why do cats purr",
				GroupName: "cat",
				RoundType: "free_form",
				Enabled:   true,
			}}, nil
		},
	})

	id := uuid.Must(uuid.NewV4()).String()
	req := httptest.NewRequest(http.MethodPost, "/admin/questions/"+id+"/delete?page=2", nil)
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	srv.adminDeleteQuestionHandler(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, int32(1), gotPage)
	assert.Contains(t, rec.Body.String(), "why do cats purr")
}

func TestAdminPageParam(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want int32
	}{
		{"", 1},
		{"abc", 1},
		{"0", 1},
		{"-1", 1},
		{"3000000000", 1},
		{"102261128", 102261128},
		{"2", 2},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodGet, "/admin?page="+tt.in, nil)
			assert.Equal(t, tt.want, adminPageParam(req))
		})
	}
}

func TestTrimQuestionsPage(t *testing.T) {
	t.Parallel()

	makeQuestions := func(n int) []service.Question {
		questions := make([]service.Question, 0, n)
		for i, text := range questionTexts(n) {
			questions = append(questions, service.Question{
				ID:        "q" + string(rune('a'+i)),
				Text:      text,
				GroupName: "cat",
				RoundType: "free_form",
				Enabled:   true,
			})
		}
		return questions
	}

	questions, hasNext := trimQuestionsPage(makeQuestions(adminPageSize))
	assert.Len(t, questions, adminPageSize)
	assert.False(t, hasNext)

	questions, hasNext = trimQuestionsPage(makeQuestions(adminPageSize + 1))
	assert.Len(t, questions, adminPageSize)
	assert.True(t, hasNext)

	questions, hasNext = trimQuestionsPage(nil)
	assert.Empty(t, questions)
	assert.False(t, hasNext)
}

func TestAdminQuestionsTableHandlerGroupFilter(t *testing.T) {
	t.Parallel()

	var gotFilters service.GetQuestionFilters
	srv := newQuestionTestServer(stubServicer{
		getQuestions: func(
			_ context.Context, filters service.GetQuestionFilters, _ int32, _ int32,
		) ([]service.Question, error) {
			gotFilters = filters
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/questions/list?filter_group_name=food_opinions", nil)
	rec := httptest.NewRecorder()
	srv.adminQuestionsTableHandler(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "food_opinions", gotFilters.GroupName)
}

func TestAdminQuestionsTableHandlerSearchFilter(t *testing.T) {
	t.Parallel()

	var gotFilters service.GetQuestionFilters
	srv := newQuestionTestServer(stubServicer{
		getQuestions: func(
			_ context.Context, filters service.GetQuestionFilters, _ int32, _ int32,
		) ([]service.Question, error) {
			gotFilters = filters
			return nil, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/questions/list?filter_text=flight", nil)
	rec := httptest.NewRecorder()
	srv.adminQuestionsTableHandler(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "flight", gotFilters.Text)
}

func TestAdminGroupsPageHandler(t *testing.T) {
	t.Parallel()

	srv := newQuestionTestServer(stubServicer{
		getGroups: func(context.Context) ([]service.Group, error) {
			return []service.Group{{ID: "g1", Name: "food_opinions", Type: "questions"}}, nil
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/groups", nil)
	rec := httptest.NewRecorder()
	srv.adminGroupsPageHandler(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, "food_opinions")
	assert.Contains(t, body, "Groups")
	// Read-only viewer: no add-group form.
	assert.NotContains(t, body, "Add group")
}
