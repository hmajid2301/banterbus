package http

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gitlab.com/hmajid2301/banterbus/internal/identity"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/transport/http/middleware"
	"gitlab.com/hmajid2301/banterbus/internal/views"
	"gitlab.com/hmajid2301/banterbus/internal/views/pages"
)

const (
	adminDefaultLocale = "en-GB"
	adminPageSize      = 20
	adminPageNumber    = 1
)

func (s *Server) adminPageHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	languages, err := views.ListLanguages()
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to list supported languages", slog.Any("error", err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	groups, err := s.QuestionService.GetGroups(ctx)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get groups")
		return
	}

	page := adminPageParam(r)
	questions, hasNext, ok := s.adminQuestionsPage(w, r, page, adminFilters(r))
	if !ok {
		return
	}

	canWriteQuestions, canWriteGroups, canReadGroups := s.adminPermissions(ctx)

	data := pages.AdminData{
		Languages:         languages,
		Environment:       s.Config.Environment,
		User:              adminUserName(ctx),
		Groups:            groups,
		Questions:         questions,
		GameName:          service.DefaultGameName,
		RoundType:         r.FormValue("filter_round_type"),
		Enabled:           r.FormValue("enabled"),
		GroupName:         r.FormValue("filter_group_name"),
		SearchText:        r.FormValue("filter_text"),
		Page:              page,
		HasNext:           hasNext,
		CanWriteQuestions: canWriteQuestions,
		CanWriteGroups:    canWriteGroups,
		CanEditQuestions:  canWriteQuestions && canReadGroups,
	}

	templ.Handler(pages.Admin(data)).ServeHTTP(w, r)
}

func (s *Server) adminGroupsPageHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	languages, err := views.ListLanguages()
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to list supported languages", slog.Any("error", err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	groups, err := s.QuestionService.GetGroups(ctx)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get groups")
		return
	}

	_, canWriteGroups, _ := s.adminPermissions(ctx)

	data := pages.AdminGroupsData{
		Languages:      languages,
		Environment:    s.Config.Environment,
		User:           adminUserName(ctx),
		Groups:         groups,
		CanWriteGroups: canWriteGroups,
	}

	templ.Handler(pages.AdminGroups(data)).ServeHTTP(w, r)
}

func (s *Server) adminQuestionsPage(
	w http.ResponseWriter,
	r *http.Request,
	page int32,
	filters service.GetQuestionFilters,
) ([]service.Question, bool, bool) {
	questions, err := s.QuestionService.GetQuestions(r.Context(), filters, adminPageSize+1, page)
	if err != nil {
		s.writeQuestionError(r.Context(), w, err, "get questions")
		return nil, false, false
	}
	questions, hasNext := trimQuestionsPage(questions)
	return questions, hasNext, true
}

func (s *Server) adminQuestionsTableHandler(w http.ResponseWriter, r *http.Request) {
	page := adminPageParam(r)
	questions, hasNext, ok := s.adminQuestionsPage(w, r, page, adminFilters(r))
	if !ok {
		return
	}
	canWriteQuestions, _, canReadGroups := s.adminPermissions(r.Context())
	canEdit := canWriteQuestions && canReadGroups
	renderTempl(w, r, pages.QuestionsTable(questions, canWriteQuestions, canEdit, page, hasNext))
}

func (s *Server) adminNewQuestionFormHandler(w http.ResponseWriter, r *http.Request) {
	groups, err := s.QuestionService.GetGroups(r.Context())
	if err != nil {
		s.writeQuestionError(r.Context(), w, err, "get groups")
		return
	}

	renderTempl(w, r, pages.QuestionForm(service.QuestionDetail{}, groups, true))
}

func (s *Server) adminEditQuestionFormHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := adminPathID(w, r)
	if !ok {
		return
	}

	question, err := s.QuestionService.GetQuestion(ctx, id)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get question")
		return
	}

	groups, err := s.QuestionService.GetGroups(ctx)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get groups")
		return
	}

	renderTempl(w, r, pages.QuestionForm(question, groups, false))
}

func (s *Server) adminSaveQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	text := r.FormValue("text")
	groupName := r.FormValue("group_name")
	roundType := r.FormValue("round_type")

	if idRaw := r.FormValue("id"); idRaw == "" {
		if _, err := s.QuestionService.Add(ctx, text, groupName, roundType); err != nil {
			s.writeQuestionError(ctx, w, err, "add question")
			return
		}
	} else {
		id, err := uuid.FromString(idRaw)
		if err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		if _, err := s.QuestionService.UpdateQuestion(ctx, id, groupName, roundType); err != nil {
			s.writeQuestionError(ctx, w, err, "update question")
			return
		}
		if text != "" {
			if _, err := s.QuestionService.UpdateTranslation(ctx, id, adminDefaultLocale, text); err != nil {
				s.writeQuestionError(ctx, w, err, "update translation")
				return
			}
		}
	}

	s.adminQuestionsTableHandler(w, r)
}

