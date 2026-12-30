package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type pgTestStore struct{ pool *pgxpool.Pool }

// Общий снимок для total и страницы, включая offset за последней строкой.
// Оба аргумента — фрагменты SQL из кода, поисковая строка передаётся через $1.
func testPageSQL(matches, order string) string {
	return `WITH matches AS (` + matches + `), page AS (
		SELECT * FROM matches ORDER BY ` + order + ` LIMIT $2 OFFSET $3
	)
	SELECT coalesce(jsonb_agg(page ORDER BY ` + order + `), '[]'::jsonb),
		(SELECT count(*) FROM matches)
	FROM page`
}

var testListSQL = testPageSQL(`
	SELECT v.id, v.code, v.name, v.status, v.sections_count, v.questions_count,
		v.selected_questions_count, v.passing_percent, v.passing_points,
		CASE WHEN v.passing_mode IN ('percent', 'points', 'none') THEN v.passing_mode END AS passing_mode,
		v.published_version, v.published_at
	FROM v_tests v
	WHERE $1 = '' OR `+cardSearch(testSearchDocument, "$1"), "lower(name), id")

// Из документа банка в конструктор попадает только целочисленный лимит.
// У неизвестной версии или повреждённого значения не выдаём это поле.
const defaultMaxAnswerAttemptsSQL = `CASE v.data->>'schema_version'
	WHEN '1' THEN 1
	WHEN '2' THEN CASE
		WHEN jsonb_typeof(v.data->'settings') <> 'object' THEN NULL
		WHEN v.data #> '{settings,max_attempts}' IS NULL THEN 1
		WHEN jsonb_typeof(v.data #> '{settings,max_attempts}') = 'number'
			AND v.data #>> '{settings,max_attempts}' ~ '^[1-9][0-9]*$'
			AND pg_input_is_valid(v.data #>> '{settings,max_attempts}', 'integer')
		THEN (v.data #>> '{settings,max_attempts}')::integer
	END
END`

var testQuestionOptionsSQL = testPageSQL(`
	SELECT v.id, v.code, v.title, v.type, v.status, v.revision, v.default_points,
		`+defaultMaxAnswerAttemptsSQL+` AS default_max_answer_attempts
	FROM questions v
	WHERE v.status = 'active' AND ($1 = '' OR `+cardSearch(questionOptionSearchDocument, "$1")+`)`, "lower(title), id")

func (s pgTestStore) list(ctx context.Context, q string, limit, offset int) (testPage[testListItem], error) {
	var page testPage[testListItem]
	// Два вложенных jsonb_path_query в v_tests дают оценку в миллион
	// строк на тест. Из-за неё PostgreSQL запускает дорогую JIT-компиляцию
	// даже для пустого списка. Настройка действует только в этой транзакции.
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL jit = off"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, testListSQL, questionSearchPattern(q), limit, offset).Scan(&page.Items, &page.Total)
	})
	return page, err
}

func (s pgTestStore) questionOptions(ctx context.Context, q string, limit, offset int) (testPage[testQuestionOption], error) {
	var page testPage[testQuestionOption]
	err := s.pool.QueryRow(ctx, testQuestionOptionsSQL, questionSearchPattern(q), limit, offset).Scan(&page.Items, &page.Total)
	return page, err
}

// Показатели v_tests, разделы и текущие редакции вопросов должны относиться
// к одному снимку, даже если в это время меняется банк вопросов.
func (s pgTestStore) read(ctx context.Context, id string) (*testCard, error) {
	var card *testCard
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		var err error
		card, err = readTestCard(ctx, tx, id)
		return err
	})
	return card, err
}

const testFieldsSQL = `SELECT t.id::text, t.code, t.name, t.status, t.access_mode,
	t.passing_percent::text, t.passing_points::text, t.time_limit_seconds, t.completion_period_days, t.result_validity_days,
	t.revision, t.data`

func testFieldTargets(card *testCard, raw *json.RawMessage) []any {
	return []any{&card.ID, &card.Code, &card.Name, &card.Status, &card.AccessMode,
		&card.PassingPercent, &card.PassingPoints, &card.TimeLimitSeconds, &card.CompletionPeriodDays, &card.ResultValidityDays,
		&card.Revision, raw}
}

type testLockMode int

const (
	testForShare testLockMode = iota
	testForUpdate
)

type lockedTest struct {
	tx   pgx.Tx
	card testCard
	raw  json.RawMessage
}

// До проверки редакции и возможного повтора операции не разбираем документы.
func lockTest(ctx context.Context, tx pgx.Tx, id string, mode testLockMode) (*lockedTest, error) {
	query := testFieldsSQL + " FROM tests t WHERE t.id=$1"
	if mode == testForUpdate {
		query += " FOR UPDATE"
	} else {
		query += " FOR SHARE"
	}
	current := &lockedTest{tx: tx}
	err := tx.QueryRow(ctx, query, id).Scan(testFieldTargets(&current.card, &current.raw)...)
	if err != nil {
		return nil, err
	}
	return current, nil
}

func lockTestForUpdate(ctx context.Context, tx pgx.Tx, id string, revision int64) (*testInput, error) {
	current, err := lockTest(ctx, tx, id, testForUpdate)
	if err != nil {
		return nil, err
	}
	if current.card.Revision != revision {
		return nil, errTestRevisionConflict
	}
	if err := readTestDocuments(ctx, tx, &current.card, current.raw); err != nil {
		return nil, err
	}
	return &current.card.testInput, nil
}

