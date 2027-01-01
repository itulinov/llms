package main

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func distributionRequest(testID string, item snapshotItem) analyticsRequest {
	in := analyticsGrouped(analyticsDistribution, testID)
	in.Filters.QuestionIDs = []string{item.QuestionID}
	in.Filters.QuestionRevision = item.QuestionRevision
	in.Period.Basis = "event"
	return in
}

func checkDistributionBins(t *testing.T, rows []analyticsGroup, counts ...int) {
	t.Helper()
	if len(rows) != len(counts) {
		t.Fatalf("ожидалось %d диапазонов, получено %d", len(counts), len(rows))
	}
	for i, n := range counts {
		if rows[i].Label == "" || rows[i].Selection.Bin == nil || *rows[i].Selection.Bin != i {
			t.Fatalf("нарушен порядок диапазонов: %+v", rows[i])
		}
		checkAnalyticsCounts(t, rows[i].Metrics, map[analyticsMetricID]int{"bin_count": n})
	}
}

func testAnalyticsDistribution(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	admin, db := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	f := newPortalReader(t, ctx, pool)
	s := storedSnapshot(t, 1)
	first, second := s.Sections[0].Items, s.Sections[1].Items
	multi := first[1].Question.Data
	multi.Answers = append(multi.Answers, &choiceAnswer{textAnswer: textAnswer{questionElement{answerID3}, "Сосна"}})
	v := f.publish(t, s, 1)
	numbers := []string{"-999999999.999999", "-0.000002", "-0.000001", "0", "0", "0.000001", "0.000002", "999999999.999999"}
	texts := []string{"Я", " " + strings.Repeat("я", 9), strings.Repeat("🌲", 11), strings.Repeat("ю", 30),
		strings.Repeat("ё", 31), strings.Repeat("ю", 100), strings.Repeat("Я", 101), "  Эталон  с пробелами "}
	for i, n := range numbers {
		p := startResultPlayer(t, f, v, f.now)
		p.send(t, moveStep(2, rightChoice))
		options := []string{answerID1}
		if i%2 == 0 {
			options = append(options, answerID2)
		}
		p.send(t, moveStep(3, answerIDs("option_ids", options...)))
		p.send(t, sectionStep(string(builderJSON(t, testAnswer{Text: texts[i]}))))
		p.send(t, moveStep(2, `{"value":`+n+"}"))
		q := p.out.State.Question
		p.send(t, moveStep(3, string(builderJSON(t, testAnswer{Pairs: []testAnswerPair{
			{q.Left[0].ID, q.Right[1].ID}, {q.Left[1].ID, q.Right[0].ID},
		}}))))
		order := []string{answerID1, answerID2}
		if i < 2 {
			slices.Reverse(order)
		}
		p.send(t, finishStep(answerIDs("ordered_ids", order...)))
	}
	skipped := startResultPlayer(t, f, v, f.now)
	skipped.send(t, sectionStep("null"))
	skipped.send(t, finishStep("null"))
	history := publishedHistory(t, ctx, pool, v)
	report := func(t *testing.T, item snapshotItem, total int) analyticsResponse[analyticsGroup] {
		t.Helper()
		page := c.page(t, distributionRequest(f.testID, item), 8)
		if page.GroupBy != "answer" || page.AttemptScope != "credited" || page.Total != int64(total) || len(page.Items) != total ||
			findAnalyticsMetric(t, page.Totals, "answered").Basis != "finished_at" {
			t.Fatal("неверная совокупность или основание", page)
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"skipped": 1})
		for _, g := range page.Items {
			if g.QuestionType != item.Question.Type || g.Label == "" {
				t.Fatal("нет исторической подписи или типа", g)
			}
		}
		return page
	}
	t.Run("Choice", func(t *testing.T) {
		page := report(t, first[0], 2)
		for i, id := range []string{answerID1, answerID2} {
			g := page.Items[i]
			if g.Selection.ID != id {
				t.Fatal("потеряна связь с UUID варианта", g)
			}
			n := []int{8, 0}[i]
			checkAnalyticsCounts(t, g.Metrics, map[analyticsMetricID]int{"choices": n})
			checkAnalyticsRate(t, g.Metrics, "choice_rate", n, 8, []string{"100", "0"}[i])
		}
		in := distributionRequest(f.testID, first[0])
		in.Filters.Skipped = analyticsPtr(true)
		empty := c.page(t, in, 0)
		checkAnalyticsRate(t, empty.Items[0].Metrics, "choice_rate", 0, 0, "")
		in.Filters.Skipped = nil
		in.Filters.QuestionRevision++
		if c.page(t, in, 0).Total != 0 {
			t.Fatal("объединены разные редакции")
		}
		in.Filters.QuestionRevision--
		in.Sort = &analyticsSort{"average_position", "asc"}
		w := c.request(ctx, "POST", analyticsReportPath, builderJSON(t, in))
		checkQuestionHTTPError(t, w, 400, analyticsValidationFailed, "sort.field")
		in.Sort = nil
		in.Filters.QuestionTypes = []string{"order"}
		c.page(t, in, 0)
	})
	t.Run("Multiple", func(t *testing.T) {
		page := report(t, first[1], 5)
		checkResultValues(t, page.Totals, 8, "count", map[analyticsMetricID]string{"average_choices": "1.5"})
		for i, id := range []string{answerID1, answerID2, answerID3} {
			g := page.Items[i]
			if g.Selection.ID != id {
				t.Fatal("неверный UUID", g)
			}
			checkAnalyticsRate(t, g.Metrics, "choice_rate", 8-i*4, 8, []string{"100", "50", "0"}[i])
		}
		for i, g := range page.Items[3:] {
			if g.Selection.Number != i+1 {
				t.Fatal("неверное число выбранных вариантов", g)
			}
			checkAnalyticsRate(t, g.Metrics, "bin_rate", 4, 8, "50")
		}
		in := distributionRequest(f.testID, first[1])
		in.Sort, in.Limit = &analyticsSort{"bin_count", "desc"}, 2
		if got := c.page(t, in, 8); !reflect.DeepEqual(got.Items, page.Items[3:]) || got.Total != 5 {
			t.Fatal("при сортировке отсутствующие значения должны идти последними")
		}
	})
	t.Run("Match", func(t *testing.T) {
		page := report(t, second[1], 4)
		pairs := second[1].Question.Data.Answers
		right := []string{pairs[1].(*matchAnswer).Right.ID, pairs[0].(*matchAnswer).Right.ID}
		for i, g := range page.Items {
			if g.Selection.LeftID != pairs[i/2].(*matchAnswer).Left.ID || g.Selection.RightID != right[i%2] ||
				g.RightLabel != "Россия" || g.Label != pairs[i/2].(*matchAnswer).Left.Text {
				t.Fatal("подмена UUID одноимённых элементов", g)
			}
			checkAnalyticsRate(t, g.Metrics, "choice_rate", []int{8, 0, 0, 8}[i], 8, []string{"100", "0", "0", "100"}[i])
		}
		in := distributionRequest(f.testID, second[1])
		in.Filters.Correctness = []string{"correct"}
		filtered := c.page(t, in, 8)
		checkAnalyticsCounts(t, filtered.Totals, map[analyticsMetricID]int{"skipped": 0})
		in.Sort, in.Limit, in.Offset = &analyticsSort{"choices", "desc"}, 2, 1
		got := c.page(t, in, 8)
		if got.Total != 4 || !reflect.DeepEqual(got.Items, []analyticsGroup{filtered.Items[3], filtered.Items[1]}) {
			t.Fatal("неверная страница матрицы", got.Items)
		}
	})
	t.Run("Order", func(t *testing.T) {
		page := report(t, second[2], 4)
		for i, g := range page.Items {
			if g.Selection.ID != []string{answerID2, answerID1}[i/2] || g.Selection.Number != i%2+1 {
				t.Fatal("неверная позиция элемента", g)
			}
			checkAnalyticsRate(t, g.Metrics, "choice_rate", []int{2, 6, 6, 2}[i], 8, []string{"25", "75", "75", "25"}[i])
			checkResultValues(t, g.Metrics, 8, "position", map[analyticsMetricID]string{"average_position": []string{"1.75", "1.25"}[i/2]})
		}
		in := distributionRequest(f.testID, second[2])
		in.Sort, in.Limit, in.Offset = &analyticsSort{"average_position", "desc"}, 1, 1
		if !reflect.DeepEqual(c.page(t, in, 8).Items, page.Items[1:2]) {
			t.Fatal("неверная сортировка по средней позиции")
		}
	})
	t.Run("Text", func(t *testing.T) {
		page := report(t, first[2], 4)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"correct": 1, "incorrect": 7, "ungraded": 0})
		checkDistributionBins(t, page.Items, 2, 3, 2, 1)
		checkAnalyticsRate(t, page.Items[1].Metrics, "bin_rate", 3, 8, "37.5")
		for _, text := range texts {
			if strings.Contains(string(builderJSON(t, page)), text) {
				t.Fatal("свободный ответ попал в отчёт")
			}
		}
	})
	t.Run("Numerical", func(t *testing.T) {
		page := report(t, second[0], 10)
		checkResultValues(t, page.Totals, 8, "number", map[analyticsMetricID]string{
			"min_value": numbers[0], "max_value": numbers[7], "median_value": "0", "average_value": "0",
		})
		checkDistributionBins(t, page.Items, 1, 0, 0, 0, 2, 4, 0, 0, 0, 1)
		in := distributionRequest(f.testID, second[0])
		in.Filters.QuestionTypes = []string{string(questionNumerical)}
		in.Filters.NumericBounds = []questionDecimal{-1, 0, 1}
		got := c.page(t, in, 8)
		checkDistributionBins(t, got.Items, 2, 1, 3, 2)
		checkAnalyticsRate(t, got.Items[2].Metrics, "bin_rate", 3, 8, "37.5")
		if got.Items[2].Label != "[0, 0.000001]" || !reflect.DeepEqual(page.Totals, got.Totals) {
			t.Fatal("потеряны границы или изменён итог", got)
		}
		in.Sort, in.Limit, in.Offset = &analyticsSort{"bin_rate", "asc"}, 1, 1
		if !reflect.DeepEqual(c.page(t, in, 8).Items, got.Items[:1]) {
			t.Fatal("неустойчивая сортировка диапазонов")
		}
		in.Offset = 4
		if after := c.page(t, in, 8); len(after.Items) != 0 || after.Total != 4 || !reflect.DeepEqual(after.Totals, got.Totals) {
			t.Fatal("потерян итог за последней страницей")
		}
		in = distributionRequest(f.testID, second[0])
		in.Filters.Skipped = analyticsPtr(true)
		empty := c.page(t, in, 0)
		checkResultValues(t, empty.Totals, 0, "number", map[analyticsMetricID]string{
			"min_value": "", "max_value": "", "median_value": "", "average_value": "",
		})
		if empty.Total != 0 {
			t.Fatal("пустая автоматическая гистограмма не должна иметь границ")
		}
		in.Filters.QuestionTypes = []string{string(questionNumerical)}
		in.Filters.NumericBounds = []questionDecimal{-1, 1}
		in.Filters.QuestionRevision++
		empty = c.page(t, in, 0)
		checkDistributionBins(t, empty.Items, 0, 0, 0)
		checkAnalyticsRate(t, empty.Items[1].Metrics, "bin_rate", 0, 0, "")
	})
	if history != publishedHistory(t, ctx, pool, v) {
		t.Fatal("изменена история ответов")
	}
	t.Run("Publications", func(t *testing.T) { testDistributionPublications(t, c, db) })
	t.Run("MatrixPrivacy", func(t *testing.T) { testDistributionMatrixPrivacy(t, c, db) })
	t.Run("Boundaries", func(t *testing.T) { testDistributionBoundaries(t, c, db) })
	t.Run("Clear", func(t *testing.T) { testDistributionClear(t, c, db) })
	t.Run("Corrupt", func(t *testing.T) { testDistributionCorrupt(t, c, db) })
}

