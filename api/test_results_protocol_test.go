package main

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func protocolPath(id, attemptID string) string {
	return strings.ToUpper(id) + "/attempts/" + strings.ToUpper(attemptID) + "/questions"
}

func (c resultReader) questions(t *testing.T, id, attemptID, query string, total int64, count int) []resultQuestion {
	t.Helper()
	w := c.request(c.ctx, "GET", testResultsPath+"/"+protocolPath(id, attemptID)+query, nil)
	page := questionResult[testPage[resultQuestion]](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if w.Header().Get("Cache-Control") != "no-store" || page.Total != total || page.Items == nil || len(page.Items) != count {
		t.Fatalf("ожидалось %d из %d вопросов, получено %s", count, total, w.Body)
	}
	for i, row := range page.Items {
		if row.AttemptID != attemptID || row.Hint != "" || i > 0 && row.Position <= page.Items[i-1].Position {
			t.Fatalf("нарушен состав или порядок протокола: %s", w.Body)
		}
	}
	return page.Items
}

func testPostgresResultProtocol(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	for _, version := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("V%d", version), func(t *testing.T) {
			testProtocolAnswers(t, c, db, version)
		})
	}
	t.Run("Selection", func(t *testing.T) { testProtocolSelection(t, c, db) })
	t.Run("Skipped", func(t *testing.T) { testProtocolSkipped(t, c, db) })
	t.Run("Timeout", func(t *testing.T) { testProtocolTimeout(t, c, db) })
	t.Run("Corrupt", func(t *testing.T) { testProtocolCorrupt(t, c, db) })
}

