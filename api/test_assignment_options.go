package main

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Один снимок БД определяет состав, порядок и время проверки. Документы
// запрашиваем отдельно по точным UUID. test_versions запрещает UPDATE и DELETE.
const assignmentLatestSQL = `SELECT t.id::text, p.id::text, statement_timestamp() FROM tests t
	CROSS JOIN LATERAL (
		SELECT id, data FROM test_versions
		WHERE test_id=t.id ORDER BY version DESC LIMIT 1
	) p
	WHERE t.status='active'`

const assignmentOptionsOrder = ` ORDER BY lower(p.data #>> '{test,name}'), t.id`

const assignmentTestOptionsSQL = assignmentLatestSQL + `
	AND ($1='' OR t.name ILIKE $1 OR t.code ILIKE $1
		OR p.data #>> '{test,name}' ILIKE $1 OR p.data #>> '{test,code}' ILIKE $1)` + assignmentOptionsOrder

// В памяти остаётся максимум одна проверенная версия на тест. У повреждённой
// версии тоже запоминаем UUID, чтобы не разбирать её заново на каждой странице.
type assignmentOptionCache struct {
	latest  sync.Map // test_id -> *checkedAssignmentOption
	loading chan struct{}
}

type checkedAssignmentOption struct {
	item   assignmentTestOption
	timers *testSnapshot
}

func (v testPublication) checkOption(raw json.RawMessage) *checkedAssignmentOption {
	o := &checkedAssignmentOption{item: assignmentTestOption{
		assignmentSelfOption: assignmentSelfOption{TestID: v.TestID, PublishedVersion: v.Version, PublishedAt: v.PublishedAt},
		TestVersionID:        v.ID, PublishedByLogin: v.PublishedByLogin,
	}}
	s, problem := v.readSnapshot(raw)
	if problem != nil || !supportedAttemptSnapshot(s) {
		return o
	}
	o.item.Name, o.item.Code = s.Test.Name, s.Test.Code
	// Для проверки сроков Portal достаточно лимитов теста и разделов.
	// Не удерживаем в памяти вопросы, эталоны и тексты инструкций.
	s.Test = snapshotTest{
		TimeLimitSeconds: s.Test.TimeLimitSeconds, CompletionPeriodDays: s.Test.CompletionPeriodDays,
		ResultValidityDays: s.Test.ResultValidityDays,
		Data:               snapshotTestData{testData{SchemaVersion: s.Test.Data.SchemaVersion, DeadlinePolicy: s.Test.Data.DeadlinePolicy}},
	}
	for i, section := range s.Sections {
		s.Sections[i] = snapshotSection{SortOrder: section.SortOrder, TimeLimitSeconds: section.TimeLimitSeconds}
	}
	o.timers = s
	return o
}

type assignmentOptionRef struct {
	testID, versionID string
	checked           *checkedAssignmentOption
}

func (c *assignmentOptionCache) lookup(refs []assignmentOptionRef) []string {
	var missing []string
	for i, r := range refs {
		if r.checked != nil {
			continue
		}
		if value, ok := c.latest.Load(r.testID); ok {
			entry := value.(*checkedAssignmentOption)
			if entry.item.TestVersionID == r.versionID {
				refs[i].checked = entry
				continue
			}
		}
		missing = append(missing, r.versionID)
	}
	return missing
}

func (s pgAssignmentStore) loadOptions(ctx context.Context, refs []assignmentOptionRef) error {
	c := s.options
	if len(c.lookup(refs)) == 0 {
		return nil
	}
	// Параллельные запросы Admin и Portal разделяют одну загрузку. Пока
	// ждём, не занимаем соединение. Уже проверенные страницы не ждут.
	select {
	case c.loading <- struct{}{}:
		defer func() { <-c.loading }()
	case <-ctx.Done():
		return ctx.Err()
	}
	missing := c.lookup(refs)
	if len(missing) == 0 {
		return nil
	}
	rows, err := s.pool.Query(ctx, `SELECT `+publicationColumns+`, data
		FROM test_versions WHERE id=ANY($1::uuid[])`, missing)
	if err != nil {
		return err
	}
	if err := c.checkVersions(ctx, rows); err != nil {
		return err
	}
	if len(c.lookup(refs)) != 0 {
		return errors.New("не найдены выбранные публикации тестов")
	}
	return nil
}

func (c *assignmentOptionCache) checkVersions(ctx context.Context, rows pgx.Rows) error {
	defer rows.Close()
	// При первом чтении большого каталога обрабатываем поток снимков
	// параллельно с чтением из PostgreSQL, ограничивая объём работы в памяти.
	var wg sync.WaitGroup
	defer wg.Wait()
	slots := make(chan struct{}, 4)
	for rows.Next() {
		var v testPublication
		var raw json.RawMessage
		if err := rows.Scan(append(v.targets(), &raw)...); err != nil {
			return err
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return ctx.Err()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			c.latest.Store(v.TestID, v.checkOption(raw))
		}()
	}
	return rows.Err()
}

func (s pgAssignmentStore) testOptions(ctx context.Context, q string, limit, offset int, employeeID *string) (testPage[assignmentTestOption], error) {
	page := testPage[assignmentTestOption]{Items: make([]assignmentTestOption, 0, limit)}
	query := assignmentTestOptionsSQL
	args := []any{questionSearchPattern(q)}
	if employeeID != nil {
		query = assignmentSelfOptionsSQL
		args = append(args, *employeeID)
	}
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	var refs []assignmentOptionRef
	var now time.Time
	for rows.Next() {
		var r assignmentOptionRef
		if err := rows.Scan(&r.testID, &r.versionID, &now); err != nil {
			return page, err
		}
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if err := s.loadOptions(ctx, refs); err != nil {
		return page, err
	}
	for _, r := range refs {
		o := r.checked
		if o.timers == nil || employeeID != nil && (assignmentPeriod{}).validate(o.timers, now) != nil {
			continue
		}
		page.Total++
		if page.Total > int64(offset) && len(page.Items) < limit {
			page.Items = append(page.Items, o.item)
		}
	}
	return page, nil
}