const testCardSQL = testFieldsSQL + `, v.sections_count, v.questions_count, v.selected_questions_count,
	v.published_version, v.published_at, v.has_unpublished_changes, v.has_changed_questions,
	v.changed_questions_count, v.has_archived_questions, v.can_publish,
	t.created_at, t.updated_at, t.created_by, t.updated_by
FROM v_tests v JOIN tests t ON t.id = v.id WHERE v.id = $1`

func readTestCard(ctx context.Context, tx pgx.Tx, id string) (*testCard, error) {
	var card testCard
	var raw json.RawMessage
	targets := append(testFieldTargets(&card, &raw),
		&card.SectionsCount, &card.QuestionsCount, &card.SelectedQuestionsCount,
		&card.PublishedVersion, &card.PublishedAt, &card.HasUnpublishedChanges, &card.HasChangedQuestions,
		&card.ChangedQuestionsCount, &card.HasArchivedQuestions, &card.CanPublish,
		&card.CreatedAt, &card.UpdatedAt, &card.CreatedBy, &card.UpdatedBy)
	if err := tx.QueryRow(ctx, testCardSQL, id).Scan(targets...); err != nil {
		return nil, err
	}
	if err := readTestDocuments(ctx, tx, &card, raw); err != nil {
		return nil, err
	}
	card.Warnings = card.publicationWarnings()
	return &card, nil
}

func readTestDocuments(ctx context.Context, tx pgx.Tx, card *testCard, raw json.RawMessage) error {
	data, problem := parseTestData(raw)
	if problem != nil {
		return problem
	}
	card.Data = *data
	if err := readTestSections(ctx, tx, card); err != nil {
		return err
	}
	if err := readTestItems(ctx, tx, card); err != nil {
		return err
	}
	// Проверяем совместимость документов с колонками до выдачи и до PUT.
	// У старой карточки, как и при создании, разделов может ещё не быть.
	if _, problem := validateParsedTestInput(&card.testInput, true); problem != nil {
		return problem
	}
	return nil
}

func readTestSections(ctx context.Context, tx pgx.Tx, card *testCard) error {
	rows, err := tx.Query(ctx, `SELECT id::text, code, name, sort_order, selection_mode, selection_count,
		order_mode, passing_percent::text, passing_points::text, time_limit_seconds, data
		FROM test_sections WHERE test_id = $1 ORDER BY sort_order`, card.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	card.Sections = make([]testSection, 0, card.SectionsCount)
	for rows.Next() {
		var section testSection
		var raw json.RawMessage
		err := rows.Scan(&section.ID, &section.Code, &section.Name, &section.SortOrder,
			&section.SelectionMode, &section.SelectionCount, &section.OrderMode,
			&section.PassingPercent, &section.PassingPoints, &section.TimeLimitSeconds, &raw)
		if err != nil {
			return err
		}
		data, problem := parseTestSectionData(raw, fmt.Sprintf("sections[%d].data", len(card.Sections)))
		if problem != nil {
			return problem
		}
		section.Data = *data
		section.Items = []testItem{}
		card.Sections = append(card.Sections, section)
	}
	return rows.Err()
}

func readTestItems(ctx context.Context, tx pgx.Tx, card *testCard) error {
	rows, err := tx.Query(ctx, `SELECT i.section_id::text, i.id::text, i.question_id::text,
		i.sort_order, i.points::text, i.max_answer_attempts, i.is_required, i.data,
		v.code, v.title, v.type, v.status, v.revision, v.default_points::text, `+defaultMaxAnswerAttemptsSQL+`,
		COALESCE(i.points, v.default_points)::text,
		CASE WHEN i.points IS NULL THEN 'question' ELSE 'test' END
		FROM test_questions i JOIN questions v ON v.id = i.question_id
		WHERE i.test_id = $1 ORDER BY i.section_id, i.sort_order`, card.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	index := make(map[string]int, len(card.Sections))
	for i := range card.Sections {
		index[card.Sections[i].ID] = i
	}
	for rows.Next() {
		var sectionID string
		var raw json.RawMessage
		item := testItem{TestQuestionInfo: &TestQuestionInfo{}}
		err := rows.Scan(&sectionID, &item.ID, &item.QuestionID, &item.SortOrder,
			&item.Points, &item.MaxAnswerAttempts, &item.IsRequired, &raw, &item.QuestionCode, &item.QuestionTitle,
			&item.QuestionType, &item.QuestionStatus, &item.QuestionRevision,
			&item.DefaultPoints, &item.DefaultMaxAnswerAttempts, &item.EffectivePoints, &item.PointsSource)
		if err != nil {
			return err
		}
		i, ok := index[sectionID]
		if !ok {
			return fmt.Errorf("отсутствует раздел %s для размещения %s", sectionID, item.ID)
		}
		section := &card.Sections[i]
		path := fmt.Sprintf("sections[%d].items[%d].data", i, len(section.Items))
		data, problem := parseTestQuestionData(raw, path)
		if problem != nil {
			return problem.forQuestion(item.QuestionID)
		}
		item.Data = data
		section.Items = append(section.Items, item)
	}
	return rows.Err()
}
