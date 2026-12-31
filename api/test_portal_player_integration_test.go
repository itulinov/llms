package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type portalPlayDB struct {
	ctx   context.Context
	pool  *pgxpool.Pool
	admin questionAdmin
}

func testPostgresPortalPlayer(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	_, admin := questionAdmins(t, ctx, pool)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	db := portalPlayDB{ctx, pool, admin}
	t.Run("Commands", db.commands)
	t.Run("Resume", db.resume)
	t.Run("AnswerTypes", db.answerTypes)
	t.Run("Navigation", db.navigation)
	t.Run("Timeouts", db.timeouts)
	t.Run("Series", db.series)
	t.Run("Security", db.security)
	t.Run("Concurrency", db.concurrency)
	t.Run("Locks", db.locks)
	t.Run("Rollback", db.rollback)
	t.Run("README", func(t *testing.T) {
		t.Run("Preview", db.readmePreview)
		t.Run("Player", func(t *testing.T) { db.readmePlayer(t, false) })
		t.Run("Hidden", func(t *testing.T) { db.readmePlayer(t, true) })
	})
}

// Вручную готовим только публикацию и сотрудника. Назначение создаёт API
// этапа 17, а UUID попытки, вопроса и редакцию клиент узнаёт из ответов Portal.
type portalPlaySession struct {
	portalReadFixture
	version   assignmentVersion
	id        string
	sequence  int
	forbidden []string
	out       portalPlayerReceipt
}

func (db portalPlayDB) player(t *testing.T, s *testSnapshot) *portalPlaySession {
	t.Helper()
	f := newPortalReader(t, db.ctx, db.pool)
	f.exec(t, "UPDATE tests SET status='active', access_mode='open' WHERE id=$1", f.testID)
	v := f.publish(t, s, 1)
	return &portalPlaySession{portalReadFixture: f, version: assignmentVersion{v.ID, v.Version}}
}

func (db portalPlayDB) assign(t *testing.T, s *testSnapshot, period assignmentPeriod) *portalPlaySession {
	t.Helper()
	p := db.player(t, s)
	in := assignmentCreateInput{CollaboratorID: p.owner, TestID: p.testID, assignmentVersion: p.version, assignmentPeriod: period}
	c := assignmentAccepted(t, assignmentPost(t, db.admin, "", p.testID, in)(db.ctx))
	p.open(t, c.AssignmentID)
	return p
}

func (p *portalPlaySession) connect(pool *pgxpool.Pool, shuffle variantShuffle) {
	p.client.handler = portalPlayerRoutes(portalStore{pool}, pgAttemptStore{
		pool: pool, now: func() time.Time { return p.now }, shuffle: shuffle,
	})
}

func (p *portalPlaySession) open(t *testing.T, id string) {
	t.Helper()
	p.id = id
	w := p.client.request(p.ctx, "GET", portalPlayerPath+"/"+id, nil)
	detail := questionResult[portalPlayerDetail](t, w, 200)
	if detail.ID != id || !detail.CanStart || detail.Instruction == nil || detail.Revision != 1 {
		t.Fatalf("назначение не готово к запуску: %s", w.Body)
	}
	// Точка отсчёта после выдачи назначения. Срок сессии проверяет сама БД.
	p.now = detail.ServerTime
	p.connect(p.pool, keepVariantOrder)
	before := p.read(t)
	if before.Status != "assigned" || before.Revision != detail.Revision || before.State != nil || before.Assignment != nil {
		t.Fatal("state до запуска изменил назначение")
	}
	storedAssignmentFixture{id: id, revision: detail.Revision}.checkUnstarted(t, p.ctx, p.pool)
}

func (p *portalPlaySession) post(body []byte) *httptest.ResponseRecorder {
	return p.postContext(p.ctx, body)
}

func (p *portalPlaySession) postContext(ctx context.Context, body []byte) *httptest.ResponseRecorder {
	return p.client.request(ctx, "POST", portalPlayerPath+"/"+p.id+"/play", body)
}

func (p *portalPlaySession) response(t *testing.T, w *httptest.ResponseRecorder) portalPlayerReceipt {
	t.Helper()
	got := questionResult[portalPlayerReceipt](t, w, 200)
	checkBuilderJSON(t, got, w.Body.String())
	p.checkPortalFields(t, w, "play")
	if got.AssignmentID != p.id || !got.ServerTime.Equal(p.now) || got.Revision < 1 {
		t.Fatalf("неверное назначение, редакция или серверное время: %s", w.Body)
	}
	active := got.AttemptID != ""
	if !active && (got.TestDeadline != nil || got.SectionDeadline != nil || got.QuestionDeadline != nil) {
		t.Fatal("таймеры без активной попытки")
	}
	if got.Status != "in_progress" && got.Status != "completed" {
		if got.Assignment != nil || active || got.State != nil || got.Result != nil || got.CreditedResult != nil {
			t.Fatalf("лишние данные прохождения при статусе %s", got.Status)
		}
		return got
	}
	if got.Assignment == nil || got.Assignment.IsFinal != (got.Status == "completed") ||
		active != (got.State != nil) || active == (got.Result != nil) ||
		active && (got.Assignment.IsFinal || got.CreditedResult != nil) {
		t.Fatalf("несогласованное состояние прохождения: %s", w.Body)
	}
	if active && got.State.Question.MaxAttempts > 1 &&
		(got.State.AttemptsUsed == nil || got.State.AttemptsRemaining == nil || got.State.AnswerLocked == nil) {
		t.Fatal("нет счётчиков попыток ответа или признака блокировки")
	}
	return got
}

func (p *portalPlaySession) read(t *testing.T) portalPlayerReceipt {
	t.Helper()
	p.out = p.response(t, p.post([]byte(playerStateBody)))
	if p.out.PortalPlayerConfirmation != nil {
		t.Fatal("state вернул подтверждение команды")
	}
	return p.out
}

func (p *portalPlaySession) unchanged(t *testing.T) {
	t.Helper()
	want := p.out
	want.PortalPlayerConfirmation, want.ServerTime = nil, p.now
	got := p.read(t)
	checkBuilderJSON(t, got, string(builderJSON(t, want)))
}

func (p *portalPlaySession) command(t *testing.T, step attemptCommand) (string, []byte) {
	t.Helper()
	p.sequence++
	key := creationID("portal", p.id, fmt.Sprint(p.sequence)).String()
	body := map[string]any{"action": step.action, "request_id": key, "expected_revision": p.out.Revision}
	if step.answer != nil {
		if p.out.State == nil {
			t.Fatalf("нет текущего вопроса для %s", step.action)
		}
		body["attempt_id"], body["item_id"], body["answer"] = p.out.AttemptID, p.out.State.Question.ItemID, step.answer
	}
	if step.nextSection {
		body["next_section"] = true
	} else if step.position > 0 {
		body["position"] = step.position
	}
	return key, builderJSON(t, body)
}

func (p *portalPlaySession) send(t *testing.T, step attemptCommand) portalPlayerReceipt {
	t.Helper()
	key, body := p.command(t, step)
	return p.accept(t, step, key, p.post(body))
}

