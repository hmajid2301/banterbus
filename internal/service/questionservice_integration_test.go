package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/service/randomizer"
	db "gitlab.com/hmajid2301/banterbus/internal/store/db"
)

func getDefaultText() string {
	id, _ := uuid.NewV4()
	return "what do you think of cats " + id.String()
}

func getDefaultGroup() string {
	return "cat" // Use existing group from seed data
}

var defaultRoundType = "free_form"

func TestIntegrationQuestionServiceAdd(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully add question", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		questionText := getDefaultText()
		questionGroup := getDefaultGroup()
		q, err := questionService.Add(ctx, questionText, questionGroup, defaultRoundType)
		assert.NoError(t, err)
		expectedQuestion := service.Question{
			ID:        q.ID,
			Text:      questionText,
			GroupName: questionGroup,
			Locale:    "en-GB",
			RoundType: defaultRoundType,
			Enabled:   true,
		}

		assert.Equal(t, expectedQuestion, q)
	})
}

// func TestIntegrationQuestionServiceAddTranslation(t *testing.T) {
// 	t.Run("Should successfully add question translation", func(t *testing.T) {
// 		pool, teardown := setupSubtest(t)
// 		t.Cleanup(teardown)
//
// 		str, err := db.NewDB(pool)
// 		assert.NoError(t, err)
// 		randomizer := randomizer.NewUserRandomizer()
//
// 		ctx, err := getI18nCtx(t.Context())
// 		require.NoError(t, err)
//
// 		questionService := service.NewQuestionService(str, randomizer, "en-GB")
//
// 		text := "what do you think of cats"
// 		group := "cat"
// 		roundType := "free_form"
//
// 		q, err := questionService.Add(ctx, text, group, roundType)
//
// 		textTranslation := "what do you think of cats"
// 		q, err := questionService.AddTranslation(ctx, q.questionID, textTranslation, "pt-PT")
// 		assert.NoError(t, err)
//
// 		expectedQuestion := service.QuestionTranslation{
// 			Text:   text,
// 			Locale: "pt-PT",
// 		}
// 		assert.Equal(t, expectedQuestion, q)
// 	})
// }

func TestIntegrationQuestionGetGroupNames(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully get group names", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		groups, err := questionService.GetGroups(ctx)
		assert.NoError(t, err)

		// Note: These are question groups, not answers. The test verifies group structure correctly.
		expectedGroups := []service.Group{
			{ID: "01945c66-891a-7894-ae92-c18087c73a23", Name: "programming", Type: "questions"},
			{ID: "01947acd-d953-76d1-881b-247a59906035", Name: "person", Type: "questions"},
			{ID: "01945c66-891c-7942-9a2a-339a62a74800", Name: "horse", Type: "questions"},
			{ID: "01947acd-d953-76d1-881b-247a59906036", Name: "food", Type: "questions"},
			{ID: "01945c66-891c-7aa2-b6ca-088679706a5b", Name: "colour", Type: "questions"},
			{ID: "01945c66-891b-7d3e-804c-f2e170b0b0ce", Name: "cat", Type: "questions"},
			{ID: "01945c66-891c-74d5-9870-7a8777e37588", Name: "bike", Type: "questions"},
			{ID: "01945c66-891c-7d8a-b404-be384c9515a6", Name: "animal", Type: "questions"},
		}
		for _, exp := range expectedGroups {
			assert.Contains(t, groups, exp)
		}
		assert.GreaterOrEqual(t, len(groups), len(expectedGroups))
	})
}

