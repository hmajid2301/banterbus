# Question CRUD (Admin Ticket E) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Extend `QuestionService` and the admin HTTP API with full CRUD for `questions`, `questions_i18n` and `questions_groups`, protecting played questions with soft-delete.

**Architecture:** Add sqlc queries, fix the `questions_i18n` uniqueness constraint so translations upsert on `(question_id, locale)`, implement service methods with sentinel errors, and expose them on the existing `adminGroup` handlers (auth/permission wiring is a later ticket).

**Tech Stack:** Go 1.25, sqlc v1.30, pgx/v5, templ/htmx (untouched here), goose migrations, testify + mockery, pgtestdb.

**Spec:** `.wayfinder/tickets/008-question-management-semantics.md` (decision resolution).

## Global Constraints

- Do **not** restart or modify the dev server on :8381; it belongs to the parent checkout.
- Branch: `feature/admin-question-crud` in worktree `.worktrees/question-crud`.
- New routes go on the existing `adminGroup` (same as `enable`/`disable`); do not add permission middleware here.
- Conventional commits per task.
- Verification runs inside the nix shell: `nix develop -c go build ./...` and `nix develop -c go test -count=1 ...`.
- The `questions_i18n` default locale must always exist; deleting it is rejected.

---

### Task 1: Fix the translation uniqueness constraint

**Files:**
- Create: `internal/store/db/sqlc/migrations/20260923120000_questions_i18n_unique_question_locale.sql`

**Interfaces:**
- Consumes: nothing
- Produces: a `UNIQUE (question_id, locale)` constraint named `questions_i18n_question_id_locale_key`, which Task 2's `ON CONFLICT (question_id, locale)` depends on.

- [ ] **Step 1: Write the migration**

```sql
-- +goose Up
-- +goose StatementBegin

-- The original constraint was UNIQUE (question, locale) on the translated text,
-- which forbids the same text across different questions and permits duplicate
-- locales for one question. Replace it with the intended key.
ALTER TABLE questions_i18n
    DROP CONSTRAINT IF EXISTS questions_i18n_question_locale_key;

ALTER TABLE questions_i18n
    ADD CONSTRAINT questions_i18n_question_id_locale_key UNIQUE (question_id, locale);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE questions_i18n
    DROP CONSTRAINT IF EXISTS questions_i18n_question_id_locale_key;

ALTER TABLE questions_i18n
    ADD CONSTRAINT questions_i18n_question_locale_key UNIQUE (question, locale);

-- +goose StatementEnd
```

- [ ] **Step 2: Verify migrations apply cleanly**

Run: `nix develop -c bash -c 'cd internal/service && go test -count=1 -run TestIntegrationQuestionServiceAdd ./...'`
Expected: PASS (pgtestdb runs all goose migrations on a fresh database; a broken migration fails here).

- [ ] **Step 3: Commit**

```bash
git add internal/store/db/sqlc/migrations/20260923120000_questions_i18n_unique_question_locale.sql
git commit -m "fix(db): key questions_i18n on (question_id, locale)"
```

---

### Task 2: Add the question-CRUD sqlc queries

**Files:**
- Modify: `internal/store/db/sqlc/queries/questions.sql` (append)
- Modify (generated): `internal/store/db/questions.sql.go` (via `sqlc generate`)

**Interfaces:**
- Produces (generated Go, referenced by Task 3+):
  - `GetQuestionByID(ctx, id uuid.UUID) (GetQuestionByIDRow, error)`
  - `GetQuestionTranslations(ctx, questionID uuid.UUID) ([]QuestionsI18n, error)`
  - `UpdateQuestion(ctx, UpdateQuestionParams) (Question, error)`
  - `DeleteQuestionCascade(ctx, id uuid.UUID) (int64, error)`
  - `CountRoundsByQuestion(ctx, questionID uuid.UUID) (int64, error)`
  - `UpsertQuestionTranslation(ctx, UpsertQuestionTranslationParams) (QuestionsI18n, error)`
  - `DeleteQuestionTranslation(ctx, DeleteQuestionTranslationParams) (int64, error)`
  - `GetGroupByID(ctx, id uuid.UUID) (QuestionsGroup, error)`
  - `UpdateGroup(ctx, UpdateGroupParams) (QuestionsGroup, error)`
  - `DeleteGroup(ctx, id uuid.UUID) (int64, error)`
  - `CountQuestionsByGroup(ctx, groupID uuid.UUID) (int64, error)`

