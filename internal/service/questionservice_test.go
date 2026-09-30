package service_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	mockService "gitlab.com/hmajid2301/banterbus/internal/service/mocks"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

func TestQuestionServiceAdd(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully add new question", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		roundType := "multiple_choice"
		groupName := "example"
		text := "an example question"

		mockStore.EXPECT().CreateQuestionWithTranslation(ctx, db.CreateQuestionArgs{
			GameName:  "fibbing_it",
			GroupName: groupName,
			RoundType: roundType,
			Text:      text,
			Locale:    "en-GB",
		}).Return(uuid.UUID{}, nil)

		question, err := srv.Add(ctx, text, groupName, roundType)
		assert.NoError(t, err)

		expectedQuestion := service.Question{
			ID:        question.ID,
			Text:      text,
			GroupName: groupName,
			Locale:    "en-GB",
			RoundType: roundType,
			Enabled:   true,
		}
		assert.Equal(t, expectedQuestion, question)
	})

	t.Run("Should fail to add new question, db fails", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		roundType := "multiple_choice"
		groupName := "example"
		text := "an example question"

		mockStore.EXPECT().CreateQuestionWithTranslation(ctx, db.CreateQuestionArgs{
			GameName:  "fibbing_it",
			GroupName: groupName,
			RoundType: roundType,
			Text:      text,
			Locale:    "en-GB",
		}).Return(uuid.UUID{}, fmt.Errorf("failed to create question"))

		_, err := srv.Add(ctx, text, groupName, roundType)
		assert.Error(t, err)
	})
}

func TestQuestionServiceAddTranslation(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully add new question translation", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		text := "portguese words"
		locale := "pt-PT"

		var err error
		u, err := uuid.NewV7()
		require.NoError(t, err)
		questionID, err := uuid.NewV7()
		require.NoError(t, err)
		mockRandom.EXPECT().GetID().Return(u, nil)
		mockStore.EXPECT().AddQuestionTranslation(ctx, db.AddQuestionTranslationParams{
			ID:         u,
			Question:   text,
			Locale:     locale,
			QuestionID: questionID,
		}).Return(db.QuestionsI18n{}, nil)

		question, err := srv.AddTranslation(ctx, questionID, text, locale)
		assert.NoError(t, err)

		expectedQuestion := service.QuestionTranslation{
			Text:   text,
			Locale: locale,
		}
		assert.Equal(t, expectedQuestion, question)
	})

	t.Run("Should fail to add new question translation, db fails", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		text := "portguese words"
		locale := "pt-PT"

		var err error
		u, err := uuid.NewV7()
		require.NoError(t, err)
		questionID, err := uuid.NewV7()
		require.NoError(t, err)
		mockRandom.EXPECT().GetID().Return(u, nil)
		mockStore.EXPECT().AddQuestionTranslation(ctx, db.AddQuestionTranslationParams{
			ID:         u,
			Question:   text,
			Locale:     locale,
			QuestionID: questionID,
		}).Return(db.QuestionsI18n{}, fmt.Errorf("failed to add question translation"))

		_, err = srv.AddTranslation(ctx, questionID, text, locale)
		assert.Error(t, err)
	})
}

func TestQuestionServiceGetGroups(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully get all group", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		var err error
		u, err := uuid.NewV7()
		require.NoError(t, err)
		mockStore.EXPECT().GetGroups(ctx).Return([]db.QuestionsGroup{
			{
				ID:        u,
				GroupName: "cat",
			},
			{
				ID:        u,
				GroupName: "programming",
			},
		}, nil)

		groups, err := srv.GetGroups(ctx)
		assert.NoError(t, err)
		expectedGroups := []service.Group{
			{
				ID:   u.String(),
				Name: "cat",
			},
			{
				ID:   u.String(),
				Name: "programming",
			},
		}
		assert.Equal(t, expectedGroups, groups)
	})

	t.Run("Should fail get all group, request to DB fails", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		mockStore.EXPECT().GetGroups(ctx).Return(nil, fmt.Errorf("failed to make request"))
		_, err := srv.GetGroups(ctx)
		assert.Error(t, err)
	})
}