func TestIntegrationQuestionGetQuestions(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully get questions with no filters", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		filters := service.GetQuestionFilters{Game: service.DefaultGameName}
		questions, err := questionService.GetQuestions(ctx, filters, 100, 1)
		assert.NoError(t, err)

		expectedQuestions := []service.Question{
			{
				ID:        "4b1355bb-82de-40c8-8eda-0c634091cc3c",
				Text:      "to get arrested",
				GroupName: "person",
				Locale:    "en-GB",
				RoundType: "most_likely",
				Enabled:   true,
			},
			{
				ID:        "a91af98c-f989-4e00-aa14-7a34e732519e",
				Text:      "to eat ice-cream from the tub",
				GroupName: "person",
				Locale:    "en-GB",
				RoundType: "most_likely",
				Enabled:   true,
			},
			{
				ID:        "fac6a98f-e3b5-4328-999c-b39fd86657ba",
				Text:      "to fight a police officer",
				GroupName: "person",
				Locale:    "en-GB",
				RoundType: "most_likely",
				Enabled:   true,
			},
			{
				ID:        "6b60f097-b714-4f9e-b8cb-de75a7890381",
				Text:      "to steal a horse",
				GroupName: "horse",
				Locale:    "en-GB",
				RoundType: "most_likely",
				Enabled:   true,
			},
			{
				ID:        "6b60f097-b714-4f9e-b8cb-de75a7890382",
				Text:      "to ride a horse",
				GroupName: "horse",
				Locale:    "en-GB",
				RoundType: "most_likely",
				Enabled:   true,
			},
			{
				ID:        "93dd56a8-c8a3-4c63-93dc-9d890c4d2b74",
				Text:      "What do you think about programmers",
				GroupName: "programming",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "066e7a8a-b0b7-44d4-b882-582a64151c15",
				Text:      "What don't you like about programmers",
				GroupName: "programming",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "654327b9-36a2-4d75-b4bf-d68d19fcfe7c",
				Text:      "what don't you think about programmers",
				GroupName: "programming",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "281bc3c7-f55d-4a8a-88cf-4e0d67d2825e",
				Text:      "what don't you think about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "fc1a3c9f-3d98-452e-b77e-c6c7f353176d",
				Text:      "what don't you like about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "393dae17-84fe-449d-ba0f-8c9d320a46e6",
				Text:      "what do you like about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "393dae17-84fe-449d-ba0f-8c9d320a46e7",
				Text:      "what do you think about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730348",
				Text:      "Favourite bike colour",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730350",
				Text:      "Who would win in a fight a bike or a car",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730351",
				Text:      "What color bike do you prefer",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730352",
				Text:      "How fast can a bike go",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730353",
				Text:      "What is your favorite food",
				GroupName: "food",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730354",
				Text:      "What food do you dislike",
				GroupName: "food",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "89b20c84-12ae-444d-ad9c-26f72d3f28ab",
				Text:      "What do you think about camels",
				GroupName: "horse",
				Locale:    "en-GB",
				RoundType: "multiple_choice",
				Enabled:   true,
			},
			{
				ID:        "68ed9133-dc58-41bb-b642-c48470998127",
				Text:      "What do you think about horses",
				GroupName: "horse",
				Locale:    "en-GB",
				RoundType: "multiple_choice",
				Enabled:   true,
			},
			{
				ID:        "e90d613d-2e6c-4331-9204-9b685c0795b7",
				Text:      "Are cats cute",
				GroupName: "animal",
				Locale:    "en-GB",
				RoundType: "multiple_choice",
				Enabled:   true,
			},
			{
				ID:        "89deb03f-66be-4265-91e6-dedd9227718a",
				Text:      "Dogs are cuter than cats",
				GroupName: "animal",
				Locale:    "en-GB",
				RoundType: "multiple_choice",
				Enabled:   true,
			},
		}
		for _, exp := range expectedQuestions {
			assert.Contains(t, questions, exp)
		}
		assert.GreaterOrEqual(t, len(questions), len(expectedQuestions))
	})

	t.Run("Should successfully get questions with group filter", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		filters := service.GetQuestionFilters{
			Game:      service.DefaultGameName,
			GroupName: "animal",
		}
		questions, err := questionService.GetQuestions(ctx, filters, 100, 1)
		assert.NoError(t, err)

		expectedQuestions := []service.Question{
			{
				ID:        "e90d613d-2e6c-4331-9204-9b685c0795b7",
				Text:      "Are cats cute",
				GroupName: "animal",
				Locale:    "en-GB",
				RoundType: "multiple_choice",
				Enabled:   true,
			},
			{
				ID:        "89deb03f-66be-4265-91e6-dedd9227718a",
				Text:      "Dogs are cuter than cats",
				GroupName: "animal",
				Locale:    "en-GB",
				RoundType: "multiple_choice",
				Enabled:   true,
			},
		}
		assert.Equal(t, expectedQuestions, questions)
	})

	t.Run("Should successfully get questions with round type filter", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		filters := service.GetQuestionFilters{
			Game:      service.DefaultGameName,
			RoundType: "free_form",
		}
		questions, err := questionService.GetQuestions(ctx, filters, 100, 1)
		assert.NoError(t, err)

		expectedQuestions := []service.Question{
			{
				ID:        "93dd56a8-c8a3-4c63-93dc-9d890c4d2b74",
				Text:      "What do you think about programmers",
				GroupName: "programming",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "066e7a8a-b0b7-44d4-b882-582a64151c15",
				Text:      "What don't you like about programmers",
				GroupName: "programming",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "654327b9-36a2-4d75-b4bf-d68d19fcfe7c",
				Text:      "what don't you think about programmers",
				GroupName: "programming",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "281bc3c7-f55d-4a8a-88cf-4e0d67d2825e",
				Text:      "what don't you think about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "fc1a3c9f-3d98-452e-b77e-c6c7f353176d",
				Text:      "what don't you like about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "393dae17-84fe-449d-ba0f-8c9d320a46e6",
				Text:      "what do you like about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "393dae17-84fe-449d-ba0f-8c9d320a46e7",
				Text:      "what do you think about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730348",
				Text:      "Favourite bike colour",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730350",
				Text:      "Who would win in a fight a bike or a car",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730351",
				Text:      "What color bike do you prefer",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730352",
				Text:      "How fast can a bike go",
				GroupName: "bike",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730353",
				Text:      "What is your favorite food",
				GroupName: "food",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "8aa9f87f-31d9-4421-aae5-2024ca730354",
				Text:      "What food do you dislike",
				GroupName: "food",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
		}
		for _, exp := range expectedQuestions {
			assert.Contains(t, questions, exp)
		}
		assert.GreaterOrEqual(t, len(questions), len(expectedQuestions))
	})

	t.Run("Should successfully get questions with all the filters", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		filters := service.GetQuestionFilters{
			Game:      service.DefaultGameName,
			GroupName: "cat",
			RoundType: "free_form",
		}
		questions, err := questionService.GetQuestions(ctx, filters, 100, 1)
		assert.NoError(t, err)

		expectedQuestions := []service.Question{
			{
				ID:        "281bc3c7-f55d-4a8a-88cf-4e0d67d2825e",
				Text:      "what don't you think about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "fc1a3c9f-3d98-452e-b77e-c6c7f353176d",
				Text:      "what don't you like about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "393dae17-84fe-449d-ba0f-8c9d320a46e6",
				Text:      "what do you like about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
			{
				ID:        "393dae17-84fe-449d-ba0f-8c9d320a46e7",
				Text:      "what do you think about cats",
				GroupName: "cat",
				Locale:    "en-GB",
				RoundType: "free_form",
				Enabled:   true,
			},
		}
		assert.Equal(t, expectedQuestions, questions)
	})

	t.Run("Should successfully get questions with limit", func(t *testing.T) {
		t.Parallel()
		// Cleanup is already handled with t.Cleanup(teardown) which is the recommended approach
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		filters := service.GetQuestionFilters{Game: service.DefaultGameName}
		questions, err := questionService.GetQuestions(ctx, filters, 1, 1)
		assert.NoError(t, err)
		assert.Len(t, questions, 1)
	})

	// t.Run("Should successfully get questions with limit and offset", func(t *testing.T) {
	// 	pool, teardown := setupSubtest(t)
	// 	t.Cleanup(teardown)
	//
	// 	str, err := db.NewDB(pool)
	// 	assert.NoError(t, err)
	// 	randomizer := randomizer.NewUserRandomizer()
	//
	// 	ctx, err := getI18nCtx()
	// 	require.NoError(t, err)
	//
	// 	questionService := service.NewQuestionService(str, randomizer, "en-GB")
	//
	// 	filters := service.GetQuestionFilters{}
	// 	questions, err := questionService.GetQuestions(ctx, filters, 1, 1)
	// 	assert.NoError(t, err)
	//
	// 	expectedQuestions := []service.Question{
	// 		{
	// 			Text:      "to eat ice-cream from the tub",
	// 			GroupName: "all",
	// 			Locale:    "en-GB",
	// 			RoundType: "most_likely",
	// 		},
	// 	}
	// 	assert.Equal(t, expectedQuestions, questions)
	// })
}

