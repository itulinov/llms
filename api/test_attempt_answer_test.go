package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Ожидаемую редакцию и размещение для каждой команды берём из последней
// выдачи. После записи сравниваем её с восстановлением в другой транзакции.
type answerSession struct {
	ctx  context.Context
	pool *pgxpool.Pool
	storedAssignmentFixture
	out *assignmentReceipt
}

func startAnswerSession(t *testing.T, ctx context.Context, pool *pgxpool.Pool, s *testSnapshot) *answerSession {
	t.Helper()
	f := seedAssignment(t, ctx, pool, s, false)
	out, err := fixtureStore(pool, 0).start(ctx, f.owner, f.id, answerID1, f.revision)
	if err != nil || out.state == nil {
		t.Fatalf("ошибка запуска: %v", err)
	}
	f.revision, f.attemptID, f.itemID = out.revision, out.attemptID, out.state.Question.ItemID
	return &answerSession{ctx, pool, f, out}
}

func (p *answerSession) request(in attemptCommand) assignmentCommand {
	if in.itemID == "" {
		in.itemID = p.out.state.Question.ItemID
	}
	return assignmentCommand{assignmentID: p.id, attemptID: p.out.attemptID, expectedRevision: p.out.revision,
		requestID: fmt.Sprintf("40000000-0000-4000-8000-%012d", p.out.revision), attemptCommand: in}
}

func (p *answerSession) send(t *testing.T, second int, in attemptCommand) *playerState {
	t.Helper()
	store := fixtureStore(p.pool, time.Duration(second)*time.Second)
	cmd := p.request(in)
	got, err := store.transact(p.ctx, p.owner, cmd)
	if err != nil || got.replayed || got.revision != p.out.revision+1 || got.acceptedRevision != got.revision ||
		got.acceptedAttemptID != p.out.attemptID || got.attemptID != p.out.attemptID || got.state == nil {
		t.Fatalf("вопрос %d, команда %s не подтверждена: %v", p.out.state.QuestionNumber, in.action, err)
	}
	want := *got
	want.acceptedAttemptID, want.acceptedRevision = "", 0
	resumed, err := store.state(p.ctx, p.owner, p.id)
	if err != nil || !reflect.DeepEqual(resumed, &want) {
		t.Fatalf("после %s изменилось состояние прохождения: %v", in.action, err)
	}
	p.out = resumed
	return resumed.state
}

func (p *answerSession) reject(t *testing.T, in attemptCommand, field string) {
	t.Helper()
	store := fixtureStore(p.pool, p.out.serverTime.Sub(attemptStartTime))
	got, err := store.transact(p.ctx, p.owner, p.request(in))
	var problem *testError
	if got != nil || !errors.As(err, &problem) || problem.Field != field {
		t.Fatalf("вопрос %d, команда %s, ожидалась ошибка поля %s: %v", p.out.state.QuestionNumber, in.action, field, err)
	}
}

func answerStep(answer string) attemptCommand {
	return attemptCommand{action: submitAnswer, answer: []byte(answer)}
}

func moveStep(position int, answer string) attemptCommand {
	return attemptCommand{action: moveQuestion, position: position, answer: []byte(answer)}
}

func sectionStep(answer string) attemptCommand {
	return attemptCommand{action: moveQuestion, nextSection: true, answer: []byte(answer)}
}

