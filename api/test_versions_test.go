package main

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

const versionsPath = builderCardPath + "/versions"

type fakeVersionStore struct {
	id                    string
	limit, offset, number int
	expected              int
	key                   string
	details               *testVersionDetails
	err                   error
}

func (s *fakeVersionStore) versions(_ context.Context, id string, limit, offset int) (testVersionPage, error) {
	s.id, s.limit, s.offset = id, limit, offset
	return testVersionPage{testPage: testPage[testVersionInfo]{Items: []testVersionInfo{}}, HasUnpublishedChanges: true}, s.err
}

func (s *fakeVersionStore) version(_ context.Context, id string, version int) (*testVersionDetails, error) {
	s.id, s.number = id, version
	return s.details, s.err
}

func versionHandler(store testVersionStore, auth authStore) http.Handler {
	a := &authService{store: auth, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerTestVersions(mux, a, store)
	return a.csrf(mux)
}

func TestVersionsPermissions(t *testing.T) {
	for _, path := range []string{versionsPath, versionsPath + "/1", restorePath} {
		for _, tc := range []struct {
			cookie string
			auth   fakeStore
			want   int
		}{
			{"", fakeStore{}, 401},
			{"lms_portal_session", fakeStore{u: user{Role: "admin"}}, 401},
			{"lms_session", fakeStore{err: pgx.ErrNoRows}, 401},
			{"lms_session", fakeStore{u: user{Role: "employee"}}, 403},
			{"lms_session", fakeStore{err: errors.New("db down")}, 503},
		} {
			r := httptest.NewRequest("GET", path, nil)
			if path == restorePath {
				r = publishRequest(path, restoreBody, answerID1)
			}
			if tc.cookie != "" {
				r.AddCookie(&http.Cookie{Name: tc.cookie, Value: strings.Repeat("A", 43)})
			}
			store := &fakeVersionStore{}
			w := httptest.NewRecorder()
			versionHandler(store, &tc.auth).ServeHTTP(w, r)
			if w.Code != tc.want || store.id != "" {
				t.Fatalf("%s: ожидался отказ HTTP %d до обращения к хранилищу, получен %d", path, tc.want, w.Code)
			}
		}
	}
}

func TestVersionsHTTP(t *testing.T) {
	store := &fakeVersionStore{}
	handler := versionHandler(store, &fakeStore{u: user{Role: "admin"}})
	get := func(path string) *httptest.ResponseRecorder {
		return questionRequest(handler, "GET", path, "")
	}
	for _, path := range []string{"/admin/tests/bad/versions", "/admin/tests/bad/versions/1"} {
		checkQuestionHTTPError(t, get(path), 400, "test_validation_failed", "id")
	}
	for _, query := range []string{"limit=-1", "limit=0", "limit=101", "limit=x", "offset=-1", "offset=0.5",
		"offset=9223372036854775808"} {
		checkQuestionHTTPError(t, get(versionsPath+"?"+query), 400, "test_validation_failed", "pagination")
	}
	for _, version := range []string{"0", "-1", "+1", "1.5", "1e2", "NaN", "%201", "2147483648", "18446744073709551616"} {
		checkQuestionHTTPError(t, get(versionsPath+"/"+version), 400, "test_validation_failed", "version")
	}
	if store.id != "" {
		t.Fatal("некорректный запрос передан в хранилище")
	}

	checkQuestionResponse(t, get(versionsPath), 200, `{"items":[],"total":0,
		"published_version":null,"published_at":null,"has_unpublished_changes":true,
		"has_changed_questions":false,"changed_questions_count":0,"has_archived_questions":false,"can_publish":false}`)
	if store.id != answerID1 || store.limit != 25 || store.offset != 0 {
		t.Fatalf("параметры истории по умолчанию: %+v", store)
	}
	upper := strings.Replace(versionsPath, answerID1, strings.ToUpper(answerID1), 1)
	if w := get(upper + "?limit=100&offset=123"); w.Code != 200 || store.id != answerID1 || store.limit != 100 || store.offset != 123 {
		t.Fatalf("параметры истории: %+v", store)
	}

	store.err = pgx.ErrNoRows
	checkQuestionHTTPError(t, get(versionsPath), 404, "test_not_found", "id")
	checkQuestionHTTPError(t, get(upper+"/2147483647"), 404, "test_version_not_found", "version")
	if store.id != answerID1 || store.number != math.MaxInt32 {
		t.Fatalf("не передан предельный номер версии: %+v", store)
	}
	store.err = errors.New("внутреннее сообщение базы")
	for _, path := range []string{versionsPath, versionsPath + "/1"} {
		checkQuestionResponse(t, get(path), 500, `{"error":"Internal Server Error"}`)
		if w := questionRequest(handler, "PUT", path, "{}"); w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("попытка изменить публикацию %s вернула HTTP %d", path, w.Code)
		}
	}
}