// Сверяем каждую строку с реальной выдачей Portal. Даже при скрытом
// результате администратору доступны решения из закреплённой публикации.
func testProtocolAnswers(t *testing.T, c resultReader, db portalPlayDB, version int) {
	s := storedSnapshot(t, version)
	s.Test.Data.Results = testResults{}
	if version == 3 {
		s.Test.Data.Attempts.Limit = 1
		data := s.Sections[1].Items[0].Question.Data
		for i, op := range []numericalOperator{numberEqual, numberGreater, numberGreaterEqual, numberLess, numberLessEqual} {
			value := questionDecimal(i)
			data.Answers = append(data.Answers, &numericalAnswer{
				questionElement: questionElement{ID: creationID("condition", answerID1, string(op)).String()},
				Operator:        op, Value: &value,
			})
		}
	}
	multi := s.Sections[0].Items[1].Question.Data
	multi.Answers = append(multi.Answers, &choiceAnswer{
		textAnswer: textAnswer{questionElement: questionElement{ID: answerID3}, Text: "Сосна"},
	})
	*multi.Settings.ShuffleAnswers = true
	s.Sections[0].Items[0].Question.Content = ptr("Исторический <вопрос>\n№ 1")
	p := db.assign(t, s, assignmentPeriod{})
	p.connect(db.pool, rotateVariant)
	start := p.send(t, attemptCommand{action: startAttempt})
	c.missing(t, protocolPath(p.id, start.AttemptID))
	answers := []string{rightChoice, answerIDs("option_ids", answerID3, answerID2),
		`{"text":"Учебник"}`, `{"value":0}`, "", answerIDs("ordered_ids", answerID1, answerID2)}
	if version == 1 {
		answers[2] = `{"text":"  Эталон  с пробелами "}`
		answers[3] = `{"value":-999999999.999999}`
	} else if version == 2 {
		answers[2] = `{"text":"Мой <ответ>\nс пробелами "}`
		answers[3] = `{"value":-24.560001}`
	}
	var issued []portalPlayerReceipt
	for i, answer := range answers {
		issued = append(issued, p.out)
		q := p.out.State.Question
		if q.Type == questionMatchItem {
			// Разные UUID с одинаковым видимым значением взаимозаменяемы.
			answer = string(builderJSON(t, testAnswer{Pairs: []testAnswerPair{
				{q.Left[0].ID, q.Right[1].ID}, {q.Left[1].ID, q.Right[0].ID},
			}}))
			answers[i] = answer
		}
		p.now = p.now.Add(time.Second)
		if q.MaxAttempts > 1 {
			p.send(t, answerStep(answer))
			answer = "null"
		}
		switch i {
		case 2:
			p.send(t, sectionStep(answer))
		case 5:
			p.send(t, finishStep(answer))
		default:
			p.send(t, moveStep(i%3+2, answer))
		}
	}
	if p.out.Status != "completed" || p.out.Result.Score != "" {
		t.Fatal("ожидалось завершение со скрытым результатом")
	}
	changed := storedSnapshot(t, version)
	changed.Sections[0].Items[0].Question.Content = ptr("Отредактированный вопрос")
	p.publish(t, changed, 2)
	before := p.history(t)
	rows := c.questions(t, p.id, start.AttemptID, "", 6, 6)
	answers[0] = string(builderJSON(t, testAnswer{OptionID: strings.ToUpper(answerID1)}))
	for i, row := range rows {
		section := s.Sections[i/3]
		src := section.Items[i%3]
		want := issued[i].State.Question
		used := 0
		if want.MaxAttempts > 1 {
			used = 1
		}
		want.MaxAttempts, want.Hint = max(1, want.MaxAttempts), ""
		at := issued[i].ServerTime.Add(time.Second)
		if !reflect.DeepEqual(row.playerQuestion, want) || row.Position != i+1 || row.SectionPosition != i%3+1 ||
			row.SectionID != section.ID || row.QuestionID != src.QuestionID || row.QuestionRevision != src.QuestionRevision ||
			!sameAttemptTime(row.StartedAt, &issued[i].ServerTime) || !sameAttemptTime(row.AnsweredAt, &at) ||
			!sameAttemptTime(row.QuestionDeadline, issued[i].QuestionDeadline) || row.TimeExpired || row.Cleared ||
			row.AttemptsUsed != used || row.MaxScore != testNumber(src.EffectivePoints) {
			t.Fatalf("вопрос %d не соответствует выдаче: %s", i+1, builderJSON(t, row))
		}
		correct := i != 1 && !(version == 2 && i == 2)
		score := row.MaxScore
		if !correct {
			score = "0.0000"
		}
		if row.IsCorrect == nil || *row.IsCorrect != correct || row.Score == nil || *row.Score != score {
			t.Fatalf("потеряна оценка вопроса %d: %s", i+1, builderJSON(t, row))
		}
		checkBuilderJSON(t, row.Answer, answers[i])
		event := c.events(t, eventPath(p.id, start.AttemptID, row.ItemID), 1, 1)[0]
		if event.EventType != "submitted" || event.SequenceNumber != 1 ||
			(used == 0) != (event.AttemptNumber == nil) || used > 0 && *event.AttemptNumber != used {
			t.Fatalf("искажена нумерация отправки вопроса %d", row.Position)
		}
		checkLastEvent(t, event, row)
	}
	checkProtocolSolutions(t, rows, version)
	second := "?section_id=" + strings.ToUpper(s.Sections[1].ID)
	if !reflect.DeepEqual(rows[2:4], c.questions(t, p.id, start.AttemptID, "?offset=2&limit=2", 6, 2)) ||
		!reflect.DeepEqual(rows[3:], c.questions(t, p.id, start.AttemptID, second, 3, 3)) ||
		!reflect.DeepEqual(rows[4:5], c.questions(t, p.id, start.AttemptID, second+"&limit=1&offset=1", 3, 1)) {
		t.Fatal("пагинация или фильтр раздела изменили вопросы")
	}
	c.questions(t, p.id, start.AttemptID, second+"&offset=3", 3, 0)
	c.questions(t, p.id, start.AttemptID, "?section_id="+answerID1, 0, 0)
	if before != p.history(t) {
		t.Fatal("чтение протокола изменило историю")
	}
}