func testStoredAnswerTypes(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	s.Test.Data.Navigation.AllowSkip = false
	for _, section := range s.Sections {
		for _, item := range section.Items {
			item.Question.Data.Settings.MaxAttempts = 3
		}
	}
	// Обе правые стороны одинаковы по тексту, перестановка их UUID допустима.
	pairs := correctTestAnswers(&s.Sections[1].Items[1].Question)[0].Pairs
	pairs[0].RightID, pairs[1].RightID = pairs[1].RightID, pairs[0].RightID
	paired := string(builderJSON(t, testAnswer{Pairs: pairs}))
	pairs[1].RightID = pairs[0].RightID
	duplicate := string(builderJSON(t, testAnswer{Pairs: pairs}))
	p := startAnswerSession(t, ctx, pool, s)
	for i, tc := range []struct {
		kind                         questionType
		invalid, field, wrong, right string
	}{
		{questionMultipleChoice, `{"option_id":"` + answerID3 + `"}`, "answer.option_id", wrongChoice, rightChoice},
		{questionMultipleResponse, answerIDs("option_ids", answerID1, answerID2, answerID3), "answer.option_ids",
			answerIDs("option_ids", answerID1), answerIDs("option_ids", answerID2, answerID1)},
		{questionGapFill, `{"text":"   "}`, "answer.text", `{"text":"учебник"}`, `{"text":"Несколько  Книг\nдля чтения  дома"}`},
		{questionNumerical, `{"value":0.0000001}`, "answer.value", `{"value":-24.560002}`, `{"value":-24.560001}`},
		{questionMatchItem, duplicate, "answer.pairs[1].right_id", "", paired},
		{questionOrder, answerIDs("ordered_ids", answerID1), "answer.ordered_ids",
			answerIDs("ordered_ids", answerID2, answerID1), answerIDs("ordered_ids", answerID1, answerID2)},
	} {
		state := p.out.state
		if state.Question.Type != tc.kind || state.QuestionNumber != i+1 || state.Answer != nil || *state.AttemptsUsed != 0 {
			t.Fatalf("ожидалась первая выдача %s", tc.kind)
		}
		p.reject(t, answerStep(tc.invalid), tc.field)
		p.reject(t, moveStep(2, tc.right), "answer")
		used := 1
		if tc.wrong != "" {
			wrong := p.send(t, i*3+1, answerStep(tc.wrong))
			if *wrong.AnswerLocked || *wrong.AttemptsUsed != 1 || wrong.AnsweredCount != i+1 {
				t.Fatalf("неверный ответ на %s заблокировал повтор", tc.kind)
			}
			used++
		}
		correct := p.send(t, i*3+2, answerStep(tc.right))
		if !*correct.AnswerLocked || *correct.AttemptsUsed != used || *correct.AttemptsRemaining != 3-used ||
			correct.AnsweredCount != i+1 || correct.QuestionNumber != i+1 {
			t.Fatalf("неверные счётчики после правильного ответа на %s", tc.kind)
		}
		if tc.kind == questionMultipleChoice {
			if correct.Answer.OptionID != strings.ToUpper(answerID1) {
				t.Fatal("UUID не приведён к регистру выданного варианта")
			}
		} else {
			checkBuilderJSON(t, correct.Answer, tc.right)
		}
		p.reject(t, answerStep(tc.right), "answer")
		switch i {
		case 2:
			p.send(t, i*3+3, sectionStep("null"))
		case 5:
			p.reject(t, sectionStep("null"), "action")
		default:
			p.send(t, i*3+3, moveStep(state.Position+1, "null"))
		}
	}
	var valid bool
	err := pool.QueryRow(ctx, `SELECT count(*)=11 AND count(*) FILTER (WHERE e.is_correct)=6
		AND bool_and(b.answer_locked AND b.is_correct AND b.score=b.max_score AND e.sequence_number=e.attempt_number
			AND e.score=CASE WHEN e.is_correct THEN b.max_score ELSE 0 END
			AND (e.attempt_number=b.attempts_used) = e.is_correct
			AND (NOT e.is_correct OR (b.answer,b.answered_at)=(e.answer,e.answered_at)))
		AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=$1)=17
		FROM test_assignment_answers b JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
		WHERE b.assignment_id=$1`, p.id).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("последние оценки, история или журнал команд не согласованы: %v", err)
	}
}