func (s *Server) adminDeleteQuestionHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := adminPathID(w, r)
	if !ok {
		return
	}

	if _, err := s.QuestionService.DeleteQuestion(r.Context(), id); err != nil {
		s.writeQuestionError(r.Context(), w, err, "delete question")
		return
	}

	page := adminPageParam(r)
	questions, hasNext, ok := s.adminQuestionsPage(w, r, page, adminFilters(r))
	if !ok {
		return
	}
	if len(questions) == 0 && page > 1 {
		page--
		questions, hasNext, ok = s.adminQuestionsPage(w, r, page, adminFilters(r))
		if !ok {
			return
		}
	}

	canWriteQuestions, _, canReadGroups := s.adminPermissions(r.Context())
	canEdit := canWriteQuestions && canReadGroups
	renderTempl(w, r, pages.QuestionsTable(questions, canWriteQuestions, canEdit, page, hasNext))
}

func (s *Server) adminToggleQuestionHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := adminPathID(w, r)
	if !ok {
		return
	}

	question, err := s.QuestionService.GetQuestion(ctx, id)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get question")
		return
	}

	if question.Enabled {
		err = s.QuestionService.DisableQuestion(ctx, id)
	} else {
		err = s.QuestionService.EnableQuestion(ctx, id)
	}
	if err != nil {
		s.writeQuestionError(ctx, w, err, "toggle question")
		return
	}

	s.adminQuestionsTableHandler(w, r)
}

func (s *Server) adminSaveTranslationHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := adminPathID(w, r)
	if !ok {
		return
	}

	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	locale := r.FormValue("locale")
	if !validLocale(locale) {
		http.Error(w, "Invalid locale", http.StatusBadRequest)
		return
	}

	if _, err := s.QuestionService.UpdateTranslation(ctx, id, locale, r.FormValue("text")); err != nil {
		s.writeQuestionError(ctx, w, err, "update translation")
		return
	}

	question, err := s.QuestionService.GetQuestion(ctx, id)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get question")
		return
	}

	groups, err := s.QuestionService.GetGroups(ctx)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get groups")
		return
	}

	renderTempl(w, r, pages.QuestionForm(question, groups, false))
}

func (s *Server) adminSaveGroupHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}

	name := r.FormValue("name")
	groupType := r.FormValue("type")

	if idRaw := r.FormValue("id"); idRaw == "" {
		if _, err := s.QuestionService.AddGroup(ctx, name, groupType); err != nil {
			s.writeQuestionError(ctx, w, err, "add group")
			return
		}
	} else {
		id, err := uuid.FromString(idRaw)
		if err != nil {
			http.Error(w, "Bad Request", http.StatusBadRequest)
			return
		}
		if _, err := s.QuestionService.UpdateGroup(ctx, id, name, groupType); err != nil {
			s.writeQuestionError(ctx, w, err, "update group")
			return
		}
	}

	s.renderGroupsPanel(w, r)
}

func (s *Server) adminDeleteGroupHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := adminPathID(w, r)
	if !ok {
		return
	}

	if err := s.QuestionService.DeleteGroup(r.Context(), id); err != nil {
		s.writeQuestionError(r.Context(), w, err, "delete group")
		return
	}

	s.renderGroupsPanel(w, r)
}

func (s *Server) renderGroupsPanel(w http.ResponseWriter, r *http.Request) {
	groups, err := s.QuestionService.GetGroups(r.Context())
	if err != nil {
		s.writeQuestionError(r.Context(), w, err, "get groups")
		return
	}

	_, canWriteGroups, _ := s.adminPermissions(r.Context())
	renderTempl(w, r, pages.GroupsPanel(groups, canWriteGroups))
}

// adminPermissions reports the question and group permissions granted to the
// current request, applying write-implies-read for the read checks.
func (s *Server) adminPermissions(ctx context.Context) (canWriteQuestions, canWriteGroups, canReadGroups bool) {
	permissions := middleware.PermissionsFromContext(ctx)
	canWriteQuestions = permissions[middleware.PermissionQuestionsWrite]
	canWriteGroups = permissions[middleware.PermissionGroupsWrite]
	canReadGroups = permissions[middleware.PermissionGroupsRead] || canWriteGroups
	return
}

func validLocale(locale string) bool {
	for _, allowed := range service.SupportedLocales() {
		if locale == allowed {
			return true
		}
	}
	return false
}

func adminPageParam(r *http.Request) int32 {
	page, err := strconv.ParseInt(r.FormValue("page"), 10, 32)
	if err != nil || page < adminPageNumber {
		return adminPageNumber
	}
	return int32(page)
}

func trimQuestionsPage(questions []service.Question) ([]service.Question, bool) {
	if len(questions) <= adminPageSize {
		return questions, false
	}
	return questions[:adminPageSize], true
}

func adminFilters(r *http.Request) service.GetQuestionFilters {
	filters := service.GetQuestionFilters{
		RoundType: r.FormValue("filter_round_type"),
		GroupName: r.FormValue("filter_group_name"),
		Text:      r.FormValue("filter_text"),
		Game:      service.DefaultGameName,
	}

	switch r.FormValue("enabled") {
	case "all":
	case "false":
		value := false
		filters.Enabled = &value
	default:
		value := true
		filters.Enabled = &value
	}

	return filters
}

func adminPathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return uuid.UUID{}, false
	}
	return id, true
}

func adminUserName(ctx context.Context) string {
	user, ok := identity.GetFromContext(ctx)
	if !ok {
		return ""
	}
	if user.Name != "" {
		return user.Name
	}
	if user.Email != "" {
		return user.Email
	}
	return user.Subject
}

func renderTempl(w http.ResponseWriter, r *http.Request, component templ.Component) {
	templ.Handler(component).ServeHTTP(w, r)
}
