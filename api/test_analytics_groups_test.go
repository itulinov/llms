package main

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func analyticsGrouped(report analyticsReport, testID string) analyticsRequest {
	in := analyticsReportRequest(report)
	in.Filters.TestIDs = []string{testID}
	return in
}

func testAnalyticsGroups(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	author, editor := versionAdmins(t, ctx, pgTestStore{pool})
	db := portalPlayDB{ctx, pool, author}
	db.admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	client := analyticsClient{editor, ctx}
	client.handler = analyticsHandler(pool, pgAuthStore{pool})
	t.Run("Transfer", func(t *testing.T) {
		in := analyticsGrouped(analyticsSubdivisions, testAnalyticsTransfer(t, db))
		in.Sort = &analyticsSort{"name", "asc"}
		page := client.page(t, in, 10)
		if page.Total != 2 || page.Items[0].Label != "А" || page.Items[1].Label != "Б" {
			t.Fatal("утрачено подразделение первого запуска")
		}
		for i, n := range []int{1, 9} {
			row := page.Items[i]
			if row.StaffSource != "snapshot" || row.Selection.ID == "" {
				t.Fatal("нет UUID или происхождения названия")
			}
			checkAnalyticsCounts(t, row.Metrics, map[analyticsMetricID]int{"recipients": n, "completed_recipients": n, "participants": n, "passed_participants": 1})
		}
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"recipients": 9, "completed_recipients": 9, "participants": 9, "passed_participants": 1, "results": 10, "reassigned": 1})
		checkAnalyticsRate(t, page.Totals, "participant_rate", 9, 9, "100")
		checkAnalyticsRate(t, page.Totals, "passed_rate", 2, 10, "20")
		checkResultValues(t, page.Totals, 1, "count", map[analyticsMetricID]string{"passed_participants": "1"})
		checkResultValues(t, page.Totals, 9, "count", map[analyticsMetricID]string{"results_per_participant": "1.1111111111111111"})
		in.Report, in.Sort, in.Limit = analyticsEmployees, &analyticsSort{"results", "desc"}, 1
		page = client.page(t, in, 10)
		if page.Total != 9 || len(page.Items) != 1 {
			t.Fatal("неверная страница сотрудников")
		}
		checkAnalyticsCounts(t, page.Items[0].Metrics, map[analyticsMetricID]int{"results": 2, "participants": 1})
		for _, field := range []string{"assigned", "completed_recipients", "participant_rate"} {
			in.Sort.Field = field
			client.page(t, in, 10)
		}
		in.Offset = 10
		page = client.page(t, in, 10)
		if page.Total != 9 || len(page.Items) != 0 {
			t.Fatal("утрачены итоги после последней страницы")
		}
		checkAnalyticsRate(t, page.Totals, "passed_rate", 2, 10, "20")
	})
	t.Run("Lifecycle", func(t *testing.T) {
		reader := resultReader{editor, ctx}
		reader.handler = resultHandler(pool, pgAuthStore{pool})
		in := analyticsGrouped(analyticsTests, testAnalyticsLifecycle(t, db, reader))
		page := client.page(t, in, 9)
		if page.Total != 1 {
			t.Fatal("публикации не объединены в тест")
		}
		checkAnalyticsCounts(t, page.Items[0].Metrics, map[analyticsMetricID]int{
			"participants": 3, "completed_recipients": 4, "open_recipients": 3, "overdue_recipients": 1,
			"passed_participants": 1, "results": 3, "launches": 7, "active_attempts": 1, "cancelled_attempts": 1, "completed_attempts": 5,
		})
		checkAnalyticsRate(t, page.Totals, "participant_rate", 3, 8, "37.5")
		checkAnalyticsRate(t, page.Totals, "invalidated_rate", 1, 4, "25")
		in.Filters.Validity = "invalidated"
		checkAnalyticsCounts(t, client.page(t, in, 9).Totals, map[analyticsMetricID]int{"participants": 1, "results": 1})
		in.Filters.Availability = []string{"waiting_next_attempt"}
		checkAnalyticsCounts(t, client.page(t, in, 1).Totals, map[analyticsMetricID]int{"participants": 0, "between_attempts": 1})
	})
	t.Run("Empty", func(t *testing.T) {
		for _, report := range []analyticsReport{analyticsEmployees, analyticsPublications} {
			page := client.page(t, analyticsGrouped(report, answerID1), 0)
			if page.Total != 0 || len(page.Items) != 0 {
				t.Fatal("появилась группа без исходных записей")
			}
			checkAnalyticsRate(t, page.Totals, "participant_rate", 0, 0, "")
			checkResultValues(t, page.Totals, 0, "count", map[analyticsMetricID]string{"results_per_participant": ""})
		}
	})
	t.Run("Events", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		s := analyticsSingle(t)
		p := startResultPlayer(t, f, f.publish(t, s, 1), f.now)
		p.now = f.now.Add(3 * time.Second)
		p.send(t, finishStep(rightChoice))
		in := analyticsGrouped(analyticsTests, f.testID)
		in.Period = &analyticsPeriod{"event", f.now, p.now}
		first := client.page(t, in, 0)
		checkAnalyticsCounts(t, first.Totals, map[analyticsMetricID]int{"completed": 0, "results": 0, "launches": 1})
		in.Period = &analyticsPeriod{"event", p.now, p.now.Add(time.Microsecond)}
		second := client.page(t, in, 0)
		checkAnalyticsCounts(t, second.Totals, map[analyticsMetricID]int{"completed": 1, "completed_recipients": 1, "results": 1, "launches": 0})
		for id, want := range map[analyticsMetricID]string{"completed": "finished_at", "expired": "due_at", "results": "finished_at", "launches": "attempt_started_at"} {
			if got := findAnalyticsMetric(t, second.Totals, id).Basis; got != want {
				t.Errorf("основание %s: %s", id, got)
			}
		}
	})
	t.Run("Repeated", func(t *testing.T) {
		p := db.readmePlayer(t, false)
		in := analyticsGrouped(analyticsEmployees, p.testID)
		in.AttemptScope = "credited"
		credited := client.page(t, in, 1)
		counts := map[analyticsMetricID]int{
			"launches": 2, "completed_attempts": 2, "retries": 1, "credited": 1, "uncredited": 0, "submitted": 1, "worsened": 1,
		}
		checkAnalyticsCounts(t, credited.Totals, counts)
		checkAnalyticsCounts(t, credited.Items[0].Metrics, counts)
		checkResultValues(t, credited.Totals, 1, "seconds", map[analyticsMetricID]string{"attempts_duration": "10"})
		checkResultValues(t, credited.Totals, 1, "percentage_points", map[analyticsMetricID]string{"average_change": "-100"})
		in.Selection = &credited.Items[0].Selection
		if d := client.details(t, in, "submitted", "records"); d.Total != 1 || len(d.Items) != 1 || d.Items[0].AttemptNumber != 1 {
			t.Error("в детализации завершений по команде должна остаться только первая, засчитанная попытка")
		}
		if d := client.details(t, in, "uncredited", "records"); d.Total != 0 || len(d.Items) != 0 {
			t.Error("в режиме зачёта в детализацию попала незасчитанная попытка")
		}
		in.Selection = nil
		in.AttemptScope = "all_completed"
		checkAnalyticsCounts(t, client.page(t, in, 1).Totals, map[analyticsMetricID]int{
			"launches": 2, "retries": 1, "credited": 1, "uncredited": 1, "submitted": 2,
		})
		in.Filters.Credited = analyticsPtr(false)
		in.Filters.QuestionTypes = []string{string(questionGapFill)}
		page := client.page(t, in, 1)
		checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"results": 1, "launches": 1, "retries": 1, "retried_assignments": 1,
			"credited": 0, "uncredited": 1, "first_passed": 1, "worsened": 1, "submitted": 1})
		for _, id := range []analyticsMetricID{"launches", "uncredited", "submitted"} {
			d := client.details(t, in, id, "records")
			if d.Total != 1 || len(d.Items) != 1 || d.Items[0].AttemptNumber != 2 {
				t.Fatalf("%s: в детализации должна остаться только вторая, незасчитанная попытка", id)
			}
		}
		checkAnalyticsRate(t, page.Totals, "retried_rate", 1, 1, "100")
		checkResultValues(t, page.Totals, 1, "seconds", map[analyticsMetricID]string{"total_duration": "5", "attempts_duration": "10", "calendar_duration": "70"})
		checkResultValues(t, page.Totals, 1, "percentage_points", map[analyticsMetricID]string{"average_change": "-100"})
	})
	t.Run("Staff", func(t *testing.T) { testAnalyticsStaff(t, db, client) })
	t.Run("SameTime", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		v := f.publish(t, analyticsSingle(t), 1)
		f.exec(t, "UPDATE collaborators SET lastname='Первая',firstname='Анна' WHERE id=$1", f.owner)
		a := startResultPlayer(t, f, v, f.now)
		a.send(t, finishStep(rightChoice))
		f.exec(t, "UPDATE collaborators SET lastname='Вторая' WHERE id=$1", f.owner)
		b := startResultPlayer(t, f, v, f.now)
		b.send(t, finishStep(wrongChoice))
		want := "Первая Анна"
		if b.id > a.id {
			want = "Вторая Анна"
		}
		g := client.page(t, analyticsGrouped(analyticsEmployees, f.testID), 2).Items[0]
		if g.Label != want {
			t.Fatalf("при равном времени ожидалось %s, получено %s", want, g.Label)
		}
	})
	t.Run("Publications", func(t *testing.T) {
		ids := testAnalyticsScores(t, db)
		in := analyticsReportRequest(analyticsPublications)
		in.Filters.TestVersionIDs = ids
		in.Limit, in.Offset = 1, 1
		page := client.page(t, in, 6)
		if page.Total != 4 || len(page.Items) != 1 {
			t.Fatal("неверная страница публикаций")
		}
		g := page.Items[0]
		if g.Selection.ID != ids[1] || g.PreviousVersion != 1 || g.Version != 2 || g.PublishedAt == nil ||
			g.TestID == "" || g.ResultPolicy == "" || g.PassingMode == "" || g.MinPossibleScore != "20.0000" ||
			g.MaxPossibleScore != "20.0000" || !g.LimitedComparability || len(page.Warnings) == 0 {
			t.Fatal("нет данных о сравнении версий с разными максимумами")
		}
		checkAnalyticsCounts(t, g.Metrics, map[analyticsMetricID]int{"results_change": 0})
		checkResultValues(t, g.Metrics, 1, "percentage_points", map[analyticsMetricID]string{"average_percent_change": "-30", "passed_rate_change": "-100"})
		checkResultValues(t, g.Metrics, 1, "seconds", map[analyticsMetricID]string{"average_duration_change": "0"})
		in.Sort, in.Offset = &analyticsSort{"results_change", "desc"}, 0
		g = client.page(t, in, 6).Items[0]
		if g.Version != 4 || g.PreviousVersion != 3 || findAnalyticsMetric(t, g.Metrics, "passed_rate_change").Value != nil {
			t.Fatal("диагностику сравнили как нулевую успешность")
		}
		checkAnalyticsCounts(t, g.Metrics, map[analyticsMetricID]int{"results_change": 2})
		in.Filters.Outcomes = []string{"passed"}
		in.Sort = nil
		checkHiddenRate(t, client.page(t, in, 6), "passed_rate_change")
	})
	t.Run("Conditions", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		s := analyticsSingle(t)
		f.publish(t, s, 1)
		s.Test.Name = "Только переименование"
		f.publish(t, s, 2)
		s.Test.PassingPercent = analyticsPtr(testNumber("42"))
		f.publish(t, s, 3)
		s.Test.Data.Attempts.ResultPolicy = "last"
		f.publish(t, s, 4)
		s.Sections[0].SelectionMode, s.Sections[0].SelectionCount = "random", analyticsPtr(1)
		f.publish(t, s, 5)
		s.Test.PassingPercent = analyticsPtr(testNumber("42.00"))
		f.publish(t, s, 6)
		in := analyticsGrouped(analyticsPublications, f.testID)
		in.Sort = &analyticsSort{"version", "desc"}
		page := client.page(t, in, 0)
		if page.Total != 6 || len(page.Warnings) != 3 {
			t.Fatalf("сравнение условий: %v", page.Warnings)
		}
		for _, g := range page.Items {
			if g.LimitedComparability != (g.Version >= 3 && g.Version <= 5) {
				t.Errorf("неверное предупреждение у версии %d", g.Version)
			}
		}
		s.Test.Data.Attempts.ResultPolicy = "unknown"
		bad := f.publish(t, s, 7)
		in.Filters.TestVersionIDs = []string{bad.ID}
		w := client.request(ctx, "POST", analyticsReportPath, builderJSON(t, in))
		checkQuestionHTTPError(t, w, 500, analyticsInvalidData, "")
	})
	t.Run("Restore", func(t *testing.T) { testAnalyticsRestoredVersion(t, db, client, author, editor) })
}