func testStoredAnswerEdits(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 1)
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: true}
	p := startAnswerSession(t, ctx, pool, s)
	p.reject(t, answerStep(rightChoice), "action")
	first := p.request(moveStep(2, wrongChoice))
	p.send(t, 1, first.attemptCommand)
	if state := p.send(t, 2, moveStep(1, "null")); state.Answer.OptionID != answerID2 {
		t.Fatal("возврат потерял первый ответ")
	}
	p.send(t, 3, moveStep(2, rightChoice))
	if state := p.send(t, 4, moveStep(1, "null")); !strings.EqualFold(state.Answer.OptionID, answerID1) {
		t.Fatal("правка ответа не сохранилась")
	}
	p.send(t, 5, moveStep(2, "null"))
	if state := p.send(t, 6, moveStep(1, "null")); state.Answer != nil || state.AnsweredCount != 0 {
		t.Fatal("после очистки сохранился ответ")
	}
	replay, err := fixtureStore(pool, 7*time.Second).transact(ctx, p.owner, first)
	if err != nil || !replay.replayed || replay.acceptedRevision != first.expectedRevision+1 ||
		replay.revision != p.out.revision || !reflect.DeepEqual(replay.state, p.out.state) {
		t.Fatalf("повтор move после очистки изменил состояние: %v", err)
	}
	var valid bool
	err = pool.QueryRow(ctx, `SELECT bool_and(b.answer IS NULL AND b.is_correct IS NULL AND b.score IS NOT DISTINCT FROM 0
		AND b.answered_at IS NULL AND b.attempts_used=0 AND NOT b.answer_locked)
		AND count(e.id)=3 AND count(e.attempt_number)=0 AND count(e.id) FILTER (WHERE b.position=2)=0
		AND bool_and((CASE e.sequence_number
			WHEN 1 THEN e.event_type='submitted' AND NOT e.is_correct AND e.score=0 AND e.answer->>'option_id'=$2
			WHEN 2 THEN e.event_type='submitted' AND e.is_correct AND e.score=b.max_score AND e.answer->>'option_id'=$3
			WHEN 3 THEN e.event_type='cleared' AND e.answer IS NULL AND e.is_correct IS NULL AND e.score=0 AND e.answered_at=$4
		END) IS TRUE) FILTER (WHERE e.id IS NOT NULL)
		FROM test_assignment_answers b LEFT JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
		WHERE b.assignment_id=$1 AND b.position<=2`, p.id, answerID2, strings.ToUpper(answerID1), attemptStartTime.Add(5*time.Second)).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("ошибка истории замен, очистки или пропуска: %v", err)
	}
}

func testStoredAnswerNavigation(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 3)
	show, back := true, false
	s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: false, ShowQuestionMap: &show}
	s.Sections[0].Data.Navigation.AllowBack = &back
	s.Sections[1].Data.Navigation.Mode = ptr("sequential")
	p := startAnswerSession(t, ctx, pool, s)
	p.reject(t, moveStep(2, "null"), "answer")
	p.reject(t, answerStep("null"), "answer")
	wrongItem := answerStep(rightChoice)
	wrongItem.itemID = s.Sections[0].Items[1].ID
	p.reject(t, wrongItem, "item_id")
	p.send(t, 1, answerStep(wrongChoice))
	p.reject(t, moveStep(3, "null"), "position")
	p.reject(t, sectionStep("null"), "position")
	p.reject(t, moveStep(2, rightChoice), "answer")
	state := p.send(t, 2, answerStep(wrongChoice))
	if !*state.AnswerLocked || *state.AttemptsUsed != 2 || *state.AttemptsRemaining != 0 || state.AnsweredCount != 1 {
		t.Fatal("исчерпание лимита повторных ответов не заблокировало вопрос")
	}
	p.reject(t, answerStep(rightChoice), "answer")
	p.send(t, 3, moveStep(2, "null"))
	multi := answerIDs("option_ids", answerID1, answerID2)
	p.reject(t, moveStep(1, multi), "position")
	p.reject(t, moveStep(3, answerIDs("option_ids", answerID1, answerID1)), "answer.option_ids[1]")
	state = p.send(t, 4, moveStep(3, multi))
	if state.Question.Hint != *s.Sections[0].Items[2].Question.Data.Hint || *state.AttemptsUsed != 0 || state.Question.MaxAttempts != 73 {
		t.Fatal("потеряна подсказка или изменён лимит попыток")
	}
	p.send(t, 5, answerStep(`{"text":"Учебник"}`))
	state = p.send(t, 6, sectionStep("null"))
	if state.SectionNumber != 2 || state.Position != 1 || state.QuestionNumber != 4 || state.Question.MaxAttempts != 0 ||
		state.Navigation.Mode != "sequential" || !*state.Navigation.ShowQuestionMap || state.AnsweredCount != 3 {
		t.Fatal("не применены переопределения навигации или лимита размещения")
	}
	previousSection := moveStep(2, `{"value":0}`)
	previousSection.itemID = s.Sections[0].Items[2].ID
	p.reject(t, previousSection, "item_id")
	p.reject(t, moveStep(3, `{"value":0}`), "position")
	p.reject(t, moveStep(2, "null"), "answer")
	p.send(t, 7, moveStep(2, `{"value":0}`))
	var valid bool
	err := pool.QueryRow(ctx, `SELECT p.current_position=5 AND p.current_section_id=$2
		AND p.section_started_at=$3 AND p.last_activity_at=$4 AND a.last_activity_at=$4
		AND p.data->'sections'->0->>'finish_reason'='submitted'
		AND (p.data->'sections'->0->>'finished_at')::timestamptz=$3
		AND (SELECT count(*) FROM test_assignment_commands WHERE assignment_id=a.id)=8
		AND (SELECT count(*) FROM test_answer_attempts e JOIN test_assignment_answers b
			ON b.id=e.assignment_answer_id WHERE b.assignment_id=a.id)=5
		AND (SELECT score=0 AND NOT is_correct AND attempts_used=2 AND answer_locked
			FROM test_assignment_answers WHERE assignment_id=a.id AND position=1)
		AND (SELECT answer->>'value'='0' AND is_correct AND score=max_score AND attempts_used=0
			FROM test_assignment_answers WHERE assignment_id=a.id AND position=4)
		FROM test_assignments a JOIN test_assignment_attempts p ON p.assignment_id=a.id WHERE a.id=$1`,
		p.id, s.Sections[1].ID, attemptStartTime.Add(6*time.Second), attemptStartTime.Add(7*time.Second)).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("переходы изменили историю, счётчики или сроки: %v", err)
	}
}

