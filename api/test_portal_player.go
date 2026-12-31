package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// До маршрутизации проверяем исходные сегменты пути. Кодированные разделители
// и похожие адреса не получают увеличенный лимит тела запроса.
func isPortalPlayerCommand(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	path, ok := strings.CutPrefix(r.URL.EscapedPath(), portalPlayerPath+"/")
	id, action, found := strings.Cut(path, "/")
	return ok && found && questionUUID.MatchString(id) && action == "play"
}

func registerPortalPlayer(mux *http.ServeMux, portal *authService, store pgAttemptStore) {
	mux.Handle("POST "+portalPlayerPath+"/{id}/play", portal.RequireAuth(http.HandlerFunc(store.play)))
}

func (s pgAttemptStore) play(w http.ResponseWriter, r *http.Request) {
	if !isPortalPlayerCommand(r) {
		writeAssignmentError(w, invalidAssignmentField("id", "Укажите полный UUID назначения в пути команды"))
		return
	}
	var raw json.RawMessage
	if decode(r, &raw) != nil {
		reply(w, http.StatusBadRequest, invalidTestField("body", "Ожидается один объект JSON"))
		return
	}
	cmd, problem := parsePortalPlayerCommand(strings.ToLower(r.PathValue("id")), raw)
	if problem != nil {
		reply(w, http.StatusBadRequest, problem)
		return
	}
	ctx := r.Context()
	actor := ctx.Value(userKey{}).(user)
	s.portal = true
	receipt, err := s.transact(ctx, actor.ID, cmd)
	if err != nil {
		writePortalPlayerError(w, err)
		return
	}
	reply(w, http.StatusOK, portalPlayerResponse(cmd, receipt))
}

// Не передаём клиенту ошибки PostgreSQL, пути внутри снимка и документы
// конструктора. Ошибки ввода относятся только к полям публичной команды.
func writePortalPlayerError(w http.ResponseWriter, err error) {
	var problem *testError
	switch {
	case errors.Is(err, errPortalSession):
		fail(w, http.StatusUnauthorized)
	case errors.Is(err, errAssignmentNotFound):
		writeAssignmentError(w, errAssignmentMissing)
	case errors.Is(err, errAssignmentRevision):
		reply(w, http.StatusConflict, errAssignmentRevision.testError)
	case errors.Is(err, errAssignmentRequest):
		reply(w, http.StatusConflict, errAssignmentRequest.testError)
	case errors.Is(err, errAttemptClosed):
		reply(w, http.StatusConflict, errAttemptClosed)
	case errors.Is(err, errNextAttemptUnavailable):
		reply(w, http.StatusConflict, errNextAttemptUnavailable)
	case errors.As(err, &problem):
		field := problem.Field
		if problem.Code == "test_validation_failed" && problem.QuestionID == "" &&
			(field == "action" || field == "item_id" || field == "position" || field == "answer" ||
				strings.HasPrefix(field, "answer.") || field == "available_from" || field == "due_at") {
			reply(w, http.StatusBadRequest, problem)
			return
		}
		reply(w, http.StatusInternalServerError, errAttemptData)
	case errors.Is(err, context.DeadlineExceeded):
		fail(w, http.StatusServiceUnavailable)
	default:
		fail(w, http.StatusInternalServerError)
	}
}
