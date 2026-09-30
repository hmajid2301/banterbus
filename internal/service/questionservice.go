package service

import (
	"context"
	"errors"
	"strings"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

const (
	DefaultGameName = "fibbing_it"
)

type QuestionStore interface {
	CreateQuestionWithTranslation(ctx context.Context, arg db.CreateQuestionArgs) (uuid.UUID, error)
	AddQuestionTranslation(ctx context.Context, arg db.AddQuestionTranslationParams) (db.QuestionsI18n, error)
	GetGroups(ctx context.Context) ([]db.QuestionsGroup, error)
	GetQuestions(ctx context.Context, arg db.GetQuestionsParams) ([]db.GetQuestionsRow, error)
	AddGroup(ctx context.Context, arg db.AddGroupParams) (db.QuestionsGroup, error)
	DisableQuestion(ctx context.Context, id uuid.UUID) (db.Question, error)
	EnableQuestion(ctx context.Context, id uuid.UUID) (db.Question, error)
	GetQuestionByID(ctx context.Context, id uuid.UUID) (db.GetQuestionByIDRow, error)
	GetQuestionTranslations(ctx context.Context, questionID uuid.UUID) ([]db.QuestionsI18n, error)
	UpdateQuestion(ctx context.Context, arg db.UpdateQuestionParams) (db.Question, error)
	DeleteQuestionCascade(ctx context.Context, questionID uuid.UUID) (int64, error)
	CountRoundsByQuestion(ctx context.Context, questionID uuid.UUID) (int64, error)
	UpsertQuestionTranslation(
		ctx context.Context,
		arg db.UpsertQuestionTranslationParams,
	) (db.QuestionsI18n, error)
	DeleteQuestionTranslation(ctx context.Context, arg db.DeleteQuestionTranslationParams) (int64, error)
	GetGroupByName(ctx context.Context, groupName string) (db.QuestionsGroup, error)
	GetGroupByID(ctx context.Context, id uuid.UUID) (db.QuestionsGroup, error)
	UpdateGroup(ctx context.Context, arg db.UpdateGroupParams) (db.QuestionsGroup, error)
	DeleteGroup(ctx context.Context, id uuid.UUID) (int64, error)
	CountQuestionsByGroup(ctx context.Context, groupID uuid.UUID) (int64, error)
}

type QuestionService struct {
	store         QuestionStore
	randomizer    Randomizer
	defaultLocale string
}

func NewQuestionService(store QuestionStore, randomizer Randomizer, defaultLocale string) *QuestionService {
	return &QuestionService{store: store, randomizer: randomizer, defaultLocale: defaultLocale}
}

func (q QuestionService) Add(
	ctx context.Context,
	text string,
	group string,
	roundType string,
) (Question, error) {
	text = strings.TrimSpace(text)
	group = strings.TrimSpace(group)

	if err := validateQuestionText(text); err != nil {
		return Question{}, err
	}
	if err := validateGroupName(group); err != nil {
		return Question{}, err
	}
	if err := validateRoundType(roundType); err != nil {
		return Question{}, err
	}

	u, err := q.store.CreateQuestionWithTranslation(ctx, db.CreateQuestionArgs{
		GameName:  DefaultGameName,
		GroupName: group,
		RoundType: roundType,
		Text:      text,
		Locale:    q.defaultLocale,
	})

	return Question{
		ID:        u.String(),
		Text:      text,
		GroupName: group,
		Locale:    q.defaultLocale,
		RoundType: roundType,
		Enabled:   true,
	}, err
}

func (q QuestionService) AddTranslation(
	ctx context.Context,
	questionID uuid.UUID,
	text string,
	locale string,
) (QuestionTranslation, error) {
	text = strings.TrimSpace(text)
	if err := validateQuestionText(text); err != nil {
		return QuestionTranslation{}, err
	}

	u, err := q.randomizer.GetID()
	if err != nil {
		return QuestionTranslation{}, err
	}
	_, err = q.store.AddQuestionTranslation(ctx, db.AddQuestionTranslationParams{
		ID:         u,
		Question:   text,
		Locale:     locale,
		QuestionID: questionID,
	})

	return QuestionTranslation{
		Text:   text,
		Locale: locale,
	}, err
}

func (q QuestionService) GetGroups(ctx context.Context) ([]Group, error) {
	groupsDB, err := q.store.GetGroups(ctx)
	if err != nil {
		return nil, err
	}

	groups := []Group{}
	for _, g := range groupsDB {
		group := Group{Name: g.GroupName, ID: g.ID.String(), Type: g.GroupType}
		groups = append(groups, group)
	}

	return groups, nil
}

type GetQuestionFilters struct {
	Locale    string
	RoundType string
	GroupName string
	// Enabled filters by enabled state. nil means no filter.
	Enabled *bool
}

// GetQuestions retrieves questions with filters and pagination
func (q QuestionService) GetQuestions(
	ctx context.Context,
	filters GetQuestionFilters,
	limit int32,
	pageNum int32,
) ([]Question, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	if pageNum <= 0 {
		pageNum = 1
	}

	offset := (pageNum - 1) * limit

	enabled := pgtype.Bool{}
	if filters.Enabled != nil {
		enabled = pgtype.Bool{Bool: *filters.Enabled, Valid: true}
	}

	qq, err := q.store.GetQuestions(ctx, db.GetQuestionsParams{
		Column1:     filters.Locale,
		Column2:     filters.RoundType,
		Column3:     filters.GroupName,
		Enabled:     enabled,
		LimitCount:  limit,
		OffsetCount: offset,
	})

	questions := make([]Question, 0, len(qq))
	for _, q := range qq {
		question := Question{
			ID:        q.ID.String(),
			Text:      q.Question,
			GroupName: q.GroupName,
			Locale:    q.Locale,
			RoundType: q.RoundType,
			Enabled:   q.Enabled.Bool,
		}
		questions = append(questions, question)
	}

	return questions, err
}

func (q QuestionService) AddGroup(ctx context.Context, name string, groupType ...string) (Group, error) {
	gType := "questions"
	if len(groupType) > 0 {
		gType = groupType[0]
	}
	name = strings.TrimSpace(name)

	if err := validateGroupName(name); err != nil {
		return Group{}, err
	}
	if !allowedGroupTypes[gType] {
		return Group{}, ErrGroupTypeInvalid
	}

	u, err := q.randomizer.GetID()
	if err != nil {
		return Group{}, err
	}

	_, err = q.store.AddGroup(ctx, db.AddGroupParams{
		ID:        u,
		GroupName: name,
		GroupType: gType,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return Group{}, ErrGroupExists
		}
		return Group{}, err
	}

	return Group{
		ID:   u.String(),
		Name: name,
		Type: gType,
	}, nil
}

func (q QuestionService) DisableQuestion(ctx context.Context, id uuid.UUID) error {
	_, err := q.store.DisableQuestion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrQuestionNotFound
	}
	return err
}