func checkProtocolSolutions(t *testing.T, rows []resultQuestion, version int) {
	t.Helper()
	checkBuilderJSON(t, rows[0].CorrectAnswers, `[{"option_id":"`+strings.ToUpper(answerID1)+`"}]`)
	checkBuilderJSON(t, rows[1].CorrectAnswers, "["+answerIDs("option_ids", answerID1, answerID2)+"]")
	if rows[0].Options[0].ID != answerID2 || rows[1].Options[1].ID != answerID3 ||
		rows[5].Options[0].ID != answerID2 || rows[4].Right[0].ID == answerID3 {
		t.Fatal("перемешанный порядок подменён исходным")
	}
	pairs := rows[4]
	if len(pairs.CorrectAnswers) != 1 || len(pairs.CorrectAnswers[0].Pairs) != 2 ||
		pairs.CorrectAnswers[0].Pairs[0] != (testAnswerPair{answerID2, answerID3}) ||
		pairs.Answer.Pairs[1].LeftID != answerID2 || pairs.Answer.Pairs[1].RightID == answerID3 {
		t.Fatal("выбранные эквивалентные пары подменены эталоном")
	}
	checkBuilderJSON(t, rows[5].CorrectAnswers, "["+answerIDs("ordered_ids", answerID1, answerID2)+"]")
	text, number := rows[2], rows[3]
	if version == 1 {
		if text.Feedback != "Отлично" || text.CorrectConditions != nil || number.CorrectConditions != nil {
			t.Fatal("формат старых эталонов или обратная связь изменились")
		}
		checkBuilderJSON(t, text.CorrectAnswers, `[{"text":"  Эталон  с пробелами "}]`)
		checkBuilderJSON(t, number.CorrectAnswers, `[{"value":-999999999.999999},{"value":0}]`)
		return
	}
	if text.CorrectAnswers != nil || number.CorrectAnswers != nil || text.Feedback != map[int]string{2: "Нет", 3: "Да"}[version] ||
		text.Explanation != " Ответ приведён\nв предисловии " {
		t.Fatal("утрачены условия, объяснение или обратная связь")
	}
	checkBuilderJSON(t, text.CorrectConditions, `[{"operator":"contains","text":"  Книг\nдля чтения  "},{"operator":"eq","text":"Учебник"}]`)
	conditions := `[{"operator":"range","value":-24.560001,"upper_bound":999999999.999999},
		{"operator":"tolerance","value":-50,"tolerance":0.000007}`
	if version == 3 {
		conditions += `,{"operator":"eq","value":0},{"operator":"gt","value":0.000001},
			{"operator":"gte","value":0.000002},{"operator":"lt","value":0.000003},{"operator":"lte","value":0.000004}`
	}
	checkBuilderJSON(t, number.CorrectConditions, conditions+"]")
}

func testProtocolSelection(t *testing.T, c resultReader, db portalPlayDB) {
	s := variantSnapshotV3(t, true)
	s.Sections = s.Sections[:1]
	s.Test.Data.Attempts.Limit, s.Test.Data.Attempts.AllowAfterPass = 2, true
	p := db.assign(t, s, assignmentPeriod{})
	first := p.send(t, attemptCommand{action: startAttempt})
	p.send(t, answerStep(wrongChoice))
	p.send(t, answerStep(rightChoice))
	p.send(t, finishStep("null"))
	// Даже закрытый запуск недоступен до окончательного завершения.
	c.missing(t, protocolPath(p.id, first.AttemptID))
	p.connect(db.pool, rotateVariant)
	next := p.send(t, attemptCommand{action: nextAttempt})
	p.send(t, moveStep(2, "null"))
	p.send(t, answerStep(wrongChoice))
	p.send(t, finishStep("null"))
	if c.card(t, p.id).CreditedAttemptID != first.AttemptID {
		t.Fatal("для проверки обеих попыток нужна незасчитанная последняя")
	}
	before := p.history(t)
	last := c.questions(t, p.id, next.AttemptID, "", 2, 2)
	one := c.questions(t, p.id, first.AttemptID, "", 2, 2)
	items := s.Sections[0].Items
	if one[0].ItemID != items[0].ID || one[1].ItemID != items[1].ID ||
		last[0].ItemID != items[2].ID || last[1].ItemID != items[0].ID ||
		one[0].Options[0].ID != answerID1 || last[1].Options[0].ID != answerID2 ||
		one[0].AttemptsUsed != 2 || one[0].Answer.OptionID != answerID1 || !*one[0].IsCorrect ||
		last[1].AttemptsUsed != 1 || last[1].Answer.OptionID != answerID2 || *last[1].IsCorrect {
		t.Fatal("состав, порядок или ответы двух попыток перепутаны")
	}
	c.missing(t, protocolPath(p.id, answerID1))
	c.missing(t, protocolPath(answerID2, first.AttemptID))
	if before != p.history(t) {
		t.Fatal("чтение изменило выборку или историю попыток")
	}
}