func testStoredAnswerTimers(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	s.Test.Data.Navigation = testNavigation{Mode: "free", AllowBack: true, AllowSkip: true}
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	first, second := 8, 12
	for i, limit := range []*int{&first, &second} {
		settings := &s.Sections[0].Items[i].Question.Data.Settings
		settings.MaxAttempts, settings.TimeLimitSeconds = 3, limit
	}
	p := startAnswerSession(t, ctx, pool, s)
	firstEnd := attemptStartTime.Add(8 * time.Second)
	secondEnd := attemptStartTime.Add(14 * time.Second)
	p.send(t, 1, answerStep(wrongChoice))
	p.send(t, 2, moveStep(2, "null"))
	state := p.send(t, 3, moveStep(1, "null"))
	if state.Display.ShowTimer || !p.out.questionDeadline.Equal(firstEnd) || *state.AnswerLocked ||
		*state.AttemptsRemaining != 2 || state.Answer.OptionID != answerID2 {
		t.Fatal("возврат изменил ответ, таймер или остаток попыток")
	}
	state = p.send(t, 4, moveStep(2, "null"))
	if *state.AttemptsUsed != 0 || !p.out.questionDeadline.Equal(secondEnd) {
		t.Fatal("пропуск израсходовал попытку или запустил новый таймер")
	}
	// В момент истечения первого вопроса даже команда для второго должна
	// получить конфликт. После перечитывания её ключ можно использовать снова.
	cmd := p.request(moveStep(1, "null"))
	out, err := fixtureStore(pool, 8*time.Second).transact(ctx, p.owner, cmd)
	if !errors.Is(err, errAssignmentRevision) || out.revision != p.out.revision+1 || out.acceptedRevision != 0 ||
		out.state.Position != 2 || !reflect.DeepEqual(out.state.SectionExpired, []bool{true, false, false}) {
		t.Fatalf("пропущено истечение вопроса на другой позиции: %v", err)
	}
	cmd.expectedRevision = out.revision
	p.out, err = fixtureStore(pool, 9*time.Second).transact(ctx, p.owner, cmd)
	if err != nil || p.out.replayed || !*p.out.state.TimeExpired || !*p.out.state.AnswerLocked ||
		p.out.state.Answer.OptionID != answerID2 || *p.out.state.AttemptsUsed != 1 || !p.out.questionDeadline.Equal(firstEnd) {
		t.Fatalf("возврат к истёкшему вопросу потерял результат: %v", err)
	}
	p.reject(t, answerStep(rightChoice), "answer")
	p.reject(t, moveStep(2, rightChoice), "answer")
	p.send(t, 10, moveStep(2, "null"))
	var valid bool
	err = pool.QueryRow(ctx, `SELECT a.next_timeout_at=$2 AND a.last_activity_at=$3
		AND b.time_expired AND b.answer_locked AND b.attempts_used=1 AND b.answered_at=$4
		AND b.score=0 AND NOT b.is_correct AND b.question_deadline=$5
		AND (SELECT count(*) FROM test_answer_attempts WHERE assignment_answer_id=b.id)=1
		AND (SELECT score=0 AND answer IS NULL AND is_correct IS NULL AND attempts_used=0
			FROM test_assignment_answers WHERE assignment_id=a.id AND position=2)
		FROM test_assignments a JOIN test_assignment_answers b ON b.assignment_id=a.id
		WHERE a.id=$1 AND b.position=1`, p.id, secondEnd, attemptStartTime.Add(10*time.Second),
		attemptStartTime.Add(time.Second), firstEnd).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("не сохранены сроки или оценка ответа после истечения времени: %v", err)
	}
}