func TestIntegrationQuestionAddGroup(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully add group", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		group, err := questionService.AddGroup(ctx, "cat-"+uuid.Must(uuid.NewV4()).String())
		assert.NoError(t, err)
		expectedGroup := service.Group{
			ID:   group.ID,
			Name: group.Name,
			Type: "questions",
		}
		assert.Equal(t, expectedGroup, group)

		// A duplicate name is rejected by the unique constraint.
		_, err = questionService.AddGroup(ctx, group.Name)
		assert.ErrorIs(t, err, service.ErrGroupExists)
	})
}

func TestIntegrationQuestionDisableQuestion(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully disable question", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		text := "what do you think of cats"
		group := "cat"
		roundType := "free_form"

		q, err := questionService.Add(ctx, text, group, roundType)
		require.NoError(t, err)

		err = questionService.DisableQuestion(ctx, uuid.Must(uuid.FromString(q.ID)))
		assert.NoError(t, err)
	})
}

func TestIntegrationQuestionEnableQuestion(t *testing.T) {
	t.Parallel()

	t.Run("Should successfully enable question", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		baseDelay := (time.Millisecond * 100)
		str := db.NewDB(pool, 3, baseDelay)
		randomizer := randomizer.NewUserRandomizer()

		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)

		questionService := service.NewQuestionService(str, randomizer, "en-GB")

		text := "what do you think of cats"
		group := "cat"
		roundType := "free_form"

		q, err := questionService.Add(ctx, text, group, roundType)
		require.NoError(t, err)

		err = questionService.DisableQuestion(ctx, uuid.Must(uuid.FromString(q.ID)))
		require.NoError(t, err)

		err = questionService.EnableQuestion(ctx, uuid.Must(uuid.FromString(q.ID)))
		assert.NoError(t, err)
	})
}