func TestQuestionServiceGetQuestions(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully get questions", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		questionsDB := []db.GetQuestionsRow{
			{
				Question:  "Why are cats cool",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
			},
			{
				Question:  "What is your favourite cat",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
			},
		}
		mockStore.EXPECT().GetQuestions(ctx, db.GetQuestionsParams{
			Column1:     "en-GB",
			Column2:     "free_form",
			Column3:     "cat",
			Enabled:     pgtype.Bool{},
			LimitCount:  100,
			OffsetCount: 0,
		}).Return(questionsDB, nil)

		filters := service.GetQuestionFilters{
			Locale:    "en-GB",
			RoundType: "free_form",
			GroupName: "cat",
		}
		questions, err := srv.GetQuestions(ctx, filters, 100, 1)
		assert.NoError(t, err)
		expectedQuestions := []service.Question{
			{
				ID:        questions[0].ID,
				Text:      "Why are cats cool",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   false,
			},
			{
				ID:        questions[1].ID,
				Text:      "What is your favourite cat",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   false,
			},
		}
		assert.Equal(t, expectedQuestions, questions)
	})

	t.Run("Should fail to get questions, DB fails", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		mockStore.EXPECT().GetQuestions(ctx, db.GetQuestionsParams{
			Column1:     "en-GB",
			Column2:     "free_form",
			Column3:     "cat",
			Enabled:     pgtype.Bool{},
			LimitCount:  100,
			OffsetCount: 0,
		}).Return(nil, fmt.Errorf("fail to get questions"))

		filters := service.GetQuestionFilters{
			Locale:    "en-GB",
			RoundType: "free_form",
			GroupName: "cat",
		}
		_, err := srv.GetQuestions(ctx, filters, 100, 1)
		assert.Error(t, err)
	})
}

func TestQuestionServiceDisableQuestion(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully disable question", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		u, err := uuid.NewV7()
		require.NoError(t, err)
		mockStore.EXPECT().DisableQuestion(ctx, u).Return(db.Question{}, nil)

		err = srv.DisableQuestion(ctx, u)
		assert.NoError(t, err)
	})

	t.Run("Should fail to disable question, db fails", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		u, err := uuid.NewV7()
		require.NoError(t, err)
		mockStore.EXPECT().DisableQuestion(ctx, u).Return(db.Question{}, errors.New("DB failed"))

		err = srv.DisableQuestion(ctx, u)
		assert.Error(t, err)
	})
}

func TestQuestionServiceEnableQuestion(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully enable question", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		u, err := uuid.NewV7()
		require.NoError(t, err)
		mockStore.EXPECT().EnableQuestion(ctx, u).Return(db.Question{}, nil)

		err = srv.EnableQuestion(ctx, u)
		assert.NoError(t, err)
	})

	t.Run("Should fail to enable question, db fails", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		u, err := uuid.NewV7()
		require.NoError(t, err)
		mockStore.EXPECT().EnableQuestion(ctx, u).Return(db.Question{}, fmt.Errorf("failed to enable question"))

		err = srv.EnableQuestion(ctx, u)
		assert.Error(t, err)
	})

}

func TestQuestionServiceAddGroup(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully add new group", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		var err error
		u, err := uuid.NewV7()
		require.NoError(t, err)
		mockRandom.EXPECT().GetID().Return(u, nil)
		mockStore.EXPECT().AddGroup(ctx, db.AddGroupParams{
			ID:        u,
			GroupName: "cat",
			GroupType: "questions",
		}).Return(db.QuestionsGroup{}, nil)

		group, err := srv.AddGroup(ctx, "cat")
		assert.NoError(t, err)
		expectedGroup := service.Group{
			ID:   u.String(),
			Name: "cat",
			Type: "questions",
		}
		assert.Equal(t, expectedGroup, group)
	})

	t.Run("Should fail to add new group, db fails", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		ctx := t.Context()

		var err error
		u, err := uuid.NewV7()
		require.NoError(t, err)
		mockRandom.EXPECT().GetID().Return(u, nil)
		mockStore.EXPECT().AddGroup(ctx, db.AddGroupParams{
			ID:        u,
			GroupName: "cat",
			GroupType: "questions",
		}).Return(db.QuestionsGroup{}, fmt.Errorf("failed to add group to db"))

		_, err = srv.AddGroup(ctx, "cat")
		assert.Error(t, err)
	})
}

