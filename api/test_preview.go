package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type testPreviewSource interface {
	previewSnapshot(context.Context, string, snapshotRevisions) (*testSnapshot, error)
}

// start принимает редакции, state — только preview_id. Остальные действия
// требуют state_version. При нескольких попытках ответ принимает только
// attempt, а move и finish требуют null. Цель move — position внутри
// раздела с 1 или next_section: true.
type previewRequest struct {
	action      string
	revisions   snapshotRevisions
	id          string
	version     int64
	itemID      string
	answer      json.RawMessage
	position    int
	nextSection bool
}

type previewResponse struct {
	issuedAt         time.Time             // Реальное время выдачи для Server-Timing, без сдвига advance_wait.
	PreviewID        string                `json:"preview_id"`
	StateVersion     int64                 `json:"state_version"`
	ServerTime       time.Time             `json:"server_time"`
	TestDeadline     *time.Time            `json:"test_deadline,omitempty"`
	SectionDeadline  *time.Time            `json:"section_deadline,omitempty"`
	QuestionDeadline *time.Time            `json:"question_deadline,omitempty"`
	Assignment       *playerAssignment     `json:"assignment,omitempty"`
	State            *playerState          `json:"state,omitempty"`
	Result           *playerResult         `json:"result,omitempty"`
	CreditedResult   *playerCreditedResult `json:"credited_result,omitempty"`
}

func readPreviewRequest(r *http.Request) (previewRequest, *testError) {
	var raw json.RawMessage
	var in previewRequest
	if decode(r, &raw) != nil {
		return in, invalidTestField("body", "Ожидается один объект JSON")
	}
	root := readTestRoot(raw)
	root.readRequired("action", &in.action)
	if root.problem != nil {
		return in, finishTestObject(root)
	}
	switch in.action {
	case "start":
		var problem *testError
		in.revisions, problem = readSnapshotRevisions(root)
		return in, problem
	case "state", "attempt", "move", "finish", "next_attempt", "advance_wait", "finalize", "close":
		root.readRequired("preview_id", &in.id)
	default:
		return in, invalidTestField("action", "Неизвестное действие предпросмотра")
	}
	if in.action != "state" {
		root.readRequired("state_version", &in.version)
	}
	switch in.action {
	case "attempt":
		root.readRequired("item_id", &in.itemID)
		root.readRequired("answer", &in.answer)
	case "move", "finish":
		root.readRequired("item_id", &in.itemID)
		// В отличие от остальных обязательных полей здесь допустим явный null.
		in.answer = root.fields["answer"]
		delete(root.fields, "answer")
		if root.problem == nil && in.answer == nil {
			return in, invalidTestField("answer", "Укажите ответ или null для пропуска")
		}
	}
	if in.action == "move" {
		root.read("next_section", &in.nextSection)
		if !in.nextSection {
			root.readRequired("position", &in.position)
		}
	}
	if problem := finishTestObject(root); problem != nil {
		return in, problem
	}
	if in.id == "" {
		return in, invalidTestField("preview_id", "Укажите идентификатор предпросмотра")
	}
	if in.action != "state" && in.version < 1 {
		return in, invalidTestField("state_version", "Укажите положительный номер состояния")
	}
	return in, nil
}

var (
	errPreviewExpired = &testError{
		Code: "test_preview_expired", Field: "preview_id",
		Message: "Предпросмотр недоступен или срок его действия истёк. Запустите предпросмотр заново",
	}
	errPreviewLimit = &testError{
		Code: "test_preview_limit", Field: "action",
		Message: "Достигнут предел числа предпросмотров. Закройте другие прохождения или повторите попытку позже",
	}
	errPreviewConflict = &testConflict{testError: testError{
		Code: "test_preview_state_conflict", Field: "state_version",
		Message: "Состояние предпросмотра изменилось. Запросите актуальное состояние",
	}}
)

// В пути ошибки сохранённого документа могут быть индекс эталона,
// оператор или произвольный ключ JSONB. Для перехода к вопросу в
// конструкторе достаточно ссылки на размещение и UUID вопроса.
func previewStartError(err error) error {
	var problem *testError
	if errors.As(err, &problem) && problem.QuestionID != "" {
		if path, _, ok := strings.Cut(problem.Field, ".question.data"); ok {
			return invalidTestField(path+".question_id", "Проверьте данные вопроса в банке вопросов").forQuestion(problem.QuestionID)
		}
	}
	return err
}

func registerTestPreview(mux *http.ServeMux, a *authService, store testPreviewSource, sessions *previewSessions) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := testPathID(w, r)
		if id == "" {
			return
		}
		in, problem := readPreviewRequest(r)
		if problem != nil {
			writeTestError(w, problem)
			return
		}
		ctx := r.Context()
		owner := previewOwner{id, ctx.Value(userKey{}).(user).ID, ctx.Value(sessionHashKey{}).([32]byte)}
		var out *previewResponse
		var err error
		var started time.Time
		if in.action == "start" || in.action == "next_attempt" {
			started = sessions.now()
		}
		if in.action == "start" {
			out, err = sessions.start(ctx, store, owner, in.revisions)
			if err != nil {
				err = previewStartError(err)
			}
		} else {
			out, err = sessions.apply(owner, in)
		}
		switch err {
		case errPreviewExpired:
			reply(w, http.StatusGone, errPreviewExpired)
		case errPreviewLimit:
			reply(w, http.StatusTooManyRequests, errPreviewLimit)
		case nil:
			if out == nil {
				reply(w, http.StatusNoContent, nil)
				return
			}
			if !started.IsZero() {
				preparation := out.issuedAt.Sub(started).Milliseconds()
				w.Header().Set("Server-Timing", "preview;dur="+strconv.FormatInt(preparation, 10))
			}
			reply(w, http.StatusOK, out)
		default:
			writeTestError(w, err)
		}
	})
	mux.Handle("POST "+testsPath+"/{id}/preview", a.RequireAuth(RequireRole("admin", handler)))
}