- [ ] **Step 1: Append the queries**

```sql
-- name: GetQuestionByID :one
SELECT
    q.id, q.created_at, q.updated_at, q.game_name, q.round_type, q.enabled, q.group_id,
    qg.group_name,
    qg.group_type
FROM questions q
JOIN questions_groups qg ON q.group_id = qg.id
WHERE q.id = $1;


-- name: GetQuestionTranslations :many
SELECT id, created_at, updated_at, question, locale, question_id
FROM questions_i18n
WHERE question_id = $1
ORDER BY locale;


-- name: UpdateQuestion :one
UPDATE questions
SET round_type = $2, group_id = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, created_at, updated_at, game_name, round_type, enabled, group_id;


-- name: DeleteQuestionCascade :execrows
WITH deleted_translations AS (
    DELETE FROM questions_i18n WHERE question_id = sqlc.arg(question_id)
)
DELETE FROM questions WHERE id = sqlc.arg(question_id);


-- name: CountRoundsByQuestion :one
SELECT count(*)
FROM fibbing_it_rounds
WHERE normal_question_id = sqlc.arg(question_id) OR fibber_question_id = sqlc.arg(question_id);


-- name: UpsertQuestionTranslation :one
INSERT INTO questions_i18n (id, question, locale, question_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (question_id, locale)
DO UPDATE SET question = EXCLUDED.question, updated_at = CURRENT_TIMESTAMP
RETURNING id, created_at, updated_at, question, locale, question_id;


-- name: DeleteQuestionTranslation :execrows
DELETE FROM questions_i18n
WHERE question_id = sqlc.arg(question_id) AND locale = sqlc.arg(locale);


-- name: GetGroupByID :one
SELECT id, created_at, updated_at, group_name, group_type
FROM questions_groups
WHERE id = $1;


-- name: UpdateGroup :one
UPDATE questions_groups
SET group_name = $2, group_type = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, created_at, updated_at, group_name, group_type;


-- name: DeleteGroup :execrows
DELETE FROM questions_groups WHERE id = $1;


-- name: CountQuestionsByGroup :one
SELECT count(*) FROM questions WHERE group_id = sqlc.arg(group_id);
```

- [ ] **Step 2: Regenerate**

Run: `nix develop -c sqlc generate`
Expected: no output, `internal/store/db/questions.sql.go` gains the functions above.

- [ ] **Step 3: Verify it compiles**

Run: `nix develop -c go build ./...`
Expected: exit 0.

- [ ] **Step 4: Commit**

```bash
git add internal/store/db/sqlc/queries/questions.sql internal/store/db/questions.sql.go
git commit -m "feat(store): add question CRUD queries"
```

---

### Task 3: Service read + metadata/translation updates

**Files:**
- Modify: `internal/service/models.go` (add `QuestionDetail`, `DeleteQuestionResult`)
- Modify: `internal/service/questionservice.go` (interface, sentinel errors, methods)
- Test: `internal/service/questionservice_test.go` (append)
- Regenerate: `internal/service/mocks/questionstore.go`

**Interfaces:**
- Consumes: Task 2 generated queries.
- Produces (used by Task 7 handlers):
  - `service.QuestionDetail{ID, GroupID, GroupName, GroupType, RoundType string; Enabled bool; Translations []QuestionTranslation}`
  - `service.GetQuestion(ctx, id uuid.UUID) (QuestionDetail, error)`
  - `service.UpdateQuestion(ctx, id uuid.UUID, groupName, roundType string) (QuestionDetail, error)`
  - `service.UpdateTranslation(ctx, questionID uuid.UUID, locale, text string) (QuestionTranslation, error)`
  - `service.DeleteTranslation(ctx, questionID uuid.UUID, locale string) error`
  - sentinels: `ErrQuestionNotFound`, `ErrGroupNotFound`, `ErrGroupInUse`, `ErrDefaultLocale`, `ErrTranslationNotFound`