func testProtocolSkipped(t *testing.T, c resultReader, db portalPlayDB) {
	s := storedSnapshot(t, 1)
	s.Sections = s.Sections[:1]
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	p := db.assign(t, s, assignmentPeriod{})
	first := p.send(t, attemptCommand{action: startAttempt})
	second := p.send(t, moveStep(2, rightChoice))
	p.send(t, moveStep(1, "null"))
	p.send(t, finishStep("null"))
	rows := c.questions(t, p.id, first.AttemptID, "", 3, 3)
	for i, row := range rows {
		if row.Answer != nil || row.IsCorrect != nil || row.AnsweredAt != nil || row.Score == nil || *row.Score != "0.0000" ||
			row.Feedback != "Пропущено" || row.Cleared != (i == 0) || row.AttemptsUsed != 0 || row.MaxAttempts != 1 ||
			!sameAttemptTime(row.StartedAt, []*time.Time{&first.ServerTime, &second.ServerTime, nil}[i]) {
			t.Fatalf("очистка, пропуск или неоткрытый вопрос: %s", builderJSON(t, row))
		}
	}
}

func testProtocolTimeout(t *testing.T, c resultReader, db portalPlayDB) {
	s := storedSnapshot(t, 2)
	s.Sections[0].Data.Navigation = testNavigationOverrides{}
	limit, seconds := 10, 5
	first := s.Sections[0].Items
	first[0].Question.Data.Settings.TimeLimitSeconds = &seconds
	first[0].Question.Data.Settings.MaxAttempts = 2
	first[1].Question.Data.Settings.TimeLimitSeconds = &limit
	p := db.assign(t, s, assignmentPeriod{TimeLimitSeconds: &limit})
	start := p.send(t, attemptCommand{action: startAttempt})
	p.send(t, moveStep(2, "null"))
	p.send(t, moveStep(1, "null"))
	p.now = p.now.Add(time.Second)
	saved := p.send(t, answerStep(rightChoice))
	p.now = start.TestDeadline.Add(time.Minute)
	p.read(t)
	rows := c.questions(t, p.id, start.AttemptID, "", 6, 6)
	q := rows[0]
	if !q.TimeExpired || !sameAttemptTime(q.StartedAt, &start.ServerTime) || !sameAttemptTime(q.QuestionDeadline, start.QuestionDeadline) ||
		!sameAttemptTime(q.AnsweredAt, &saved.ServerTime) || q.Answer == nil || q.IsCorrect == nil || !*q.IsCorrect ||
		q.AttemptsUsed != 1 || q.MaxAttempts != 2 || q.Score == nil || *q.Score != q.MaxScore {
		t.Fatalf("истечение времени изменило ответ или его оценку: %s", builderJSON(t, q))
	}
	if !sameAttemptTime(rows[1].QuestionDeadline, start.TestDeadline) || rows[1].TimeExpired {
		t.Fatal("при совпадении таймеров приоритет должен оставаться у теста")
	}
	for _, row := range rows[2:] {
		if row.StartedAt != nil || row.QuestionDeadline != nil || row.TimeExpired || row.Answer != nil {
			t.Fatal("после общего тайм-аута протокол открыл пропущенный вопрос")
		}
	}
}