func (q QuestionService) EnableQuestion(ctx context.Context, id uuid.UUID) error {
	_, err := q.store.EnableQuestion(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrQuestionNotFound
	}
	return err
}

const (
	MaxQuestionTextLength = 500
	MaxGroupNameLength    = 100
)

var (
	ErrQuestionNotFound    = errors.New("question not found")
	ErrGroupNotFound       = errors.New("group not found")
	ErrGroupInUse          = errors.New("group has questions")
	ErrGroupExists         = errors.New("group already exists")
	ErrDefaultLocale       = errors.New("cannot delete the default locale")
	ErrTranslationNotFound = errors.New("translation not found")
	ErrQuestionTextInvalid = errors.New("question text must be 1-500 characters")
	ErrGroupNameInvalid    = errors.New("group name must be 1-100 characters")
	ErrGroupTypeInvalid    = errors.New("invalid group type")
	ErrRoundTypeInvalid    = errors.New("invalid round type")
)

var (
	allowedGroupTypes = map[string]bool{"questions": true}
	allowedRoundTypes = map[string]bool{
		RoundTypeFreeForm:       true,
		RoundTypeMultipleChoice: true,
		RoundTypeMostLikely:     true,
	}
)

func validateRoundType(roundType string) error {
	if !allowedRoundTypes[roundType] {
		return ErrRoundTypeInvalid
	}
	return nil
}

func validateQuestionText(text string) error {
	length := len([]rune(strings.TrimSpace(text)))
	if length == 0 || length > MaxQuestionTextLength {
		return ErrQuestionTextInvalid
	}
	return nil
}

func validateGroupName(name string) error {
	length := len([]rune(strings.TrimSpace(name)))
	if length == 0 || length > MaxGroupNameLength {
		return ErrGroupNameInvalid
	}
	return nil
}

// GetQuestion returns a question with its group and all translations.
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
	for _, translation := range translations {
		detail.Translations = append(detail.Translations, QuestionTranslation{
			Text:   translation.Question,
			Locale: translation.Locale,
		})
	}

	return detail, nil
}

// UpdateQuestion changes a question's round type and group.
func (q QuestionService) UpdateQuestion(
	ctx context.Context,
	id uuid.UUID,
	groupName string,
	roundType string,
) (QuestionDetail, error) {
	groupName = strings.TrimSpace(groupName)
	if err := validateGroupName(groupName); err != nil {
		return QuestionDetail{}, err
	}
	if err := validateRoundType(roundType); err != nil {
		return QuestionDetail{}, err
	}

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

// UpdateTranslation inserts or updates the text for a question in a locale.
func (q QuestionService) UpdateTranslation(
	ctx context.Context,
	questionID uuid.UUID,
	locale string,
	text string,
) (QuestionTranslation, error) {
	text = strings.TrimSpace(text)
	if err := validateQuestionText(text); err != nil {
		return QuestionTranslation{}, err
	}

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

// DeleteTranslation removes a non-default locale for a question.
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

// DeleteQuestion hard deletes an unplayed question, or disables one referenced
// by a round so game history survives.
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
		// A round can be created between the count above and this delete. When
		// that happens the FK rejects the delete; fall back to disabling so the
		// caller still gets the intended soft-delete behaviour.
		if isForeignKeyViolation(err) {
			if _, disableErr := q.store.DisableQuestion(ctx, id); disableErr != nil {
				return DeleteQuestionResult{}, disableErr
			}
			return DeleteQuestionResult{Disabled: true}, nil
		}
		return DeleteQuestionResult{}, err
	}

	return DeleteQuestionResult{Deleted: true}, nil
}

// UpdateGroup renames a question group and/or changes its type.
func (q QuestionService) UpdateGroup(
	ctx context.Context,
	id uuid.UUID,
	name string,
	groupType string,
) (Group, error) {
	name = strings.TrimSpace(name)
	if err := validateGroupName(name); err != nil {
		return Group{}, err
	}
	if !allowedGroupTypes[groupType] {
		return Group{}, ErrGroupTypeInvalid
	}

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
		if isUniqueViolation(err) {
			return Group{}, ErrGroupExists
		}
		return Group{}, err
	}

	return Group{ID: id.String(), Name: name, Type: groupType}, nil
}

// DeleteGroup removes a group only when no questions reference it.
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
		// A question can be added between the count above and this delete; the
		// FK then rejects the delete, which still means the group is in use.
		if isForeignKeyViolation(err) {
			return ErrGroupInUse
		}
		return err
	}

	return nil
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
