package service

import (
	"context"

	"github.com/gofrs/uuid/v5"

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
		group := Group{Name: g.GroupName, ID: g.ID.String()}
		groups = append(groups, group)
	}

	return groups, nil
}

type GetQuestionFilters struct {
	Locale    string
	RoundType string
	GroupName string
	Enabled   string
}

// PaginatedQuestionsResult represents paginated question results
type PaginatedQuestionsResult struct {
	Questions   []Question `json:"questions"`
	TotalCount  int32      `json:"total_count"`
	CurrentPage int32      `json:"current_page"`
	PageSize    int32      `json:"page_size"`
	TotalPages  int32      `json:"total_pages"`
	HasNext     bool       `json:"has_next"`
	HasPrev     bool       `json:"has_prev"`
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

	qq, err := q.store.GetQuestions(ctx, db.GetQuestionsParams{
		Column1: filters.Locale,
		Column2: filters.RoundType,
		Column3: filters.GroupName,
		Column4: true,
		Limit:   limit,
		Offset:  offset,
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

// GetQuestionsWithPagination retrieves questions with complete pagination information
func (q QuestionService) GetQuestionsWithPagination(
	ctx context.Context,
	filters GetQuestionFilters,
	limit int32,
	pageNum int32,
) (PaginatedQuestionsResult, error) {

	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	if pageNum <= 0 {
		pageNum = 1
	}

	totalCount := int32(0)

	questions, err := q.GetQuestions(ctx, filters, limit, pageNum)
	if err != nil {
		return PaginatedQuestionsResult{}, err
	}

	totalPages := (totalCount + limit - 1) / limit // Ceiling division
	if totalPages == 0 {
		totalPages = 1
	}

	return PaginatedQuestionsResult{
		Questions:   questions,
		TotalCount:  totalCount,
		CurrentPage: pageNum,
		PageSize:    limit,
		TotalPages:  totalPages,
		HasNext:     pageNum < totalPages,
		HasPrev:     pageNum > 1,
	}, nil
}

func (q QuestionService) AddGroup(ctx context.Context, name string, groupType ...string) (Group, error) {
	u, err := q.randomizer.GetID()
	if err != nil {
		return Group{}, err
	}

	gType := "questions"
	if len(groupType) > 0 {
		gType = groupType[0]
	}

	_, err = q.store.AddGroup(ctx, db.AddGroupParams{
		ID:        u,
		GroupName: name,
		GroupType: gType,
	})
	if err != nil {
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
	return err
}

func (q QuestionService) EnableQuestion(ctx context.Context, id uuid.UUID) error {
	_, err := q.store.EnableQuestion(ctx, id)
	return err
}