func testProtocolCorrupt(t *testing.T, c resultReader, db portalPlayDB) {
	for name, change := range map[string]string{
		"Order":    `NEW.data := NEW.data - 'option_ids'`,
		"Revision": `NEW.question_revision := NEW.question_revision+1`,
		"Answer":   `NEW.answer := NEW.answer || '{"secret":"Лишнее поле"}'::jsonb`,
		"Option":   `NEW.answer := jsonb_set(NEW.answer,'{option_id}',to_jsonb(gen_random_uuid()))`,
		"Score":    `NEW.score := 1`,
	} {
		t.Run(name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts.Limit = 2
			p := db.assign(t, s, assignmentPeriod{})
			bad := p.send(t, attemptCommand{action: startAttempt})
			// Имитируем ошибку записи после проверки строки триггером guard_answer.
			p.exec(t, `CREATE FUNCTION damage_protocol() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN `+change+`; RETURN NEW; END; $$;
				CREATE TRIGGER z_damage_protocol BEFORE UPDATE ON test_assignment_answers
				FOR EACH ROW EXECUTE FUNCTION damage_protocol()`)
			func() {
				defer p.exec(t, `DROP TRIGGER z_damage_protocol ON test_assignment_answers; DROP FUNCTION damage_protocol()`)
				p.send(t, finishStep(wrongChoice))
			}()
			good := p.send(t, attemptCommand{action: nextAttempt})
			p.send(t, finishStep(rightChoice))
			before := p.history(t)
			w := c.request(c.ctx, "GET", testResultsPath+"/"+protocolPath(p.id, bad.AttemptID), nil)
			checkPlayError(t, w, 500, errResultData)
			path := eventPath(p.id, bad.AttemptID, bad.State.Question.ItemID)
			checkPlayError(t, c.request(c.ctx, "GET", testResultsPath+"/"+path, nil), 500, errResultData)
			c.questions(t, p.id, good.AttemptID, "", 1, 1)
			c.attempts(t, p.id, "", 2, 2)
			if p.history(t) != before {
				t.Fatal("при чтении повреждённого протокола произошла запись")
			}
		})
	}
}

// Перенос 012 допускает сохранённый ответ без оценки, времени отправки и
// порядка вариантов. Наличие эталона не восполняет эти исторические поля.
func TestProtocolPartialLegacy(t *testing.T) {
	s := storedSnapshot(t, 1)
	_, rows := storedVariant(t, s)
	r := rows[0]
	r.startedAt = &attemptStartTime
	r.data = []byte(`{"schema_version":1}`)
	r.answer = builderJSON(t, attemptAnswerData{SchemaVersion: 1, testAnswer: testAnswer{OptionID: answerID1}})
	items, err := legacyProtocolItems(s, [][2]string{{r.sectionID, r.itemID}})
	if err != nil {
		t.Fatal(err)
	}
	p := resultProtocol{attemptID: answerID2, legacy: true, items: items}
	got, err := p.question(&r, false)
	if err != nil || got.Answer == nil || got.Answer.OptionID != answerID1 || len(got.CorrectAnswers) != 1 ||
		got.Options != nil || got.AnsweredAt != nil || got.IsCorrect != nil || got.Score != nil || got.Feedback != "" {
		t.Fatalf("для неполного ответа восстановлены неизвестные сведения: %s, %v", builderJSON(t, got), err)
	}
	r.data = []byte(`{"schema_version":1,"option_ids":["неизвестный"]}`)
	if _, err := p.question(&r, false); err != errResultData {
		t.Fatal("повреждённый порядок принят за отсутствие данных")
	}
	r = rows[1]
	if _, err := p.question(&r, false); err != errResultData {
		t.Fatal("подставлен отсутствующий вопрос из публикации")
	}
	if _, err := legacyProtocolItems(s, [][2]string{{r.sectionID, answerID3}}); err != errResultData {
		t.Fatal("принято размещение вне публикации")
	}
}