func testAnalyticsStaff(t *testing.T, db portalPlayDB, c analyticsClient) {
	f := newPortalReader(t, db.ctx, db.pool)
	v := f.publish(t, analyticsSingle(t), 1)
	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Завод')")
	sub := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Цех',$1)", org)
	const pos = "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)"
	one := f.insert(t, pos, sub, f.owner)
	f.exec(t, "UPDATE collaborators SET lastname='Петрова', firstname='Анна' WHERE id=$1", f.owner)
	startResultPlayer(t, f, v, f.now.Add(-time.Hour)).send(t, finishStep(rightChoice))
	two := f.insert(t, pos, sub, f.owner)
	f.exec(t, "UPDATE collaborators SET main_position_id=$2, lastname='Соколова' WHERE id=$1", f.owner, two)
	f.exec(t, "UPDATE orgs SET name='Фабрика' WHERE id=$1", org)
	startResultPlayer(t, f, v, f.now).send(t, finishStep(wrongChoice))
	f.exec(t, "UPDATE orgs SET name='Холдинг' WHERE id=$1", org)
	f.exec(t, "UPDATE collaborators SET lastname='Новая',is_dismiss=true WHERE id=$1", f.owner)
	f.assign(t, v, f.now)
	analyticsPeer(t, f, 1).assign(t, v, f.now)
	in := analyticsGrouped(analyticsPositions, f.testID)
	in.Sort = &analyticsSort{"name", "desc"}
	page := c.page(t, in, 4)
	items := page.Items
	if len(items) != 3 || items[0].Label != "Мастер" || items[1].Label != "Мастер" || items[0].Selection.ID >= items[1].Selection.ID ||
		!items[2].Selection.Missing || items[2].Label != "Нет данных" {
		t.Fatal("слились одноимённые должности или потеряна группа без должности")
	}
	// В обеих строках SQL key равен NULL. Общий итог и группа без должности
	// должны получить каждый свои счётчики выдачи, попыток и результатов.
	checkAnalyticsCounts(t, page.Totals, map[analyticsMetricID]int{"assigned": 4, "launches": 2, "results": 2})
	checkAnalyticsCounts(t, items[2].Metrics, map[analyticsMetricID]int{"assigned": 1, "launches": 0, "results": 0})
	checkAnalyticsRate(t, page.Totals, "passed_rate", 1, 2, "50")
	checkAnalyticsRate(t, items[2].Metrics, "passed_rate", 0, 0, "")
	in.Filters.PositionIDs = []string{one}
	checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"passed": 1})
	in.Filters.PositionIDs = nil
	in.Filters.Missing = []string{"position_id"}
	checkAnalyticsRate(t, c.page(t, in, 1).Totals, "participant_rate", 0, 1, "0")
	in.Filters.Missing = nil
	in.Filters.CollaboratorIDs = []string{f.owner}
	for _, tc := range []struct {
		report            analyticsReport
		current, snapshot string
	}{
		{analyticsEmployees, "Новая Анна", "Соколова Анна"}, {analyticsOrganizations, "Холдинг", "Фабрика"},
	} {
		in.Report = tc.report
		in.Filters.StaffSources = nil
		g := c.page(t, in, 3).Items[0]
		if g.Label != tc.current || g.StaffSource != "current" {
			t.Fatalf("текущее название: %q", g.Label)
		}
		req := in
		req.Sort = &analyticsSort{"started_at", "asc"}
		req.Selection = &g.Selection
		rows := c.details(t, req, "assigned", "records").Items
		if len(rows) != 3 || rows[0].StaffSource != "snapshot" || rows[0].StaffLabel == tc.snapshot ||
			rows[0].StaffLabel == "" || rows[1].StaffLabel != tc.snapshot || rows[2].StaffSource != "current" || rows[2].StaffLabel != tc.current {
			t.Fatalf("потеряна история кадровой группы %s", in.Report)
		}
		in.Filters.StaffSources = []string{"snapshot"}
		g = c.page(t, in, 2).Items[0]
		if g.Label != tc.snapshot || g.StaffSource != "snapshot" {
			t.Fatalf("последнее историческое название: %q", g.Label)
		}
	}

	// После переноса ветки первый запуск принадлежит прежней организации,
	// а не начатая выдача использует новое место работы.
	other := f.insert(t, "INSERT INTO orgs(name) VALUES ('Новая организация')")
	parent := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Головной отдел',$1)", other)
	f.exec(t, "UPDATE subdivisions SET org_id=$1,parent_id=$2 WHERE id=$3", other, parent, sub)
	in.Filters.StaffSources = nil
	in.Filters.OrgIDs = []string{other}
	checkAnalyticsCounts(t, c.page(t, in, 1).Totals, map[analyticsMetricID]int{"started": 0, "participants": 0})
	in.Filters.OrgIDs = []string{org}
	checkAnalyticsCounts(t, c.page(t, in, 2).Totals, map[analyticsMetricID]int{"participants": 1, "results": 2})
	in.Filters.OrgIDs = nil
	in.Filters.SubdivisionIDs = []string{parent}
	c.page(t, in, 0)
	in.Filters.SubdivisionIDs = []string{sub}
	c.page(t, in, 3)

}