func TestIntegrationQuestionServiceCRUD(t *testing.T) {
	t.Parallel()

	t.Run("Should update a question and upsert translations", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		str := db.NewDB(pool, 3, 100*time.Millisecond)
		randomizer := randomizer.NewUserRandomizer()
		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)
		svc := service.NewQuestionService(str, randomizer, "en-GB")

		created, err := svc.Add(ctx, getDefaultText(), getDefaultGroup(), defaultRoundType)
		require.NoError(t, err)
		id, err := uuid.FromString(created.ID)
		require.NoError(t, err)

		_, err = svc.UpdateQuestion(ctx, id, "colour", "most_likely")
		require.NoError(t, err)

		_, err = svc.UpdateTranslation(ctx, id, "en-GB", "updated text")
		require.NoError(t, err)
		// second upsert on the same (question, locale) must not violate uniqueness
		_, err = svc.UpdateTranslation(ctx, id, "en-GB", "updated again")
		require.NoError(t, err)

		got, err := svc.GetQuestion(ctx, id)
		require.NoError(t, err)
		assert.Equal(t, "colour", got.GroupName)
		assert.Equal(t, "most_likely", got.RoundType)
		assert.Equal(t, "updated again", translationText(got, "en-GB"))
	})

	t.Run("Should hard delete an unplayed question", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		str := db.NewDB(pool, 3, 100*time.Millisecond)
		randomizer := randomizer.NewUserRandomizer()
		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)
		svc := service.NewQuestionService(str, randomizer, "en-GB")

		created, err := svc.Add(ctx, getDefaultText(), getDefaultGroup(), defaultRoundType)
		require.NoError(t, err)
		id, err := uuid.FromString(created.ID)
		require.NoError(t, err)

		res, err := svc.DeleteQuestion(ctx, id)
		require.NoError(t, err)
		assert.True(t, res.Deleted)
		assert.False(t, res.Disabled)

		_, err = svc.GetQuestion(ctx, id)
		assert.ErrorIs(t, err, service.ErrQuestionNotFound)

		_, err = svc.DeleteQuestion(ctx, id)
		assert.ErrorIs(t, err, service.ErrQuestionNotFound)
	})

	t.Run("Should refuse to delete a group that has questions", func(t *testing.T) {
		t.Parallel()
		pool, teardown := setupSubtest(t)
		t.Cleanup(teardown)

		str := db.NewDB(pool, 3, 100*time.Millisecond)
		randomizer := randomizer.NewUserRandomizer()
		ctx, err := getI18nCtx(t.Context())
		require.NoError(t, err)
		svc := service.NewQuestionService(str, randomizer, "en-GB")

		group, err := svc.AddGroup(ctx, "empty-group-"+uuid.Must(uuid.NewV4()).String())
		require.NoError(t, err)
		groupID, err := uuid.FromString(group.ID)
		require.NoError(t, err)

		require.NoError(t, svc.DeleteGroup(ctx, groupID))
		assert.ErrorIs(t, svc.DeleteGroup(ctx, groupID), service.ErrGroupNotFound)

		groups, err := svc.GetGroups(ctx)
		require.NoError(t, err)
		var catID uuid.UUID
		for _, g := range groups {
			if g.Name == "cat" {
				catID, err = uuid.FromString(g.ID)
				require.NoError(t, err)
			}
		}
		require.NotEqual(t, uuid.UUID{}, catID)
		assert.ErrorIs(t, svc.DeleteGroup(ctx, catID), service.ErrGroupInUse)
	})
}

