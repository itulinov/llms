package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type assignmentRaces struct {
	ctx                   context.Context
	pool                  *pgxpool.Pool
	author, admin, editor questionAdmin
}

func newAssignmentRaces(t *testing.T, ctx context.Context, pool *pgxpool.Pool) assignmentRaces {
	t.Helper()
	author, editor := versionAdmins(t, ctx, pgTestStore{pool})
	admin := author
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	editor.handler = admin.handler
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role) VALUES ('attempts','test','admin')"); err != nil {
		t.Fatal(err)
	}
	return assignmentRaces{ctx, pool, author, admin, editor}
}

func (r assignmentRaces) publication(t *testing.T) bulkFixture {
	t.Helper()
	card, _ := singleSnapshotTest(t, r.ctx, pgTestStore{r.pool}, r.author)
	card.Status, card.AccessMode = "active", "open"
	saved := putBuilderCard(t, r.ctx, r.author, *card)
	v := publishForRestore(t, r.ctx, r.author, &saved, saved.ID)
	in := assignmentPreviewInput{TestID: v.TestID, assignmentVersion: assignmentVersion{v.ID, v.Version}}
	return bulkFixture{recipientFixture{r.ctx, r.pool, v.TestID}, r.admin, in}
}

// Сначала дожидаемся первой транзакции в очереди PostgreSQL, затем ставим
// вторую за ней. Обе должны ждать до снятия блокировки третьим соединением.
// Время возврата из HTTP-обработчика для определения порядка не используем.
func (r assignmentRaces) queue(t *testing.T, stmt string, arg any, first, second func(context.Context)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
	defer cancel()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if tag, err := tx.Exec(ctx, stmt, arg); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("не удалось заблокировать строку: %s, %v", tag, err)
	}
	done := make(chan int, 2)
	for i, call := range []func(context.Context){first, second} {
		go func() {
			call(ctx)
			done <- i + 1
		}()
		waitForBlockedRequests(t, ctx, tx, done, i+1)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-done:
		case <-ctx.Done():
			t.Fatal("операции не завершились после снятия блокировки", ctx.Err())
		}
	}
}

func (r assignmentRaces) concurrency(t *testing.T) {
	for _, name := range []string{"SameKey", "DifferentKeys"} {
		t.Run(name, func(t *testing.T) {
			f := r.publication(t)
			in := assignmentCreateInput{TestID: f.testID, assignmentVersion: f.in.assignmentVersion, CollaboratorID: f.person(t)}
			key := f.in.TestVersionID
			if name == "SameKey" {
				key = f.testID
			}
			first := assignmentPost(t, r.admin, "", f.testID, in)
			second := assignmentPost(t, r.editor, "", key, in)
			results := blockedRequests(t, r.ctx, r.pool, "SELECT FROM collaborators WHERE id=$1 FOR UPDATE",
				[]any{in.CollaboratorID}, first, second)
			if results[0].Code != 201 {
				results[0], results[1] = results[1], results[0]
			}
			winner := assignmentAccepted(t, results[0])
			assignmentConflict(t, results[1], "already_exists", winner.AssignmentID)
			// Даже одинаковый ключ другого автора не даёт ему подтверждение победителя.
			var actor string
			if err := r.pool.QueryRow(r.ctx, "SELECT actor_login FROM test_assignment_operations WHERE id=$1",
				winner.OperationID).Scan(&actor); err != nil {
				t.Fatal(err)
			}
			if actor == r.editor.login {
				first, second = second, first
			}
			if assignmentAccepted(t, first(r.ctx)) != winner {
				t.Fatal("повтор вернул другое назначение")
			}
			assignmentConflict(t, second(r.ctx), "already_exists", winner.AssignmentID)
			checkAttemptRows(t, r.ctx, r.pool, `SELECT count(*)=1 AND bool_and(a.id=$2 AND a.collaborator_id=$3
				AND a.assigned_by=o.actor_account_id AND o.id=$4 AND o.assignment_id=a.id AND a.revision=1)
				AND (SELECT count(*)=1 FROM test_assignment_operations WHERE idempotency_key IN ($1,$5))
				FROM test_assignments a JOIN test_assignment_operations o ON o.id=a.creation_operation_id
				WHERE a.test_id=$1`, f.testID, winner.AssignmentID, in.CollaboratorID, winner.OperationID, key)
		})
	}
	t.Run("BulkOverlap", func(t *testing.T) { r.overlap(t, false) })
	t.Run("BulkAndIndividual", func(t *testing.T) { r.overlap(t, true) })

	// Фоновая выборка охватывает всю БД. Завершаем проверки обработчика
	// до появления активных попыток из остальных сценариев.
	t.Run("TimeoutWorker", func(t *testing.T) {
		for _, action := range []string{"cancel", "extend"} {
			t.Run(action, func(t *testing.T) {
				t.Run("WorkerFirst", func(t *testing.T) { r.timeout(t, action) })
				t.Run("AdminFirst", func(t *testing.T) { r.skipLocked(t, action) })
			})
		}
	})
	for _, action := range []string{"cancel", "extend"} {
		t.Run(action, func(t *testing.T) {
			for _, step := range []attemptAction{startAttempt, submitAnswer, moveQuestion, finishAttempt, nextAttempt, finalizeAssignment} {
				t.Run(string(step), func(t *testing.T) {
					t.Run("AdminFirst", func(t *testing.T) { r.attempt(t, action, step, true) })
					t.Run("PlayerFirst", func(t *testing.T) { r.attempt(t, action, step, false) })
				})
			}
		})
	}
}

