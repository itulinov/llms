package main

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func eventPath(id, attemptID, itemID string) string {
	return protocolPath(id, attemptID) + "/" + strings.ToUpper(itemID) + "/events"
}

func (c resultReader) events(t *testing.T, path string, total int64, count int) []resultEvent {
	t.Helper()
	w := c.request(c.ctx, "GET", testResultsPath+"/"+path, nil)
	page := questionResult[testPage[resultEvent]](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || page.Total != total || page.Items == nil || len(page.Items) != count {
		t.Fatalf("ожидалось %d из %d событий, получено %s", count, total, w.Body)
	}
	return page.Items
}

func checkLastEvent(t *testing.T, event resultEvent, q resultQuestion) {
	t.Helper()
	if !reflect.DeepEqual(event.Answer, q.Answer) || !reflect.DeepEqual(event.IsCorrect, q.IsCorrect) ||
		!reflect.DeepEqual(event.Score, q.Score) || !sameAttemptTime(event.AnsweredAt, q.AnsweredAt) {
		t.Fatalf("последняя отправка расходится с протоколом вопроса %d", q.Position)
	}
}

func testPostgresResultEvents(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	t.Run("Submissions", func(t *testing.T) { testResultSubmissions(t, c, db) })
	t.Run("Clear", func(t *testing.T) { testResultClear(t, c, db) })
	t.Run("Ownership", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		s := singleQuestionAssignment(t)
		s.Test.Data.Attempts.Limit = 1
		v := f.publish(t, s, 1)
		a := startResultPlayer(t, f, v, f.now)
		first, item := a.out.AttemptID, a.out.State.Question.ItemID
		a.send(t, finishStep(rightChoice))
		b := startResultPlayer(t, f, v, f.now.Add(time.Second))
		second := b.out.AttemptID
		b.send(t, finishStep(wrongChoice))
		c.missing(t, eventPath(a.id, second, item))
		c.missing(t, eventPath(b.id, first, item))
		c.missing(t, eventPath(a.id, first, s.Sections[0].Items[0].QuestionID))
		c.missing(t, eventPath(a.id, first, answerID3)+"?offset=5")
	})
}

// Одно размещение попадает в обе выборки, но меняет позицию и порядок
// вариантов. Вторая попытка не засчитана и имеет свою нумерацию отправок.
func testResultSubmissions(t *testing.T, c resultReader, db portalPlayDB) {
	s := variantSnapshotV3(t, true)
	s.Sections = s.Sections[:1]
	s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.AllowAfterPass = 2, true
	p := db.assign(t, s, assignmentPeriod{})
	first := p.send(t, attemptCommand{action: startAttempt})
	item := first.State.Question.ItemID
	path := eventPath(p.id, first.AttemptID, item)
	c.missing(t, path)
	p.now = p.now.Add(time.Second)
	step := answerStep(wrongChoice)
	key, body := p.command(t, step)
	wrong := p.accept(t, step, key, p.post(body))
	p.now = p.now.Add(time.Second)
	right := p.send(t, answerStep(rightChoice))
	p.reject(t, answerStep(wrongChoice), 400, "test_validation_failed", "answer")
	p.send(t, finishStep("null"))
	c.missing(t, path)
	p.connect(db.pool, rotateVariant)
	next := p.send(t, attemptCommand{action: nextAttempt})
	p.send(t, moveStep(2, "null"))
	p.send(t, answerStep(wrongChoice))
	p.send(t, finishStep("null"))
	p.publish(t, singleQuestionAssignment(t), 2)
	before := p.history(t)
	replayed := p.response(t, p.post(body))
	if !replayed.Replayed || replayed.AcceptedRevision != wrong.Revision || replayed.AcceptedAttemptID != first.AttemptID {
		t.Fatal("не подтверждён повтор первой команды после завершения")
	}
	events := c.events(t, path, 2, 2)
	for i, e := range events {
		if e.SequenceNumber != int64(i+1) || e.AttemptNumber == nil || *e.AttemptNumber != i+1 || e.EventType != "submitted" ||
			!sameAttemptTime(e.AnsweredAt, []*time.Time{&wrong.ServerTime, &right.ServerTime}[i]) ||
			e.Answer == nil || e.Answer.OptionID != first.State.Question.Options[1-i].ID ||
			e.IsCorrect == nil || *e.IsCorrect != (i == 1) || e.Score == nil || i == 0 && *e.Score != "0.0000" {
			t.Fatalf("изменена отправка %d: %s", i+1, builderJSON(t, e))
		}
	}
	q := c.questions(t, p.id, first.AttemptID, "", 2, 2)[0]
	checkLastEvent(t, events[1], q)
	if *q.Score != q.MaxScore || c.card(t, p.id).Score != q.MaxScore {
		t.Fatal("отправки исказили итоговый балл")
	}
	other := c.events(t, eventPath(p.id, next.AttemptID, item), 1, 1)[0]
	last := c.questions(t, p.id, next.AttemptID, "", 2, 2)[1]
	checkLastEvent(t, other, last)
	if other.SequenceNumber != 1 || other.AttemptNumber == nil || *other.AttemptNumber != 1 ||
		other.Answer.OptionID != last.Options[0].ID || *other.IsCorrect {
		t.Fatal("перепутаны события двух попыток")
	}
	c.missing(t, eventPath(p.id, first.AttemptID, next.State.Question.ItemID))
	c.missing(t, eventPath(p.id, next.AttemptID, s.Sections[0].Items[1].ID))
	if before != p.history(t) {
		t.Fatal("повтор команды или чтение истории изменили данные")
	}
}