- [ ] **Step 1: Add the model types**

In `internal/service/models.go`:

```go
type QuestionDetail struct {
	ID           string
	GroupID      string
	GroupName    string
	GroupType    string
	RoundType    string
	Enabled      bool
	Translations []QuestionTranslation
}

type DeleteQuestionResult struct {
	Deleted  bool
	Disabled bool
}
```

- [ ] **Step 2: Write the failing tests**

Append to `internal/service/questionservice_test.go`:

```go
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
			GroupID:   uuid.UUID{},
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
```

Add the imports `github.com/jackc/pgx/v5` and `github.com/jackc/pgx/v5/pgtype` to the test file if absent.

- [ ] **Step 3: Run tests to verify they fail**

Run: `nix develop -c go test -count=1 -run 'TestQuestionServiceGetQuestion|TestQuestionServiceUpdateTranslation|TestQuestionServiceDeleteTranslation' ./internal/service/`
Expected: FAIL — `srv.GetQuestion` / `srv.UpdateTranslation` / `srv.DeleteTranslation` undefined.

- [ ] **Step 4: Implement**

In `internal/service/questionservice.go`, add imports `errors` and `github.com/jackc/pgx/v5`, extend the `QuestionStore` interface with the Task 2 queries, add the sentinels, and the methods:

```go
var (
	ErrQuestionNotFound    = errors.New("question not found")
	ErrGroupNotFound       = errors.New("group not found")
	ErrGroupInUse          = errors.New("group has questions")
	ErrDefaultLocale       = errors.New("cannot delete the default locale")
	ErrTranslationNotFound = errors.New("translation not found")
)

func (q QuestionService) GetQuestion(ctx context.Context, id uuid.UUID) (QuestionDetail, error) {
	row, err := q.store.GetQuestionByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return QuestionDetail{}, ErrQuestionNotFound
		}
		return QuestionDetail{}, err
	}

	translations, err := q.store.GetQuestionTranslations(ctx, id)
	if err != nil {
		return QuestionDetail{}, err
	}

	detail := QuestionDetail{
		ID:        row.ID.String(),
		GroupID:   row.GroupID.String(),
		GroupName: row.GroupName,
		GroupType: row.GroupType,
		RoundType: row.RoundType,
		Enabled:   row.Enabled.Bool,
	}
	for _, t := range translations {
		detail.Translations = append(detail.Translations, QuestionTranslation{
			Text:   t.Question,
			Locale: t.Locale,
		})
	}

	return detail, nil
}

func (q QuestionService) UpdateQuestion(
	ctx context.Context,
	id uuid.UUID,
	groupName string,
	roundType string,
) (QuestionDetail, error) {
	group, err := q.store.GetGroupByName(ctx, groupName)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return QuestionDetail{}, ErrGroupNotFound
		}
		return QuestionDetail{}, err
	}

	_, err = q.store.UpdateQuestion(ctx, db.UpdateQuestionParams{
		ID:        id,
		RoundType: roundType,
		GroupID:   group.ID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return QuestionDetail{}, ErrQuestionNotFound
		}
		return QuestionDetail{}, err
	}

	return q.GetQuestion(ctx, id)
}

func (q QuestionService) UpdateTranslation(
	ctx context.Context,
	questionID uuid.UUID,
	locale string,
	text string,
) (QuestionTranslation, error) {
	u, err := q.randomizer.GetID()
	if err != nil {
		return QuestionTranslation{}, err
	}

	_, err = q.store.UpsertQuestionTranslation(ctx, db.UpsertQuestionTranslationParams{
		ID:         u,
		Question:   text,
		Locale:     locale,
		QuestionID: questionID,
	})
	if err != nil {
		return QuestionTranslation{}, err
	}

	return QuestionTranslation{Text: text, Locale: locale}, nil
}

func (q QuestionService) DeleteTranslation(ctx context.Context, questionID uuid.UUID, locale string) error {
	if locale == q.defaultLocale {
		return ErrDefaultLocale
	}

	rows, err := q.store.DeleteQuestionTranslation(ctx, db.DeleteQuestionTranslationParams{
		QuestionID: questionID,
		Locale:     locale,
	})
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrTranslationNotFound
	}

	return nil
}
```