func testAnalyticsRestoredVersion(t *testing.T, db portalPlayDB, c analyticsClient, author, editor questionAdmin) {
	ctx := db.ctx
	card, q := singleSnapshotTest(t, ctx, pgTestStore{db.pool}, author)
	first := publishForRestore(t, ctx, author, card, card.ID)
	f := newPortalReader(t, ctx, db.pool)
	startResultPlayer(t, f, first, f.now).send(t, finishStep(`{"text":"Ошибка"}`))
	in := analyticsGrouped(analyticsPublications, card.ID)
	before := c.page(t, in, 1).Items[0]
	q.Content, q.DefaultPoints, q.Data = ptr("Изменённое условие"), "18.1250", []byte(gapDocumentV2)
	editor.save(t, ctx, q)
	current := getBuilderCard(t, ctx, author, card.ID)
	current.Name = "Изменённый тест"
	current = putBuilderCard(t, ctx, author, current)
	second := publishForRestore(t, ctx, author, &current, first.ID)
	third := questionResult[testPublication](t, restoreRequest(editor, card.ID, 1, 2, answerID1)(ctx), 201)
	rows := c.page(t, in, 1).Items
	if len(rows) != 3 || !reflect.DeepEqual(before, rows[0]) || rows[1].Selection.ID != second.ID || rows[2].Selection.ID != third.ID || rows[2].Label != before.Label ||
		rows[2].PreviousVersion != 2 || !rows[1].LimitedComparability || !rows[2].LimitedComparability {
		t.Fatal("изменена статистика или потеряна публикация без наблюдений")
	}
	checkAnalyticsCounts(t, rows[1].Metrics, map[analyticsMetricID]int{"results": 0, "results_change": -1})
	for _, id := range []analyticsMetricID{"average_percent_change", "average_duration_change", "passed_rate_change"} {
		if findAnalyticsMetric(t, rows[1].Metrics, id).Value != nil {
			t.Fatalf("%s без наблюдений", id)
		}
	}
	in.Filters.TestVersionIDs = []string{first.ID, third.ID}
	rows = c.page(t, in, 1).Items
	if len(rows) != 2 || rows[1].PreviousVersion != 1 || rows[1].LimitedComparability {
		t.Fatal("одинаковые условия исходной и восстановленной публикаций не распознаны")
	}
}