func testResultClear(t *testing.T, c resultReader, db portalPlayDB) {
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[:1]
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	p := db.assign(t, s, assignmentPeriod{})
	first := p.send(t, attemptCommand{action: startAttempt})
	path := eventPath(p.id, first.AttemptID, first.State.Question.ItemID)
	// Время нескольких событий совпадает. Порядок определяет sequence_number.
	second := p.send(t, moveStep(2, wrongChoice))
	p.send(t, moveStep(1, "null"))
	p.send(t, moveStep(2, rightChoice))
	p.send(t, moveStep(1, "null"))
	p.now = p.now.Add(time.Second)
	cleared := p.send(t, finishStep("null"))
	before := p.history(t)
	events := c.events(t, path, 3, 3)
	for i, e := range events {
		if e.SequenceNumber != int64(i+1) || e.AttemptNumber != nil {
			t.Fatal("при лимите 1 нумеруются только события")
		}
	}
	if events[0].EventType != "submitted" || events[0].Answer.OptionID != answerID2 || *events[0].IsCorrect ||
		events[1].EventType != "submitted" || events[1].Answer.OptionID != strings.ToUpper(answerID1) || !*events[1].IsCorrect ||
		!sameAttemptTime(events[0].AnsweredAt, events[1].AnsweredAt) {
		t.Fatal("не сохранена история замены ответа")
	}
	e := events[2]
	if e.EventType != "cleared" || e.Answer != nil || e.IsCorrect != nil || e.Score == nil || *e.Score != "0.0000" ||
		!sameAttemptTime(e.AnsweredAt, &cleared.ServerTime) {
		t.Fatalf("неверное событие очистки: %s", builderJSON(t, e))
	}
	q := c.questions(t, p.id, first.AttemptID, "", 3, 3)[0]
	if !q.Cleared || q.Answer != nil || q.AnsweredAt != nil || c.card(t, p.id).Score != "0.0000" {
		t.Fatal("очистка не сняла ранее принятую оценку")
	}
	if !reflect.DeepEqual(events[:2], c.events(t, path+"?limit=2", 3, 2)) ||
		!reflect.DeepEqual(events[2:], c.events(t, path+"?limit=2&offset=2", 3, 1)) {
		t.Fatal("при загрузке страниц изменились события")
	}
	c.events(t, path+"?offset=3", 3, 0)
	c.events(t, eventPath(p.id, first.AttemptID, second.State.Question.ItemID), 0, 0)
	c.events(t, eventPath(p.id, first.AttemptID, s.Sections[0].Items[2].ID), 0, 0)
	if before != p.history(t) {
		t.Fatal("чтение изменило отправки, очистки или пропуски")
	}
}