// В двух редакциях одинаковые UUID и подписи, но другие правильные пары
// и порядок. При пропусках ответы сотрудников не влияют на сравнение.
func testDistributionMatrixPrivacy(t *testing.T, c analyticsClient, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := storedSnapshot(t, 1)
	items := s.Sections[1].Items[1:]
	pairs := items[0].Question.Data.Answers
	first, second := pairs[0].(*matchAnswer), pairs[1].(*matchAnswer)
	second.Right.Text = "Франция"
	order := items[1].Question.Data.Answers
	type matrix struct {
		rows []analyticsGroup
		csv  []map[string]string
	}
	original := make(map[questionType]matrix)
	for version := 1; version <= 2; version++ {
		if version == 2 {
			s.Test.Revision++
			for i := range items {
				items[i].QuestionRevision++
				items[i].Question.Revision++
			}
			first.Left, second.Left = second.Left, first.Left
			slices.Reverse(order)
			for i, answer := range order {
				answer.(*orderAnswer).CorrectOrder = i + 1
			}
		}
		v := f.publish(t, s, version)
		p := startResultPlayer(t, f, v, f.now)
		p.send(t, sectionStep("null"))
		p.send(t, finishStep("null"))
		for _, item := range items {
			in := distributionRequest(f.testID, item)
			rows := c.page(t, in, 0).Items
			in.Format = "csv"
			csv := readAnalyticsCSV(t, c.request(c.ctx, "POST", analyticsExportPath, builderJSON(t, in))).data
			if len(rows) != 4 || len(csv) != 4 {
				t.Fatalf("%s: неполная матрица пропущенных ответов", item.Question.Type)
			}
			got := matrix{rows, csv}
			if version == 1 {
				original[item.Question.Type] = got
			} else if !reflect.DeepEqual(original[item.Question.Type], got) {
				t.Errorf("%s: порядок строк отчёта или CSV зависит от эталона", item.Question.Type)
			}
		}
	}
}