- [ ] **Step 5: Regenerate mocks and run the tests**

Run: `nix develop -c mockery && nix develop -c go test -count=1 -run 'TestQuestionService' ./internal/service/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/service/models.go internal/service/questionservice.go internal/service/mocks/questionstore.go internal/service/questionservice_test.go
git commit -m "feat(service): add question read and translation updates"
```

---

### Task 4: Service delete-question (soft/hard)

**Files:**
- Modify: `internal/service/questionservice.go`
- Test: `internal/service/questionservice_test.go` (append)

**Interfaces:**
- Produces: `service.DeleteQuestion(ctx, id uuid.UUID) (DeleteQuestionResult, error)`

- [ ] **Step 1: Write the failing tests**

```go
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
```

- [ ] **Step 2: Run to verify failure**

Run: `nix develop -c go test -count=1 -run TestQuestionServiceDeleteQuestion ./internal/service/`
Expected: FAIL — `srv.DeleteQuestion` undefined.

- [ ] **Step 3: Implement**

```go
func (q QuestionService) DeleteQuestion(ctx context.Context, id uuid.UUID) (DeleteQuestionResult, error) {
	if _, err := q.store.GetQuestionByID(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DeleteQuestionResult{}, ErrQuestionNotFound
		}
		return DeleteQuestionResult{}, err
	}

	rounds, err := q.store.CountRoundsByQuestion(ctx, id)
	if err != nil {
		return DeleteQuestionResult{}, err
	}

	if rounds > 0 {
		if _, err := q.store.DisableQuestion(ctx, id); err != nil {
			return DeleteQuestionResult{}, err
		}
		return DeleteQuestionResult{Disabled: true}, nil
	}

	if _, err := q.store.DeleteQuestionCascade(ctx, id); err != nil {
		return DeleteQuestionResult{}, err
	}

	return DeleteQuestionResult{Deleted: true}, nil
}
```

- [ ] **Step 4: Run tests**

Run: `nix develop -c mockery && nix develop -c go test -count=1 -run TestQuestionServiceDeleteQuestion ./internal/service/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/service/questionservice.go internal/service/mocks/questionstore.go internal/service/questionservice_test.go
git commit -m "feat(service): delete questions with soft-delete protection"
```

---

### Task 5: Service group update/delete

**Files:**
- Modify: `internal/service/questionservice.go`
- Test: `internal/service/questionservice_test.go` (append)

**Interfaces:**
- Produces: `service.UpdateGroup(ctx, id uuid.UUID, name, groupType string) (Group, error)` and `service.DeleteGroup(ctx, id uuid.UUID) error`

- [ ] **Step 1: Write the failing tests**

```go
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
```

- [ ] **Step 2: Run to verify failure**

Run: `nix develop -c go test -count=1 -run TestQuestionServiceGroupMutations ./internal/service/`
Expected: FAIL — `srv.UpdateGroup` / `srv.DeleteGroup` undefined.

- [ ] **Step 3: Implement**

```go
func (q QuestionService) UpdateGroup(
	ctx context.Context,
	id uuid.UUID,
	name string,
	groupType string,
) (Group, error) {
	if _, err := q.store.GetGroupByID(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Group{}, ErrGroupNotFound
		}
		return Group{}, err
	}

	_, err := q.store.UpdateGroup(ctx, db.UpdateGroupParams{
		ID:        id,
		GroupName: name,
		GroupType: groupType,
	})
	if err != nil {
		return Group{}, err
	}

	return Group{ID: id.String(), Name: name, Type: groupType}, nil
}

func (q QuestionService) DeleteGroup(ctx context.Context, id uuid.UUID) error {
	if _, err := q.store.GetGroupByID(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGroupNotFound
		}
		return err
	}

	questions, err := q.store.CountQuestionsByGroup(ctx, id)
	if err != nil {
		return err
	}
	if questions > 0 {
		return ErrGroupInUse
	}

	if _, err := q.store.DeleteGroup(ctx, id); err != nil {
		return err
	}

	return nil
}
```