func testAnalyticsOptions(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	reader, db := resultClients(t, ctx, pool)
	c := analyticsClient{reader.questionAdmin, ctx}
	c.handler = analyticsHandler(pool, pgAuthStore{pool})
	f := newPortalReader(t, ctx, pool)
	s := analyticsSingle(t)
	s.Test.Name, s.Test.Code = "Архивный тест", ptr("КОД%_1")
	s.Sections[0].Items[0].Question.Title = "Исторический вопрос"
	v := f.publish(t, s, 1)
	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Верфь')")
	sub := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Сборка',$1)", org)
	f.insert(t, "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)", sub, f.owner)
	f.exec(t, "UPDATE collaborators SET lastname='Соколова', firstname='Ирина' WHERE id=$1", f.owner)
	startResultPlayer(t, f, v, f.now).send(t, finishStep(wrongChoice))
	f.exec(t, "UPDATE collaborators SET lastname='Петрова', is_dismiss=true WHERE id=$1", f.owner)
	f.exec(t, "UPDATE subdivisions SET name='Новый цех' WHERE id=$1", sub)
	f.assign(t, v, f.now)
	peer := analyticsPeer(t, f, 1)
	f.exec(t, "UPDATE collaborators SET lastname='Соколова', firstname='Ирина' WHERE id=$1", peer.owner)
	peer.assign(t, v, f.now)
	second := analyticsSingle(t)
	second.Test.Name = "Вторая публикация"
	second.Sections[0].Items[0].QuestionRevision++
	second.Sections[0].Items[0].Question.Revision++
	f.publish(t, second, 2)
	history := assignmentRaces{ctx: db.ctx, pool: db.pool}
	before := history.history(t)
	in := analyticsRequest{Filters: analyticsFilters{TestIDs: []string{f.testID}}}
	page := func(report analyticsReport, q string, total int64) []analyticsOption {
		t.Helper()
		in.Report, in.Q = report, q
		w := c.request(ctx, "POST", analyticsOptionsPath, builderJSON(t, in))
		out := questionResult[analyticsResponse[analyticsOption]](t, w, 200)
		checkBuilderJSON(t, out, w.Body.String())
		if out.Total != total || out.ServerTime.IsZero() || out.Report != report || out.Items == nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("неверные варианты %s: %s", report, w.Body)
		}
		for _, secret := range []string{c.login, f.client.login, "answer", "feedback", "explanation"} {
			if strings.Contains(w.Body.String(), secret) {
				t.Fatalf("посторонние данные в %s", report)
			}
		}
		return out.Items
	}
	in.Limit = 1
	first := page(analyticsEmployees, "  соколова ", 2)[0]
	in.Offset = 1
	last := page(analyticsEmployees, "СОКОЛОВА", 2)[0]
	if first.ID >= last.ID || first.Name != "Соколова Ирина" || last.Name != first.Name {
		t.Fatal("нестабильная страница однофамильцев")
	}
	in.Offset = 2
	if len(page(analyticsEmployees, "Соколова", 2)) != 0 {
		t.Fatal("лишняя страница")
	}
	in.Offset, in.Limit = 0, 0
	in.Filters.StaffSources = []string{"snapshot"}
	if o := page(analyticsEmployees, "", 1)[0]; o.ID != f.owner || o.StaffSource != "snapshot" || o.Name != "Соколова Ирина" {
		t.Fatal(o)
	}
	page(analyticsPositions, "мастер", 1)
	page(analyticsOrganizations, "верфь", 1)
	page(analyticsSubdivisions, "сборка", 1)
	in.Filters.StaffSources = nil
	page(analyticsSubdivisions, "новый цех", 1)
	page(analyticsEmployees, "петрова", 1)
	page(analyticsTests, "изменённая карточка", 0)
	if o := page(analyticsTests, "%_", 1)[0]; o.ID != f.testID || o.Name != "Архивный тест" || o.TestCode != "КОД%_1" {
		t.Fatal(o)
	}
	if o := page(analyticsPublications, "архив", 1)[0]; o.ID != v.ID || o.Version != 1 || o.TestID != f.testID || o.PublishedAt == nil {
		t.Fatal(o)
	}
	page(analyticsPublications, "", 2)
	page(analyticsSections, "", 1)
	page(analyticsQuestions, "", 2)
	if o := page(analyticsQuestions, "исторический", 1)[0]; o.ID != s.Sections[0].Items[0].QuestionID || o.Revision != s.Sections[0].Items[0].QuestionRevision {
		t.Fatal(o)
	}
	in.Filters.CollaboratorIDs = []string{f.owner}
	page(analyticsPublications, "", 1)
	in.Period = &analyticsPeriod{"assigned_at", f.now.Add(time.Hour), f.now.Add(2 * time.Hour)}
	in.Timezone = "UTC"
	page(analyticsPublications, "", 0)
	in.Period = &analyticsPeriod{"event", f.now, f.now.Add(time.Microsecond)}
	in.Filters.StaffSources = []string{"snapshot"}
	page(analyticsTests, "", 1)
	page(analyticsQuestions, "", 1)
	in.Period.Basis = "finished_at"
	page(analyticsSections, "", 1)
	in.Period.Basis = "invalidated_at"
	page(analyticsQuestions, "", 0)
	in.Period.Basis = "assigned_at"
	in.Filters.TestVersionIDs = []string{answerID1}
	checkQuestionHTTPError(t, c.request(ctx, "POST", analyticsOptionsPath, builderJSON(t, in)), 400, analyticsValidationFailed, "filters.test_version_ids")
	checkQuestionHTTPError(t, c.request(ctx, "POST", analyticsOptionsPath, []byte(`{"report":"results"}`)), 400, analyticsValidationFailed, "report")
	denied := analyticsHandler(pool, &fakeStore{u: user{Role: "employee"}})
	checkPlayError(t, questionRequest(denied, "POST", analyticsOptionsPath, `{"report":"employees"}`), 403, map[string]string{"error": "Forbidden"})
	f.client.handler = c.handler
	checkPlayError(t, f.client.request(ctx, "POST", analyticsOptionsPath, builderJSON(t, in)), 401, map[string]string{"error": "Unauthorized"})
	if history.history(t) != before {
		t.Fatal("справочник изменил историю")
	}
}