func testDistributionBoundaries(t *testing.T, c analyticsClient, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[1:]
	s.Sections[0].Items = s.Sections[0].Items[:1]
	v := f.publish(t, s, 1)
	in := distributionRequest(f.testID, s.Sections[0].Items[0])
	for range 2 {
		startResultPlayer(t, f, v, f.now).send(t, finishStep(`{"value":999999999.999998}`))
	}
	same := c.page(t, in, 2)
	checkDistributionBins(t, same.Items, 2)
	checkAnalyticsRate(t, same.Items[0].Metrics, "bin_rate", 2, 2, "100")
	for range 2 {
		startResultPlayer(t, f, v, f.now).send(t, finishStep(`{"value":999999999.999999}`))
	}
	page := c.page(t, in, 4)
	checkResultValues(t, page.Totals, 4, "number", map[analyticsMetricID]string{
		"median_value": "999999999.999998", "average_value": "999999999.9999985",
	})
	if page.Total < 2 || page.Total > 10 || page.Items[0].Label == page.Items[1].Label {
		t.Fatal("автоматические интервалы должны различать соседние миллионные", page)
	}
	checkAnalyticsCounts(t, page.Items[0].Metrics, map[analyticsMetricID]int{"bin_count": 2})
	checkAnalyticsCounts(t, page.Items[page.Total-1].Metrics, map[analyticsMetricID]int{"bin_count": 2})
}

