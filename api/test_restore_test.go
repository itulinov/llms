package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const restorePath = versionsPath + "/1/restore"
const restoreBody = `{"expected_published_version":3}`

func (s *fakeVersionStore) restore(ctx context.Context, id string, version, expected int, key string) (*testPublication, error) {
	s.id, s.number, s.expected, s.key = id, version, expected, key
	actor := ctx.Value(userKey{}).(user)
	return &testPublication{
		ID: answerID3, TestID: id, Version: expected + 1, SourceRevision: 7,
		PublishedAt: time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC), PublishedBy: actor.ID,
		PublishedByLogin: actor.Login, RestoredFromVersionID: ptr(answerID2),
	}, s.err
}

func TestRestoreHTTP(t *testing.T) {
	store := &fakeVersionStore{}
	handler := versionHandler(store, &fakeStore{u: user{ID: snapshotTestID, Login: "editor", Role: "admin"}})
	post := func(path, body string, keys ...string) *httptest.ResponseRecorder {
		r := publishRequest(path, body, keys...)
		r.AddCookie(&http.Cookie{Name: "lms_session", Value: strings.Repeat("A", 43)})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	checkQuestionHTTPError(t, post(testsPath+"/bad/versions/1/restore", restoreBody, answerID1),
		400, "test_validation_failed", "id")
	for _, version := range []string{"0", "-1", "1.5", "2147483648"} {
		checkQuestionHTTPError(t, post(versionsPath+"/"+version+"/restore", restoreBody, answerID1),
			400, "test_validation_failed", "version")
	}
	for _, keys := range [][]string{nil, {""}, {"ошибка"}, {answerID1, answerID1}} {
		checkQuestionHTTPError(t, post(restorePath, restoreBody, keys...), 400, "test_validation_failed", "Idempotency-Key")
	}
	for _, body := range []string{"", "[]", "null", restoreBody + "{}"} {
		checkQuestionHTTPError(t, post(restorePath, body, answerID1), 400, "test_validation_failed", "body")
	}
	for _, value := range []string{"null", "0", "-1", "1.5", "2147483648", `"3"`, `2,"expected_published_version":3`} {
		body := strings.Replace(restoreBody, "3", value, 1)
		checkQuestionHTTPError(t, post(restorePath, body, answerID1), 400, "test_validation_failed", "expected_published_version")
	}
	checkQuestionHTTPError(t, post(restorePath, "{}", answerID1), 400, "test_validation_failed", "expected_published_version")
	checkQuestionHTTPError(t, post(restorePath, `{"expected_published_version":3,"data":{}}`, answerID1),
		400, "test_validation_failed", "data")
	if w := post(restorePath, restoreBody+strings.Repeat(" ", 8192), answerID1); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("превышение лимита тела запроса вернуло HTTP %d", w.Code)
	}
	if store.id != "" {
		t.Fatal("некорректный запрос передан в хранилище")
	}

	path := strings.Replace(restorePath, answerID1, strings.ToUpper(answerID1), 1)
	w := post(path, restoreBody, strings.ToUpper(answerID2))
	checkQuestionResponse(t, w, 201, `{"id":"`+answerID3+`","test_id":"`+answerID1+`","version":4,"source_revision":7,
		"published_at":"2026-12-29T08:00:00Z","published_by":"`+snapshotTestID+`","published_by_login":"editor",
		"restored_from_version_id":"`+answerID2+`"}`)
	if store.id != answerID1 || store.number != 1 || store.expected != 3 || store.key != answerID2 {
		t.Fatalf("неверные параметры восстановления: %+v", store)
	}
	store.err = pgx.ErrNoRows
	checkQuestionHTTPError(t, post(path, restoreBody, answerID1), 404, "test_not_found", "id")
	store.err = errTestVersionNotFound
	checkQuestionHTTPError(t, post(path, restoreBody, answerID1), 404, "test_version_not_found", "version")
	store.err = errors.New("внутреннее сообщение базы")
	checkQuestionResponse(t, post(path, restoreBody, answerID1), 500, `{"error":"Internal Server Error"}`)
}
