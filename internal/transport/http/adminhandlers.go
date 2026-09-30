package http

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gitlab.com/hmajid2301/banterbus/internal/identity"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/views"
	"gitlab.com/hmajid2301/banterbus/internal/views/pages"
)

const (
	adminDefaultLocale = "en-GB"
	adminPageSize      = 100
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

	enabled := true
	questions, err := s.QuestionService.GetQuestions(
		ctx,
		service.GetQuestionFilters{Enabled: &enabled},
		adminPageSize,
		adminPageNumber,
	)
	if err != nil {
		s.writeQuestionError(ctx, w, err, "get questions")
		return
	}

	data := pages.AdminData{
		Languages:   languages,
		Environment: s.Config.Environment,
		User:        adminUserName(ctx),
		Groups:      groups,
		Questions:   questions,
		Enabled:     "true",
	}

	templ.Handler(pages.Admin(data)).ServeHTTP(w, r)
}

func (s *Server) adminQuestionsTableHandler(w http.ResponseWriter, r *http.Request) {
	questions, err := s.QuestionService.GetQuestions(r.Context(), adminFilters(r), adminPageSize, adminPageNumber)
	if err != nil {
		s.writeQuestionError(r.Context(), w, err, "get questions")
		return
	}

	renderTempl(w, r, pages.QuestionsTable(questions))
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

	s.adminQuestionsTableHandler(w, r)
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

	renderTempl(w, r, pages.GroupsPanel(groups))
}

var adminLocales = []string{"en-GB", "de-DE", "pt-PT"}

func validLocale(locale string) bool {
	for _, allowed := range adminLocales {
		if locale == allowed {
			return true
		}
	}
	return false
}

func adminFilters(r *http.Request) service.GetQuestionFilters {
	filters := service.GetQuestionFilters{RoundType: r.URL.Query().Get("round_type")}

	switch r.URL.Query().Get("enabled") {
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
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := component.Render(r.Context(), w); err != nil {
		http.Error(w, "failed to render", http.StatusInternalServerError)
	}
}