func (r assignmentRaces) overlap(t *testing.T, individual bool) {
	f := r.publication(t)
	a, b, left, right := f.person(t), f.person(t), f.person(t), f.person(t)
	type result struct {
		key string
		ids []string
		w   *httptest.ResponseRecorder
	}
	issue := func(admin questionAdmin, key string, ids ...string) func(context.Context) result {
		var post func(context.Context) *httptest.ResponseRecorder
		if len(ids) == 1 {
			post = assignmentPost(t, admin, "", key, assignmentCreateInput{
				TestID: f.testID, assignmentVersion: f.in.assignmentVersion, CollaboratorID: ids[0],
			})
		} else {
			f.admin, f.in.CollaboratorIDs = admin, ids
			post = assignmentPost(t, admin, "/bulk", key, f.request(f.preview(t, "")))
		}
		return func(ctx context.Context) result { return result{key, ids, post(ctx)} }
	}
	// Общих сотрудников передаём в противоположном порядке. У каждого
	// расчёта есть и свой получатель, который не должен остаться при отказе.
	requests := []func(context.Context) result{
		issue(r.admin, f.testID, a, b, left),
		issue(r.editor, f.in.TestVersionID, right, b, a),
	}
	if individual {
		requests = append(requests, issue(r.admin, a, a))
	}
	results := blockedRequests(t, r.ctx, r.pool, "SELECT pg_advisory_xact_lock($1)", []any{adminLock}, requests...)
	var winner result
	var op string
	for _, res := range results {
		if res.w.Code != 201 {
			continue
		}
		if winner.w != nil {
			t.Fatal("приняты две выдачи с общим получателем")
		}
		winner = res
		if len(res.ids) == 1 {
			op = assignmentAccepted(t, res.w).OperationID
		} else {
			got := questionResult[assignmentBulkResult](t, res.w, 201)
			if got.CreatedCount != len(res.ids) || got.ExcludedCount != 0 {
				t.Fatal(got)
			}
			op = got.OperationID
		}
	}
	if winner.w == nil {
		t.Fatal("не принята ни одна выдача")
	}
	var id string
	if err := r.pool.QueryRow(r.ctx, `SELECT id::text FROM test_assignments WHERE creation_operation_id=$1
		AND collaborator_id=$2`, op, a).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, res := range results {
		if res.key == winner.key {
			continue
		}
		if len(res.ids) == 1 {
			assignmentConflict(t, res.w, "already_exists", id)
		} else {
			assignmentConflict(t, res.w, "preview_changed", "")
		}
	}
	checkAttemptRows(t, r.ctx, r.pool, `SELECT count(*)=cardinality($2::text[]) AND count(DISTINCT collaborator_id)=count(*)
		AND bool_and(collaborator_id::text=ANY($2) AND creation_operation_id=$3 AND test_version_id=$4)
		AND (SELECT count(*)=1 AND bool_and(id=$3 AND idempotency_key=$6)
			FROM test_assignment_operations WHERE idempotency_key IN ($1,$4,$5))
		FROM test_assignments WHERE test_id=$1`, f.testID, winner.ids, op, f.in.TestVersionID, a, winner.key)
}