func testDistributionClear(t *testing.T, c analyticsClient, db portalPlayDB) {
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[:1]
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	p := db.assign(t, s, assignmentPeriod{})
	p.send(t, attemptCommand{action: startAttempt})
	p.send(t, moveStep(2, rightChoice))
	p.send(t, moveStep(1, "null"))
	p.send(t, finishStep("null"))
	in := distributionRequest(p.testID, s.Sections[0].Items[0])
	in.Filters.Cleared = analyticsPtr(true)
	page := c.page(t, in, 0)
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"skipped": 1})
	checkAnalyticsRate(t, page.Items[0].Metrics, "choice_rate", 0, 0, "")
}

func testDistributionCorrupt(t *testing.T, c analyticsClient, db portalPlayDB) {
	for name, change := range map[string]string{
		"Order":  `NEW.data := NEW.data - 'option_ids'`,
		"UUID":   `NEW.answer := jsonb_set(NEW.answer,'{option_id}',to_jsonb(gen_random_uuid()))`,
		"Format": `NEW.answer := NEW.answer || '{"extra":"секрет"}'::jsonb`,
		"Grade":  `NEW.score := 1`,
	} {
		t.Run(name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts.Limit = 2
			p := db.assign(t, s, assignmentPeriod{})
			p.send(t, attemptCommand{action: startAttempt})
			p.exec(t, `CREATE FUNCTION damage_distribution() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN `+change+`; RETURN NEW; END; $$;
				CREATE TRIGGER z_damage_distribution BEFORE UPDATE ON test_assignment_answers
				FOR EACH ROW EXECUTE FUNCTION damage_distribution()`)
			func() {
				defer p.exec(t, "DROP TRIGGER z_damage_distribution ON test_assignment_answers; DROP FUNCTION damage_distribution()")
				p.send(t, finishStep(wrongChoice))
			}()
			p.send(t, attemptCommand{action: nextAttempt})
			p.send(t, finishStep(rightChoice))
			in := distributionRequest(p.testID, s.Sections[0].Items[0])
			c.page(t, in, 1)
			in.AttemptScope, in.Offset = "all_completed", 100
			w := c.request(c.ctx, "POST", analyticsReportPath, builderJSON(t, in))
			checkQuestionHTTPError(t, w, 500, analyticsInvalidData, "")
			if strings.Contains(w.Body.String(), "секрет") || strings.Contains(w.Body.String(), p.id) {
				t.Fatal("утечка данных", w.Body)
			}
			in.Filters.Credited = analyticsPtr(true)
			c.page(t, in, 1)
		})
	}
}