func testResultLegacyEvents(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	prepareLegacyResults(t, ctx, pool)
	c, _ := resultClients(t, ctx, pool)
	for _, key := range []string{"current", "outdated", "invalidated"} {
		var id, attempt, version string
		err := pool.QueryRow(ctx, `SELECT id::text, credited_attempt_id::text, test_version_id::text
			FROM test_assignments WHERE assignment_key=$1`, key).Scan(&id, &attempt, &version)
		if err != nil {
			t.Fatal(err)
		}
		v := testPublication{ID: version}
		before := publishedHistory(t, ctx, pool, v)
		for _, q := range c.questions(t, id, attempt, "", 3, 3) {
			path := eventPath(id, attempt, q.ItemID)
			if q.Answer == nil {
				c.events(t, path, 0, 0)
				continue
			}
			e := c.events(t, path, 1, 1)[0]
			if e.EventType != "legacy" || e.SequenceNumber != 1 || e.AttemptNumber != nil {
				t.Fatal("искажена нумерация перенесённого ответа")
			}
			checkLastEvent(t, e, q)
		}
		if before != publishedHistory(t, ctx, pool, v) {
			t.Fatal("чтение истории изменило перенесённые данные")
		}
	}
}

// В старом документе известен UUID, но порядок вариантов, время и оценка
// отсутствуют. Проверка ответа не должна заполнять эти пробелы.
func TestResultLegacyEvent(t *testing.T) {
	s := storedSnapshot(t, 1)
	item := variantItem{source: &s.Sections[0].Items[0], maxPoints: 999999999999}
	raw := builderJSON(t, attemptAnswerData{SchemaVersion: 1, testAnswer: testAnswer{OptionID: answerID1}})
	event := resultEvent{SequenceNumber: 1, EventType: "legacy"}
	if err := event.restore(&item, true, raw, nil); err != nil {
		t.Fatal(err)
	}
	if event.Answer == nil || event.Answer.OptionID != answerID1 || event.IsCorrect != nil || event.Score != nil ||
		event.AnsweredAt != nil || event.AttemptNumber != nil || item.options != nil {
		t.Fatalf("восстановлены неизвестные сведения: %s", builderJSON(t, event))
	}
}

func TestResultInvalidEvent(t *testing.T) {
	v, _ := storedVariant(t, storedSnapshot(t, 3))
	item := &v.sections[0].items[0]
	answer := func(id string) []byte {
		return builderJSON(t, attemptAnswerData{SchemaVersion: 1, testAnswer: testAnswer{OptionID: id}})
	}
	one, excess, correct, zero := 1, item.maxAttempts()+1, true, int64(0)
	for _, tc := range []struct {
		name, kind string
		number     *int
		raw        []byte
		score      *int64
	}{
		{"ForeignOption", "submitted", &one, answer(answerID3), &item.maxPoints},
		{"WrongGrade", "submitted", &one, answer(answerID2), &item.maxPoints},
		{"WrongScore", "submitted", &one, answer(answerID1), &zero},
		{"MissingNumber", "submitted", nil, answer(answerID1), &item.maxPoints},
		{"AboveLimit", "submitted", &excess, answer(answerID1), &item.maxPoints},
		{"UnexpectedLegacy", "legacy", nil, answer(answerID1), nil},
		{"Unknown", "unknown", nil, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := resultEvent{SequenceNumber: 1, EventType: tc.kind, AttemptNumber: tc.number, IsCorrect: &correct}
			if err := event.restore(item, false, tc.raw, tc.score); err != errResultData {
				t.Fatalf("ожидалась ошибка сохранённых данных, получено %v", err)
			}
		})
	}
}
