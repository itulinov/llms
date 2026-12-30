package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type testVersionInfo struct {
	testPublication
	RestoredFromVersion *int `json:"restored_from_version"`
	IsLatest            bool `json:"is_latest"`
}

// Показатели конструктора относятся к последней публикации независимо от offset.
type testVersionPage struct {
	testPage[testVersionInfo]
	PublishedVersion      *int       `json:"published_version"`
	PublishedAt           *time.Time `json:"published_at"`
	HasUnpublishedChanges bool       `json:"has_unpublished_changes"`
	HasChangedQuestions   bool       `json:"has_changed_questions"`
	ChangedQuestionsCount int64      `json:"changed_questions_count"`
	HasArchivedQuestions  bool       `json:"has_archived_questions"`
	CanPublish            bool       `json:"can_publish"`
}

type testVersionDetails struct {
	testVersionInfo
	Code                 *string              `json:"code"`
	Name                 string               `json:"name"`
	Status               string               `json:"status"`
	AccessMode           string               `json:"access_mode"`
	PassingPercent       *testNumber          `json:"passing_percent"`
	PassingPoints        *testNumber          `json:"passing_points,omitempty"`
	TimeLimitSeconds     *int                 `json:"time_limit_seconds"`
	CompletionPeriodDays *int                 `json:"completion_period_days"`
	ResultValidityDays   *int                 `json:"result_validity_days"`
	Settings             testData             `json:"settings"`
	Sections             []testVersionSection `json:"sections"`
}

type testVersionSection struct {
	ID               string            `json:"id"`
	Code             *string           `json:"code"`
	Name             string            `json:"name"`
	SortOrder        int               `json:"sort_order"`
	SelectionMode    string            `json:"selection_mode"`
	SelectionCount   *int              `json:"selection_count"`
	OrderMode        string            `json:"order_mode"`
	PassingPercent   *testNumber       `json:"passing_percent"`
	PassingPoints    *testNumber       `json:"passing_points,omitempty"`
	TimeLimitSeconds *int              `json:"time_limit_seconds"`
	Settings         testSectionData   `json:"settings"`
	Items            []testVersionItem `json:"items"`
}

// В выдачу не попадают ни документ вопроса, ни произвольные поля размещения.
type testVersionItem struct {
	ID                         string      `json:"id"`
	QuestionID                 string      `json:"question_id"`
	SortOrder                  int         `json:"sort_order"`
	IsRequired                 bool        `json:"is_required"`
	Points                     *testNumber `json:"points"`
	MaxAnswerAttempts          *int        `json:"max_answer_attempts,omitempty"`
	EffectiveMaxAnswerAttempts int         `json:"effective_max_answer_attempts,omitempty"`
	QuestionContent            *string     `json:"question_content"`
	TestQuestionInfo
}

type testVersionStore interface {
	versions(context.Context, string, int, int) (testVersionPage, error)
	version(context.Context, string, int) (*testVersionDetails, error)
	restore(ctx context.Context, id string, version, expected int, key string) (*testPublication, error)
}

var errTestVersionNotFound = &testError{
	Code: "test_version_not_found", Field: "version", Message: "Публикация теста не найдена",
}

func testPathVersion(w http.ResponseWriter, r *http.Request) int {
	version, err := strconv.ParseUint(r.PathValue("version"), 10, 31)
	if err != nil || version == 0 {
		writeTestError(w, invalidTestField("version", "Укажите номер публикации от 1 до 2147483647"))
		return 0
	}
	return int(version)
}

func registerTestVersions(mux *http.ServeMux, a *authService, store testVersionStore) {
	const path = testsPath + "/{id}/versions"
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, a.RequireAuth(RequireRole("admin", h)))
	}
	handle("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		id := testPathID(w, r)
		if id == "" {
			return
		}
		limit, offset, err := pagination(r)
		if err != nil {
			writeTestError(w, invalidTestField("pagination", "Укажите limit от 1 до 100 и неотрицательный offset"))
			return
		}
		page, err := store.versions(r.Context(), id, limit, offset)
		if err != nil {
			writeTestError(w, err)
			return
		}
		reply(w, http.StatusOK, page)
	})
	handle("GET "+path+"/{version}", func(w http.ResponseWriter, r *http.Request) {
		id := testPathID(w, r)
		if id == "" {
			return
		}
		version := testPathVersion(w, r)
		if version == 0 {
			return
		}
		details, err := store.version(r.Context(), id, version)
		if errors.Is(err, pgx.ErrNoRows) {
			reply(w, http.StatusNotFound, errTestVersionNotFound)
			return
		}
		if err != nil {
			writeTestError(w, err)
			return
		}
		reply(w, http.StatusOK, details)
	})
	handle("POST "+path+"/{version}/restore", restoreTestHandler(store))
}

// Источник восстановления — непосредственный предшественник по ссылке,
// даже если он сам был восстановлен из другой версии.
const testVersionColumns = publicationColumns + `,
	(SELECT source.version FROM test_versions source
	 WHERE source.test_id = p.test_id AND source.id = p.restored_from_version_id) AS restored_from_version`

// Страница, общее количество и состояние v_tests читаются одним запросом.
// Для списка не требуется разбирать документы отдельных публикаций.
const testVersionsSQL = `WITH page AS (
	SELECT ` + testVersionColumns + ` FROM test_versions p
	WHERE p.test_id = $1 ORDER BY version DESC LIMIT $2 OFFSET $3
)
SELECT COALESCE((SELECT jsonb_agg(page ORDER BY version DESC) FROM page), '[]'::jsonb),
	(SELECT count(*) FROM test_versions WHERE test_id = $1),
	v.published_version, v.published_at, v.has_unpublished_changes, v.has_changed_questions,
	v.changed_questions_count, v.has_archived_questions, v.can_publish
FROM v_tests v WHERE v.id = $1`