func TestQuestionServiceValidation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	longText := strings.Repeat("a", service.MaxQuestionTextLength+1)
	longName := strings.Repeat("a", service.MaxGroupNameLength+1)

	t.Run("Should reject empty question text", func(t *testing.T) {
		t.Parallel()
		srv := service.NewQuestionService(mockService.NewMockQuestionStore(t), mockService.NewMockRandomizer(t), "en-GB")
		_, err := srv.Add(ctx, "   ", "cat", "free_form")
		assert.ErrorIs(t, err, service.ErrQuestionTextInvalid)
	})

	t.Run("Should reject over-long question text", func(t *testing.T) {
		t.Parallel()
		srv := service.NewQuestionService(mockService.NewMockQuestionStore(t), mockService.NewMockRandomizer(t), "en-GB")
		_, err := srv.Add(ctx, longText, "cat", "free_form")
		assert.ErrorIs(t, err, service.ErrQuestionTextInvalid)
	})

	t.Run("Should reject over-long group names", func(t *testing.T) {
		t.Parallel()
		srv := service.NewQuestionService(mockService.NewMockQuestionStore(t), mockService.NewMockRandomizer(t), "en-GB")
		_, err := srv.AddGroup(ctx, longName)
		assert.ErrorIs(t, err, service.ErrGroupNameInvalid)
	})

	t.Run("Should reject an unknown round type", func(t *testing.T) {
		t.Parallel()
		srv := service.NewQuestionService(mockService.NewMockQuestionStore(t), mockService.NewMockRandomizer(t), "en-GB")
		_, err := srv.Add(ctx, "valid text", "cat", "nonsense")
		assert.ErrorIs(t, err, service.ErrRoundTypeInvalid)
	})

	t.Run("Should reject an unknown group type", func(t *testing.T) {
		t.Parallel()
		srv := service.NewQuestionService(mockService.NewMockQuestionStore(t), mockService.NewMockRandomizer(t), "en-GB")
		_, err := srv.AddGroup(ctx, "valid-name", "nonsense")
		assert.ErrorIs(t, err, service.ErrGroupTypeInvalid)
	})

	t.Run("Should reject an unknown group type on update", func(t *testing.T) {
		t.Parallel()
		srv := service.NewQuestionService(mockService.NewMockQuestionStore(t), mockService.NewMockRandomizer(t), "en-GB")
		_, err := srv.UpdateGroup(ctx, uuid.Must(uuid.NewV7()), "valid-name", "nonsense")
		assert.ErrorIs(t, err, service.ErrGroupTypeInvalid)
	})
}

func TestQuestionServiceGetQuestion(t *testing.T) {
	t.Parallel()

	t.Run("Should return question with all translations", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		id, err := uuid.NewV7()
		require.NoError(t, err)

		mockStore.EXPECT().GetQuestionByID(ctx, id).Return(db.GetQuestionByIDRow{
			ID:        id,
			GroupName: "cat",
			GroupType: "questions",
			RoundType: "free_form",
			Enabled:   pgtype.Bool{Bool: true, Valid: true},
		}, nil)
		mockStore.EXPECT().GetQuestionTranslations(ctx, id).Return([]db.QuestionsI18n{
			{Question: "the cat question", Locale: "en-GB", QuestionID: id},
			{Question: "die Katzenfrage", Locale: "de-DE", QuestionID: id},
		}, nil)

		got, err := srv.GetQuestion(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, "cat", got.GroupName)
		assert.Equal(t, "free_form", got.RoundType)
		assert.Len(t, got.Translations, 2)
	})

	t.Run("Should map no rows to ErrQuestionNotFound", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		id, err := uuid.NewV7()
		require.NoError(t, err)
		mockStore.EXPECT().GetQuestionByID(ctx, id).Return(db.GetQuestionByIDRow{}, pgx.ErrNoRows)

		_, err = srv.GetQuestion(ctx, id)
		assert.ErrorIs(t, err, service.ErrQuestionNotFound)
	})
}

func TestQuestionServiceUpdateTranslation(t *testing.T) {
	t.Parallel()

	t.Run("Should upsert a translation", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		newID, err := uuid.NewV7()
		require.NoError(t, err)
		questionID, err := uuid.NewV7()
		require.NoError(t, err)

		mockRandom.EXPECT().GetID().Return(newID, nil)
		mockStore.EXPECT().UpsertQuestionTranslation(ctx, db.UpsertQuestionTranslationParams{
			ID: newID, Question: "hi", Locale: "de-DE", QuestionID: questionID,
		}).Return(db.QuestionsI18n{}, nil)

		got, err := srv.UpdateTranslation(ctx, questionID, "de-DE", "hi")
		require.NoError(t, err)
		assert.Equal(t, service.QuestionTranslation{Text: "hi", Locale: "de-DE"}, got)
	})
}

func TestQuestionServiceDeleteTranslation(t *testing.T) {
	t.Parallel()

	t.Run("Should refuse to delete the default locale", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")

		id, err := uuid.NewV7()
		require.NoError(t, err)
		err = srv.DeleteTranslation(t.Context(), id, "en-GB")
		assert.ErrorIs(t, err, service.ErrDefaultLocale)
	})

	t.Run("Should report a missing translation", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		id, err := uuid.NewV7()
		require.NoError(t, err)
		mockStore.EXPECT().DeleteQuestionTranslation(ctx, db.DeleteQuestionTranslationParams{
			QuestionID: id, Locale: "de-DE",
		}).Return(int64(0), nil)

		err = srv.DeleteTranslation(ctx, id, "de-DE")
		assert.ErrorIs(t, err, service.ErrTranslationNotFound)
	})
}