func (r assignmentRaces) session(t *testing.T, step attemptAction, expired bool) (*answerSession, time.Time) {
	t.Helper()
	var now time.Time
	if err := r.pool.QueryRow(r.ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	start := now.UTC().Add(-time.Minute)
	if expired {
		start = start.Add(-15 * time.Minute)
	}
	due := start.Add(10 * time.Minute)
	s := singleQuestionAssignment(t)
	if step == moveQuestion || step == submitAnswer {
		s = storedSnapshot(t, 3)
		s.Sections = s.Sections[:1]
		if step == moveQuestion {
			// При одной отправке move сохраняет ответ вместе с переходом.
			first := &s.Sections[0].Items[0]
			first.MaxAnswerAttempts, first.EffectiveMaxAnswerAttempts = nil, 1
		}
		s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: true}
	}
	s.Test.Data.DeadlinePolicy, s.Sections[0].TimeLimitSeconds = "hard", nil
	if step == startAttempt {
		f := seedAssignment(t, r.ctx, r.pool, s, false)
		limit := 3600
		f.setWindow(t, r.ctx, r.pool, start, due, &limit)
		return &answerSession{r.ctx, r.pool, f, &assignmentReceipt{revision: f.revision}}, due
	}
	p := (scheduleClient{r.admin, r.ctx}).start(t, r.pool, s, start, due, 3600)
	if step == nextAttempt || step == finalizeAssignment {
		p.out = p.finish(t, start.Add(time.Second).Sub(attemptStartTime), p.request(finishStep(wrongChoice)))
	}
	return p, due
}

func (r assignmentRaces) change(t *testing.T, p *answerSession, action string, due time.Time) func(context.Context) *httptest.ResponseRecorder {
	t.Helper()
	var in assignmentInput = &assignmentCancelInput{p.out.revision, "Ошибка выбора сотрудника"}
	if action == "extend" {
		in = &assignmentExtendInput{p.out.revision, due.Add(10 * time.Minute)}
	}
	return assignmentPost(t, r.admin, "/"+p.id+"/"+action, p.id, in)
}