func translationText(detail service.QuestionDetail, locale string) string {
	for _, translation := range detail.Translations {
		if translation.Locale == locale {
			return translation.Text
		}
	}
	return ""
}

func TestIntegrationQuestionServiceSoftDelete(t *testing.T) {
	t.Parallel()

	pool, teardown := setupSubtest(t)
	t.Cleanup(teardown)

	str := db.NewDB(pool, 3, 100*time.Millisecond)
	randomizer := randomizer.NewUserRandomizer()
	ctx, err := getI18nCtx(t.Context())
	require.NoError(t, err)

	lobbySrv := service.NewLobbyService(str, randomizer, "en-GB")
	playerSrv := service.NewPlayerService(str, randomizer)
	svc := service.NewQuestionService(str, randomizer, "en-GB")

	// Start a real game so a round references a seeded question.
	_, err = startGame(ctx, lobbySrv, playerSrv)
	require.NoError(t, err)

	var questionID uuid.UUID
	err = pool.QueryRow(
		ctx,
		"SELECT normal_question_id FROM fibbing_it_rounds ORDER BY created_at DESC LIMIT 1",
	).Scan(&questionID)
	require.NoError(t, err)

	result, err := svc.DeleteQuestion(ctx, questionID)
	require.NoError(t, err)
	assert.True(t, result.Disabled, "question referenced by a round must be disabled, not deleted")
	assert.False(t, result.Deleted)

	detail, err := svc.GetQuestion(ctx, questionID)
	require.NoError(t, err)
	assert.False(t, detail.Enabled)
}