func TestVersionDetailsHTTP(t *testing.T) {
	card, questions := snapshotFixture(t)
	info := testVersionInfo{testPublication: testPublication{
		ID: answerID3, TestID: card.ID, Version: 1, SourceRevision: card.Revision,
		PublishedAt: time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC), PublishedBy: answerID2, PublishedByLogin: "author",
	}, IsLatest: true}
	snapshot, problem := info.readSnapshot(snapshotJSON(t))
	if problem != nil {
		t.Fatal(problem)
	}
	store := &fakeVersionStore{details: info.details(snapshot)}
	handler := versionHandler(store, &fakeStore{u: user{Role: "admin"}})
	w := questionRequest(handler, "GET", testsPath+"/"+card.ID+"/versions/1", "")
	got := questionResult[testVersionDetails](t, w, 200)
	checkBuilderJSON(t, got, w.Body.String())
	if store.id != card.ID || store.number != 1 || got.testVersionInfo != info ||
		got.Name != card.Name || *got.Code != *card.Code || got.Status != card.Status || got.AccessMode != card.AccessMode ||
		*got.PassingPercent != "0" || *got.TimeLimitSeconds != 90 || *got.CompletionPeriodDays != 7 ||
		*got.ResultValidityDays != 365 || !reflect.DeepEqual(got.Settings, card.Data) || len(got.Sections) != 2 {
		t.Fatalf("неверные настройки версии: %s", w.Body)
	}
	for i, section := range got.Sections {
		want := card.Sections[i]
		if section.ID != want.ID || section.Name != want.Name || section.SortOrder != want.SortOrder ||
			!reflect.DeepEqual(section.Code, want.Code) || !reflect.DeepEqual(section.Settings, want.Data) ||
			!reflect.DeepEqual(section.TimeLimitSeconds, want.TimeLimitSeconds) || !reflect.DeepEqual(section.PassingPercent, want.PassingPercent) ||
			section.OrderMode != want.OrderMode || section.SelectionMode != want.SelectionMode ||
			!reflect.DeepEqual(section.SelectionCount, want.SelectionCount) || len(section.Items) != 3 {
			t.Fatalf("потеряны настройки раздела %d: %+v", i, section)
		}
		for j, item := range section.Items {
			placement := want.Items[j]
			q := questions[placement.QuestionID]
			if item.ID != placement.ID || item.SortOrder != placement.SortOrder || item.IsRequired != placement.IsRequired ||
				item.QuestionID != q.ID || item.QuestionRevision != q.Revision || item.QuestionType != q.Type ||
				item.QuestionTitle != q.Title || *item.QuestionContent != *q.Content || *item.QuestionCode != *q.Code ||
				item.QuestionStatus != q.Status || item.DefaultPoints != q.DefaultPoints || !reflect.DeepEqual(item.Points, placement.Points) {
				t.Fatalf("сведения о вопросе %d.%d изменились: %+v", i, j, item)
			}
			if placement.Points == nil {
				if item.PointsSource != "question" || item.EffectivePoints != q.DefaultPoints {
					t.Fatalf("потеряны наследуемые баллы: %+v", item)
				}
			} else if item.PointsSource != "test" || item.EffectivePoints != "99999999.9999" {
				t.Fatalf("потеряна стоимость размещения: %+v", item)
			}
		}
	}
	for _, forbidden := range []string{`"data"`, `"question":`, `"extra"`, `"answers"`, `"grading"`, `"is_correct"`,
		`"correct_order"`, `"tolerance"`, `"feedback"`, `"comment"`, "Берёза", "Эталон", "-999999999.999999",
		"Казань", "Россия", "Финиш", "Заметка", "Отлично", "Попробуйте ещё"} {
		if strings.Contains(w.Body.String(), forbidden) {
			t.Errorf("в выдачу версии попало закрытое значение %q", forbidden)
		}
	}
}