func testStoredExpiredSkip(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	s := storedSnapshot(t, 2)
	s.Test.Data.Navigation.AllowSkip = false
	seconds := 5
	first := &s.Sections[0].Items[0].Question.Data.Settings
	first.MaxAttempts, first.TimeLimitSeconds = 2, &seconds
	p := startAnswerSession(t, ctx, pool, s)
	p.reject(t, moveStep(2, "null"), "answer")
	out, err := fixtureStore(pool, 5*time.Second).transact(ctx, p.owner, p.request(answerStep(rightChoice)))
	if !errors.Is(err, errAssignmentRevision) || !*out.state.TimeExpired || !*out.state.AnswerLocked ||
		out.state.Answer != nil || *out.state.AttemptsUsed != 0 {
		t.Fatalf("на границе таймера принят запоздалый ответ: %v", err)
	}
	p.out = out
	p.reject(t, answerStep(rightChoice), "answer")
	p.send(t, 6, moveStep(2, "null"))
	state := p.send(t, 7, moveStep(3, answerIDs("option_ids", answerID1, answerID2)))
	if !state.SectionExpired[0] || state.SectionAnswered[0] || state.AnsweredCount != 1 {
		t.Fatal("истёкший пропуск не позволил пройти дальше или засчитан как ответ")
	}
	var valid bool
	err = pool.QueryRow(ctx, `SELECT answer IS NULL AND is_correct IS NULL AND score=0 AND answered_at IS NULL
		AND attempts_used=0 AND answer_locked AND time_expired
		AND NOT EXISTS (SELECT FROM test_answer_attempts e WHERE e.assignment_answer_id=b.id)
		FROM test_assignment_answers b WHERE assignment_id=$1 AND position=1`, p.id).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("ошибка хранения пропуска по таймеру: %v", err)
	}
}

func TestStoredNumericalConditions(t *testing.T) {
	for _, tc := range []struct{ operator, extra, wrong, right string }{
		{"eq", "", "0.000001", "0"},
		{"gt", "", "0", "0.000001"},
		{"gte", "", "-0.000001", "0"},
		{"lt", "", "0", "-0.000001"},
		{"lte", "", "0.000001", "0"},
		{"range", `,"upper_bound":0.000002`, "0.000003", "0.000002"},
		{"tolerance", `,"tolerance":0.000002`, "-0.000003", "-0.000002"},
	} {
		t.Run(tc.operator, func(t *testing.T) {
			s := storedSnapshot(t, 2)
			item := &s.Sections[1].Items[0]
			answer := fmt.Sprintf(`{"id":%q,"operator":%q,"value":0%s}`, answerID1, tc.operator, tc.extra)
			in := validationInputV2(questionNumerical, answer, `,"settings":{"max_attempts":3}`)
			item.Question.Data = checkQuestionValidation(t, in, "", "")
			v, _ := storedVariant(t, s)
			now := attemptStartTime
			a := lockedAssignment{now: now, active: newTestAttempt(v, now, s.Test.TimeLimitSeconds, nil)}
			a.active.issueQuestion(now)
			next := sectionStep("null")
			next.itemID = s.Sections[0].Items[0].ID
			if err := a.submit(next); err != nil {
				t.Fatal(err)
			}
			for i, raw := range []string{tc.wrong, tc.right} {
				a.now = a.now.Add(time.Second)
				cmd := answerStep(`{"value":` + raw + `}`)
				cmd.itemID = item.ID
				if err := a.submit(cmd); err != nil {
					t.Fatal(err)
				}
				a.active = roundTripAttempt(t, a.active, a.now, s.Test.TimeLimitSeconds, nil)
				grade := a.active.answers[item.ID]
				if grade.attemptsUsed != i+1 || grade.answerLocked != (i == 1) || *grade.correct != (i == 1) ||
					grade.score != int64(i)*v.sections[1].items[0].maxPoints {
					t.Fatalf("после восстановления изменилась оценка ответа %d", i+1)
				}
			}
		})
	}
}