func (r assignmentRaces) attempt(t *testing.T, action string, step attemptAction, adminFirst bool) {
	p, due := r.session(t, step, false)
	cmd := p.between(step, answerID2)
	switch step {
	case submitAnswer:
		cmd = p.request(answerStep(wrongChoice))
	case moveQuestion:
		cmd = p.request(moveStep(2, rightChoice))
	case finishAttempt:
		cmd = p.request(finishStep(rightChoice))
	}
	post := r.change(t, p, action, due)
	store := pgAttemptStore{pool: r.pool, shuffle: keepVariantOrder}
	var w *httptest.ResponseRecorder
	var out *assignmentReceipt
	var err error
	admin := func(ctx context.Context) { w = post(ctx) }
	player := func(ctx context.Context) { out, err = store.transact(ctx, p.owner, cmd) }
	if adminFirst {
		r.queue(t, lockAssignmentRow, p.id, admin, player)
	} else {
		r.queue(t, lockAssignmentRow, p.id, player, admin)
	}

	// До запуска продление недоступно. Такой отказ оставляет редакцию
	// свободной для start. Во всех других парах выигрывает первый запрос.
	revision := cmd.expectedRevision + 1
	changed := adminFirst && !(action == "extend" && step == startAttempt)
	if changed {
		checkAssignmentChange(t, w, p.id, revision)
		if !errors.Is(err, errAssignmentRevision) || out == nil || out.acceptedRevision != 0 {
			t.Fatalf("проигрыватель не отклонил устаревшую команду: %+v, %v", out, err)
		}
	} else {
		code := "revision_conflict"
		if adminFirst {
			code = "extension_unavailable"
		}
		if err != nil || out == nil || out.acceptedRevision != revision || out.replayed {
			t.Fatalf("команда не принята: %+v, %v", out, err)
		}
		assignmentConflict(t, w, code, "")
	}
	originalDue := due
	status, attempts, events, position := "in_progress", 1, 0, 1
	between := step == nextAttempt || step == finalizeAssignment
	if between {
		events = 1
	}
	switch {
	case changed && action == "cancel":
		status = "cancelled"
		if step == startAttempt {
			attempts = 0
		}
	case changed:
		due = due.Add(10 * time.Minute)
	case step == nextAttempt:
		attempts++
	case step == finishAttempt:
		status, events = "completed", 1
	case step == finalizeAssignment:
		status = "completed"
	case step == moveQuestion:
		position, events = 2, 1
	case step == submitAnswer:
		events++
	}
	if out.revision != revision || out.status != status {
		t.Fatalf("неверное состояние после гонки: %+v", out)
	}
	checkAttemptRows(t, r.ctx, r.pool, `SELECT a.status=$2 AND a.revision=$3 AND a.due_at=$4
		AND a.attempts_started=$5 AND (a.score IS NOT NULL)=(a.status='completed')
		AND (a.next_timeout_at IS NOT NULL)=(a.status='in_progress')
		AND (SELECT count(*)=$5 FROM test_assignment_attempts WHERE assignment_id=a.id)
		AND (SELECT count(*)=$6 FROM test_answer_attempts e JOIN test_assignment_answers b
			ON b.id=e.assignment_answer_id WHERE b.assignment_id=a.id)
		AND (SELECT count(*)=$7::boolean::int FROM test_assignment_operations WHERE assignment_id=a.id)
		AND EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=a.id AND action=$8 AND accepted_revision=$3)=$7
		AND (SELECT count(*)=1-$7::boolean::int AND count(*)=count(*) FILTER (WHERE action=$10 AND accepted_revision=$3)
			FROM test_assignment_commands WHERE assignment_id=a.id AND request_id=$9)
		FROM test_assignments a WHERE a.id=$1`,
		p.id, status, revision, due, attempts, events, changed, action, cmd.requestID, step)
	if between {
		checkAttemptRows(t, r.ctx, r.pool, `SELECT status='completed' AND revision=2 AND score=0 AND effective_due_at=$2
			FROM test_assignment_attempts WHERE id=$1`, p.attemptID, originalDue)
	}
	if changed && action == "cancel" && !between && attempts != 0 {
		checkAttemptRows(t, r.ctx, r.pool, `SELECT p.status='cancelled' AND p.finished_at=a.finished_at AND p.score IS NULL
			FROM test_assignment_attempts p JOIN test_assignments a ON a.id=p.assignment_id WHERE p.id=$1`, p.attemptID)
	}
	state, err := store.state(r.ctx, p.owner, p.id)
	active := status == "in_progress" && !(changed && between)
	if err != nil || state.status != status || state.revision != revision || (state.state != nil) != active ||
		active && (!sameAttemptTime(state.testDeadline, &due) || state.state.Position != position) {
		t.Fatalf("не удалось восстановить состояние после гонки: %+v, %v", state, err)
	}
}

func (r assignmentRaces) timeout(t *testing.T, action string) {
	p, due := r.session(t, finishAttempt, true)
	post := r.change(t, p, action, due)
	worker := attemptTimeoutWorker{store: pgAttemptStore{pool: r.pool}}
	var err error
	var w *httptest.ResponseRecorder
	// Обработчик уже захватил назначение через SKIP LOCKED, но ещё ждёт
	// попытку. Операция администратора должна дождаться фиксации перехода.
	r.queue(t, "SELECT FROM test_assignment_attempts WHERE id=$1 FOR UPDATE", p.attemptID,
		func(ctx context.Context) { err = worker.batch(ctx) },
		func(ctx context.Context) { w = post(ctx) })
	if err != nil || len(worker.retryAfter) != 0 {
		t.Fatalf("ошибка обработки сроков: %v, %v", err, worker.retryAfter)
	}
	assignmentConflict(t, w, "revision_conflict", "")
	if err := worker.batch(r.ctx); err != nil || len(worker.retryAfter) != 0 {
		t.Fatalf("ошибка повторной проверки: %v", err)
	}
	checkAttemptRows(t, r.ctx, r.pool, `SELECT a.revision=$2 AND a.status='completed' AND a.finished_at=$3
		AND a.next_timeout_at IS NULL AND a.due_at=$3 AND p.finished_at=$3 AND p.revision=2
		AND p.status='completed' AND p.finish_reason='deadline' AND a.score=p.score
		AND NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=a.id)
		AND (SELECT count(*)=1 FROM test_assignment_commands WHERE assignment_id=a.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id WHERE a.id=$1`, p.id, p.out.revision+1, due)
}