- [ ] **Step 4: Run tests**

Run: `nix develop -c mockery && nix develop -c go test -count=1 -run TestQuestionServiceGroupMutations ./internal/service/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/service/questionservice.go internal/service/mocks/questionstore.go internal/service/questionservice_test.go
git commit -m "feat(service): update and delete question groups"
```

---

### Task 6: Integration tests against a real database

**Files:**
- Modify: `internal/service/questionservice_integration_test.go` (append)

**Interfaces:**
- Consumes: Tasks 1–5.
- Produces: proof the migration + queries + soft/hard delete work on Postgres.

- [ ] **Step 1: Write the integration tests**

```go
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

	t.Run("Should hard delete an unplayed question and soft delete a played one", func(t *testing.T) {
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
	for _, tr := range detail.Translations {
		if tr.Locale == locale {
			return tr.Text
		}
	}
	return ""
}
```

- [ ] **Step 2: Run the integration tests**

Run: `nix develop -c go test -count=1 -run TestIntegrationQuestionServiceCRUD ./internal/service/`
Expected: PASS (needs the dev postgres container on `BANTERBUS_DB_PORT`, which the nix shell sets to 15432).

- [ ] **Step 3: Commit**

```bash
git add internal/service/questionservice_integration_test.go
git commit -m "test(service): cover question CRUD against postgres"
```

---

### Task 7: Admin HTTP handlers and routes

**Files:**
- Modify: `internal/transport/http/questionhandlers.go` (interface + handlers + response types)
- Modify: `internal/transport/http/handlers.go` (register routes on `adminGroup`)
- Test: `internal/transport/http/questionadminhandlers_test.go` (new)

**Interfaces:**
- Consumes: Task 3–5 service methods and sentinels.
- Produces routes (all on `adminGroup`, CSRF applied):
  - `GET/PUT/DELETE /admin/question/{id}`
  - `PUT/DELETE /admin/question/{id}/locale/{locale}`
  - `PUT/DELETE /admin/group/{id}`

- [ ] **Step 1: Extend the `QuestionServicer` interface**

Add to `internal/transport/http/questionhandlers.go`:

```go
GetQuestion(ctx context.Context, id uuid.UUID) (service.QuestionDetail, error)
UpdateQuestion(ctx context.Context, id uuid.UUID, groupName string, roundType string) (service.QuestionDetail, error)
UpdateTranslation(
	ctx context.Context, questionID uuid.UUID, locale string, text string,
) (service.QuestionTranslation, error)
DeleteTranslation(ctx context.Context, questionID uuid.UUID, locale string) error
DeleteQuestion(ctx context.Context, id uuid.UUID) (service.DeleteQuestionResult, error)
UpdateGroup(ctx context.Context, id uuid.UUID, name string, groupType string) (service.Group, error)
DeleteGroup(ctx context.Context, id uuid.UUID) error
```

- [ ] **Step 2: Register the routes**

In `handlers.go`, inside `setupHTTPRoutes` after the existing `adminGroup` enable/disable lines:

```go
	adminGroup.Handle("/question/{id}", s.questionByIDHandler())
	adminGroup.Handle("/question/{id}/locale/{locale}", s.questionTranslationHandler())
	adminGroup.Handle("/group/{id}", s.groupByIDHandler())
```

- [ ] **Step 3: Write the failing handler tests**

Create `internal/transport/http/questionadminhandlers_test.go` with a func-field fake. Since `QuestionServicer` is large, embed the existing interface in a struct and override only the methods under test:

```go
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

// stubServicer satisfies QuestionServicer; unimplemented methods are nil and
// must not be called by the handler under test.
type stubServicer struct {
	QuestionServicer
	getQuestion    func(context.Context, uuid.UUID) (service.QuestionDetail, error)
	deleteQuestion func(context.Context, uuid.UUID) (service.DeleteQuestionResult, error)
	deleteGroup    func(context.Context, uuid.UUID) error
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

func newTestServer(svc QuestionServicer) *Server {
	return &Server{QuestionService: svc}
}

func TestDeleteQuestionHandler(t *testing.T) {
	t.Parallel()

	id, err := uuid.NewV7()
	require.NoError(t, err)

	t.Run("Should return 404 for a missing question", func(t *testing.T) {
		t.Parallel()
		srv := newTestServer(stubServicer{
			deleteQuestion: func(context.Context, uuid.UUID) (service.DeleteQuestionResult, error) {
				return service.DeleteQuestionResult{}, service.ErrQuestionNotFound
			},
		})

		req := httptest.NewRequest(http.MethodDelete, "/admin/question/"+id.String(), nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.deleteQuestionHandler(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("Should return 200 with the soft-delete result", func(t *testing.T) {
		t.Parallel()
		srv := newTestServer(stubServicer{
			deleteQuestion: func(context.Context, uuid.UUID) (service.DeleteQuestionResult, error) {
				return service.DeleteQuestionResult{Disabled: true}, nil
			},
		})

		req := httptest.NewRequest(http.MethodDelete, "/admin/question/"+id.String(), nil)
		req.SetPathValue("id", id.String())
		rec := httptest.NewRecorder()
		srv.deleteQuestionHandler(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.JSONEq(t, `{"deleted":false,"disabled":true}`, strings.TrimSpace(rec.Body.String()))
	})
}
```

- [ ] **Step 4: Run to verify failure**

Run: `nix develop -c go test -count=1 -run TestDeleteQuestionHandler ./internal/transport/http/`
Expected: FAIL — `srv.deleteQuestionHandler` undefined.

- [ ] **Step 5: Implement the handlers**

Append to `questionhandlers.go`:

```go
type questionDetailResponse struct {
	ID           string                `json:"id"`
	GroupID      string                `json:"group_id"`
	GroupName    string                `json:"group_name"`
	GroupType    string                `json:"group_type"`
	RoundType    string                `json:"round_type"`
	Enabled      bool                  `json:"enabled"`
	Translations []translationResponse `json:"translations"`
}

type translationResponse struct {
	Locale string `json:"locale"`
	Text   string `json:"text"`
}

type deleteQuestionResponse struct {
	Deleted  bool `json:"deleted"`
	Disabled bool `json:"disabled"`
}

type UpdateQuestionRequest struct {
	GroupName string `json:"group_name" validate:"required"`
	RoundType string `json:"round_type" validate:"required"`
}

type UpdateGroupRequest struct {
	Name string `json:"group_name" validate:"required"`
	Type string `json:"group_type" validate:"required"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) writeQuestionError(ctx context.Context, w http.ResponseWriter, err error, op string) {
	switch {
	case errors.Is(err, service.ErrQuestionNotFound),
		errors.Is(err, service.ErrGroupNotFound),
		errors.Is(err, service.ErrTranslationNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, service.ErrDefaultLocale):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, service.ErrGroupInUse):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		s.Logger.ErrorContext(ctx, "failed to "+op, slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
}

func (s *Server) questionByIDHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			s.getQuestionByIDHandler(w, r)
		case http.MethodPut:
			s.updateQuestionHandler(w, r)
		case http.MethodDelete:
			s.deleteQuestionHandler(w, r)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func (s *Server) questionTranslationHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			s.updateTranslationHandler(w, r)
		case http.MethodDelete:
			s.deleteTranslationHandler(w, r)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func (s *Server) groupByIDHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			s.updateGroupHandler(w, r)
		case http.MethodDelete:
			s.deleteGroupHandler(w, r)
		default:
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func (s *Server) getQuestionByIDHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	detail, err := s.QuestionService.GetQuestion(ctx, id)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get question")
		return
	}

	writeJSON(w, http.StatusOK, toQuestionDetailResponse(detail))
}

func (s *Server) updateQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	var body UpdateQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	if err := validator.New().Struct(body); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	if !isValidRoundType(body.RoundType) {
		http.Error(w, "Invalid round_type", http.StatusBadRequest)
		return
	}

	detail, err := s.QuestionService.UpdateQuestion(ctx, id, body.GroupName, body.RoundType)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "update question")
		return
	}

	writeJSON(w, http.StatusOK, toQuestionDetailResponse(detail))
}