func TestStoredAnswerTextLimit(t *testing.T) {
	s := storedSnapshot(t, 2)
	text := &s.Sections[0].Items[2]
	v, _ := storedVariant(t, s)
	a := lockedAssignment{now: attemptStartTime, active: newTestAttempt(v, attemptStartTime, s.Test.TimeLimitSeconds, nil)}
	a.active.issueQuestion(a.now)
	move := moveStep(3, "null")
	move.itemID = s.Sections[0].Items[0].ID
	if err := a.submit(move); err != nil {
		t.Fatal(err)
	}
	reserved := len(text.Question.Data.Answers[0].(*textCondition).Text)
	atLimit := strings.Repeat("я", maxAttemptExtraTextBytes/2) + strings.Repeat("x", reserved)
	cmd := answerStep(`{"text":"` + atLimit + `"}`)
	cmd.itemID = text.ID
	if err := a.submit(cmd); err != nil || a.active.extraTextBytes != maxAttemptExtraTextBytes {
		t.Fatalf("не принят ответ на точной границе 4 МиБ: %v", err)
	}
	cmd.answer = []byte(`{"text":"` + atLimit + `!"}`)
	var problem *testError
	if err := a.submit(cmd); !errors.As(err, &problem) || problem.Field != "answer.text" {
		t.Fatalf("не отклонён лишний байт: %v", err)
	}
	grade := a.active.answers[text.ID]
	if grade.attemptsUsed != 1 || grade.answer.Text != atLimit || a.active.extraTextBytes != maxAttemptExtraTextBytes {
		t.Fatal("отклонённый текст заменил принятый или израсходовал попытку")
	}
	cmd.answer = []byte(`{"text":"Учебник"}`)
	if err := a.submit(cmd); err != nil || a.active.extraTextBytes != 0 || !a.active.answers[text.ID].answerLocked {
		t.Fatalf("не освободилось место после замены ответа: %v", err)
	}
}

func TestStoredAnswerRequiresAttempt(t *testing.T) {
	s := storedSnapshot(t, 3)
	s.Sections = s.Sections[:1]
	v, _ := storedVariant(t, s)
	a := lockedAssignment{now: attemptStartTime}
	if err := a.submit(answerStep(rightChoice)); !errors.Is(err, errAttemptClosed) {
		t.Fatalf("ответ без активной попытки: %v", err)
	}
	a.active = newTestAttempt(v, a.now, s.Test.TimeLimitSeconds, nil)
	a.active.issueQuestion(a.now)
	for _, action := range []attemptAction{moveQuestion, finishAttempt} {
		cmd := attemptCommand{action: action, itemID: v.sections[0].items[0].source.ID, answer: []byte(rightChoice)}
		if action == moveQuestion {
			cmd.position = 2
		}
		var problem *testError
		if err := a.submit(cmd); !errors.As(err, &problem) || problem.Field != "answer" ||
			a.lastActivityAt != nil || a.active.result != nil || a.active.position != 0 || len(a.active.answers) != 0 {
			t.Fatalf("удалось обойти attempt через %s: %v", action, err)
		}
	}
}

func testStoredMoveRollback(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	p := startAnswerSession(t, ctx, pool, storedSnapshot(t, 1))
	// Сбой выдачи второго вопроса после записи ответа и события первого.
	if _, err := pool.Exec(ctx, `CREATE TRIGGER fail_issue BEFORE UPDATE ON test_assignment_answers
		FOR EACH ROW WHEN (NEW.position=2) EXECUTE FUNCTION testing_reject_change()`); err != nil {
		t.Fatal(err)
	}
	move := moveStep(2, rightChoice)
	store := fixtureStore(pool, time.Second)
	out, err := store.transact(ctx, p.owner, p.request(move))
	if _, dropErr := pool.Exec(ctx, "DROP TRIGGER fail_issue ON test_assignment_answers"); dropErr != nil {
		t.Fatal(dropErr)
	}
	var dbErr *pgconn.PgError
	if out != nil || !errors.As(err, &dbErr) || dbErr.Code != "23514" {
		t.Fatalf("ожидалась ошибка выдачи второго вопроса: %v", err)
	}
	p.checkWrites(t, ctx, pool, 0, 0, 1)
	if state := p.send(t, 2, move); state.Position != 2 || state.AnsweredCount != 1 {
		t.Fatal("после отката не удалось повторить переход")
	}
}
