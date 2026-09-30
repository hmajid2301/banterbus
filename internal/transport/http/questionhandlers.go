package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gitlab.com/hmajid2301/banterbus/internal/service"
)

type QuestionServicer interface {
	Add(ctx context.Context, text string, group string, roundType string) (service.Question, error)
	AddTranslation(
		ctx context.Context,
		questionID uuid.UUID,
		text string,
		locale string,
	) (service.QuestionTranslation, error)
	GetQuestions(
		ctx context.Context,
		filters service.GetQuestionFilters,
		limit int32,
		pageNum int32,
	) ([]service.Question, error)
	DisableQuestion(ctx context.Context, id uuid.UUID) error
	EnableQuestion(ctx context.Context, id uuid.UUID) error
	GetQuestion(ctx context.Context, id uuid.UUID) (service.QuestionDetail, error)
	UpdateQuestion(
		ctx context.Context,
		id uuid.UUID,
		groupName string,
		roundType string,
	) (service.QuestionDetail, error)
	UpdateTranslation(
		ctx context.Context,
		questionID uuid.UUID,
		locale string,
		text string,
	) (service.QuestionTranslation, error)
	DeleteTranslation(ctx context.Context, questionID uuid.UUID, locale string) error
	DeleteQuestion(ctx context.Context, id uuid.UUID) (service.DeleteQuestionResult, error)
	UpdateGroup(ctx context.Context, id uuid.UUID, name string, groupType string) (service.Group, error)
	DeleteGroup(ctx context.Context, id uuid.UUID) error
	AddGroup(ctx context.Context, name string, groupType ...string) (service.Group, error)
	GetGroups(ctx context.Context) ([]service.Group, error)
}

type NewQuestion struct {
	Text      string `json:"text"       validate:"required"`
	GroupName string `json:"group_name" validate:"required"`
	RoundType string `json:"round_type" validate:"required"`
}

func (s *Server) addQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to ready request body", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer r.Body.Close()

	var newQuestion NewQuestion
	if err := json.Unmarshal(body, &newQuestion); err != nil {
		s.Logger.ErrorContext(ctx, "failed to unmarshal json", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	validate := validator.New()
	err = validate.Struct(newQuestion)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to validate json", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	_, err = s.QuestionService.Add(ctx, newQuestion.Text, newQuestion.GroupName, newQuestion.RoundType)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "add question")
		return
	}

	w.WriteHeader(http.StatusCreated)
}

type NewQuestionTranslation struct {
	Text string `json:"text" validate:"required"`
}

type Question struct {
	Questions []service.Question `json:"questions"`
}

func (s *Server) getQuestionsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	roundType := r.URL.Query().Get("round_type")
	groupName := r.URL.Query().Get("group_name")

	if roundType != "" {
		validRoundTypes := []string{
			service.RoundTypeFreeForm,
			service.RoundTypeMultipleChoice,
			service.RoundTypeMostLikely,
		}
		isValidRoundType := false
		for _, validType := range validRoundTypes {
			if roundType == validType {
				isValidRoundType = true
				break
			}
		}
		if !isValidRoundType {
			http.Error(
				w,
				"Invalid round_type. Valid values: free_form, multiple_choice, most_likely",
				http.StatusBadRequest,
			)
			return
		}
	}

	if groupName != "" && len(strings.TrimSpace(groupName)) == 0 {
		http.Error(w, "Invalid group_name: cannot be empty or whitespace", http.StatusBadRequest)
		return
	}
	limitQuery := r.URL.Query().Get("limit")
	pageNumQuery := r.URL.Query().Get("page_num")

	if limitQuery == "" {
		limitQuery = "100"
	}

	if pageNumQuery == "" {
		pageNumQuery = "1"
	}

	limit, err := strconv.Atoi(limitQuery)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to parse limit", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	if limit < 0 || limit > math.MaxInt32 {
		s.Logger.ErrorContext(ctx, "limit out of range must be greater than 0", slog.Any("limit", limit))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	pageNum, err := strconv.Atoi(pageNumQuery)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to parse pageNum", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	if pageNum < 1 || pageNum > math.MaxInt32 {
		s.Logger.ErrorContext(ctx, "pageNum out of range must be greater than 0", slog.Any("page_num", pageNum))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	var enabled *bool
	switch r.URL.Query().Get("enabled") {
	case "", "true":
		value := true
		enabled = &value
	case "false":
		value := false
		enabled = &value
	case "all":
		enabled = nil
	default:
		http.Error(w, "Invalid enabled. Valid values: true, false, all", http.StatusBadRequest)
		return
	}

	filters := service.GetQuestionFilters{
		Locale:    "",
		RoundType: roundType,
		GroupName: groupName,
		Enabled:   enabled,
	}

	//nolint:gosec // disable G109
	questions, err := s.QuestionService.GetQuestions(ctx, filters, int32(limit), int32(pageNum))
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to get questions", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	respBody := Question{
		Questions: questions,
	}

	resp, err := json.Marshal(respBody)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to encode questions", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_, err = w.Write(resp)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to write JSON", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
}