func (s pgTestStore) versions(ctx context.Context, id string, limit, offset int) (testVersionPage, error) {
	var page testVersionPage
	err := s.pool.QueryRow(ctx, testVersionsSQL, id, limit, offset).Scan(&page.Items, &page.Total,
		&page.PublishedVersion, &page.PublishedAt, &page.HasUnpublishedChanges, &page.HasChangedQuestions,
		&page.ChangedQuestionsCount, &page.HasArchivedQuestions, &page.CanPublish)
	if err != nil {
		return testVersionPage{}, err
	}
	for i := range page.Items {
		item := &page.Items[i]
		item.IsLatest = item.Version == *page.PublishedVersion
		// JSONB использует часовой пояс PostgreSQL. Сохраняем тот же формат
		// времени, что у published_at из v_tests и при чтении одной версии.
		item.PublishedAt = item.PublishedAt.In(page.PublishedAt.Location())
	}
	return page, nil
}

func (s pgTestStore) version(ctx context.Context, id string, version int) (*testVersionDetails, error) {
	var info testVersionInfo
	var raw json.RawMessage
	err := s.pool.QueryRow(ctx, `SELECT `+testVersionColumns+`,
		p.version = (SELECT max(version) FROM test_versions WHERE test_id = $1), p.data
		FROM test_versions p WHERE p.test_id = $1 AND p.version = $2`, id, version).
		Scan(append(info.targets(), &info.RestoredFromVersion, &info.IsLatest, &raw)...)
	if err != nil {
		return nil, err
	}
	snapshot, problem := info.readSnapshot(raw)
	if problem != nil {
		return nil, problem
	}
	return info.details(snapshot), nil
}

// Сверяем документ с метаданными строки. Пути ошибок внутри эталонов,
// в том числе неизвестные ключи повреждённого документа, не выдаём.
func (p testPublication) readSnapshot(raw json.RawMessage) (*testSnapshot, *testError) {
	snapshot, problem := parseTestSnapshot(raw)
	if problem == nil && snapshot.Test.ID == p.TestID && snapshot.Test.Revision == p.SourceRevision {
		return snapshot, nil
	}
	if problem != nil && (problem.Code == "test_unsupported_schema_version" || problem.Code == "test_unsupported_grading_engine_version") {
		return nil, &testError{Code: problem.Code, Field: "version", Message: problem.Message}
	}
	return nil, &testError{Code: "test_snapshot_invalid", Field: "version",
		Message: "Снимок публикации повреждён или не соответствует её метаданным"}
}

func (v testVersionInfo) details(snapshot *testSnapshot) *testVersionDetails {
	t := snapshot.Test
	details := &testVersionDetails{
		testVersionInfo: v, Code: t.Code, Name: t.Name, Status: t.Status, AccessMode: t.AccessMode,
		PassingPercent: t.PassingPercent, TimeLimitSeconds: t.TimeLimitSeconds,
		CompletionPeriodDays: t.CompletionPeriodDays, ResultValidityDays: t.ResultValidityDays,
		Settings: t.Data.testData, Sections: make([]testVersionSection, len(snapshot.Sections)),
	}
	if t.snapshotThreshold != nil {
		details.PassingPoints = t.PassingPoints
	}
	for i, section := range snapshot.Sections {
		dst := testVersionSection{
			ID: section.ID, Code: section.Code, Name: section.Name, SortOrder: section.SortOrder,
			SelectionMode: section.SelectionMode, SelectionCount: section.SelectionCount,
			OrderMode: section.OrderMode, PassingPercent: section.PassingPercent,
			TimeLimitSeconds: section.TimeLimitSeconds, Settings: section.Data.testSectionData,
			Items: make([]testVersionItem, len(section.Items)),
		}
		if section.snapshotThreshold != nil {
			dst.PassingPoints = section.PassingPoints
		}
		for j, item := range section.Items {
			q := item.Question
			dst.Items[j] = testVersionItem{
				ID: item.ID, QuestionID: item.QuestionID, SortOrder: item.SortOrder,
				IsRequired: item.IsRequired, Points: item.Points, QuestionContent: q.Content,
				TestQuestionInfo: TestQuestionInfo{
					QuestionCode: q.Code, QuestionTitle: q.Title, QuestionType: q.Type, QuestionStatus: q.Status,
					QuestionRevision: item.QuestionRevision, DefaultPoints: q.DefaultPoints,
					EffectivePoints: item.EffectivePoints, PointsSource: item.PointsSource,
				},
			}
			// В 1/1 всегда одна попытка, в 2/2 лимит задан только вопросом.
			if snapshot.SchemaVersion >= 2 {
				limit := q.defaultMaxAnswerAttempts()
				dst.Items[j].DefaultMaxAnswerAttempts = &limit
				dst.Items[j].EffectiveMaxAnswerAttempts = limit
			}
			if item.snapshotAnswerAttempts != nil {
				dst.Items[j].MaxAnswerAttempts = item.MaxAnswerAttempts
				dst.Items[j].EffectiveMaxAnswerAttempts = item.EffectiveMaxAnswerAttempts
			}
		}
		details.Sections[i] = dst
	}
	return details
}