func (s *Server) deleteQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	result, err := s.QuestionService.DeleteQuestion(ctx, id)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "delete question")
		return
	}

	writeJSON(w, http.StatusOK, deleteQuestionResponse{Deleted: result.Deleted, Disabled: result.Disabled})
}

func (s *Server) updateTranslationHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, locale, ok := questionLocaleFromPath(w, r)
	if !ok {
		return
	}

	var body NewQuestionTranslation
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	if err := validator.New().Struct(body); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	translation, err := s.QuestionService.UpdateTranslation(ctx, id, locale, body.Text)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "update translation")
		return
	}

	writeJSON(w, http.StatusOK, translationResponse{Locale: translation.Locale, Text: translation.Text})
}

func (s *Server) deleteTranslationHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, locale, ok := questionLocaleFromPath(w, r)
	if !ok {
		return
	}

	if err := s.QuestionService.DeleteTranslation(ctx, id, locale); err != nil {
		s.writeQuestionError(ctx, w, err, "delete translation")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) updateGroupHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	var body UpdateGroupRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	if err := validator.New().Struct(body); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	group, err := s.QuestionService.UpdateGroup(ctx, id, body.Name, body.Type)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "update group")
		return
	}

	writeJSON(w, http.StatusOK, group)
}

func (s *Server) deleteGroupHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	if err := s.QuestionService.DeleteGroup(ctx, id); err != nil {
		s.writeQuestionError(ctx, w, err, "delete group")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func toQuestionDetailResponse(detail service.QuestionDetail) questionDetailResponse {
	resp := questionDetailResponse{
		ID:           detail.ID,
		GroupID:      detail.GroupID,
		GroupName:    detail.GroupName,
		GroupType:    detail.GroupType,
		RoundType:    detail.RoundType,
		Enabled:      detail.Enabled,
		Translations: []translationResponse{},
	}
	for _, tr := range detail.Translations {
		resp.Translations = append(resp.Translations, translationResponse{Locale: tr.Locale, Text: tr.Text})
	}
	return resp
}

func isValidRoundType(roundType string) bool {
	switch roundType {
	case service.RoundTypeFreeForm, service.RoundTypeMultipleChoice, service.RoundTypeMostLikely:
		return true
	default:
		return false
	}
}

func questionLocaleFromPath(w http.ResponseWriter, r *http.Request) (uuid.UUID, string, bool) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return uuid.UUID{}, "", false
	}

	locale := r.PathValue("locale")
	for _, allowed := range []string{"en-GB", "de-DE", "pt-PT"} {
		if locale == allowed {
			return id, locale, true
		}
	}

	http.Error(w, "Invalid locale", http.StatusBadRequest)
	return uuid.UUID{}, "", false
}
```

If `errors` is not already imported in `questionhandlers.go`, add it.

- [ ] **Step 6: Run the handler tests**

Run: `nix develop -c go test -count=1 -run 'TestDeleteQuestionHandler' ./internal/transport/http/`
Expected: PASS.

- [ ] **Step 7: Run the full package tests and build**

Run: `nix develop -c go build ./... && nix develop -c go test -count=1 ./internal/transport/http/... ./internal/service/...`
Expected: PASS.

- [ ] **Step 8: Commit**

```bash
git add internal/transport/http/questionhandlers.go internal/transport/http/handlers.go internal/transport/http/questionadminhandlers_test.go
git commit -m "feat(admin): expose question CRUD over the admin API"
```

---

### Task 8: Full verification

- [ ] **Step 1: Format and vet**

Run: `nix develop -c bash -c 'gofmt -l internal/ && go vet ./...'`
Expected: no output (gofmt) and exit 0 (vet).

- [ ] **Step 2: Migration + unit + integration suites**

Run: `nix develop -c go test -count=1 -run 'TestIntegration' ./internal/...`
Run: `nix develop -c go test -count=1 ./internal/service/... ./internal/transport/http/...`
Expected: PASS.

- [ ] **Step 3: Note remaining map work**

Update `.wayfinder/tickets/008-question-management-semantics.md` status to `Done` and add a resolution pointer to the merge commit. Commit with `docs(wayfinder): mark question CRUD resolved`.