func (s *Server) disableQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id := r.PathValue("id")

	questionID, err := uuid.FromString(id)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to parse question UUID", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	err = s.QuestionService.DisableQuestion(ctx, questionID)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "disable question")
		return
	}

	w.WriteHeader(http.StatusOK)
}

func (s *Server) enableQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id := r.PathValue("id")

	questionID, err := uuid.FromString(id)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to parse question UUID", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	err = s.QuestionService.EnableQuestion(ctx, questionID)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "enable question")
		return
	}

	w.WriteHeader(http.StatusOK)
}

type NewGroup struct {
	Name string `json:"group_name"           validate:"required"`
	Type string `json:"group_type,omitempty"` // Optional, defaults to "questions"
}

func (s *Server) addGroupHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to ready request body", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer r.Body.Close()

	var newGroup NewGroup
	if err := json.Unmarshal(body, &newGroup); err != nil {
		s.Logger.ErrorContext(ctx, "failed to unmarshal json", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	validate := validator.New()
	err = validate.Struct(newGroup)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to validate json", slog.Any("error", err))
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	_, err = s.QuestionService.AddGroup(ctx, newGroup.Name, newGroup.Type)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "add group")
		return
	}

	w.WriteHeader(http.StatusCreated)
}

type Group struct {
	Groups []service.Group `json:"groups"`
}

func (s *Server) getGroupsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	groups, err := s.QuestionService.GetGroups(ctx)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to get groups", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	respBody := Group{
		Groups: groups,
	}

	resp, err := json.Marshal(respBody)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to encode groups", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	_, err = w.Write(resp)
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to write JSON", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
}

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

// PatchQuestionRequest updates only the supplied fields.
type PatchQuestionRequest struct {
	GroupName *string `json:"group_name"`
	RoundType *string `json:"round_type"`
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
	case errors.Is(err, service.ErrDefaultLocale),
		errors.Is(err, service.ErrQuestionTextInvalid),
		errors.Is(err, service.ErrGroupNameInvalid),
		errors.Is(err, service.ErrGroupTypeInvalid),
		errors.Is(err, service.ErrRoundTypeInvalid):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, service.ErrGroupInUse), errors.Is(err, service.ErrGroupExists):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		s.Logger.ErrorContext(ctx, "failed to "+op, slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
	}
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

func (s *Server) patchQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	var body PatchQuestionRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	if body.GroupName == nil && body.RoundType == nil {
		http.Error(w, "at least one of group_name or round_type is required", http.StatusBadRequest)
		return
	}

	current, err := s.QuestionService.GetQuestion(ctx, id)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get question")
		return
	}

	groupName := current.GroupName
	if body.GroupName != nil {
		groupName = *body.GroupName
	}

	roundType := current.RoundType
	if body.RoundType != nil {
		if !isValidRoundType(*body.RoundType) {
			http.Error(w, "Invalid round_type", http.StatusBadRequest)
			return
		}
		roundType = *body.RoundType
	}

	detail, err := s.QuestionService.UpdateQuestion(ctx, id, groupName, roundType)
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

type groupResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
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

	writeJSON(w, http.StatusOK, groupResponse{ID: group.ID, Name: group.Name, Type: group.Type})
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
	for _, translation := range detail.Translations {
		resp.Translations = append(resp.Translations, translationResponse{
			Locale: translation.Locale,
			Text:   translation.Text,
		})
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