func (p *portalPlaySession) accept(t *testing.T, step attemptCommand, key string, w *httptest.ResponseRecorder) portalPlayerReceipt {
	t.Helper()
	got := p.response(t, w)
	attempt := p.out.AttemptID
	switch step.action {
	case startAttempt, nextAttempt:
		attempt = got.AttemptID
		if !questionUUID.MatchString(attempt) || got.State == nil || got.State.QuestionNumber != 1 ||
			got.State.AnsweredCount != 0 || got.State.Answer != nil || got.CreditedResult != nil {
			t.Fatalf("%s не открыл чистую попытку", step.action)
		}
	case moveQuestion, submitAnswer:
		if got.AttemptID != attempt || got.State == nil {
			t.Fatalf("%s не вернул активную попытку", step.action)
		}
	case finishAttempt, finalizeAssignment:
		if got.AttemptID != "" || got.State != nil || got.Result == nil {
			t.Fatalf("%s не вернул итог", step.action)
		}
	}
	if got.PortalPlayerConfirmation == nil || got.Replayed || got.RequestID != key || got.AcceptedAttemptID != attempt ||
		got.AcceptedRevision != p.out.Revision+1 || got.Revision != got.AcceptedRevision {
		t.Fatalf("ошибка подтверждения %s: %+v", step.action, got.PortalPlayerConfirmation)
	}
	checkAttemptRows(t, p.ctx, p.pool, `SELECT a.revision=c.accepted_revision AND a.revision=$3
		AND a.status=$4 AND c.action=$5 AND coalesce(c.attempt_id::text,'')=$6
		FROM test_assignments a JOIN test_assignment_commands c ON c.assignment_id=a.id
		WHERE a.id=$1 AND c.request_id=$2`, p.id, key, got.Revision, got.Status, step.action, attempt)
	p.out = got
	return got
}

func (p *portalPlaySession) reject(t *testing.T, step attemptCommand, status int, code, field string) {
	t.Helper()
	_, body := p.command(t, step)
	checkQuestionHTTPError(t, p.post(body), status, code, field)
	p.unchanged(t)
}

// Сверяем Portal с двумя прохождениями «Мер длины» из README. Из ответа
// предпросмотра читаем только общие поля. Состав самого HTTP-ответа,
// включая отсутствие разбора засчитанной попытки, проверяет p.response.
func (db portalPlayDB) readmePreview(t *testing.T) {
	var steps []struct {
		Request  json.RawMessage
		Response portalPlayerReceipt
	}
	raw := readmeTestExamples(t, "test-preview", "sequence")["sequence"]
	if err := json.Unmarshal(raw, &steps); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 6 {
		t.Fatalf("ожидалось шесть шагов в примере README, получено %d", len(steps))
	}
	p := &portalPlaySession{portalReadFixture: newPortalReader(t, db.ctx, db.pool)}
	v := p.publish(t, readmeExtendedPublication(t).snapshot, 1)
	p.open(t, p.assign(t, v, steps[0].Response.ServerTime).id)
	for i, step := range steps {
		in, problem := readPreviewRequest(publishRequest(previewPath, string(step.Request)))
		if problem != nil {
			t.Fatalf("шаг %d: %v", i+1, problem)
		}
		want := step.Response
		want.AssignmentID, want.Revision, want.Status = p.id, p.out.Revision, "in_progress"
		p.now = want.ServerTime
		if in.action == "advance_wait" {
			// В Portal интервал истекает по серверному времени.
			p.read(t)
		} else {
			if in.itemID != "" && (p.out.State == nil || p.out.State.Question.ItemID != in.itemID) {
				t.Fatalf("шаг %d: ожидался вопрос %s", i+1, in.itemID)
			}
			sent := p.send(t, attemptCommand{action: attemptAction(in.action), answer: in.answer})
			want.Revision++
			want.AttemptID = sent.AttemptID
			if in.action == "finalize" {
				want.Status = "completed"
			}
			p.unchanged(t)
		}
		checkBuilderJSON(t, p.out, string(builderJSON(t, want)))
	}
}

// Отправляем через HTTP тела из test-player. Подставляем только UUID,
// которые PostgreSQL создаёт для назначения и каждого запуска.
func (db portalPlayDB) readmePlayer(t *testing.T, hidden bool) *portalPlaySession {
	e := readPortalPlayerExamples(t)
	snapshot := readmeExtendedPublication(t).snapshot
	snapshot.Test.Data.Results.ShowResult = !hidden
	p := &portalPlaySession{portalReadFixture: newPortalReader(t, db.ctx, db.pool)}
	v := p.publish(t, snapshot, 1)
	p.open(t, p.assign(t, v, e.instruction.AssignedAt).id)
	row := p.page(t, "?limit=10&offset=0", 1, 1)[0]
	detail := p.detail(t, row)
	// Время GET берётся из statement_timestamp(), для команд задаём часы примера.
	row.ID, row.ServerTime = e.list.Items[0].ID, e.list.Items[0].ServerTime
	detail.ID, detail.ServerTime = e.instruction.ID, e.instruction.ServerTime
	checkBuilderJSON(t, row, string(builderJSON(t, e.list.Items[0])))
	checkBuilderJSON(t, detail, string(builderJSON(t, e.instruction)))

	ids := []string{e.instruction.ID, p.id}
	replaceIDs := func(raw json.RawMessage) string {
		return strings.NewReplacer(ids...).Replace(string(raw))
	}
	for _, step := range e.sequence {
		want := step.Response
		p.now = want.ServerTime
		p.out = p.response(t, p.post([]byte(replaceIDs(step.Request))))
		if want.AttemptID != "" {
			ids = append(ids, want.AttemptID, p.out.AttemptID)
		}
		if hidden && want.Result != nil {
			want.Result = &portalPlayerResult{CompletionMessage: want.Result.CompletionMessage}
			want.CreditedResult = nil
		}
		checkBuilderJSON(t, p.out, replaceIDs(builderJSON(t, want)))
		p.unchanged(t)
	}
	if hidden {
		e.hidden.AssignmentID = p.id
		checkBuilderJSON(t, p.out, string(builderJSON(t, e.hidden)))
		return p
	}

	p.now = e.replay.ServerTime
	replayed := p.response(t, p.post([]byte(replaceIDs(e.sequence[1].Request))))
	checkBuilderJSON(t, replayed, replaceIDs(builderJSON(t, e.replay)))
	w := p.post([]byte(replaceIDs(e.conflict.Request)))
	checkQuestionHTTPError(t, w, 409, e.conflict.Response.Code, e.conflict.Response.Field)
	checkBuilderJSON(t, e.conflict.Response, w.Body.String())
	p.unchanged(t)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT status='completed' AND revision=6 AND attempts_started=2
		AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id)=5
		AND (SELECT count(*) FROM test_assignment_attempts p JOIN test_assignment_answers b ON b.attempt_id=p.id
			JOIN test_answer_attempts e ON e.assignment_answer_id=b.id WHERE p.assignment_id=a.id)=2
		FROM test_assignments a WHERE id=$1`, p.id)
	return p
}

func (db portalPlayDB) commands(t *testing.T) {
	t.Run("SelfAndReassign", func(t *testing.T) {
		p := db.player(t, singleQuestionAssignment(t))
		first := assignmentAccepted(t, selfPost(t, p.client, p.testID, p.testID, 1)(db.ctx))
		p.open(t, first.AssignmentID)
		start := p.send(t, attemptCommand{action: startAttempt})
		done := p.send(t, finishStep(rightChoice))
		if done.Status != "completed" || done.Result.ScorePercent != "100.00" {
			t.Fatal("самостоятельное назначение не завершилось после успеха")
		}
		in := assignmentReassignInput{Revision: done.Revision, assignmentVersion: p.version}
		next := assignmentAccepted(t, assignmentPost(t, db.admin, "/"+p.id+"/reassign", p.id, in)(db.ctx))
		p.open(t, next.AssignmentID)
		again := p.send(t, attemptCommand{action: startAttempt})
		p.send(t, finishStep(wrongChoice))
		p.send(t, attemptCommand{action: finalizeAssignment})
		checkAttemptRows(t, db.ctx, db.pool, `SELECT a.previous_assignment_id=b.id AND b.source_type='self'
			AND a.status='completed' AND b.status='completed' AND a.score=0 AND b.score=b.max_score
			AND a.credited_attempt_id=$3 AND b.credited_attempt_id=$4 AND a.credited_attempt_id<>b.credited_attempt_id
			FROM test_assignments a,test_assignments b WHERE a.id=$1 AND b.id=$2`,
			p.id, first.AssignmentID, again.AttemptID, start.AttemptID)
	})
	t.Run("Bulk", func(t *testing.T) {
		p := db.player(t, singleQuestionAssignment(t))
		_, other := p.portalEmployee(t, "bulk.second")
		f := bulkFixture{p.recipientFixture, db.admin, assignmentPreviewInput{TestID: p.testID, assignmentVersion: p.version}}
		f.in.CollaboratorIDs = []string{p.owner, other}
		preview := f.preview(t, "")
		result := questionResult[assignmentBulkResult](t, f.confirm(t, f.request(preview))(db.ctx), 201)
		p.open(t, p.page(t, "", 1, 1)[0].ID)
		p.send(t, attemptCommand{action: startAttempt})
		p.send(t, finishStep(rightChoice))
		checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=2
			AND count(*) FILTER (WHERE id=$2 AND status='completed' AND attempts_started=1)=1
			AND count(*) FILTER (WHERE collaborator_id=$3 AND status='assigned' AND attempts_started=0)=1
			FROM test_assignments WHERE creation_operation_id=$1`, result.OperationID, p.id, other)
	})
}