// В обратном порядке администратор уже удерживает назначение и ждёт
// попытку. Обработчик на границе прежнего срока обязан пропустить строку,
// чтобы параллельный повтор запроса успел встать в очередь за тем же ключом.
func (r assignmentRaces) skipLocked(t *testing.T, action string) {
	p, due := r.session(t, finishAttempt, false)
	post := r.change(t, p, action, due)
	worker := attemptTimeoutWorker{store: fixtureStore(r.pool, due.Sub(attemptStartTime))}
	var first, again *httptest.ResponseRecorder
	var observed int64
	var err error
	r.queue(t, "SELECT FROM test_assignment_attempts WHERE id=$1 FOR UPDATE", p.attemptID,
		func(ctx context.Context) { first = post(ctx) },
		func(ctx context.Context) {
			// Если в очередь попал сам обработчик, он вернулся бы уже
			// после COMMIT администратора и увидел бы новую редакцию.
			if err = worker.batch(ctx); err == nil {
				err = r.pool.QueryRow(ctx, "SELECT revision FROM test_assignments WHERE id=$1", p.id).Scan(&observed)
			}
			again = post(ctx)
		})
	if err != nil || len(worker.retryAfter) != 0 || observed != p.out.revision {
		t.Fatalf("обработчик не пропустил занятое назначение: редакция %d, %v, %v", observed, err, worker.retryAfter)
	}
	got := checkAssignmentChange(t, first, p.id, p.out.revision+1)
	if checkAssignmentChange(t, again, p.id, got.Revision) != got {
		t.Fatal("повтор изменил подтверждение операции")
	}
	// После фиксации продления или отмены прежний срок тоже не действует.
	if err := worker.batch(r.ctx); err != nil || len(worker.retryAfter) != 0 {
		t.Fatalf("ошибка повторной проверки: %v", err)
	}
	checkAttemptRows(t, r.ctx, r.pool, `SELECT a.revision=$2 AND p.revision=2 AND p.status=a.status AND a.score IS NULL
		AND CASE WHEN $3 THEN a.status='cancelled' AND a.next_timeout_at IS NULL
			ELSE a.status='in_progress' AND a.next_timeout_at=$4 AND p.expires_at=$4 END
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		p.id, got.Revision, action == "cancel", due.Add(10*time.Minute))
}

// Кадровая правка и подтверждение расчёта проходят через обычные HTTP-маршруты.
// Сначала в очередь на adminLock встаёт кадровая транзакция. Даже при наличии
// второго, неизменившегося получателя весь прежний расчёт должен быть отклонён.
func (r assignmentRaces) locks(t *testing.T) {
	auth := &authService{store: pgAuthStore{r.pool}, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerEmployees(mux, auth, r.pool)
	registerStructure(mux, auth, r.pool)
	staff := r.editor
	staff.handler = auth.csrf(mux)
	for _, change := range []string{"Dismissal", "Position", "Transfer"} {
		t.Run(change, func(t *testing.T) {
			f := r.publication(t)
			person, stable := f.person(t), f.person(t)
			org := f.insert(t, "INSERT INTO orgs(name) VALUES ('Источник')")
			unit := f.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Цех',$1)", org)
			position := f.insert(t, "INSERT INTO positions(name,subdivision_id,collaborator_id) VALUES ('Мастер',$1,$2)", unit, person)
			f.in.OrgIDs, f.in.CollaboratorIDs = []string{org}, []string{stable}
			before := f.preview(t, "")
			if before.Counts.Recipients != 2 {
				t.Fatal(before.Counts)
			}
			post := f.confirm(t, f.request(before))
			version := func(path string) string {
				t.Helper()
				card := questionResult[struct {
					UpdatedAt string `json:"updated_at"`
				}](t, staff.request(r.ctx, "GET", path, nil), 200)
				return card.UpdatedAt
			}
			want := []string{stable}
			var method, path string
			var body []byte
			switch change {
			case "Dismissal":
				method, path = "PUT", "/admin/collaborators/"+person
				body = builderJSON(t, map[string]any{"updated_at": version(path), "lastname": "Получатель", "is_dismiss": true})
			case "Position":
				// Количество не меняется, но подтверждение относится к другой паре сотрудников.
				replacement := f.person(t)
				want = append(want, replacement)
				method, path = "PUT", "/admin/positions/"+position
				body = builderJSON(t, map[string]string{"updated_at": version(path), "name": "Мастер",
					"subdivision_id": unit, "collaborator_id": replacement})
			case "Transfer":
				method, path = "POST", "/admin/subdivisions/"+unit
				to := f.insert(t, "INSERT INTO orgs(name) VALUES ('Принимающая организация')")
				in := transferRequest{Org: to, UpdatedAt: version(path)}
				w := staff.request(r.ctx, "POST", path+"/transfer-preview", builderJSON(t, in))
				in.Revision = questionResult[transferPreview](t, w, 200).Revision
				path += "/transfer"
				body = builderJSON(t, in)
			}
			var edit, confirm *httptest.ResponseRecorder
			r.queue(t, "SELECT pg_advisory_xact_lock($1)", adminLock,
				func(ctx context.Context) { edit = staff.request(ctx, method, path, body) },
				func(ctx context.Context) { confirm = post(ctx) })
			questionResult[map[string]any](t, edit, 200)
			assignmentConflict(t, confirm, "preview_changed", "")
			f.unchanged(t)
			after := f.preview(t, "?decision=recipients")
			var ids []string
			for _, row := range after.Items {
				ids = append(ids, row.CollaboratorID)
			}
			slices.Sort(want)
			if after.PreviewRevision == before.PreviewRevision || after.Counts.Recipients != len(want) || !slices.Equal(ids, want) {
				t.Fatalf("не учтена кадровая правка: %+v", after)
			}
		})
	}
	const lockTestRow = "SELECT FROM tests WHERE id=$1 FOR UPDATE"
	t.Run("Publication", func(t *testing.T) {
		f := r.publication(t)
		card := getBuilderCard(t, r.ctx, r.author, f.testID)
		publish := publicationRequest(t, r.author, f.testID, f.in.TestVersionID, testPublishInput{
			snapshotRevisions: expectedSnapshot(&card), ExpectedPublishedVersion: card.PublishedVersion,
		})
		create := assignmentPost(t, r.admin, "", f.testID, assignmentCreateInput{
			TestID: f.testID, CollaboratorID: f.person(t), assignmentVersion: f.in.assignmentVersion,
		})
		var published, issued *httptest.ResponseRecorder
		r.queue(t, lockTestRow, f.testID,
			func(ctx context.Context) { published = publish(ctx) },
			func(ctx context.Context) { issued = create(ctx) })
		if v := questionResult[testPublication](t, published, 201); v.Version != 2 {
			t.Fatal(v)
		}
		assignmentConflict(t, issued, "version_conflict", "")
		f.unchanged(t)
	})
	t.Run("Access", func(t *testing.T) {
		f := r.publication(t)
		client, _ := f.portalEmployee(t, "race.portal")
		self := selfPost(t, client, f.testID, f.testID, 1)
		card := getBuilderCard(t, r.ctx, r.author, f.testID)
		card.AccessMode = "assigned"
		edit := builderEdit(t, r.author, card)
		var saved, issued *httptest.ResponseRecorder
		r.queue(t, lockTestRow, f.testID,
			func(ctx context.Context) { saved = edit(ctx) },
			func(ctx context.Context) { issued = self(ctx) })
		if got := questionResult[testCard](t, saved, 200); got.AccessMode != "assigned" {
			t.Fatal("режим доступа не изменился")
		}
		assignmentConflict(t, issued, "self_unavailable", "")
		f.unchanged(t)
	})
}