func TestQuestionServiceDeleteQuestion(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should hard delete an unplayed question", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetQuestionByID(ctx, id).Return(db.GetQuestionByIDRow{ID: id}, nil)
		mockStore.EXPECT().CountRoundsByQuestion(ctx, id).Return(int64(0), nil)
		mockStore.EXPECT().DeleteQuestionCascade(ctx, id).Return(int64(1), nil)

		got, err := srv.DeleteQuestion(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, service.DeleteQuestionResult{Deleted: true}, got)
	})

	t.Run("Should soft delete a played question", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetQuestionByID(ctx, id).Return(db.GetQuestionByIDRow{ID: id}, nil)
		mockStore.EXPECT().CountRoundsByQuestion(ctx, id).Return(int64(3), nil)
		mockStore.EXPECT().DisableQuestion(ctx, id).Return(db.Question{}, nil)

		got, err := srv.DeleteQuestion(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, service.DeleteQuestionResult{Disabled: true}, got)
	})

	t.Run("Should map a missing question", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetQuestionByID(ctx, id).Return(db.GetQuestionByIDRow{}, pgx.ErrNoRows)

		_, err := srv.DeleteQuestion(ctx, id)
		assert.ErrorIs(t, err, service.ErrQuestionNotFound)
	})
}

func TestQuestionServiceGroupMutations(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should update a group", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetGroupByID(ctx, id).Return(db.QuestionsGroup{ID: id}, nil)
		mockStore.EXPECT().UpdateGroup(ctx, db.UpdateGroupParams{
			ID: id, GroupName: "animals", GroupType: "questions",
		}).Return(db.QuestionsGroup{}, nil)

		got, err := srv.UpdateGroup(ctx, id, "animals", "questions")
		require.NoError(t, err)
		assert.Equal(t, service.Group{ID: id.String(), Name: "animals", Type: "questions"}, got)
	})

	t.Run("Should refuse to delete a group in use", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetGroupByID(ctx, id).Return(db.QuestionsGroup{ID: id}, nil)
		mockStore.EXPECT().CountQuestionsByGroup(ctx, id).Return(int64(2), nil)

		err := srv.DeleteGroup(ctx, id)
		assert.ErrorIs(t, err, service.ErrGroupInUse)
	})

	t.Run("Should delete an empty group", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetGroupByID(ctx, id).Return(db.QuestionsGroup{ID: id}, nil)
		mockStore.EXPECT().CountQuestionsByGroup(ctx, id).Return(int64(0), nil)
		mockStore.EXPECT().DeleteGroup(ctx, id).Return(int64(1), nil)

		assert.NoError(t, srv.DeleteGroup(ctx, id))
	})

	t.Run("Should map a missing group on delete", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetGroupByID(ctx, id).Return(db.QuestionsGroup{}, pgx.ErrNoRows)

		err := srv.DeleteGroup(ctx, id)
		assert.ErrorIs(t, err, service.ErrGroupNotFound)
	})
}

func TestQuestionServiceDeleteRacesForeignKeys(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should fall back to disabling when a round appears mid-delete", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetQuestionByID(ctx, id).Return(db.GetQuestionByIDRow{ID: id}, nil)
		mockStore.EXPECT().CountRoundsByQuestion(ctx, id).Return(int64(0), nil)
		mockStore.EXPECT().DeleteQuestionCascade(ctx, id).Return(int64(0), &pgconn.PgError{Code: "23503"})
		mockStore.EXPECT().DisableQuestion(ctx, id).Return(db.Question{}, nil)

		got, err := srv.DeleteQuestion(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, service.DeleteQuestionResult{Disabled: true}, got)
	})

	t.Run("Should map a group FK race to ErrGroupInUse", func(t *testing.T) {
		t.Parallel()
		mockStore := mockService.NewMockQuestionStore(t)
		mockRandom := mockService.NewMockRandomizer(t)
		srv := service.NewQuestionService(mockStore, mockRandom, "en-GB")
		ctx := t.Context()

		mockStore.EXPECT().GetGroupByID(ctx, id).Return(db.QuestionsGroup{ID: id}, nil)
		mockStore.EXPECT().CountQuestionsByGroup(ctx, id).Return(int64(0), nil)
		mockStore.EXPECT().DeleteGroup(ctx, id).Return(int64(0), &pgconn.PgError{Code: "23503"})

		err := srv.DeleteGroup(ctx, id)
		assert.ErrorIs(t, err, service.ErrGroupInUse)
	})
}
