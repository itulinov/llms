package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAssignmentOperationFingerprint(t *testing.T) {
	admin := user{ID: answerID1, Login: "author", Role: "admin"}
	read := func(target, body string, input assignmentInput) assignmentOperation {
		t.Helper()
		key, p := readAssignmentRequest(publishRequest(testAssignmentsPath, "{"+body+"}", answerID1), input)
		if p != nil {
			t.Fatal(p)
		}
		op, err := newAssignmentOperation(admin, key, target, input)
		if err != nil {
			t.Fatal(err)
		}
		return op
	}
	const base = assignmentTestJSON + "," + assignmentRevisionJSON + `,"expected_count":2`
	const ids = `["` + answerID1 + `","` + answerID2 + `"]`
	lists, shuffled := "", ""
	for _, field := range []string{"collaborator_ids", "org_ids", "subdivision_ids", "position_ids",
		"position_common_ids", "excluded_collaborator_ids"} {
		lists += `,"` + field + `":` + ids
		shuffled += `,"` + field + `":["` + strings.ToUpper(answerID2) + `","` + answerID1 + `","` + answerID2 + `"]`
	}
	body := base + lists + `,"due_at":"2027-03-01T12:00:00.123456Z"`
	first := read("", body, &assignmentBulkInput{})
	same := read("", `"due_at":"2027-03-01T15:00:00.1234569+03:00","available_from":null,`+
		`"include_descendants":true,"include_reassignments":false,`+
		strings.NewReplacer(answerID1, strings.ToUpper(answerID1), "abcdef", "ABCDEF").Replace(base)+shuffled, &assignmentBulkInput{})
	if first.hash != same.hash || first.action != "bulk_create" || first.id != same.id {
		t.Fatal("изменение порядка критериев, регистра, повторов UUID или часового пояса изменило отпечаток")
	}
	for _, changed := range []string{
		strings.Replace(body, "123456Z", "123457Z", 1),
		strings.Replace(body, "abcdef", "bbcdef", 1),
		strings.Replace(body, `"expected_count":2`, `"expected_count":3`, 1),
		strings.Replace(body, `"expected_published_version":2`, `"expected_published_version":3`, 1),
		strings.Replace(body, ids, `["`+answerID1+`"]`, 1),
		body + `,"include_descendants":false`, body + `,"include_reassignments":true`,
	} {
		other := read("", changed, &assignmentBulkInput{})
		if first.hash == other.hash || first.id != other.id || first.assignmentKey(answerID1) != other.assignmentKey(answerID1) {
			t.Errorf("не обнаружено изменение параметров %s", changed)
		}
	}
	cancel := read(answerID1, `"revision":9007199254740992,"reason":" Перенос "`, &assignmentCancelInput{})
	retry := read(strings.ToUpper(answerID1), `"reason":"Перенос","revision":9007199254740992`, &assignmentCancelInput{})
	if cancel.hash != retry.hash || cancel.reason != "Перенос" {
		t.Fatal("не нормализован UUID пути или причина отмены")
	}
	for _, other := range []assignmentOperation{
		read(answerID2, `"revision":9007199254740992,"reason":"Перенос"`, &assignmentCancelInput{}),
		read(answerID1, `"revision":9007199254740993,"reason":"Перенос"`, &assignmentCancelInput{}),
		read(answerID1, `"revision":9007199254740992,"reason":"Ошибка"`, &assignmentCancelInput{}),
		read(answerID1, `"revision":1,"due_at":"2027-01-01T00:00:00Z"`, &assignmentExtendInput{}),
		read(answerID1, `"revision":1,`+assignmentChoiceJSON, &assignmentReassignInput{}),
	} {
		if cancel.hash == other.hash || cancel.id != other.id {
			t.Errorf("ключ и отпечаток для %s", other.action)
		}
	}
	key := first.assignmentKey(answerID1)
	another, err := newAssignmentOperation(admin, answerID2, "", &assignmentCreateInput{})
	if err != nil || key == "" || key != same.assignmentKey(strings.ToUpper(answerID1)) ||
		key == first.assignmentKey(answerID2) || key == another.assignmentKey(answerID1) {
		t.Fatal("ключ назначения должен определяться операцией и получателем")
	}
}

