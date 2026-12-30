package main

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (r assignmentRaces) history(t *testing.T) string {
	t.Helper()
	var state string
	err := r.pool.QueryRow(r.ctx, `SELECT jsonb_build_array(
		(SELECT jsonb_agg(o ORDER BY id) FROM test_assignment_operations o),
		`+assignmentHistorySQL+`)::text`).Scan(&state)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func (r assignmentRaces) rollback(t *testing.T) {
	t.Run("BulkRetry", func(t *testing.T) {
		f := r.publication(t)
		f.in.CollaboratorIDs = []string{f.person(t), f.person(t), f.person(t)}
		post := f.confirm(t, f.request(f.preview(t, "")))
		// nextval переживает откат. Первый запрос падает на второй строке,
		// второй уже ждёт тот же ключ и обязан записать все три с нуля.
		f.exec(t, `CREATE SEQUENCE bulk_writes;
			CREATE TRIGGER fail_second BEFORE INSERT ON test_assignments
			FOR EACH ROW WHEN (nextval('bulk_writes')=2) EXECUTE FUNCTION testing_reject_change()`)
		t.Cleanup(func() { f.exec(t, "DROP TRIGGER fail_second ON test_assignments; DROP SEQUENCE bulk_writes") })
		results := blockedRequests(t, r.ctx, r.pool, "SELECT pg_advisory_xact_lock($1)", []any{adminLock}, post, post)
		if results[0].Code != 201 {
			results[0], results[1] = results[1], results[0]
		}
		got := questionResult[assignmentBulkResult](t, results[0], 201)
		if results[1].Code != 500 || got.CreatedCount != 3 || got.ExcludedCount != 0 {
			t.Fatalf("ошибка частичной записи или повтора: %+v, HTTP %d", got, results[1].Code)
		}
		checkAttemptRows(t, r.ctx, r.pool, `SELECT count(*)=3 AND count(DISTINCT collaborator_id)=3
			AND bool_and(creation_operation_id=$2 AND collaborator_id::text=ANY($3::text[]))
			AND (SELECT last_value=5 FROM bulk_writes)
			AND (SELECT count(*)=1 AND bool_and(id=$2 AND created_count=3)
				FROM test_assignment_operations WHERE idempotency_key=$1)
			FROM test_assignments WHERE test_id=$1`, f.testID, got.OperationID, f.in.CollaboratorIDs)
	})
	for _, action := range []string{"extend", "cancel"} {
		t.Run(action, func(t *testing.T) {
			p, due := r.session(t, finishAttempt, false)
			post := r.change(t, p, action, due)
			before := r.history(t)
			// Обе строки уже обновлены, журнал записан, ошибка возникает
			// только при COMMIT. Подтверждение не должно выйти из транзакции.
			f := recipientFixture{ctx: r.ctx, pool: r.pool}
			f.exec(t, `CREATE CONSTRAINT TRIGGER reject_confirmation AFTER INSERT ON test_assignment_operations
				DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION testing_reject_change()`)
			w := post(r.ctx)
			f.exec(t, "DROP TRIGGER reject_confirmation ON test_assignment_operations")
			if w.Code != 500 || r.history(t) != before {
				t.Fatalf("ошибка COMMIT оставила изменения или подтверждение: HTTP %d %s", w.Code, w.Body)
			}
			both := blockedRequests(t, r.ctx, r.pool, lockAssignmentRow, []any{p.id}, post, post)
			want := checkAssignmentChange(t, both[0], p.id, p.out.revision+1)
			if checkAssignmentChange(t, both[1], p.id, want.Revision) != want {
				t.Fatal("параллельные повторы после отката вернули разные подтверждения")
			}
			checkAttemptRows(t, r.ctx, r.pool, `SELECT a.revision=$2 AND p.revision=2
				AND (SELECT count(*)=1 AND bool_and(id=$3 AND action=$4 AND accepted_revision=a.revision)
					FROM test_assignment_operations WHERE assignment_id=a.id)
				AND CASE WHEN $4='cancel' THEN a.status='cancelled' AND p.status='cancelled' AND p.finished_at=a.finished_at
					ELSE a.status='in_progress' AND p.status='in_progress' AND p.effective_due_at=$5 AND a.due_at=$5 END
				FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
				p.id, want.Revision, want.OperationID, action, due.Add(10*time.Minute))
		})
	}
	t.Run("LostReceipt", r.lostReceipt)
}

func (r assignmentRaces) lostReceipt(t *testing.T) {
	f := r.publication(t)
	f.in.CollaboratorIDs = []string{f.person(t), f.person(t), f.person(t)}
	f.in.ExcludedCollaboratorIDs = f.in.CollaboratorIDs[:1]
	in := f.request(f.preview(t, ""))
	// Ответ не читаем. Подтверждение и UUID одного из получателей берём
	// непосредственно из зафиксированной операции, затем меняем назначение.
	f.confirm(t, in)(r.ctx)
	var want assignmentBulkResult
	var id string
	err := r.pool.QueryRow(r.ctx, `SELECT o.id::text,o.created_count,(o.data->>'excluded_count')::integer,a.id::text
		FROM test_assignment_operations o JOIN test_assignments a ON a.creation_operation_id=o.id
		WHERE o.idempotency_key=$1 AND a.collaborator_id=$2`, f.testID, f.in.CollaboratorIDs[1]).
		Scan(&want.OperationID, &want.CreatedCount, &want.ExcludedCount, &id)
	if err != nil || want.CreatedCount != 2 || want.ExcludedCount != 1 {
		t.Fatalf("массовая операция не зафиксирована: %+v, %v", want, err)
	}
	path := "/" + id + "/cancel"
	cancel := assignmentCancelInput{1, "Смена программы"}
	assignmentPost(t, r.admin, path, id, cancel)(r.ctx)
	var operation string
	if err := r.pool.QueryRow(r.ctx, `SELECT id::text FROM test_assignment_operations
		WHERE assignment_id=$1 AND action='cancel' AND accepted_revision=2`, id).Scan(&operation); err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE tests SET status='closed' WHERE id=$1", f.testID)
	before := r.history(t)
	reconnected, err := pgxpool.NewWithConfig(r.ctx, r.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	f.admin.handler = assignmentHandler(reconnected, pgAuthStore{reconnected})
	got := questionResult[assignmentBulkResult](t, f.confirm(t, in)(r.ctx), 201)
	again := assignmentPost(t, f.admin, path, id, cancel)
	if got != want || checkAssignmentChange(t, again(r.ctx), id, 2).OperationID != operation {
		t.Fatal("после переподключения изменилось подтверждение")
	}
	cancel.Reason = "Другая причина"
	assignmentConflict(t, assignmentPost(t, f.admin, path, id, cancel)(r.ctx), "request_conflict", "")
	if r.history(t) != before {
		t.Fatal("повтор после COMMIT изменил назначения или журнал")
	}
}