// Обе строки закрыты до 013 без порядка вариантов, времени отправки и оценки.
// В первой сохранился UUID из публикации, во второй UUID нельзя подтвердить.
func testAnalyticsLegacyDistribution(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	migration := prepareAttemptUpgrade(t, ctx, pool)
	f := recipientFixture{ctx: ctx, pool: pool}
	f.exec(t, `
		INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,
			creation_method,assigned_by,assignment_key)
		SELECT test_id,test_version_id,collaborator_id,'manual','manual',assigned_by,k
		FROM test_assignments CROSS JOIN unnest(ARRAY['unknown','known']) k WHERE assignment_key='current';
		UPDATE test_assignments SET status='in_progress', started_at=now()
		WHERE assignment_key IN ('unknown','known');
		INSERT INTO test_assignment_answers(assignment_id,question_id,question_revision,section_id,
			item_id,position,max_score,data,started_at,answer)
		SELECT a.id,b.question_id,b.question_revision,b.section_id,b.item_id,b.position,b.max_score,
			'{"schema_version":1}',a.started_at,CASE WHEN a.assignment_key='known' THEN b.answer
				ELSE jsonb_set(b.answer,'{option_id}',to_jsonb(gen_random_uuid())) END
		FROM test_assignments a CROSS JOIN test_assignment_answers b
		JOIN test_assignments src ON src.id=b.assignment_id AND src.assignment_key='current'
		WHERE a.assignment_key IN ('unknown','known') AND b.position=1;
		UPDATE test_assignments SET status='completed', finish_reason='timeout',
			finished_at=started_at+interval '5 minutes',score=0,max_score=5,score_percent=0,is_passed=false
		WHERE assignment_key IN ('unknown','known')`)
	migrateLegacyResults(t, ctx, pool, migration)
	admin, _ := resultClients(t, ctx, pool)
	c := analyticsClient{admin.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	var item snapshotItem
	var testID, option string
	if err := pool.QueryRow(ctx, `SELECT a.test_id::text,b.question_id::text,b.question_revision,b.answer->>'option_id'
		FROM test_assignments a JOIN test_assignment_answers b ON a.id=b.assignment_id
		WHERE a.assignment_key='known'`).Scan(&testID, &item.QuestionID, &item.QuestionRevision, &option); err != nil {
		t.Fatal(err)
	}
	in := distributionRequest(testID, item)
	in.Filters.Legacy = analyticsPtr(true)
	page := c.page(t, in, 3)
	if !slices.Contains(page.Excluded, analyticsExclusion{"legacy_unrecognized_answer", 1}) ||
		!slices.Contains(page.Excluded, analyticsExclusion{"invalidated", 1}) || len(page.Warnings) == 0 ||
		page.Total != 2 || page.Items[0].Selection.ID != option {
		t.Fatal("не разделены исторические ответы и исключения", page)
	}
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"skipped": 0})
	checkAnalyticsRate(t, page.Items[0].Metrics, "choice_rate", 2, 3, "66.6666666666666667")
	in.Filters.Validity = "invalidated"
	c.page(t, in, 1)

	var id, owner string
	var end time.Time
	if err := pool.QueryRow(ctx, `SELECT id::text,collaborator_id::text,next_timeout_at FROM test_assignments
		WHERE assignment_key='active'`).Scan(&id, &owner, &end); err != nil {
		t.Fatal(err)
	}
	store := pgAttemptStore{pool: pool, now: func() time.Time { return end }}
	if _, err := store.state(ctx, owner, id); err != nil {
		t.Fatal(err)
	}
	in.Filters.Validity = ""
	checkAnalyticsRate(t, c.page(t, in, 4).Items[0].Metrics, "choice_rate", 3, 4, "75")
}