func TestAssignmentOperationScope(t *testing.T) {
	admin := user{ID: answerID1, Role: "admin"}
	portal := user{ID: answerID1, CollaboratorID: &admin.ID}
	for _, tc := range []struct {
		actor       user
		key, target string
		in          assignmentInput
	}{
		{admin, "", "", &assignmentCreateInput{}},
		{admin, answerID1, answerID2, &assignmentBulkInput{}},
		{admin, answerID1, "", &assignmentUpdateInput{}},
		{admin, answerID1, "", &assignmentPreviewInput{}},
		{admin, answerID1, answerID2, &assignmentSelfInput{}},
		{portal, answerID1, "", &assignmentCreateInput{}},
		{user{}, answerID1, answerID2, &assignmentSelfInput{}},
	} {
		if _, err := newAssignmentOperation(tc.actor, tc.key, tc.target, tc.in); err == nil {
			t.Errorf("принят недопустимый запрос %T от %q", tc.in, tc.actor.Role)
		}
	}
}

// Для проверки журнала достаточно минимальной публикации. Конкурентные
// сценарии в тех же группах используют полноценные снимки и HTTP-маршруты.
func testPostgresAssignmentOperations(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	if _, err := pool.Exec(ctx, `INSERT INTO accounts(id,login,password_hash,role) VALUES
		($1,'author','test','admin'),($2,'editor','test','admin')`, answerID1, answerID2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO collaborators(id,lastname,login) VALUES
		($1,'Первый','employee'),($2,'Второй',NULL),($3,'Третий',NULL)`, answerID1, answerID2, answerID3); err != nil {
		t.Fatal(err)
	}
	races := newAssignmentRaces(t, ctx, pool)
	ctx = context.WithValue(ctx, userKey{}, user{ID: answerID1, Login: "author", Role: "admin"})
	for _, tc := range []struct {
		name      string
		run       func(*testing.T, context.Context, operationFixture)
		scenarios func(*testing.T)
	}{
		{"Operations", testOperationReplay, nil},
		{"Actors", testOperationActors, nil},
		{"Concurrency", testOperationConcurrency, races.concurrency},
		{"Rollback", testOperationRollback, races.rollback},
		{"Locks", testOperationBulkReplay, races.locks},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := operationFixture{pgAssignmentStore: newAssignmentStore(pool), key: creationID("key", t.Name(), "1").String()}
			f.in.CollaboratorID, f.in.ExpectedPublishedVersion = answerID2, 1
			err := pool.QueryRow(ctx, `WITH test AS (INSERT INTO tests(name) VALUES ($1) RETURNING id)
				INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
				SELECT id,1,1,$2,'author','{"schema_version":1}' FROM test RETURNING test_id::text,id::text`,
				t.Name(), answerID1).Scan(&f.in.TestID, &f.in.TestVersionID)
			if err != nil {
				t.Fatal(err)
			}
			tc.run(t, ctx, f)
			if tc.scenarios != nil {
				tc.scenarios(t)
			}
		})
	}
}

type operationFixture struct {
	pgAssignmentStore
	key string
	in  assignmentCreateInput
}

func (f operationFixture) insert(ctx context.Context, tx pgx.Tx, op assignmentOperation, recipient string) (assignmentChange, error) {
	source := "manual"
	if op.collaboratorID != nil {
		source = "self"
	}
	c := assignmentChange{after: &f.in.assignmentPeriod}
	err := tx.QueryRow(ctx, `INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,
		creation_method,assigned_by,creation_operation_id,assignment_key)
		VALUES ($1,$2,$3,$4,$4,$5,$6,$7) RETURNING id::text,revision`,
		f.in.TestID, f.in.TestVersionID, recipient, source, op.accountID, op.id, op.assignmentKey(recipient)).
		Scan(&c.assignmentID, &c.revision)
	return c, err
}

func (f operationFixture) create(ctx context.Context) (*assignmentOperationResult, error) {
	return f.transact(ctx, f.key, "", &f.in, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		return f.insert(ctx, tx, op, f.in.CollaboratorID)
	})
}

func unexpectedOperation(pgx.Tx, assignmentOperation) (assignmentChange, error) {
	return assignmentChange{}, errors.New("повтор дошёл до проверки изменяемых данных")
}

func testOperationReplay(t *testing.T, ctx context.Context, f operationFixture) {
	// Ответ потерян. Получаем ожидаемые идентификаторы независимо через SQL.
	if _, err := f.create(ctx); err != nil {
		t.Fatal(err)
	}
	var want assignmentConfirmation
	err := f.pool.QueryRow(ctx, `SELECT creation_operation_id::text,id::text,revision FROM test_assignments WHERE test_id=$1`,
		f.in.TestID).Scan(&want.OperationID, &want.AssignmentID, &want.Revision)
	if err != nil {
		t.Fatal(err)
	}
	limit := 120
	update := &assignmentUpdateInput{Revision: want.Revision, assignmentPeriod: assignmentPeriod{TimeLimitSeconds: &limit}}
	updated, err := f.transact(ctx, answerID2, want.AssignmentID, update, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		c := assignmentChange{assignmentID: strings.ToUpper(want.AssignmentID), before: &f.in.assignmentPeriod, after: &update.assignmentPeriod}
		err := tx.QueryRow(ctx, `UPDATE test_assignments SET time_limit_seconds=$2 WHERE id=$1 RETURNING revision`,
			c.assignmentID, limit).Scan(&c.revision)
		return c, err
	})
	if err != nil || updated.confirmation.Revision != want.Revision+1 {
		t.Fatalf("изменение: %+v, %v", updated, err)
	}
	cancel := &assignmentCancelInput{Revision: updated.confirmation.Revision, Reason: "Перенос обучения"}
	_, err = f.transact(ctx, answerID3, want.AssignmentID, cancel, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		c := assignmentChange{assignmentID: want.AssignmentID, before: &update.assignmentPeriod}
		err := tx.QueryRow(ctx, `UPDATE test_assignments SET status='cancelled',finish_reason='cancelled',finished_at=now()
			WHERE id=$1 RETURNING revision`, c.assignmentID).Scan(&c.revision)
		return c, err
	})
	if err != nil {
		t.Fatal(err)
	}
	renamed := context.WithValue(ctx, userKey{}, user{ID: answerID1, Role: "admin", Login: "renamed"})
	replay, err := f.transact(renamed, strings.ToUpper(f.key), "", &f.in, unexpectedOperation)
	if err != nil || replay.confirmation == nil || *replay.confirmation != want || replay.bulk != nil {
		t.Fatalf("подтверждение после потери ответа: %+v, %v", replay, err)
	}
	replay, err = f.transact(renamed, answerID2, strings.ToUpper(want.AssignmentID), update, unexpectedOperation)
	if err != nil || !reflect.DeepEqual(replay, updated) {
		t.Fatalf("повтор после смены редакции: %+v, %v", replay, err)
	}
	changed := f.in
	changed.ExpectedPublishedVersion++
	for _, tc := range []struct {
		key, target string
		input       assignmentInput
	}{
		{f.key, "", &changed},
		{f.key, want.AssignmentID, update},
		{answerID2, answerID1, update},
		{answerID3, want.AssignmentID, &assignmentCancelInput{Revision: cancel.Revision, Reason: "Другая причина"}},
	} {
		if out, err := f.transact(ctx, tc.key, tc.target, tc.input, unexpectedOperation); out != nil || err != errAssignmentKeyConflict {
			t.Fatalf("ожидался конфликт ключа: %+v, %v", out, err)
		}
	}
	checkAttemptRows(t, ctx, f.pool, `SELECT count(*)=3 AND bool_and(actor_account_id=$2 AND actor_login='author'
		AND created_at IS NOT NULL AND data->>'schema_version'='1' AND octet_length(request_hash)=32)
		AND count(*) FILTER (WHERE action='create' AND accepted_revision=1 AND created_count=1)=1
		AND count(*) FILTER (WHERE action='update' AND accepted_revision=2 AND created_count=0
			AND data#>'{before,time_limit_seconds}'='null'::jsonb AND data#>>'{after,time_limit_seconds}'='120')=1
		AND count(*) FILTER (WHERE action='cancel' AND accepted_revision=3 AND data->>'reason'=$3)=1
		FROM test_assignment_operations WHERE assignment_id=$1`, want.AssignmentID, answerID1, cancel.Reason)
}

func testOperationActors(t *testing.T, ctx context.Context, f operationFixture) {
	author, err := f.create(ctx)
	if err != nil {
		t.Fatal(err)
	}
	editor := context.WithValue(ctx, userKey{}, user{ID: answerID2, Login: "editor", Role: "admin"})
	f.in.CollaboratorID = answerID3
	other, err := f.create(editor)
	if err != nil || other.confirmation.OperationID == author.confirmation.OperationID {
		t.Fatalf("один ключ у двух администраторов: %+v, %v", other, err)
	}
	id := answerID1
	portal := context.WithValue(ctx, userKey{}, user{ID: id, CollaboratorID: &id, Login: "employee"})
	in := &assignmentSelfInput{ExpectedPublishedVersion: 1}
	self, err := f.transact(portal, f.key, f.in.TestID, in, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		return f.insert(ctx, tx, op, id)
	})
	if err != nil || self.confirmation.OperationID == author.confirmation.OperationID {
		t.Fatalf("совпадающие UUID автора в Admin и Portal: %+v, %v", self, err)
	}
	retry, err := f.transact(portal, f.key, f.in.TestID, in, unexpectedOperation)
	if err != nil || !reflect.DeepEqual(retry, self) {
		t.Fatalf("повтор Portal: %+v, %v", retry, err)
	}
	checkAttemptRows(t, ctx, f.pool, `SELECT count(*)=3 AND count(DISTINCT a.assignment_key)=3
		AND count(DISTINCT o.actor_account_id)=2 AND count(*) FILTER (WHERE o.actor_collaborator_id=$2
			AND o.actor_login='employee' AND a.assigned_by IS NULL AND a.collaborator_id=$2)=1
		FROM test_assignment_operations o JOIN test_assignments a ON a.creation_operation_id=o.id
		WHERE o.idempotency_key=$1`, f.key, id)
}

func testOperationBulkReplay(t *testing.T, ctx context.Context, f operationFixture) {
	in := &assignmentBulkInput{assignmentPreviewInput: assignmentPreviewInput{
		TestID: f.in.TestID, assignmentVersion: f.in.assignmentVersion,
		assignmentCriteria: assignmentCriteria{CollaboratorIDs: []string{answerID2, answerID1, answerID3}},
	}, PreviewRevision: strings.Repeat("a", 64), ExpectedCount: 2}
	out, err := f.transact(ctx, f.key, "", in, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		for _, recipient := range in.CollaboratorIDs[:2] {
			if _, err := f.insert(ctx, tx, op, recipient); err != nil {
				return assignmentChange{}, err
			}
		}
		return assignmentChange{createdCount: 2, excludedCount: 1, after: &in.assignmentPeriod}, nil
	})
	if err != nil || out.bulk == nil || out.bulk.CreatedCount != 2 || out.bulk.ExcludedCount != 1 || out.confirmation != nil {
		t.Fatalf("массовое подтверждение: %+v, %v", out, err)
	}
	if _, err := f.pool.Exec(ctx, "UPDATE collaborators SET is_dismiss=true WHERE id=$1", answerID2); err != nil {
		t.Fatal(err)
	}
	// Повтор не ждёт кадровых изменений и не пересчитывает состав.
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", adminLock); err != nil {
		t.Fatal(err)
	}
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	replay, err := f.transact(short, f.key, "", in, unexpectedOperation)
	if err != nil || !reflect.DeepEqual(out, replay) {
		t.Fatalf("повтор при занятой кадровой блокировке: %+v, %v", replay, err)
	}
	checkAttemptRows(t, ctx, f.pool, `SELECT count(*)=2 AND count(DISTINCT assignment_key)=2
		FROM test_assignments WHERE creation_operation_id=$1`, out.bulk.OperationID)
}

func testOperationConcurrency(t *testing.T, ctx context.Context, f operationFixture) {
	type response struct {
		out *assignmentOperationResult
		err error
	}
	var calls atomic.Int32
	run := func(ctx context.Context) response {
		out, err := f.transact(ctx, f.key, "", &f.in, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
			calls.Add(1)
			return f.insert(ctx, tx, op, f.in.CollaboratorID)
		})
		return response{out, err}
	}
	// Первая транзакция ждёт adminLock, вторая — ключ первой.
	results := blockedRequests(t, ctx, f.pool, "SELECT pg_advisory_xact_lock($1)", []any{adminLock}, run, run)
	a, b := results[0], results[1]
	if calls.Load() != 1 || a.err != nil || b.err != nil || a.out == nil || !reflect.DeepEqual(a.out, b.out) {
		t.Fatalf("параллельная запись выполнена %d раз: %+v, %+v", calls.Load(), a, b)
	}
	checkAttemptRows(t, ctx, f.pool, `SELECT count(*)=1 AND bool_and(id=$2 AND creation_operation_id=$3)
		FROM test_assignments WHERE test_id=$1`, f.in.TestID, a.out.confirmation.AssignmentID, a.out.confirmation.OperationID)
}

func testOperationRollback(t *testing.T, ctx context.Context, f operationFixture) {
	empty := func() {
		t.Helper()
		checkAttemptRows(t, ctx, f.pool, `SELECT NOT EXISTS (SELECT FROM test_assignments WHERE test_id=$1)
			AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE idempotency_key=$2)`, f.in.TestID, f.key)
	}
	out, err := f.transact(ctx, f.key, "", &f.in, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		c, err := f.insert(ctx, tx, op, f.in.CollaboratorID)
		if err != nil {
			return c, err
		}
		return c, errAssignmentVersion
	})
	if out != nil || err != errAssignmentVersion {
		t.Fatalf("отказ операции: %+v, %v", out, err)
	}
	empty()
	bulk := &assignmentBulkInput{assignmentPreviewInput: assignmentPreviewInput{
		TestID: f.in.TestID, assignmentVersion: f.in.assignmentVersion,
		assignmentCriteria: assignmentCriteria{CollaboratorIDs: []string{answerID2, answerID1}},
	}, PreviewRevision: strings.Repeat("a", 64), ExpectedCount: 2}
	for _, count := range []int{1, 2} {
		out, err = f.transact(ctx, f.key, "", bulk, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
			_, err := f.insert(ctx, tx, op, f.in.CollaboratorID)
			return assignmentChange{createdCount: count}, err
		})
		// Расхождение с запросом проверяет Go, с фактическими строками — триггер.
		var dbErr *pgconn.PgError
		if out != nil || count == 1 && err != errAssignmentPreviewChanged ||
			count == 2 && (!errors.As(err, &dbErr) || dbErr.Code != "23514") {
			t.Fatalf("неполная операция (%d): %+v, %v", count, out, err)
		}
		empty()
	}
	// Ошибка отложенного триггера наступает после записи подтверждения.
	if _, err := f.pool.Exec(ctx, `CREATE CONSTRAINT TRIGGER fail_commit AFTER INSERT ON test_assignment_operations
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION testing_reject_change()`); err != nil {
		t.Fatal(err)
	}
	out, err = f.create(ctx)
	var dbErr *pgconn.PgError
	if out != nil || !errors.As(err, &dbErr) || dbErr.Code != "23514" {
		t.Fatalf("ошибка COMMIT: %+v, %v", out, err)
	}
	empty()
	if _, err := f.pool.Exec(ctx, "DROP TRIGGER fail_commit ON test_assignment_operations"); err != nil {
		t.Fatal(err)
	}
	out, err = f.create(ctx)
	if err != nil || out.confirmation == nil {
		t.Fatalf("повтор после отката: %+v, %v", out, err)
	}
	id := out.confirmation.AssignmentID
	update := &assignmentUpdateInput{Revision: out.confirmation.Revision}
	for _, reported := range []string{id, answerID3} {
		result, err := f.transact(ctx, answerID1, id, update, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
			c := assignmentChange{assignmentID: reported, after: &update.assignmentPeriod}
			if reported != id {
				c.before = &f.in.assignmentPeriod
			}
			err := tx.QueryRow(ctx, "UPDATE test_assignments SET due_at=NULL WHERE id=$1 RETURNING revision", id).Scan(&c.revision)
			return c, err
		})
		if err == nil || result != nil {
			t.Fatal("принято изменение без прежних параметров или с другим UUID")
		}
		checkAttemptRows(t, ctx, f.pool, `SELECT revision=$2 AND NOT EXISTS
			(SELECT FROM test_assignment_operations WHERE assignment_id=$1 AND action='update')
			FROM test_assignments WHERE id=$1`, id, update.Revision)
	}
}
