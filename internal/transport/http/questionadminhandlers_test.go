package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/service"
)

// stubServicer satisfies QuestionServicer. Unimplemented methods are promoted
// from the embedded nil interface and must not be called by the handler under
// test.
type stubServicer struct {
	QuestionServicer
	getQuestion       func(context.Context, uuid.UUID) (service.QuestionDetail, error)
	deleteQuestion    func(context.Context, uuid.UUID) (service.DeleteQuestionResult, error)
	deleteGroup       func(context.Context, uuid.UUID) error
	updateQuestion    func(context.Context, uuid.UUID, string, string) (service.QuestionDetail, error)
	patchQuestion     func(context.Context, uuid.UUID, *string, *string) (service.QuestionDetail, error)
	updateTranslation func(context.Context, uuid.UUID, string, string) (service.QuestionTranslation, error)
	updateGroup       func(context.Context, uuid.UUID, string, string) (service.Group, error)
	getQuestions      func(context.Context, service.GetQuestionFilters, int32, int32) ([]service.Question, error)
	getGroups         func(context.Context) ([]service.Group, error)
}

func (s stubServicer) GetQuestion(ctx context.Context, id uuid.UUID) (service.QuestionDetail, error) {
	return s.getQuestion(ctx, id)
}

func (s stubServicer) DeleteQuestion(ctx context.Context, id uuid.UUID) (service.DeleteQuestionResult, error) {
	return s.deleteQuestion(ctx, id)
}

func (s stubServicer) DeleteGroup(ctx context.Context, id uuid.UUID) error {
	return s.deleteGroup(ctx, id)
}

func (s stubServicer) UpdateQuestion(
	ctx context.Context,
	id uuid.UUID,
	groupName string,
	roundType string,
) (service.QuestionDetail, error) {
	return s.updateQuestion(ctx, id, groupName, roundType)
}

func (s stubServicer) PatchQuestion(
	ctx context.Context,
	id uuid.UUID,
	groupName *string,
	roundType *string,
) (service.QuestionDetail, error) {
	return s.patchQuestion(ctx, id, groupName, roundType)
}

func (s stubServicer) UpdateTranslation(
	ctx context.Context,
	id uuid.UUID,
	locale string,
	text string,
) (service.QuestionTranslation, error) {
	return s.updateTranslation(ctx, id, locale, text)
}

func (s stubServicer) UpdateGroup(
	ctx context.Context,
	id uuid.UUID,
	name string,
	groupType string,
) (service.Group, error) {
	return s.updateGroup(ctx, id, name, groupType)
}

func (s stubServicer) GetQuestions(
	ctx context.Context,
	filters service.GetQuestionFilters,
	limit int32,
	pageNum int32,
) ([]service.Question, error) {
	return s.getQuestions(ctx, filters, limit, pageNum)
}

func (s stubServicer) GetGroups(ctx context.Context) ([]service.Group, error) {
	return s.getGroups(ctx)
}

func newQuestionTestServer(svc QuestionServicer) *Server {
	return &Server{QuestionService: svc}
}

func TestGetQuestionByIDHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should return the question detail", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			getQuestion: func(context.Context, uuid.UUID) (service.QuestionDetail, error) {
				return service.QuestionDetail{
					ID:           id.String(),
					GroupName:    "cat",
					RoundType:    "free_form",
					Enabled:      true,
					Translations: []service.QuestionTranslation{{Locale: "en-GB", Text: "hi"}},
				}, nil
			},
		})

		req := httptest.NewRequest(http.MethodGet, "/admin/questions/"+id.String(), nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.getQuestionByIDHandler(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{
			"id":"`+id.String()+`",
			"group_id":"",
			"group_name":"cat",
			"group_type":"",
			"round_type":"free_form",
			"enabled":true,
			"translations":[{"locale":"en-GB","text":"hi"}]
		}`, strings.TrimSpace(rec.Body.String()))
	})

	t.Run("Should return 400 for a non-UUID id", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{})

		req := httptest.NewRequest(http.MethodGet, "/admin/questions/not-a-uuid", nil)
		req.SetPathValue("id", "not-a-uuid")
		rec := httptest.NewRecorder()
		srv.getQuestionByIDHandler(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

func TestDeleteQuestionHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should return 404 for a missing question", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			deleteQuestion: func(context.Context, uuid.UUID) (service.DeleteQuestionResult, error) {
				return service.DeleteQuestionResult{}, service.ErrQuestionNotFound
			},
		})

		req := httptest.NewRequest(http.MethodDelete, "/admin/questions/"+id.String(), nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.deleteQuestionHandler(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("Should return 200 with the soft-delete result", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			deleteQuestion: func(context.Context, uuid.UUID) (service.DeleteQuestionResult, error) {
				return service.DeleteQuestionResult{Disabled: true}, nil
			},
		})

		req := httptest.NewRequest(http.MethodDelete, "/admin/questions/"+id.String(), nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.deleteQuestionHandler(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"deleted":false,"disabled":true}`, strings.TrimSpace(rec.Body.String()))
	})
}

func TestDeleteGroupHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should return 409 when the group still has questions", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			deleteGroup: func(context.Context, uuid.UUID) error {
				return service.ErrGroupInUse
			},
		})

		req := httptest.NewRequest(http.MethodDelete, "/admin/groups/"+id.String(), nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.deleteGroupHandler(rec, req)

		assert.Equal(t, http.StatusConflict, rec.Code)
	})

	t.Run("Should return 204 on success", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			deleteGroup: func(context.Context, uuid.UUID) error { return nil },
		})

		req := httptest.NewRequest(http.MethodDelete, "/admin/groups/"+id.String(), nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.deleteGroupHandler(rec, req)

		assert.Equal(t, http.StatusNoContent, rec.Code)
	})
}

func TestUpdateQuestionHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should update and return the question detail", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			updateQuestion: func(
				_ context.Context, _ uuid.UUID, groupName string, roundType string,
			) (service.QuestionDetail, error) {
				return service.QuestionDetail{
					ID:           id.String(),
					GroupName:    groupName,
					RoundType:    roundType,
					Enabled:      true,
					Translations: []service.QuestionTranslation{},
				}, nil
			},
		})

		req := httptest.NewRequest(
			http.MethodPut,
			"/admin/questions/"+id.String(),
			strings.NewReader(`{"group_name":"cat","round_type":"free_form"}`),
		)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.updateQuestionHandler(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{
			"id":"`+id.String()+`",
			"group_id":"",
			"group_name":"cat",
			"group_type":"",
			"round_type":"free_form",
			"enabled":true,
			"translations":[]
		}`, strings.TrimSpace(rec.Body.String()))
	})

	t.Run("Should reject an invalid round type", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{})

		req := httptest.NewRequest(
			http.MethodPut,
			"/admin/questions/"+id.String(),
			strings.NewReader(`{"group_name":"cat","round_type":"nonsense"}`),
		)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.updateQuestionHandler(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("Should reject a missing group name", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			updateQuestion: func(context.Context, uuid.UUID, string, string) (service.QuestionDetail, error) {
				return service.QuestionDetail{}, service.ErrGroupNameInvalid
			},
		})

		req := httptest.NewRequest(
			http.MethodPut,
			"/admin/questions/"+id.String(),
			strings.NewReader(`{"round_type":"free_form"}`),
		)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.updateQuestionHandler(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

func TestUpdateTranslationHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should upsert a translation", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			updateTranslation: func(
				_ context.Context, _ uuid.UUID, locale string, text string,
			) (service.QuestionTranslation, error) {
				return service.QuestionTranslation{Locale: locale, Text: text}, nil
			},
		})

		req := httptest.NewRequest(
			http.MethodPut,
			"/admin/questions/"+id.String()+"/translations/de-DE",
			strings.NewReader(`{"text":"hallo"}`),
		)
		req.SetPathValue("id", id.String())
		req.SetPathValue("locale", "de-DE")
		rec := httptest.NewRecorder()
		srv.updateTranslationHandler(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"locale":"de-DE","text":"hallo"}`, strings.TrimSpace(rec.Body.String()))
	})

	t.Run("Should reject an unsupported locale", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{})

		req := httptest.NewRequest(
			http.MethodPut,
			"/admin/questions/"+id.String()+"/translations/fr-FR",
			strings.NewReader(`{"text":"bonjour"}`),
		)
		req.SetPathValue("id", id.String())
		req.SetPathValue("locale", "fr-FR")
		rec := httptest.NewRecorder()
		srv.updateTranslationHandler(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

func TestPatchQuestionHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should patch only the supplied field", func(t *testing.T) {
		t.Parallel()

		var gotGroup, gotRound *string
		srv := newQuestionTestServer(stubServicer{
			patchQuestion: func(
				_ context.Context, _ uuid.UUID, groupName *string, roundType *string,
			) (service.QuestionDetail, error) {
				gotGroup, gotRound = groupName, roundType
				return service.QuestionDetail{ID: id.String(), GroupName: "cat", RoundType: "most_likely"}, nil
			},
		})

		req := httptest.NewRequest(
			http.MethodPatch,
			"/admin/questions/"+id.String(),
			strings.NewReader(`{"round_type":"most_likely"}`),
		)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.patchQuestionHandler(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		require.Nil(t, gotGroup, "group must be omitted when not supplied")
		require.NotNil(t, gotRound)
		assert.Equal(t, "most_likely", *gotRound)
	})

	t.Run("Should reject an empty patch", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{})

		req := httptest.NewRequest(http.MethodPatch, "/admin/questions/"+id.String(), strings.NewReader(`{}`))
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.patchQuestionHandler(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("Should reject an invalid round type", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			patchQuestion: func(
				_ context.Context, _ uuid.UUID, _ *string, _ *string,
			) (service.QuestionDetail, error) {
				return service.QuestionDetail{}, service.ErrRoundTypeInvalid
			},
		})

		req := httptest.NewRequest(
			http.MethodPatch,
			"/admin/questions/"+id.String(),
			strings.NewReader(`{"round_type":"nonsense"}`),
		)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.patchQuestionHandler(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

func TestUpdateGroupHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should return the group with snake_case JSON", func(t *testing.T) {
		t.Parallel()
		srv := newQuestionTestServer(stubServicer{
			updateGroup: func(
				_ context.Context, _ uuid.UUID, name string, groupType string,
			) (service.Group, error) {
				return service.Group{ID: id.String(), Name: name, Type: groupType}, nil
			},
		})

		req := httptest.NewRequest(
			http.MethodPut,
			"/admin/groups/"+id.String(),
			strings.NewReader(`{"group_name":"animals","group_type":"questions"}`),
		)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.updateGroupHandler(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{
			"id":"`+id.String()+`",
			"name":"animals",
			"type":"questions"
		}`, strings.TrimSpace(rec.Body.String()))
	})
}