func testDistributionPublications(t *testing.T, c analyticsClient, db portalPlayDB) {
	f := newPortalReader(t, db.ctx, db.pool)
	s := analyticsSingle(t)
	item := &s.Sections[0].Items[0]
	in := distributionRequest(f.testID, *item)
	for i, points := range []testNumber{"1.25", "3.75", "5"} {
		if i == 2 {
			item.QuestionRevision++
			item.Question.Revision++
			item.Question.Data.Answers[0].(*choiceAnswer).Text = "Новая подпись"
		}
		s.Test.Revision++
		item.Points, item.EffectivePoints = &points, questionPoints(points)
		v := f.publish(t, s, i+1)
		startResultPlayer(t, f, v, f.now).send(t, finishStep([]string{wrongChoice, rightChoice, rightChoice}[i]))
	}
	page := c.page(t, in, 2)
	checkAnalyticsRate(t, page.Items[0].Metrics, "choice_rate", 1, 2, "50")
	in.Filters.QuestionRevision++
	latest := c.page(t, in, 1)
	if page.Items[0].Label == "Новая подпись" || latest.Items[0].Label != "Новая подпись" {
		t.Fatal("подпись не соответствует редакции")
	}
	// Два разных набора вариантов с одинаковой редакцией нельзя объединить.
	s.Test.Revision++
	item.Question.Data.Answers[1].(*choiceAnswer).ID = answerID3
	v := f.publish(t, s, 4)
	startResultPlayer(t, f, v, f.now).send(t, finishStep(rightChoice))
	w := c.request(c.ctx, "POST", analyticsReportPath, builderJSON(t, in))
	checkQuestionHTTPError(t, w, 500, analyticsInvalidData, "")
	in.Filters.TestVersionIDs = []string{v.ID}
	c.page(t, in, 1)
}

func TestAnalyticsDistributionPages(t *testing.T) {
	d := answerDistribution{answered: 4, choices: 5, bins: []string{"1", "2", "3"}, counts: map[int]int64{
		0: 2, 2: 4, 4: 2, 5: 2, 7: 2,
	}}
	for _, tc := range []struct {
		field, dir string
		order      []int
	}{
		{"answer", "desc", []int{7, 6, 5, 4, 3, 2, 1, 0}},
		{"choices", "asc", []int{1, 3, 0, 4, 2, 5, 6, 7}},
		{"choice_rate", "desc", []int{2, 0, 4, 1, 3, 5, 6, 7}},
		{"bin_count", "asc", []int{6, 5, 7, 0, 1, 2, 3, 4}},
		{"bin_rate", "desc", []int{5, 7, 6, 0, 1, 2, 3, 4}},
	} {
		for offset := range tc.order {
			in := analyticsRequest{Sort: &analyticsSort{tc.field, tc.dir}, Offset: offset, Limit: 3}
			want := tc.order[offset:min(offset+3, len(tc.order))]
			if got := d.page(in); !slices.Equal(got, want) {
				t.Errorf("%s %s, смещение %d: %v вместо %v", tc.field, tc.dir, offset, got, want)
			}
		}
	}
}

func TestAnalyticsDistributionUngraded(t *testing.T) {
	d := answerDistribution{basis: "assigned_at", counts: make(map[int]int64)}
	d.init(*gradingItems(t)[questionGapFill])
	d.add(&testAnswer{Text: "  Эталон  с пробелами "}, nil)
	var out analyticsResponse[analyticsGroup]
	d.summary(&out, 0)
	checkAnalyticsCounts(t, out.Totals, map[analyticsMetricID]int{"answered": 1, "ungraded": 1, "correct": 0, "incorrect": 0})
	checkAnalyticsRate(t, d.group(1).Metrics, "bin_rate", 1, 1, "100")
}
