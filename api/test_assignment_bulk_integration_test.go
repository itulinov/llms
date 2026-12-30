package main

import (
	"context"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type bulkFixture struct {
	recipientFixture
	admin questionAdmin
	in    assignmentPreviewInput
}

func testPostgresAssignmentBulk(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, admin := versionAdmins(t, ctx, store)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	for _, tc := range []struct {
		name string
		run  func(bulkFixture, *testing.T)
	}{
		{"PreviewAndReplay", bulkFixture.testPreviewAndReplay},
		{"ManyPages", bulkFixture.testManyPages},
		{"Empty", bulkFixture.testEmpty},
		{"Replacement", bulkFixture.testReplacement},
		{"Locks", bulkFixture.testLocks},
		{"Rollback", bulkFixture.testRollback},
	} {
		t.Run(tc.name, func(t *testing.T) {
			card, _ := singleSnapshotTest(t, ctx, store, author)
			card.Status = "active"
			saved := putBuilderCard(t, ctx, author, *card)
			v := publishForRestore(t, ctx, author, &saved, saved.ID)
			in := assignmentPreviewInput{TestID: v.TestID, assignmentVersion: assignmentVersion{v.ID, v.Version}}
			in.IncludeDescendants = true
			tc.run(bulkFixture{recipientFixture{ctx, pool, v.TestID}, admin, in}, t)
		})
	}
}

func (f bulkFixture) person(t *testing.T) string {
	t.Helper()
	return f.insert(t, "INSERT INTO collaborators(lastname) VALUES ('Получатель')")
}

func (f bulkFixture) unit(t *testing.T) string {
	t.Helper()
	org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Филиал')")
	return f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Группа',$1)", org)
}

func (f bulkFixture) preview(t *testing.T, query string) assignmentPreview {
	t.Helper()
	w := assignmentPost(t, f.admin, "/bulk-preview"+query, "", f.in)(f.ctx)
	page := questionResult[assignmentPreview](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if !assignmentPreviewDigest.MatchString(page.PreviewRevision) || page.Items == nil {
		t.Fatalf("неверный расчёт: %s", w.Body)
	}
	return page
}

func (f bulkFixture) request(page assignmentPreview) assignmentBulkInput {
	return assignmentBulkInput{f.in, page.PreviewRevision, page.Counts.Recipients}
}

func (f bulkFixture) confirm(t *testing.T, in assignmentBulkInput) func(context.Context) *httptest.ResponseRecorder {
	t.Helper()
	return assignmentPost(t, f.admin, "/bulk", f.testID, in)
}

func (f bulkFixture) unchanged(t *testing.T) {
	t.Helper()
	checkAttemptRows(t, f.ctx, f.pool, `SELECT NOT EXISTS (SELECT FROM test_assignments
		WHERE test_id=$1 AND creation_operation_id IS NOT NULL)
		AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE idempotency_key=$1)`, f.testID)
}

func (f bulkFixture) legacy(t *testing.T, person string) string {
	t.Helper()
	return f.insert(t, `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,
		source_type,creation_method,assignment_key) VALUES ($1,$2,$3,'api','api',gen_random_uuid()::text)`,
		f.testID, f.in.TestVersionID, person)
}

func (f bulkFixture) testPreviewAndReplay(t *testing.T) {
	first, repeat, manual, dismissed, open := f.person(t), f.person(t), f.person(t), f.person(t), f.person(t)
	unit := f.unit(t)
	f.exec(t, "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)", unit, first)
	f.exec(t, "UPDATE collaborators SET is_dismiss=true WHERE id=$1", dismissed)
	f.legacy(t, open)
	previous := f.legacy(t, repeat)
	f.exec(t, `UPDATE test_assignments SET status='cancelled',finished_at=now(),finish_reason='cancelled' WHERE id=$1`, previous)
	from := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
	due := from.Add(24 * time.Hour)
	limit := 1200
	f.in.assignmentPeriod = assignmentPeriod{&from, &due, &limit}
	f.in.CollaboratorIDs = []string{repeat, first, manual, open, dismissed, first}
	f.in.SubdivisionIDs = []string{unit}
	f.in.ExcludedCollaboratorIDs = []string{manual}
	initial := f.preview(t, "")
	want := assignmentCounts{Matches: 6, Unique: 5, Duplicates: 1, Dismissed: 1, Unfinished: 1,
		Previous: 1, First: 1, Recipients: 1}
	if initial.Counts != want {
		t.Fatalf("повторная выдача по умолчанию: %+v", initial.Counts)
	}
	f.in.IncludeReassignments = true
	page := f.preview(t, "?limit=2")
	want.Reassignments, want.Recipients = 1, 2
	if page.Counts != want || page.Total != 5 || len(page.Items) != 2 || page.PreviewRevision == initial.PreviewRevision {
		t.Fatalf("первая страница: %+v", page)
	}

	// Перестановка UUID, смена регистра и удаление дубликата не меняют расчёт.
	f.in.CollaboratorIDs = []string{dismissed, open, manual, strings.ToUpper(first), repeat}
	revision := "&preview_revision=" + strings.ToUpper(page.PreviewRevision)
	next := f.preview(t, "?limit=3&offset=2"+revision)
	all := append(page.Items, next.Items...)
	if next.Counts != want || next.Total != 5 || len(all) != 5 || next.PreviewRevision != page.PreviewRevision ||
		!reflect.DeepEqual(all, f.preview(t, "?decision=all").Items) {
		t.Fatal("страницы не соответствуют полной выборке")
	}
	for i, person := range all {
		if i > 0 && person.CollaboratorID <= all[i-1].CollaboratorID {
			t.Fatal("нарушен порядок получателей")
		}
	}
	selected := f.preview(t, "?decision=recipients"+revision)
	excluded := f.preview(t, "?decision=excluded"+revision)
	if selected.Total != 2 || excluded.Total != 3 || len(selected.Items) != 2 || len(excluded.Items) != 3 ||
		selected.Counts != want || excluded.Counts != want || len(f.preview(t, "?offset=5"+revision).Items) != 0 {
		t.Fatal("фильтрация изменила итоговые счётчики или неверно применила границы страницы")
	}
	for _, person := range selected.Items {
		if person.Decision != map[string]string{first: "first", repeat: "reassign"}[person.CollaboratorID] ||
			person.ExclusionReason != nil || person.CanLogin {
			t.Fatalf("неверное решение: %+v", person)
		}
	}
	reasons := map[string]string{manual: "excluded_by_admin", open: "test_assignment_already_exists", dismissed: "test_assignment_employee_dismissed"}
	for _, person := range excluded.Items {
		if person.Decision != "excluded" || person.ExclusionReason == nil || *person.ExclusionReason != reasons[person.CollaboratorID] {
			t.Fatalf("неверная причина исключения: %+v", person)
		}
	}
	f.unchanged(t)

	in := f.request(page)
	create := f.confirm(t, in)
	w := create(f.ctx)
	result := questionResult[assignmentBulkResult](t, w, 201)
	checkBuilderJSON(t, result, w.Body.String())
	if !questionUUID.MatchString(result.OperationID) || result.CreatedCount != 2 || result.ExcludedCount != 3 {
		t.Fatalf("подтверждение: %s", w.Body)
	}
	checkAttemptRows(t, f.ctx, f.pool, `SELECT count(*)=2 AND count(DISTINCT a.assigned_at)=1
		AND bool_and(a.test_id=$1 AND a.test_version_id=$2 AND a.assigned_by=o.actor_account_id
			AND a.source_type='manual' AND a.creation_method='manual' AND a.status='assigned'
			AND a.available_from=$3 AND a.due_at=$4 AND a.time_limit_seconds=$5 AND a.revision=1
			AND a.assigned_at=a.created_at AND a.assigned_at=a.updated_at AND a.assigned_at<=o.created_at
			AND o.action='bulk_create' AND o.actor_login=$6 AND o.idempotency_key=$1 AND o.created_count=2
			AND o.data#>>'{after,time_limit_seconds}'='1200' AND o.data->>'excluded_count'='3')
		FROM test_assignments a JOIN test_assignment_operations o ON o.id=a.creation_operation_id WHERE o.id=$7`,
		f.testID, f.in.TestVersionID, from, due, limit, f.admin.login, result.OperationID)
	op := assignmentOperation{id: result.OperationID}
	for person, old := range map[string]string{first: "", repeat: previous} {
		checkAttemptRows(t, f.ctx, f.pool, `SELECT assignment_key=$3 AND coalesce(previous_assignment_id::text,'')=$4
			FROM test_assignments WHERE creation_operation_id=$1 AND collaborator_id=$2`, result.OperationID, person, op.assignmentKey(person), old)
	}

	// Ответ потерян. К моменту повтора изменились и сотрудник, и тест.
	f.exec(t, "UPDATE collaborators SET is_dismiss=true WHERE id=$1", first)
	f.exec(t, "UPDATE tests SET status='closed' WHERE id=$1", f.testID)
	slices.Reverse(in.CollaboratorIDs)
	replayed := f.confirm(t, in)(f.ctx)
	if repeated := questionResult[assignmentBulkResult](t, replayed, 201); repeated != result {
		t.Fatalf("потеряно подтверждение: %+v", repeated)
	}
	in.ExpectedCount++
	assignmentConflict(t, f.confirm(t, in)(f.ctx), "request_conflict", "")
	checkAttemptRows(t, f.ctx, f.pool, `SELECT count(*)=2 AND count(DISTINCT creation_operation_id)=1
		FROM test_assignments WHERE test_id=$1 AND creation_operation_id IS NOT NULL`, f.testID)
}

func (f bulkFixture) testManyPages(t *testing.T) {
	unit := f.unit(t)
	f.exec(t, `WITH people AS (
		INSERT INTO collaborators(lastname,is_dismiss)
		SELECT 'Сотрудник '||n,n%10=0 FROM generate_series(1,1000) n RETURNING id
	) INSERT INTO positions(name,subdivision_id,collaborator_id) SELECT 'Специалист',$1,id FROM people`, unit)
	f.in.SubdivisionIDs = []string{unit}
	page := f.preview(t, "?limit=100")
	if page.Total != 1000 || len(page.Items) != 100 || page.Counts.Recipients != 900 || page.Counts.Dismissed != 100 {
		t.Fatal(page.Counts)
	}
	// Изменение за пределами первой страницы сбрасывает редакцию всего расчёта.
	f.exec(t, `UPDATE collaborators SET lastname='Новая фамилия'
		WHERE id=(SELECT collaborator_id FROM positions
			WHERE subdivision_id=$1 ORDER BY collaborator_id DESC LIMIT 1)`, unit)
	assignmentConflict(t, f.confirm(t, f.request(page))(f.ctx), "preview_changed", "")
	f.unchanged(t)
	current := f.preview(t, "?limit=100")
	if !reflect.DeepEqual(page.Items, current.Items) || current.Counts != page.Counts {
		t.Fatal("изменился состав первой страницы")
	}
	result := questionResult[assignmentBulkResult](t, f.confirm(t, f.request(current))(f.ctx), 201)
	if result.CreatedCount != 900 || result.ExcludedCount != 100 {
		t.Fatal(result)
	}
	checkAttemptRows(t, f.ctx, f.pool, `SELECT count(DISTINCT a.collaborator_id)=900 AND bool_and(NOT c.is_dismiss)
		FROM test_assignments a JOIN collaborators c ON c.id=a.collaborator_id
		WHERE a.creation_operation_id=$1 AND a.test_id=$2`, result.OperationID, f.testID)
	client := scheduleClient{f.admin, f.ctx}
	filter := "operation_id=" + result.OperationID
	first := client.page(t, filter+"&limit=50", 900, 50)
	next := client.page(t, filter+"&limit=50&offset=50", 900, 50)
	if first[49].ID <= next[0].ID || !first[49].AssignedAt.Equal(next[0].AssignedAt) {
		t.Fatal("нарушен порядок между страницами массовой выдачи")
	}
	client.page(t, filter+"&limit=100&offset=850", 900, 50)
}

func (f bulkFixture) testEmpty(t *testing.T) {
	f.in.SubdivisionIDs = []string{f.unit(t)}
	empty := f.preview(t, "")
	if empty.Counts != (assignmentCounts{}) || empty.Total != 0 || len(empty.Items) != 0 {
		t.Fatalf("нашлись получатели пустого подразделения: %+v", empty)
	}
	in := f.request(empty)
	checkQuestionHTTPError(t, f.confirm(t, in)(f.ctx), 400, "test_assignment_validation_failed", "expected_count")
	in.ExpectedCount = 1
	assignmentConflict(t, f.confirm(t, in)(f.ctx), "preview_changed", "")

	f.in.CollaboratorIDs = []string{f.person(t)}
	f.in.ExcludedCollaboratorIDs = f.in.CollaboratorIDs
	excluded := f.preview(t, "?decision=recipients")
	if excluded.Counts.Unique != 1 || excluded.Counts.Recipients != 0 || excluded.Total != 0 || len(excluded.Items) != 0 {
		t.Fatalf("назначение исключённому сотруднику: %+v", excluded)
	}
	past := time.Now().Add(-time.Hour)
	f.in.DueAt = &past
	w := assignmentPost(t, f.admin, "/bulk-preview", "", f.in)(f.ctx)
	checkQuestionHTTPError(t, w, 400, "test_assignment_invalid_period", "due_at")
	f.unchanged(t)
}

func (f bulkFixture) testReplacement(t *testing.T) {
	unit := f.unit(t)
	one, two, stable := f.person(t), f.person(t), f.person(t)
	pos := f.insert(t, "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)", unit, one)
	f.in.SubdivisionIDs = []string{unit}
	f.in.CollaboratorIDs = []string{stable}
	before := f.preview(t, "?limit=1")
	f.exec(t, "UPDATE positions SET collaborator_id=$2 WHERE id=$1", pos, two)
	after := f.preview(t, "")
	if before.Counts.Recipients != 2 || before.Counts != after.Counts || before.PreviewRevision == after.PreviewRevision {
		t.Fatalf("замена сотрудника не отражена в редакции: %+v, %+v", before, after)
	}
	next := assignmentPost(t, f.admin, "/bulk-preview?offset=1&preview_revision="+before.PreviewRevision, "", f.in)
	assignmentConflict(t, next(f.ctx), "preview_changed", "")
	assignmentConflict(t, f.confirm(t, f.request(before))(f.ctx), "preview_changed", "")
	in := f.request(after)
	wrong := in
	wrong.ExpectedCount++
	assignmentConflict(t, f.confirm(t, wrong)(f.ctx), "preview_changed", "")
	wrong = in
	limit := 600
	wrong.TimeLimitSeconds = &limit
	assignmentConflict(t, f.confirm(t, wrong)(f.ctx), "preview_changed", "")
	wrong = in
	wrong.IncludeDescendants = false
	assignmentConflict(t, f.confirm(t, wrong)(f.ctx), "preview_changed", "")

	// Вторая должность в том же подразделении не меняет отображаемую
	// строку и число совпадений. Основание выдачи при этом изменилось.
	f.exec(t, "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)", unit, two)
	again := f.preview(t, "")
	if !reflect.DeepEqual(again.Items, after.Items) || again.Counts != after.Counts || again.PreviewRevision == after.PreviewRevision {
		t.Fatal("изменение дополнительного закрепления не обнаружено")
	}
	assignmentConflict(t, f.confirm(t, in)(f.ctx), "preview_changed", "")
	f.unchanged(t)
	created := questionResult[assignmentBulkResult](t, f.confirm(t, f.request(again))(f.ctx), 201)
	checkAttemptRows(t, f.ctx, f.pool, `SELECT count(*)=2 AND bool_and(collaborator_id IN ($2,$3))
		FROM test_assignments WHERE creation_operation_id=$1`, created.OperationID, two, stable)
}

func (f bulkFixture) testLocks(t *testing.T) {
	one, two := f.person(t), f.person(t)
	f.in.CollaboratorIDs = []string{one, two}
	history := f.legacy(t, two)
	before := f.preview(t, "")
	post := f.confirm(t, f.request(before))
	// Меняется только редакция прежнего назначения исключённого кандидата.
	results := blockedRequests(t, f.ctx, f.pool, `UPDATE test_assignments SET available_from=now() WHERE id=$1`, []any{history}, post)
	assignmentConflict(t, results[0], "preview_changed", "")
	current := f.preview(t, "")
	if current.Counts != before.Counts || !reflect.DeepEqual(current.Items, before.Items) || current.PreviewRevision == before.PreviewRevision {
		t.Fatal("редакция не учитывает историю исключённых кандидатов")
	}
	post = f.confirm(t, f.request(current))
	results = blockedRequests(t, f.ctx, f.pool, "UPDATE collaborators SET is_dismiss=true WHERE id=$1", []any{one}, post)
	assignmentConflict(t, results[0], "preview_changed", "")

	f.exec(t, "UPDATE collaborators SET is_dismiss=false WHERE id=$1", one)
	post = f.confirm(t, f.request(f.preview(t, "")))
	results = blockedRequests(t, f.ctx, f.pool, "UPDATE tests SET status='closed' WHERE id=$1", []any{f.testID}, post)
	assignmentConflict(t, results[0], "preview_changed", "")
	assignmentConflict(t, assignmentPost(t, f.admin, "/bulk-preview", "", f.in)(f.ctx), "test_unavailable", "")

	f.exec(t, "UPDATE tests SET status='active' WHERE id=$1", f.testID)
	post = f.confirm(t, f.request(f.preview(t, "")))
	results = blockedRequests(t, f.ctx, f.pool, `WITH locked AS (SELECT id FROM tests WHERE id=$1 FOR UPDATE)
		INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
		SELECT test_id,2,source_revision,published_by,published_by_login,data FROM test_versions
		WHERE test_id IN (SELECT id FROM locked)`, []any{f.testID}, post)
	assignmentConflict(t, results[0], "preview_changed", "")
	assignmentConflict(t, assignmentPost(t, f.admin, "/bulk-preview", "", f.in)(f.ctx), "version_conflict", "")
	f.unchanged(t)

	// После нового расчёта можно подтвердить именно прежнюю публикацию.
	f.in.ExpectedPublishedVersion = 2
	post = f.confirm(t, f.request(f.preview(t, "")))
	results = blockedRequests(t, f.ctx, f.pool, "SELECT id FROM test_versions WHERE id=$1 FOR UPDATE", []any{f.in.TestVersionID}, post)
	created := questionResult[assignmentBulkResult](t, results[0], 201)
	checkAttemptRows(t, f.ctx, f.pool, "SELECT test_version_id=$2 FROM test_assignments WHERE creation_operation_id=$1",
		created.OperationID, f.in.TestVersionID)
}

func (f bulkFixture) testRollback(t *testing.T) {
	f.in.CollaboratorIDs = []string{f.person(t), f.person(t), f.person(t)}
	post := f.confirm(t, f.request(f.preview(t, "")))
	// После первой записи воспроизводим и ошибку, и молчаливый пропуск
	// строки. Во втором случае расхождение обнаруживается по RETURNING.
	f.exec(t, `CREATE FUNCTION interrupt_bulk() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN
		IF EXISTS (SELECT FROM test_assignments WHERE creation_operation_id=NEW.creation_operation_id) THEN
			IF TG_ARGV[0]='skip' THEN RETURN NULL; END IF;
			RAISE EXCEPTION 'Ошибка второго назначения';
		END IF;
		RETURN NEW;
	END $$`)
	for _, mode := range []string{"fail", "skip"} {
		f.exec(t, `CREATE TRIGGER interrupt_bulk BEFORE INSERT ON test_assignments
			FOR EACH ROW EXECUTE FUNCTION interrupt_bulk('`+mode+`')`)
		w := post(f.ctx)
		if mode == "skip" {
			assignmentConflict(t, w, "preview_changed", "")
		} else if w.Code != 500 || strings.Contains(w.Body.String(), "Ошибка второго назначения") {
			t.Fatalf("ошибка записи: HTTP %d %s", w.Code, w.Body)
		}
		f.unchanged(t)
		f.exec(t, "DROP TRIGGER interrupt_bulk ON test_assignments")
	}
	result := questionResult[assignmentBulkResult](t, post(f.ctx), 201)
	if result.CreatedCount != 3 || result.ExcludedCount != 0 {
		t.Fatal(result)
	}
}