func (db portalPlayDB) resume(t *testing.T) {
	s := variantSnapshotV3(t, false)
	s.Sections[0].OrderMode = "sequential"
	p := db.assign(t, s, assignmentPeriod{})
	org := p.insert(t, "INSERT INTO orgs(name) VALUES ('Компания')")
	unit := p.insert(t, "INSERT INTO subdivisions(name,org_id) VALUES ('Отдел',$1)", org)
	position := p.insert(t, `INSERT INTO positions(name,subdivision_id,collaborator_id)
		VALUES ('Инженер',$1,$2)`, unit, p.owner)
	p.connect(db.pool, rotateVariant)
	first := p.send(t, attemptCommand{action: startAttempt})
	if first.State.QuestionsCount != 5 || len(first.State.Question.Options) != 2 || first.State.Question.Options[0].ID != answerID2 {
		t.Fatal("не применены выборка и перестановка ответов")
	}
	p.now = p.now.Add(time.Second)
	p.send(t, answerStep(wrongChoice))
	second := p.send(t, moveStep(2, "null"))
	if second.State.Question.ItemID != s.Sections[0].Items[2].ID || second.State.Question.Type != questionGapFill {
		t.Fatal("в вариант не попал выбранный вопрос")
	}
	const savedText = `{"text":"  Принятый\nответ  "}`
	p.send(t, answerStep(savedText))
	p.unchanged(t)

	// После выхода изменились кадровые данные и появилась новая публикация.
	// Повторный вход использует новую сессию, другой пул и другой порядок выборки.
	p.exec(t, "DELETE FROM portal_sessions WHERE collaborator_id=$1", p.owner)
	p.exec(t, "UPDATE collaborators SET lastname='Новая фамилия' WHERE id=$1", p.owner)
	p.exec(t, "UPDATE positions SET name='Руководитель' WHERE id=$1", position)
	newer := singleQuestionAssignment(t)
	newer.Test.Name = "Следующая публикация"
	newer.Test.Revision++
	p.publish(t, newer, 2)
	fresh, err := pgxpool.NewWithConfig(db.ctx, db.pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	p.client = p.portalSession(t, p.owner, p.client.login)
	p.connect(fresh, keepVariantOrder)
	p.now = first.ServerTime.Add(15 * time.Second)
	v := testPublication{ID: p.version.TestVersionID}
	before := publishedHistory(t, db.ctx, db.pool, v)
	for range 2 {
		p.unchanged(t)
	}
	if publishedHistory(t, db.ctx, db.pool, v) != before {
		t.Fatal("повторное чтение изменило сохранённый вариант или историю")
	}
	checkBuilderJSON(t, p.out.State.Answer, savedText)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT a.collaborator_fullname='Сотрудник'
		AND a.org_id=$2 AND a.org_name='Компания' AND a.subdivision_id=$3 AND a.subdivision_name='Отдел'
		AND a.position_id=$4 AND a.position_name='Инженер' AND a.test_version_id=$5 AND a.started_at=$6
		AND a.attempts_started=1 AND p.id=$7 AND p.issued_count=5 AND p.current_position=2
		AND (SELECT count(*)=5 AND count(started_at)=2 AND count(answer)=2
			AND count(*) FILTER (WHERE position=1 AND data->'option_ids'=$8::jsonb)=1
			FROM test_assignment_answers WHERE attempt_id=p.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		p.id, org, unit, position, p.version.TestVersionID, first.ServerTime, first.AttemptID,
		builderJSON(t, issuedIDs(first.State.Question.Options)))
	back := p.send(t, moveStep(1, "null"))
	if !reflect.DeepEqual(back.State.Question, first.State.Question) || back.State.Answer == nil ||
		back.State.Answer.OptionID != answerID2 || *back.State.AttemptsRemaining != 1 {
		t.Fatal("возврат потерял исходный порядок, ответ или оставшуюся попытку")
	}
	p.send(t, answerStep(rightChoice))
	back = p.send(t, moveStep(2, "null"))
	if !sameAttemptTime(back.QuestionDeadline, second.QuestionDeadline) {
		t.Fatal("повторный показ вопроса перезапустил таймер")
	}
	checkBuilderJSON(t, back.State.Answer, savedText)
}

// Один и тот же путь по шести вопросам для трёх поколений публикаций.
// Лимиты заданы независимо от ответа сервера, включая две замены в 3/3.
func (db portalPlayDB) answerTypes(t *testing.T) {
	for _, tc := range []struct {
		version      int
		limits       []int
		text, number string
	}{
		{1, []int{1, 1, 1, 1, 1, 1}, `{"text":"  Эталон  с пробелами "}`, `{"value":-999999999.999999}`},
		{2, []int{1, 1, 73, 3, 1, 1}, `{"text":"Несколько  Книг\nдля чтения  дома"}`, `{"value":-24.560001}`},
		{3, []int{2, 1, 73, 1, 1, 1}, `{"text":"Учебник"}`, `{"value":0}`},
	} {
		t.Run(fmt.Sprintf("V%d", tc.version), func(t *testing.T) {
			s := storedSnapshot(t, tc.version)
			s.Test.Data.Navigation.AllowSkip = false
			p := db.assign(t, s, assignmentPeriod{})
			start := p.send(t, attemptCommand{action: startAttempt})
			kinds := []questionType{questionMultipleChoice, questionMultipleResponse, questionGapFill,
				questionNumerical, questionMatchItem, questionOrder}
			answers := []string{rightChoice, answerIDs("option_ids", answerID2, answerID1), tc.text, tc.number,
				"", answerIDs("ordered_ids", answerID1, answerID2)}
			stored := make([]json.RawMessage, len(kinds))
			for i, kind := range kinds {
				state := p.out.State
				if state.Question.Type != kind || state.QuestionNumber != i+1 || state.QuestionsCount != 6 ||
					state.AnsweredCount != i || state.Answer != nil || state.Position != i%3+1 || state.SectionNumber != i/3+1 {
					t.Fatalf("ожидалась первая выдача вопроса %d (%s)", i+1, kind)
				}
				if kind == questionMatchItem {
					// Два одинаковых названия справа, выбираем разные UUID.
					q := state.Question
					if len(q.Left) != 2 || len(q.Right) != 2 || q.Right[0].Text != q.Right[1].Text {
						t.Fatal("потеряны элементы соответствия")
					}
					answers[i] = string(builderJSON(t, testAnswer{Pairs: []testAnswerPair{
						{q.Left[0].ID, q.Right[1].ID}, {q.Left[1].ID, q.Right[0].ID},
					}}))
				}
				answer := answers[i]
				stored[i] = json.RawMessage(answer)
				if kind == questionMultipleChoice {
					stored[i] = builderJSON(t, testAnswer{OptionID: strings.ToUpper(answerID1)})
				}
				if limit := tc.limits[i]; limit > 1 {
					if state.Question.MaxAttempts != limit || state.AttemptsRemaining == nil || *state.AttemptsRemaining != limit {
						t.Fatalf("%s: ожидался лимит %d", kind, limit)
					}
					got := p.send(t, answerStep(answer)).State
					checkBuilderJSON(t, got.Answer, string(stored[i]))
					if !*got.AnswerLocked || *got.AttemptsUsed != 1 || *got.AttemptsRemaining != limit-1 {
						t.Fatalf("%s: неверные счётчики принятого ответа", kind)
					}
					p.unchanged(t)
					answer = "null"
				} else if state.Question.MaxAttempts != 0 || state.AttemptsUsed != nil || state.AttemptsRemaining != nil {
					t.Fatalf("%s: лишние счётчики при однократной отправке", kind)
				}
				switch i {
				case 2:
					p.send(t, sectionStep(answer))
				case 5:
					p.send(t, finishStep(answer))
				default:
					p.send(t, moveStep(state.Position+1, answer))
				}
			}
			done := p.out
			if done.Status != "completed" || done.Result.ScorePercent != "100.00" || done.Result.Score != "100000049.3824" ||
				done.Result.Grade != "Зачёт" || done.Result.IsPassed == nil || !*done.Result.IsPassed ||
				done.Result.CompletionMessage != s.Test.Data.CompletionMessage ||
				(done.CreditedResult != nil) != (tc.version == 3) {
				t.Fatalf("неверная итоговая сводка: %+v", done.Result)
			}
			p.unchanged(t)
			checkAttemptRows(t, db.ctx, db.pool, `SELECT a.credited_attempt_id=$2 AND p.score=a.score AND p.score=p.max_score
				AND a.score=$3::numeric AND a.is_passed AND p.issued_count=6 AND jsonb_array_length(p.data->'results')=2
				AND (v.data->>'schema_version')::int=$4 AND (v.data->>'grading_engine_version')::int=$4
				AND (SELECT count(*)=6 AND bool_and(b.is_correct AND b.score=b.max_score AND b.answer=e.answer
					AND e.is_correct AND e.score=b.score AND e.event_type='submitted')
					AND jsonb_agg(b.answer-'schema_version' ORDER BY b.position)=$5::jsonb
					AND array_agg(b.max_answer_attempts ORDER BY b.position)=$6::int[]
					FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
					WHERE b.attempt_id=p.id)
				FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id
				JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
				p.id, start.AttemptID, string(done.Result.Score), tc.version, builderJSON(t, stored), tc.limits)
		})
	}
}

func (db portalPlayDB) navigation(t *testing.T) {
	t.Run("EditClearSkip", func(t *testing.T) {
		s := storedSnapshot(t, 1)
		s.Sections[0].Data.Navigation = testNavigationOverrides{}
		p := db.assign(t, s, assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		p.reject(t, answerStep(rightChoice), 400, "test_validation_failed", "action")
		p.send(t, moveStep(3, wrongChoice))
		back := p.send(t, moveStep(1, "null")).State
		checkBuilderJSON(t, back.Answer, wrongChoice)
		if !reflect.DeepEqual(back.SectionAnswered, []bool{true, false, false}) || back.AnsweredCount != 1 {
			t.Fatal("пропуск второго и третьего вопросов изменил карту ответов")
		}
		p.send(t, moveStep(2, rightChoice))
		back = p.send(t, moveStep(1, "null")).State
		if back.Answer == nil || !strings.EqualFold(back.Answer.OptionID, answerID1) {
			t.Fatal("не восстановлен исправленный ответ")
		}
		p.send(t, moveStep(2, "null"))
		back = p.send(t, moveStep(1, "null")).State
		if back.Answer != nil || back.AnsweredCount != 0 || back.SectionAnswered[0] {
			t.Fatal("очистка не сняла отметку об ответе")
		}
		p.unchanged(t)
		checkAttemptRows(t, db.ctx, db.pool, `SELECT count(*)=3 AND bool_and(b.position=1 AND b.answer IS NULL
			AND b.answered_at IS NULL AND b.is_correct IS NULL AND b.score=0 AND e.attempt_number IS NULL)
			AND array_agg(e.event_type ORDER BY e.sequence_number)=ARRAY['submitted','submitted','cleared']
			AND array_agg(e.is_correct ORDER BY e.sequence_number)=ARRAY[false,true,NULL]
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
			WHERE b.assignment_id=$1`, p.id)
	})
	t.Run("SectionsAndLimits", func(t *testing.T) {
		s := storedSnapshot(t, 3)
		show, back := true, false
		s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, ShowQuestionMap: &show}
		s.Sections[0].Data.Navigation.AllowBack = &back
		s.Sections[1].Data.Navigation.Mode = ptr("sequential")
		p := db.assign(t, s, assignmentPeriod{})
		bad := func(step attemptCommand, field string) {
			t.Helper()
			p.reject(t, step, 400, "test_validation_failed", field)
		}
		first := p.send(t, attemptCommand{action: startAttempt}).State
		if first.Navigation.AllowBack || first.Navigation.AllowSkip || first.Question.MaxAttempts != 2 {
			t.Fatal("не применены настройки раздела или лимит размещения")
		}
		bad(moveStep(2, "null"), "answer")
		bad(moveStep(2, rightChoice), "answer")
		one := p.send(t, answerStep(wrongChoice)).State
		if *one.AnswerLocked || *one.AttemptsRemaining != 1 {
			t.Fatal("после ошибки должна остаться одна отправка")
		}
		two := p.send(t, answerStep(wrongChoice)).State
		if !*two.AnswerLocked || *two.AttemptsUsed != 2 || *two.AttemptsRemaining != 0 || two.AnsweredCount != 1 {
			t.Fatal("после двух ошибок ответ должен быть заблокирован")
		}
		bad(answerStep(rightChoice), "answer")
		bad(moveStep(3, "null"), "position")
		bad(sectionStep("null"), "position")
		bad(finishStep("null"), "action")
		p.send(t, moveStep(2, "null"))
		multi := answerIDs("option_ids", answerID1, answerID2)
		bad(moveStep(1, multi), "position")
		third := p.send(t, moveStep(3, multi)).State
		if third.Question.Hint != *s.Sections[0].Items[2].Question.Data.Hint || third.Question.MaxAttempts != 73 {
			t.Fatal("потеряны подсказка или лимит банка")
		}
		p.send(t, answerStep(`{"text":"Учебник"}`))
		next := p.send(t, sectionStep("null")).State
		if next.SectionNumber != 2 || next.Position != 1 || next.QuestionNumber != 4 || next.AnsweredCount != 3 ||
			next.Navigation.Mode != "sequential" || !next.Navigation.AllowBack ||
			next.Navigation.ShowQuestionMap == nil || !*next.Navigation.ShowQuestionMap ||
			next.Question.MaxAttempts != 0 || next.AttemptsRemaining != nil {
			t.Fatal("неверные настройки второго раздела или замена лимита трёх отправок одной")
		}
		bad(answerStep(`{"value":0}`), "action")
		bad(moveStep(3, `{"value":0}`), "position")
		bad(sectionStep(`{"value":0}`), "action")
		p.send(t, moveStep(2, `{"value":0}`))
		checkAttemptRows(t, db.ctx, db.pool, `SELECT p.current_position=5 AND p.current_section_id=$2
			AND p.data#>>'{sections,0,finish_reason}'='submitted'
			AND (SELECT count(*)=5 AND count(*) FILTER (WHERE b.position=1 AND b.answer_locked
				AND b.attempts_used=2 AND NOT e.is_correct)=2
				AND count(*) FILTER (WHERE b.position=4 AND b.max_answer_attempts=1 AND e.is_correct)=1
				FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
				WHERE b.attempt_id=p.id)
			FROM test_assignment_attempts p WHERE p.assignment_id=$1`, p.id, s.Sections[1].ID)
	})
}

func (db portalPlayDB) timeouts(t *testing.T) {
	t.Run("Answer", db.answerTimeout)

	// 5 с на вопрос, 30 с на раздел, 45 с на попытку вместо 90 из публикации.
	// Сотрудник возвращается через 35 с. Отсчёт второго раздела уже начался,
	// а время ответа на его первый вопрос должно отсчитываться с выдачи.
	s := storedSnapshot(t, 2)
	question, section, limit := 5, 60, 45
	s.Sections[0].Items[0].Question.Data.Settings.TimeLimitSeconds = &question
	s.Sections[0].Items[0].Question.Data.Settings.MaxAttempts = 2
	s.Sections[1].TimeLimitSeconds = &section
	s.Sections[1].Items[0].Question.Data.Settings.TimeLimitSeconds = &question
	p := db.assign(t, s, assignmentPeriod{TimeLimitSeconds: &limit})
	start := p.send(t, attemptCommand{action: startAttempt})
	at := func(seconds int) time.Time { return start.ServerTime.Add(time.Duration(seconds) * time.Second) }
	if !sameAttemptTime(start.TestDeadline, attemptTimestamp(at(45))) ||
		!sameAttemptTime(start.SectionDeadline, attemptTimestamp(at(30))) ||
		!sameAttemptTime(start.QuestionDeadline, attemptTimestamp(at(5))) {
		t.Fatal("неверные сроки вопроса, раздела или попытки")
	}
	p.now = at(1)
	saved := p.send(t, answerStep(wrongChoice))
	p.now = at(5).Add(-time.Microsecond)
	p.unchanged(t)
	p.now = at(5)
	expired := p.read(t)
	if expired.Revision != saved.Revision+1 || expired.State == nil || expired.State.TimeExpired == nil ||
		!*expired.State.TimeExpired || !*expired.State.AnswerLocked || *expired.State.AttemptsUsed != 1 ||
		!reflect.DeepEqual(expired.State.SectionExpired, []bool{true, false, false}) ||
		expired.State.Answer == nil || expired.State.Answer.OptionID != answerID2 {
		t.Fatal("истечение вопроса потеряло ответ или не заблокировало повтор")
	}
	p.reject(t, answerStep(rightChoice), 400, "test_validation_failed", "answer")
	p.now = at(35)
	next := p.read(t)
	if next.Revision != expired.Revision+1 || next.AttemptID != start.AttemptID || next.State.QuestionNumber != 4 ||
		next.State.AnsweredCount != 1 || !sameAttemptTime(next.SectionDeadline, attemptTimestamp(at(90))) ||
		!sameAttemptTime(next.QuestionDeadline, attemptTimestamp(at(40))) || !sameAttemptTime(next.TestDeadline, start.TestDeadline) {
		t.Fatal("возвращение после тайм-аута раздела изменило сроки или позицию")
	}
	p.unchanged(t)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT a.next_timeout_at=$2 AND p.section_started_at=$3
		AND p.data#>>'{sections,0,finish_reason}'='timeout'
		AND (SELECT count(started_at)=2 AND count(*) FILTER (WHERE position=4 AND started_at=$4
			AND question_deadline=$2)=1 FROM test_assignment_answers WHERE attempt_id=p.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		p.id, at(40), at(30), at(35))
	p.now = at(50)
	done := p.read(t)
	if done.Status != "completed" || done.State != nil || done.Result.Score != "0.0000" ||
		done.TestDeadline != nil || done.SectionDeadline != nil || done.QuestionDeadline != nil {
		t.Fatal("общий таймер не закрыл попытку")
	}
	p.unchanged(t)
	checkAttemptRows(t, db.ctx, db.pool, `SELECT a.finished_at=$2 AND a.next_timeout_at IS NULL
		AND p.finished_at=$2 AND p.finish_reason='timeout' AND p.score=0 AND p.id=a.credited_attempt_id
		AND (SELECT count(*)=2 FROM test_assignment_commands WHERE assignment_id=a.id)
		AND (SELECT count(started_at)=2 AND count(answer)=1 AND count(*) FILTER (WHERE time_expired)=2
			FROM test_assignment_answers WHERE attempt_id=p.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`, p.id, at(45))
}

// Переносим заполненную 012 штатным путём. В активной попытке сотрудник
// уже ответил на первый вопрос, открыл второй и затем прервал прохождение.
func testPortalLegacy(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	sql := prepareAttemptUpgrade(t, ctx, pool)
	if applied, err := migrateAttempts(ctx, pool, string(sql)); err != nil || !applied {
		t.Fatalf("переход на 013 с активной попыткой: %v", err)
	}
	migration, err := os.ReadFile("../postgres/migrations/014_manage_test_assignments.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(migration)); err != nil {
		t.Fatal(err)
	}
	f := recipientFixture{ctx: ctx, pool: pool}
	p := &portalPlaySession{portalReadFixture: portalReadFixture{recipientFixture: f}}
	var attempt, option string
	var revision int64
	var deadline time.Time
	err = pool.QueryRow(ctx, `SELECT a.id::text,a.collaborator_id::text,a.revision,p.id::text,
		a.last_activity_at,p.section_deadline,b.data#>>'{option_ids,0}'
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id
		JOIN test_assignment_answers b ON b.attempt_id=p.id AND b.position=2
		WHERE a.assignment_key='active'`).Scan(&p.id, &p.owner, &revision, &attempt, &p.now, &deadline, &option)
	if err != nil {
		t.Fatal(err)
	}
	p.now = p.now.UTC()
	p.exec(t, "UPDATE collaborators SET login='legacy.player' WHERE id=$1", p.owner)
	p.exec(t, "INSERT INTO portal_credentials(collaborator_id,password_hash) VALUES ($1,'unused')", p.owner)
	p.client = p.portalSession(t, p.owner, "legacy.player")
	p.connect(pool, rotateVariant)
	active := p.read(t)
	if active.Revision != revision || active.AttemptID != attempt || active.State == nil || active.Assignment.AttemptLimit != 1 ||
		active.Assignment.AttemptsRemaining != 0 || active.State.Position != 2 || active.State.AnsweredCount != 1 ||
		len(active.State.Question.Options) != 2 || active.State.Question.Options[0].ID != option ||
		!sameAttemptTime(active.SectionDeadline, &deadline) {
		t.Fatal("не восстановлены позиция, срок или порядок перенесённой попытки")
	}
	p.now = p.now.Add(time.Second)
	third := p.send(t, moveStep(3, string(builderJSON(t, testAnswer{OptionID: option})))).State
	if third.Position != 3 || third.AnsweredCount != 2 || len(third.Question.Options) != 2 {
		t.Fatal("не открыт последний вопрос перенесённого варианта")
	}
	p.now = p.now.Add(time.Second)
	done := p.send(t, finishStep(string(builderJSON(t, testAnswer{OptionID: third.Question.Options[0].ID}))))
	if done.Status != "completed" || done.Result.Score != "2.5000" || done.Result.ScorePercent != "50.00" ||
		done.CreditedResult != nil || done.Assignment.CanStartNext || done.Assignment.AttemptLimit != 1 {
		t.Fatalf("неверный итог legacy: %+v", done.Result)
	}
	p.unchanged(t)
	checkAttemptRows(t, ctx, pool, `SELECT a.credited_attempt_id=$2 AND a.score=2.5 AND a.attempts_started=1
		AND a.collaborator_fullname='Петрова' AND p.data->>'legacy'='true' AND p.effective_due_at=a.due_at
		AND (SELECT count(*)=3 AND count(*) FILTER (WHERE b.position=1 AND e.event_type='legacy')=1
			AND count(*) FILTER (WHERE e.event_type='submitted')=2
			FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
			WHERE b.attempt_id=p.id)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`, p.id, attempt)
	p.reject(t, attemptCommand{action: nextAttempt}, 409, "test_attempt_closed", "attempt_id")

	// У попытки, завершённой ещё на 012, есть только сводные показатели.
	// Чтение не должно требовать отсутствующих результатов разделов.
	if err := pool.QueryRow(ctx, `SELECT a.id::text,a.revision FROM test_assignments a
		JOIN test_assignment_attempts p ON p.id=a.credited_attempt_id
		WHERE a.assignment_key='current' AND p.data ? 'legacy' AND NOT p.data ? 'results'`).Scan(&p.id, &revision); err != nil {
		t.Fatal(err)
	}
	closed := p.read(t)
	if closed.Status != "completed" || closed.Revision != revision || closed.Result.Score != "3.7500" ||
		closed.Result.ScorePercent != "75.00" || closed.Result.Grade != "Зачёт" || closed.CreditedResult != nil {
		t.Fatalf("изменена сводка завершённой попытки 012: %+v", closed.Result)
	}
}

func (db portalPlayDB) series(t *testing.T) {
	for _, tc := range []struct {
		name, policy string
		diagnostic   bool
		credit       int
	}{
		{"Best", "best", false, 1},
		{"Last", "last", false, 2},
		{"Diagnostic", "best", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: tc.policy, AllowAfterPass: !tc.diagnostic, IntervalSeconds: 10}
			if tc.diagnostic {
				s.Test.Data.PassingMode, s.Test.Data.RequireAllSections, s.Test.PassingPercent = "none", false, nil
			}
			p := db.assign(t, s, assignmentPeriod{})
			first := p.send(t, attemptCommand{action: startAttempt})
			p.now = p.now.Add(time.Second)
			wait := p.send(t, finishStep(rightChoice))
			nextAt := p.now.Add(10 * time.Second)
			if wait.Status != "in_progress" || wait.Assignment.CanStartNext || wait.Assignment.AttemptsRemaining != 1 ||
				!sameAttemptTime(wait.Assignment.NextAttemptAt, &nextAt) || wait.Assignment.StartBefore != nil ||
				wait.Result.ScorePercent != "100.00" || (wait.Result.IsPassed == nil) != tc.diagnostic ||
				wait.CreditedResult == nil || wait.CreditedResult.AttemptNumber != 1 {
				t.Fatal("после успешного или диагностического прохождения ожидался интервал")
			}
			p.now = nextAt.Add(-time.Microsecond)
			p.reject(t, attemptCommand{action: nextAttempt}, 409, "test_next_attempt_unavailable", "action")
			p.now = nextAt
			ready := p.read(t)
			before := first.ServerTime.Add(7 * 24 * time.Hour)
			if ready.Revision != wait.Revision || !ready.Assignment.CanStartNext || ready.Assignment.NextAttemptAt != nil ||
				!sameAttemptTime(ready.Assignment.StartBefore, &before) {
				t.Fatal("граница интервала не открыла повтор или изменила редакцию")
			}
			second := p.send(t, attemptCommand{action: nextAttempt})
			if second.AttemptID == first.AttemptID || second.Assignment.AttemptNumber != 2 || second.Assignment.AttemptsRemaining != 0 ||
				!sameAttemptTime(second.TestDeadline, attemptTimestamp(nextAt.Add(90*time.Second))) {
				t.Fatal("повтор не получил отдельную попытку и новый таймер")
			}
			p.now = p.now.Add(time.Second)
			done := p.send(t, finishStep(wrongChoice))
			want := wait.Result
			if tc.credit == 2 {
				want = done.Result
			}
			if done.Status != "completed" || !done.Assignment.IsFinal || done.Assignment.CanStartNext ||
				done.Result.ScorePercent != "0.00" || (done.Result.IsPassed == nil) != tc.diagnostic ||
				done.CreditedResult == nil || done.CreditedResult.AttemptNumber != tc.credit ||
				!reflect.DeepEqual(done.CreditedResult.playerTotals, want.playerTotals) {
				t.Fatalf("неверный итог серии: последняя %+v, зачёт %+v", done.Result, done.CreditedResult)
			}
			p.unchanged(t)
			checkAttemptRows(t, db.ctx, db.pool, `SELECT a.status='completed' AND a.attempts_started=2 AND c.attempt_number=$2
				AND c.score=a.score AND c.score_percent=$3::numeric AND (a.is_passed IS NULL)=$4 AND c.is_diagnostic=$4
				AND a.finished_at=$5 AND a.valid_until=c.finished_at+interval '8760 hours'
				AND a.next_attempt_at IS NULL AND a.next_timeout_at IS NULL
				AND (SELECT count(*)=2 AND bool_and(status='completed') FROM test_assignment_attempts WHERE assignment_id=a.id)
				FROM test_assignments a JOIN test_assignment_attempts c ON c.id=a.credited_attempt_id WHERE a.id=$1`,
				p.id, tc.credit, string(done.CreditedResult.ScorePercent), tc.diagnostic, done.ServerTime)
		})
	}
	for _, reselect := range []bool{false, true} {
		t.Run(fmt.Sprintf("Reselect=%t", reselect), func(t *testing.T) {
			s := variantSnapshotV3(t, reselect)
			s.Sections = s.Sections[:1]
			s.Sections[0].OrderMode = "sequential"
			s.Test.Data.Attempts.Limit = 2
			p := db.assign(t, s, assignmentPeriod{})
			first := p.send(t, attemptCommand{action: startAttempt})
			optional := p.send(t, moveStep(2, "null")).State.Question.ItemID
			p.send(t, finishStep("null"))
			p.connect(db.pool, rotateVariant)
			p.now = p.now.Add(time.Second)
			second := p.send(t, attemptCommand{action: nextAttempt})
			next := p.send(t, moveStep(2, "null")).State.Question.ItemID
			items := s.Sections[0].Items
			if first.State.Question.ItemID != items[0].ID || second.State.Question.ItemID != items[0].ID ||
				optional != items[1].ID || (!reselect && next != optional) || (reselect && next != items[2].ID) ||
				reflect.DeepEqual(first.State.Question.Options, second.State.Question.Options) {
				t.Fatal("повтор нарушил состав выборки или не перемешал варианты ответа")
			}
			p.send(t, finishStep("null"))
			checkAttemptRows(t, db.ctx, db.pool, `SELECT array_agg(item_id::text ORDER BY p.attempt_number,b.position)=$2::text[]
				FROM test_assignment_answers b JOIN test_assignment_attempts p ON p.id=b.attempt_id
				WHERE b.assignment_id=$1`, p.id, []string{items[0].ID, optional, items[0].ID, next})
		})
	}
	for _, tc := range []struct {
		name             string
		finalizeCommands int
	}{
		{"Finalize", 1},
		{"WindowClosed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts.IntervalSeconds = 10
			p := db.assign(t, s, assignmentPeriod{})
			first := p.send(t, attemptCommand{action: startAttempt})
			p.now = p.now.Add(time.Second)
			wait := p.send(t, finishStep(wrongChoice))
			if wait.Assignment.AttemptsRemaining != 2 || wait.Assignment.NextAttemptAt == nil {
				t.Fatal("до закрытия должны оставаться два запуска")
			}
			var done portalPlayerReceipt
			var finished time.Time
			if tc.finalizeCommands == 1 {
				p.now = p.now.Add(time.Second)
				finished = p.now
				done = p.send(t, attemptCommand{action: finalizeAssignment})
			} else {
				// При следующем обращении окно запуска уже закрылось.
				finished = first.ServerTime.Add(7 * 24 * time.Hour)
				p.now = finished.Add(time.Hour)
				done = p.read(t)
			}
			if done.Revision != wait.Revision+1 || done.Status != "completed" || done.Assignment.AttemptsRemaining != 0 ||
				done.Assignment.NextAttemptAt != nil || !reflect.DeepEqual(done.CreditedResult, wait.CreditedResult) {
				t.Fatal("закрытие изменило зачёт или оставило доступным повтор")
			}
			p.reject(t, attemptCommand{action: nextAttempt}, 409, "test_attempt_closed", "attempt_id")
			checkAttemptRows(t, db.ctx, db.pool, `SELECT attempts_started=1 AND credited_attempt_id=$2
				AND finished_at=$3 AND next_attempt_at IS NULL AND next_timeout_at IS NULL
				AND valid_until=$4::timestamptz + interval '8760 hours'
				AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=$1 AND action='finalize')=$5
				FROM test_assignments WHERE id=$1`, p.id, first.AttemptID, finished, wait.ServerTime, tc.finalizeCommands)
		})
	}
}

// Перечень независим от структур Go. Проверяем и вложенные объекты исходного
// HTTP-ответа, в том числе элементы вариантов, ответ сотрудника и обе сводки.
const portalListFields = `id test_name version assigned_at status available_from due_at availability attempts_started
	attempts_limit attempts_remaining can_start can_continue can_start_next_attempt can_finalize next_attempt_at effective_due_at server_time`

var portalPublicFields = map[string]string{
	"list":   "items total",
	"items":  portalListFields,
	"detail": portalListFields + " revision instruction",
	"instruction": `description instructions sections_count questions_count time_limit_seconds completion_period_days
		deadline_policy attempts passing_mode passing_percent passing_points require_all_sections`,
	"attempts": "limit allow_after_pass interval_seconds result_policy reselect_questions",
	"play": `assignment_id revision status server_time request_id accepted_revision accepted_attempt_id replayed
		attempt_id assignment state test_deadline section_deadline question_deadline result credited_result`,
	"assignment": "attempt_number attempt_limit attempts_remaining can_start_next next_attempt_at start_before is_final",
	"state": `name display navigation section_number sections_count section_name section_instructions position
		section_answered section_expired question_number questions_count answered_count question answer
		attempts_used attempts_remaining answer_locked time_expired`,
	"display":         "show_section_name show_question_number show_progress show_timer",
	"navigation":      "mode allow_back allow_skip show_question_map",
	"question":        "item_id type content options left right max_choices max_attempts hint",
	"options":         "id text",
	"left":            "id text",
	"right":           "id text",
	"answer":          "option_id option_ids text value pairs ordered_ids",
	"pairs":           "left_id right_id",
	"result":          "completion_message score max_score score_percent is_passed grade",
	"credited_result": "attempt_number score max_score score_percent is_passed grade",
}

func (p *portalPlaySession) checkPortalFields(t *testing.T, w *httptest.ResponseRecorder, root string) {
	t.Helper()
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("разрешено кэширование личных данных")
	}
	var check func(string, any)
	check = func(name string, value any) {
		t.Helper()
		switch v := value.(type) {
		case map[string]any:
			allowed := strings.Fields(portalPublicFields[name])
			for key, field := range v {
				if !slices.Contains(allowed, key) {
					t.Fatalf("лишнее поле %s.%s в ответе Portal", name, key)
				}
				check(key, field)
			}
		case []any:
			for _, entry := range v {
				check(name, entry)
			}
		case string:
			for _, secret := range p.forbidden {
				if strings.Contains(v, secret) {
					t.Fatalf("служебные или чужие данные в значении %s", name)
				}
			}
		}
	}
	check(root, questionResult[map[string]any](t, w, 200))
}

func (db portalPlayDB) security(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		t.Run(fmt.Sprintf("Hidden=%t", hidden), func(t *testing.T) {
			s := storedSnapshot(t, 3)
			s.Sections = s.Sections[:1]
			items := s.Sections[0].Items
			future := "Неоткрытая формулировка"
			items[1].Question.Content = &future
			items[0].Question.Data.Comment = "Внутренний комментарий"
			items[0].Question.Data.Feedback.Incorrect = "Разбор ошибки"
			items[2].Question.Data.Answers[0].(*textCondition).Text = "Скрытый эталон"
			s.Test.Data.Attempts.IntervalSeconds = 10
			// Остальные флаги, включая показ решений и обратной связи,
			// остаются включёнными даже при скрытом результате.
			s.Test.Data.Results.ShowResult = !hidden
			p := db.assign(t, s, assignmentPeriod{})
			// У второго сотрудника та же публикация и тот же текущий item_id.
			other := &portalPlaySession{portalReadFixture: p.portalReadFixture, version: p.version}
			other.client, other.owner = p.portalEmployee(t, creationID("other", t.Name(), "security").String())
			other.client.handler = p.client.handler
			in := assignmentCreateInput{TestID: p.testID, CollaboratorID: other.owner, assignmentVersion: p.version}
			c := assignmentAccepted(t, assignmentPost(t, db.admin, "", other.owner, in)(db.ctx))
			other.open(t, c.AssignmentID)
			foreign := other.send(t, attemptCommand{action: startAttempt})
			p.forbidden = []string{
				future, items[1].ID, items[2].ID, items[0].QuestionID, "Внутренний комментарий", "Разбор ошибки", "Скрытый эталон",
				"bank.author", db.admin.login, "Сотрудник", p.owner, p.client.login, p.client.cookie.Value, p.testID, p.version.TestVersionID,
				other.owner, other.client.login, other.client.cookie.Value, other.id, foreign.AttemptID, foreign.RequestID,
			}
			checkReads := func() {
				t.Helper()
				list := p.client.request(db.ctx, "GET", portalPlayerPath, nil)
				p.checkPortalFields(t, list, "list")
				page := questionResult[portalPlayerList](t, list, 200)
				if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != p.id {
					t.Fatal("личный список содержит чужое назначение")
				}
				detail := p.client.request(db.ctx, "GET", portalPlayerPath+"/"+p.id, nil)
				p.checkPortalFields(t, detail, "detail")
			}
			checkReads()
			p.unchanged(t)
			start := p.send(t, attemptCommand{action: startAttempt})
			checkReads()
			step := answerStep(wrongChoice)
			key, body := p.command(t, step)
			before := p.history(t)
			wrongAttempt := strings.Replace(string(body), start.AttemptID, foreign.AttemptID, 1)
			checkPlayError(t, p.post([]byte(wrongAttempt)), 409, errAttemptClosed)
			if p.history(t) != before {
				t.Fatal("чужая попытка изменила прохождение")
			}
			answer := p.accept(t, step, key, p.post(body))
			checkBuilderJSON(t, answer.State.Answer, wrongChoice)
			p.unchanged(t)
			// Даже с полным телом уже принятой команды чужой сотрудник
			// получает тот же ответ, что и для отсутствующего назначения.
			for _, id := range []string{p.id, answerID3} {
				path := portalPlayerPath + "/" + id
				checkPlayError(t, other.client.request(db.ctx, "GET", path, nil), 404, errAssignmentMissing)
				for _, raw := range [][]byte{[]byte(playerStateBody), body} {
					checkPlayError(t, other.client.request(db.ctx, "POST", path+"/play", raw), 404, errAssignmentMissing)
				}
			}
			checkResult := func(out portalPlayerReceipt) {
				t.Helper()
				if out.Result == nil || out.Result.CompletionMessage != s.Test.Data.CompletionMessage {
					t.Fatal("нет сообщения о завершении")
				}
				if hidden {
					if out.CreditedResult != nil || out.Result.playerTotals != (playerTotals{}) {
						t.Fatal("скрытый результат раскрыл показатели или номер засчитанной попытки")
					}
				} else if out.CreditedResult == nil || out.Result.ScorePercent != "0.00" {
					t.Fatal("нет разрешённой сводки")
				}
				p.replay(t, body, *answer.PortalPlayerConfirmation)
				p.unchanged(t)
				checkReads()
			}
			p.forbidden = append(p.forbidden, items[0].ID, *items[0].Question.Content)
			wait := p.send(t, finishStep("null"))
			if wait.Assignment.NextAttemptAt == nil {
				t.Fatal("нет интервала")
			}
			checkResult(wait)
			p.now = *wait.Assignment.NextAttemptAt
			ready := p.read(t)
			if !ready.Assignment.CanStartNext {
				t.Fatal("не открыт повтор")
			}
			checkResult(ready)
			checkResult(p.send(t, attemptCommand{action: finalizeAssignment}))
		})
	}
	t.Run("Cancelled", func(t *testing.T) {
		p := db.assign(t, storedSnapshot(t, 3), assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		step := answerStep(wrongChoice)
		key, body := p.command(t, step)
		accepted := p.accept(t, step, key, p.post(body))
		input := assignmentCancelInput{accepted.Revision, "Внутренняя причина отмены"}
		w := assignmentPost(t, db.admin, "/"+p.id+"/cancel", p.id, input)(db.ctx)
		cancelled := checkAssignmentChange(t, w, p.id, accepted.Revision+1)
		p.forbidden = []string{input.Reason, cancelled.OperationID, accepted.State.Question.ItemID, accepted.State.Question.Content}
		if got := p.read(t); got.Status != "cancelled" || got.Revision != cancelled.Revision {
			t.Fatal("после отмены доступно прохождение")
		}
		p.replay(t, body, *accepted.PortalPlayerConfirmation)
		p.checkPortalFields(t, p.client.request(db.ctx, "GET", portalPlayerPath+"/"+p.id, nil), "detail")
	})
	t.Run("Expired", func(t *testing.T) {
		due := attemptInstant(time.Now().Add(time.Hour))
		p := db.assign(t, singleQuestionAssignment(t), assignmentPeriod{DueAt: &due})
		p.now = due
		if got := p.read(t); got.Status != "expired" || got.Revision != 2 {
			t.Fatal("назначение не закрыто по сроку")
		}
		p.unchanged(t)
	})
}
