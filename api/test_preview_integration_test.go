package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testPostgresPreview(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	author, editor := questionAdmins(t, ctx, pool)
	store := pgTestStore{pool}
	auth := &authService{store: pgAuthStore{pool}, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerQuestions(mux, auth, pgQuestionStore{pool})
	registerTests(mux, auth, store)
	registerTestPublish(mux, auth, store)
	now := time.Now()
	sessions := newPreviewSessions(func() time.Time { return now })
	registerTestPreview(mux, auth, store, sessions)
	author.handler, editor.handler = auth.csrf(mux), auth.csrf(mux)

	start := func(t *testing.T, c *testCard) *httptest.ResponseRecorder {
		t.Helper()
		return author.request(ctx, "POST", testsPath+"/"+c.ID+"/preview", builderJSON(t, struct {
			Action string `json:"action"`
			snapshotRevisions
		}{"start", expectedSnapshot(c)}))
	}
	requests := func(id string) func(questionAdmin, string) *httptest.ResponseRecorder {
		return func(admin questionAdmin, body string) *httptest.ResponseRecorder {
			return admin.request(ctx, "POST", testsPath+"/"+id+"/preview", []byte(body))
		}
	}
	read := func(t *testing.T, w *httptest.ResponseRecorder) previewOutput {
		t.Helper()
		// Для состояния прохождения и результатов без разбора.
		checkPlayerSecrets(t, w.Body.Bytes(), false, false)
		return questionResult[previewOutput](t, w, 200)
	}

	t.Run("Snapshot", func(t *testing.T) {
		card, q := singleSnapshotTest(t, ctx, store, author)
		post := requests(card.ID)
		before := previewDatabaseState(t, ctx, pool)
		out := read(t, start(t, card))
		if out.State.Question.Content != *q.Content || before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("запуск до первой публикации изменил данные или формулировку")
		}
		// После запуска блокировки отпущены, новые редакции видны
		// только при создании следующего варианта.
		q.Content, q.DefaultPoints = ptr("Новый вопрос"), "2.0000"
		q.Data = validationInput(questionGapFill, textElement(answerID1, "Другой ответ"), "").Data
		q = editor.save(t, ctx, q)
		before = previewDatabaseState(t, ctx, pool)
		w := start(t, card)
		checkQuestionHTTPError(t, w, 409, "test_question_revision_conflict", "question_revisions")
		checkBuilderJSON(t, questionResult[testConflict](t, w, 409), w.Body.String())
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("конфликт редакции вопроса изменил БД")
		}
		updated := getBuilderCard(t, ctx, editor, card.ID)
		updated.Name = "Новая редакция теста"
		updated = putBuilderCard(t, ctx, editor, updated)
		before = previewDatabaseState(t, ctx, pool)
		checkQuestionHTTPError(t, start(t, card), 409, "test_revision_conflict", "revision")
		got := read(t, post(author, previewState(out.PreviewID)))
		if !reflect.DeepEqual(got.State, out.State) {
			t.Fatal("изменился запущенный вариант")
		}
		done := read(t, post(author, previewSubmit(got, "finish", `{"text":"  Эталон  с пробелами "}`)))
		if done.Result.Score != "9.8765" || !*done.Result.IsPassed {
			t.Fatal("при проверке использованы новые эталон или баллы")
		}
		next := read(t, start(t, &updated))
		if next.PreviewID == out.PreviewID || next.State.Name != updated.Name || next.State.Question.Content != *q.Content {
			t.Fatal("повторный запуск не использовал текущую редакцию")
		}
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("предпросмотр до публикации изменил БД")
		}
	})

	t.Run("Assignment", func(t *testing.T) {
		card, q := singleSnapshotTest(t, ctx, store, author)
		card.Data.SchemaVersion, card.Data.PassingMode = 2, "percent"
		card.Data.Attempts = &testAttempts{Limit: 2, ResultPolicy: "best", ReselectQuestions: true}
		saved := putBuilderCard(t, ctx, author, *card)
		post := requests(saved.ID)
		before := previewDatabaseState(t, ctx, pool)
		first := read(t, start(t, &saved))
		done := read(t, post(author, previewSubmit(first, "finish", `{"text":"Ошибка"}`)))
		if !done.Assignment.CanStartNext || done.Assignment.AttemptNumber != 1 || done.CreditedResult.AttemptNumber != 1 {
			t.Fatal("после ошибки должна быть доступна вторая попытка")
		}
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("первая попытка изменила данные PostgreSQL")
		}

		// Меняем и эталон, и стоимость, и правила прохождения между попытками.
		q.Content, q.DefaultPoints = ptr("Другой вопрос"), "2.0000"
		q.Data = validationInput(questionGapFill, textElement(answerID1, "Другой ответ"), "").Data
		editor.save(t, ctx, q)
		current := getBuilderCard(t, ctx, editor, saved.ID)
		current.Data.Attempts.Limit = 1
		current.Name = "Другие правила"
		current = putBuilderCard(t, ctx, editor, current)
		before = previewDatabaseState(t, ctx, pool)
		independent := read(t, start(t, &current))
		if independent.PreviewID == first.PreviewID || independent.State.Question.Content != *q.Content ||
			independent.State.Name != current.Name || independent.StateVersion != 1 || independent.Assignment.AttemptLimit != 1 {
			t.Fatal("новое назначение не использовало свежую редакцию")
		}
		command := previewAction(done, "next_attempt")
		checkQuestionHTTPError(t, post(editor, command), 410, "test_preview_expired", "preview_id")
		started := read(t, post(author, command))
		checkQuestionHTTPError(t, post(author, command), 409, "test_preview_state_conflict", "state_version")
		second := read(t, post(author, previewState(first.PreviewID)))
		if !reflect.DeepEqual(second, started) || !reflect.DeepEqual(second.State, first.State) ||
			second.StateVersion != done.StateVersion+1 || second.Assignment.AttemptNumber != 2 || second.CreditedResult != nil {
			t.Fatal("повторное прохождение не сохранило исходный снимок")
		}
		done = read(t, post(author, previewSubmit(second, "finish", `{"text":"  Эталон  с пробелами "}`)))
		if done.Result.Score != "9.8765" || !*done.Result.IsPassed || done.CreditedResult.AttemptNumber != 2 || !done.Assignment.IsFinal {
			t.Fatal("изменение банка затронуло проверку или выбор результата")
		}
		if got := read(t, post(author, previewState(independent.PreviewID))); !reflect.DeepEqual(got, independent) {
			t.Fatal("повторная попытка изменила независимое назначение")
		}
		done = read(t, post(author, previewSubmit(independent, "finish", `{"text":"Другой ответ"}`)))
		if done.Result.Score != "2.0000" || before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("неверная стоимость нового варианта или запись в PostgreSQL при предпросмотре")
		}
	})

	t.Run("AssignmentDeadline", func(t *testing.T) {
		card, _ := singleSnapshotTest(t, ctx, store, author)
		days, seconds := 2, 60
		card.CompletionPeriodDays, card.TimeLimitSeconds = &days, &seconds
		card.Data.SchemaVersion, card.Data.PassingMode = 2, "percent"
		card.Data.DeadlinePolicy, card.Data.Display.ShowTimer = "hard", false
		card.Data.Attempts = &testAttempts{Limit: 3, ResultPolicy: "best", IntervalSeconds: 2*86400 - 4}
		saved := putBuilderCard(t, ctx, author, *card)
		post := requests(saved.ID)
		before := previewDatabaseState(t, ctx, pool)
		first := read(t, start(t, &saved))
		id := first.PreviewID
		due := now.Add(48 * time.Hour)
		done := read(t, post(author, previewSubmit(first, "finish", `{"text":"Ошибка"}`)))
		if done.Assignment.CanStartNext || !done.Assignment.NextAttemptAt.Equal(due.Add(-4*time.Second)) {
			t.Fatal("потерян интервал из сохранённой карточки")
		}
		checkQuestionHTTPError(t, post(author, previewAction(done, "next_attempt")), 400, "test_validation_failed", "action")
		ready := read(t, post(author, previewAction(done, "advance_wait")))
		if !ready.ServerTime.Equal(*done.Assignment.NextAttemptAt) || !ready.Assignment.CanStartNext ||
			ready.Assignment.AttemptsRemaining != 2 || ready.Assignment.NextAttemptAt != nil {
			t.Fatal("ошибка моделирования интервала")
		}
		next := read(t, post(author, previewAction(ready, "next_attempt")))
		if next.State.Display.ShowTimer || !next.TestDeadline.Equal(due) || !next.ServerTime.Equal(ready.ServerTime) {
			t.Fatal("повторный запуск не учёл остаток срока назначения")
		}
		now = now.Add(4 * time.Second)
		late := previewSubmit(next, "finish", `{"text":"  Эталон  с пробелами "}`)
		checkQuestionHTTPError(t, post(author, late), 409, "test_preview_state_conflict", "state_version")
		done = read(t, post(author, previewState(id)))
		if !done.Assignment.IsFinal || done.Assignment.AttemptNumber != 2 || done.Result.Score != "0.0000" ||
			!done.ServerTime.Equal(due) || before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("запоздалый ответ изменил итог или предпросмотр записал данные в PostgreSQL")
		}
	})

	t.Run("ReadOnly", func(t *testing.T) {
		current, _ := singleSnapshotTest(t, ctx, store, author)
		post := requests(current.ID)
		seconds := 5
		current.TimeLimitSeconds = &seconds
		saved := putBuilderCard(t, ctx, author, *current)
		for _, key := range []string{answerID1, answerID2, answerID3} {
			publishForRestore(t, ctx, author, &saved, key)
			saved = getBuilderCard(t, ctx, author, current.ID)
		}
		seedRestoreAssignments(t, ctx, pool, current.ID)
		// Сверяем в том числе непустые результаты и статистику.
		restoreState(t, ctx, pool, current.ID)
		choice := author.create(t, ctx, questionSamples()[0])
		if _, err := pool.Exec(ctx, `INSERT INTO test_questions(test_id,section_id,question_id,sort_order)
			VALUES ($1,$2,$3,2)`, saved.ID, saved.Sections[0].ID, choice.ID); err != nil {
			t.Fatal(err)
		}
		saved = getBuilderCard(t, ctx, author, saved.ID)
		before := previewDatabaseState(t, ctx, pool)
		unchanged := func() {
			t.Helper()
			if before != previewDatabaseState(t, ctx, pool) {
				t.Fatal("предпросмотр изменил учебные данные")
			}
		}
		out := read(t, start(t, &saved))
		unchanged()
		if w := post(author, previewClose(out)); w.Code != 204 {
			t.Fatal("ошибка отмены предпросмотра", w.Code)
		}
		checkQuestionHTTPError(t, post(author, previewState(out.PreviewID)), 410, "test_preview_expired", "preview_id")
		unchanged()
		out = read(t, start(t, &saved))
		out = read(t, post(author, previewSubmit(out, "2", `{"text":"  Эталон  с пробелами "}`)))
		if out.State.AnsweredCount != 1 || out.State.Question.Type != questionMultipleChoice {
			t.Fatal("не принят промежуточный ответ")
		}
		unchanged()
		finish := previewSubmit(out, "finish", `{"option_id":"`+answerID1+`"}`)
		done := read(t, post(author, finish))
		if done.Result.Score != "19.7530" || !*done.Result.IsPassed {
			t.Fatal("неверный результат")
		}
		checkQuestionHTTPError(t, post(author, finish), 409, "test_preview_state_conflict", "state_version")
		if !reflect.DeepEqual(done.Result, read(t, post(author, previewState(out.PreviewID))).Result) {
			t.Fatal("потерян результат")
		}
		unchanged()
		out = read(t, start(t, &saved))
		now = now.Add(5 * time.Second)
		done = read(t, post(author, previewState(out.PreviewID)))
		if done.Result.Score != "0.0000" || *done.Result.IsPassed {
			t.Fatal("неверный результат при истечении времени")
		}
		unchanged()
		now = now.Add(previewResultLifetime)
		sessions.cleanup()
		checkQuestionHTTPError(t, post(author, previewState(out.PreviewID)), 410, "test_preview_expired", "preview_id")
		unchanged()
	})

	t.Run("AssignmentReview", func(t *testing.T) {
		current, q := singleSnapshotTest(t, ctx, store, author)
		q.Data = json.RawMessage(gapDocumentV2)
		author.save(t, ctx, q)
		card := getBuilderCard(t, ctx, author, current.ID)
		card.Data.SchemaVersion, card.Data.PassingMode = 2, "percent"
		card.Data.Attempts = &testAttempts{Limit: 3, ResultPolicy: "best", AllowAfterPass: true}
		card.Data.Results.ShowCorrectAnswers, card.Data.Results.ShowFeedback = true, true
		card = putBuilderCard(t, ctx, author, card)
		post := requests(card.ID)
		before := previewDatabaseState(t, ctx, pool)
		out := read(t, start(t, &card))
		for i, answer := range []string{`{"text":"Учебник"}`, `{"text":"Ошибка"}`} {
			if i > 0 {
				out = read(t, post(author, previewAction(out, "next_attempt")))
			}
			checkAttempts(t, out, 73, 0, false)
			out = read(t, post(author, previewSubmit(out, "attempt", answer)))
			checkAttempts(t, out, 73, 1, i == 0)
			out = read(t, post(author, previewSubmit(out, "finish", "null")))
			if out.Assignment.AttemptNumber != i+1 || !out.Assignment.CanStartNext ||
				out.CreditedResult.AttemptNumber != 1 || out.CreditedResult.Score != "9.8765" ||
				len(out.CreditedResult.Sections) != 0 || len(out.Result.Sections) != 0 {
				t.Fatal("неверная сводка или преждевременный разбор")
			}
		}
		command := previewAction(out, "finalize")
		checkQuestionHTTPError(t, post(editor, command), 410, "test_preview_expired", "preview_id")
		final := questionResult[previewOutput](t, post(author, command), 200)
		checkQuestionHTTPError(t, post(author, command), 409, "test_preview_state_conflict", "state_version")
		got := questionResult[previewOutput](t, post(author, previewState(out.PreviewID)), 200)
		if !reflect.DeepEqual(final, got) || !final.Assignment.IsFinal || final.Result.Score != "0.0000" ||
			len(final.Result.Sections) != 0 || final.CreditedResult.AttemptNumber != 1 || !*final.CreditedResult.IsPassed {
			t.Fatal("не удалось восстановить раздельные итоги последней и лучшей попыток")
		}
		review := final.CreditedResult.Sections[0].Review[0]
		if review.Answer.Text != "Учебник" || review.Feedback != "Да" || review.Explanation == "" ||
			len(review.CorrectConditions) != 2 || review.CorrectConditions[0].Operator != "contains" {
			t.Fatal("потерян разбор лучшей попытки")
		}
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("завершение назначения с разбором изменило учебные данные")
		}
	})

	t.Run("Attempts", func(t *testing.T) {
		current, q := singleSnapshotTest(t, ctx, store, author)
		q.Data = validationInputV2(questionGapFill, `{"id":"`+answerID1+`","text":"книг","operator":"contains"}`,
			`,"settings":{"max_attempts":3}`).Data
		author.save(t, ctx, q)
		saved := getBuilderCard(t, ctx, author, current.ID)
		post := requests(saved.ID)
		before := previewDatabaseState(t, ctx, pool)
		out := read(t, start(t, &saved))
		checkAttempts(t, out, 3, 0, false)
		body := previewSubmit(out, "attempt", `{"text":"журнал"}`)
		checkQuestionHTTPError(t, post(editor, body), 410, "test_preview_expired", "preview_id")

		// После потери HTTP-ответа повтор со старой версией отклоняется.
		// Клиент может узнать принятый ответ и остаток попыток через state.
		if w := post(author, body); w.Code != 200 {
			t.Fatalf("первая отправка отклонена, HTTP %d", w.Code)
		}
		checkQuestionHTTPError(t, post(author, body), 409, "test_preview_state_conflict", "state_version")
		state := previewState(out.PreviewID)
		out = read(t, post(author, state))
		checkAttempts(t, out, 3, 1, false)
		if out.StateVersion != 2 || out.State.Answer.Text != "журнал" {
			t.Fatal("потеряна первая попытка")
		}
		const answer = `{"text":"Мои КНИГИ"}`
		checkQuestionHTTPError(t, post(author, previewSubmit(out, "finish", answer)), 400, "test_validation_failed", "answer")
		out = read(t, post(author, previewSubmit(out, "attempt", answer)))
		checkAttempts(t, out, 3, 2, true)
		checkQuestionHTTPError(t, post(author, previewSubmit(out, "attempt", answer)), 400, "test_validation_failed", "answer")
		done := read(t, post(author, previewSubmit(out, "finish", "null")))
		if done.Result.Score != "9.8765" || done.Result.Score != done.Result.MaxScore || !*done.Result.IsPassed {
			t.Fatal("повторная попытка не засчитана по стоимости размещения")
		}
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("отправка попыток изменила данные в PostgreSQL")
		}
	})

	t.Run("Mixed", func(t *testing.T) {
		current, _ := singleSnapshotTest(t, ctx, store, author)
		number := author.create(t, ctx, questionWithData(questionNumerical, numericDocumentV2))
		part := &current.Sections[0]
		part.Items = append(part.Items, testItem{
			ID: answerID3, QuestionID: number.ID, SortOrder: 2, Data: testQuestionData{"schema_version": json.RawMessage("1")},
		})
		card := putBuilderCard(t, ctx, author, *current)
		publishForRestore(t, ctx, author, &card, card.ID)
		post := requests(card.ID)
		move := func(c *testCard) previewOutput {
			t.Helper()
			out := read(t, start(t, c))
			if out.State.Question.MaxAttempts != 0 || out.State.AttemptsUsed != nil || out.QuestionDeadline != nil {
				t.Fatal("у вопроса версии 1 появились ограничения версии 2")
			}
			out = read(t, post(author, previewSubmit(out, "2", `{"text":"  Эталон  с пробелами "}`)))
			checkAttempts(t, out, 3, 0, false)
			return out
		}
		before := previewDatabaseState(t, ctx, pool)
		out := move(&card)
		out = read(t, post(author, previewSubmit(out, "attempt", `{"value":-24.560002}`)))
		checkAttempts(t, out, 3, 1, false)
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("отправка ответов в смешанном тесте затронула БД")
		}

		// Пока открыт вопрос, редактор сдвигает нижнюю границу на миллионную.
		// Уже запущенная попытка должна засчитать прежнюю границу.
		number.Data = bytes.Replace(number.Data, []byte("-24.560001"), []byte("-24.56"), 1)
		editor.save(t, ctx, number)
		before = previewDatabaseState(t, ctx, pool)
		const boundary = `{"value":-24.560001}`
		out = read(t, post(author, previewSubmit(out, "attempt", boundary)))
		checkAttempts(t, out, 3, 2, true)
		done := read(t, post(author, previewSubmit(out, "finish", "null")))
		if done.Result.Score != "10.8765" || done.Result.Score != done.Result.MaxScore {
			t.Fatal("потеряны баллы вопроса версии 1 или верной повторной попытки")
		}
		latest := getBuilderCard(t, ctx, author, card.ID)
		out = move(&latest)
		out = read(t, post(author, previewSubmit(out, "attempt", boundary)))
		checkAttempts(t, out, 3, 1, false)
		done = read(t, post(author, previewSubmit(out, "finish", "null")))
		if done.Result.Score != "9.8765" || before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("новый запуск не учёл правку диапазона или изменил учебные данные")
		}
	})

	t.Run("QuestionDeadline", func(t *testing.T) {
		current, q := singleSnapshotTest(t, ctx, store, author)
		q.Data = validationInputV2(questionGapFill, `{"id":"`+answerID1+`","text":"книг","operator":"contains"}`,
			`,"settings":{"max_attempts":3,"time_limit_seconds":5}`).Data
		author.save(t, ctx, q)
		saved := getBuilderCard(t, ctx, author, current.ID)
		saved.Data.Navigation.AllowSkip = false
		saved.Data.Display.ShowTimer = false
		saved = putBuilderCard(t, ctx, author, saved)
		post := requests(saved.ID)
		before := previewDatabaseState(t, ctx, pool)
		out := read(t, start(t, &saved))
		end := now.Add(5 * time.Second)
		checkQuestionTimer(t, out, end, false, false)
		if out.State.Navigation.AllowSkip || out.State.Display.ShowTimer {
			t.Fatal("не применены настройки навигации и отображения таймера")
		}
		now = end.Add(-time.Nanosecond)
		out = read(t, post(author, previewSubmit(out, "attempt", `{"text":"книга"}`)))
		checkQuestionTimer(t, out, end, false, true)
		now = end
		sessions.cleanup()
		checkQuestionHTTPError(t, post(author, previewSubmit(out, "finish", "null")), 409, "test_preview_state_conflict", "state_version")
		out = read(t, post(author, previewState(out.PreviewID)))
		checkQuestionTimer(t, out, end, true, true)
		checkAttempts(t, out, 3, 1, true)
		done := read(t, post(author, previewSubmit(out, "finish", "null")))
		if done.Result.Score != "9.8765" {
			t.Fatal("потерян ответ, принятый до истечения времени")
		}

		out = read(t, start(t, &saved))
		now = now.Add(5 * time.Second)
		out = read(t, post(author, previewState(out.PreviewID)))
		checkQuestionTimer(t, out, now, true, true)
		checkAttempts(t, out, 3, 0, true)
		done = read(t, post(author, previewSubmit(out, "finish", "null")))
		if done.Result.Score != "0.0000" || before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("пропуск по времени изменил баллы или данные в PostgreSQL")
		}
	})

	t.Run("Review", func(t *testing.T) {
		current, q := singleSnapshotTest(t, ctx, store, author)
		q.Data = json.RawMessage(gapDocumentV2)
		author.save(t, ctx, q)
		card := getBuilderCard(t, ctx, author, current.ID)
		card.Data.Display.ShowSectionName = false
		card.Data.CompletionMessage = "Готово"
		post := requests(card.ID)
		const hidden = `{"completion_message":"Готово"}`
		const totals = `{"completion_message":"Готово","is_passed":false,"sections":[{}]}`
		const solution = `,"answer":{"text":"Мой ответ"},"is_correct":false,"correct_conditions":[
			{"operator":"contains","text":"  Книг\nдля чтения  "},{"operator":"eq","text":"Учебник"}]`
		const feedback = `,"feedback":"Нет"`
		const explanation = `,"explanation":" Ответ приведён\nв предисловии "`
		review := func(fields string) string {
			return `{"completion_message":"Готово","is_passed":false,"sections":[{"review":[{
				"item_id":"` + card.Sections[0].Items[0].ID + `","type":"gap_fill",
				"content":"  Формулировка\nвопроса  "` + fields + `}]}]}`
		}
		for _, tc := range []struct {
			result, solutions, feedback bool
			want                        string
		}{
			{false, false, false, hidden},
			{false, false, true, hidden},
			{false, true, false, hidden},
			{false, true, true, hidden},
			{true, false, false, totals},
			{true, false, true, review(feedback)},
			{true, true, false, review(solution)},
			{true, true, true, review(solution + feedback + explanation)},
		} {
			card.Data.Results = testResults{ShowResult: tc.result, ShowCorrectAnswers: tc.solutions, ShowFeedback: tc.feedback}
			card = putBuilderCard(t, ctx, author, card)
			before := previewDatabaseState(t, ctx, pool)
			out := read(t, start(t, &card))
			checkQuestionTimer(t, out, now.Add(481*time.Second), false, false)
			checkAttempts(t, out, 73, 0, false)
			if out.State.Question.Hint != " Сверьтесь\nс оглавлением " {
				t.Fatal("подсказка из банка не дошла до проигрывателя")
			}
			out = read(t, post(author, previewSubmit(out, "attempt", `{"text":"Мой ответ"}`)))
			checkAttempts(t, out, 73, 1, false)
			// Сверяем весь результат, включая отсутствие недоступных полей.
			for _, body := range []string{previewSubmit(out, "finish", "null"), previewState(out.PreviewID)} {
				w := post(author, body)
				checkBuilderJSON(t, questionResult[map[string]json.RawMessage](t, w, 200), `{
					"preview_id":"`+out.PreviewID+`","state_version":3,"server_time":"`+now.Format(time.RFC3339Nano)+`",
					"result":`+tc.want+`}`)
			}
			if before != previewDatabaseState(t, ctx, pool) {
				t.Fatal("чтение разбора изменило данные PostgreSQL")
			}
		}
	})

	t.Run("InvalidQuestion", func(t *testing.T) {
		current, q := singleSnapshotTest(t, ctx, store, author)
		if _, err := pool.Exec(ctx, `UPDATE questions SET data = jsonb_set($1::jsonb,
			'{answers,0,Скрытый ключ}', '"Скрытое значение"') WHERE id=$2`, gapDocumentV2, q.ID); err != nil {
			t.Fatal(err)
		}
		card := getBuilderCard(t, ctx, author, current.ID)
		before := previewDatabaseState(t, ctx, pool)
		checkQuestionResponse(t, start(t, &card), 400, `{
			"error":"test_validation_failed","field":"sections[0].items[0].question_id",
			"question_id":"`+q.ID+`","message":"Проверьте данные вопроса в банке вопросов"
		}`)
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("ошибка чтения вопроса изменила данные PostgreSQL")
		}
	})

	t.Run("PersistentParity", func(t *testing.T) { testPreviewPersistentParity(t, ctx, store, author) })

	t.Run("AdminSession", func(t *testing.T) {
		current, _ := singleSnapshotTest(t, ctx, store, author)
		post := requests(current.ID)
		before := previewDatabaseState(t, ctx, pool)
		out := read(t, start(t, current))
		state := previewState(out.PreviewID)
		checkQuestionHTTPError(t, post(editor, state), 410, "test_preview_expired", "preview_id")
		var id string
		if err := pool.QueryRow(ctx, "SELECT id::text FROM accounts WHERE login=$1", author.login).Scan(&id); err != nil {
			t.Fatal(err)
		}
		var token [32]byte
		if _, err := rand.Read(token[:]); err != nil {
			t.Fatal(err)
		}
		if err := auth.store.create(ctx, id, token[:], time.Hour); err != nil {
			t.Fatal(err)
		}
		other := author
		other.cookie = &http.Cookie{Name: author.cookie.Name, Value: base64.RawURLEncoding.EncodeToString(token[:])}
		checkQuestionHTTPError(t, post(other, previewClose(out)), 410, "test_preview_expired", "preview_id")
		attempt := previewSubmit(out, "attempt", `{"text":"текст"}`)
		checkQuestionHTTPError(t, post(other, attempt), 410, "test_preview_expired", "preview_id")
		for _, action := range []string{"next_attempt", "advance_wait", "finalize"} {
			checkQuestionHTTPError(t, post(other, previewAction(out, action)), 410, "test_preview_expired", "preview_id")
		}
		read(t, post(author, state))
		if _, err := pool.Exec(ctx, `UPDATE auth_sessions SET created_at=now()-interval '2 hours',
			expires_at=now()-interval '1 hour' WHERE account_id=$1`, id); err != nil {
			t.Fatal(err)
		}
		if w := post(author, state); w.Code != 401 {
			t.Fatal("предпросмотр доступен после истечения сессии", w.Code)
		}
		if before != previewDatabaseState(t, ctx, pool) {
			t.Fatal("проверка владельца изменила учебные данные")
		}
	})
}

// Вариант определён однозначно. Предпросмотр читает конструктор, а сотрудник
// получает независимо разобранный снимок публикации из PostgreSQL.
func testPreviewPersistentParity(t *testing.T, ctx context.Context, store pgTestStore, author questionAdmin) {
	current, q := singleSnapshotTest(t, ctx, store, author)
	q.Data = json.RawMessage(gapDocumentV2)
	author.save(t, ctx, q)
	card := getBuilderCard(t, ctx, author, current.ID)
	card.Data.SchemaVersion, card.Data.PassingMode = 2, "percent"
	card.Data.Attempts = &testAttempts{Limit: 3, AllowAfterPass: true, ResultPolicy: "best"}
	card.Data.Results.ShowCorrectAnswers, card.Data.Results.ShowFeedback = true, true
	seconds := 60
	card.TimeLimitSeconds = &seconds
	card = putBuilderCard(t, ctx, author, card)
	version := publishForRestore(t, ctx, author, &card, card.ID)
	p := startPublishedSession(t, ctx, store.pool, version)
	now := attemptStartTime
	sessions := newPreviewSessions(func() time.Time { return now })
	owner := previewOwner{testID: card.ID, adminID: version.PublishedBy}
	before := previewDatabaseState(t, ctx, store.pool)
	out, err := sessions.start(ctx, store, owner, expectedSnapshot(&card))
	check := func(action attemptAction) {
		t.Helper()
		if err != nil || out == nil {
			t.Fatalf("предпросмотр %s: %v", action, err)
		}
		if before != previewDatabaseState(t, ctx, store.pool) {
			t.Fatalf("предпросмотр %s изменил постоянные данные", action)
		}
		p.checkState(t)
		got := p.out
		if !out.ServerTime.Equal(got.serverTime) || !sameAttemptTime(out.TestDeadline, got.testDeadline) ||
			!sameAttemptTime(out.SectionDeadline, got.sectionDeadline) || !sameAttemptTime(out.QuestionDeadline, got.questionDeadline) ||
			!reflect.DeepEqual(out.State, got.state) || !reflect.DeepEqual(out.Assignment, got.assignment) ||
			!reflect.DeepEqual(out.Result, got.result) || !reflect.DeepEqual(out.CreditedResult, got.creditedResult) {
			t.Fatalf("после %s разошлись предпросмотр и прохождение: %s / %s", action, builderJSON(t, out),
				builderJSON(t, []any{got.state, got.assignment, got.result, got.creditedResult}))
		}
	}
	check(startAttempt)
	for _, step := range []attemptCommand{
		answerStep(`{"text":"Ошибка"}`), answerStep(`{"text":"Учебник"}`), finishStep("null"),
		{action: nextAttempt}, answerStep(`{"text":"Ошибка"}`), finishStep("null"), {action: finalizeAssignment},
	} {
		now = now.Add(time.Second)
		cmd := p.between(step.action, answerID3)
		if step.action == nextAttempt {
			cmd.requestID = answerID2
		} else if step.action != finalizeAssignment {
			cmd = p.request(step)
		}
		p.out, err = fixtureStore(store.pool, now.Sub(attemptStartTime)).transact(ctx, p.owner, cmd)
		if err != nil {
			t.Fatalf("постоянное прохождение %s: %v", step.action, err)
		}
		before = previewDatabaseState(t, ctx, store.pool)
		out, err = sessions.apply(owner, previewRequest{id: out.PreviewID, version: out.StateVersion,
			action: string(step.action), itemID: cmd.itemID, answer: step.answer})
		check(step.action)
	}
	if out.Result.Score != "0.0000" || out.CreditedResult.Score != "9.8765" ||
		out.CreditedResult.AttemptNumber != 1 || len(out.CreditedResult.Sections) != 1 {
		t.Fatal("итог не содержит раздельные баллы и разбор лучшей попытки")
	}
}

func previewDatabaseState(t *testing.T, ctx context.Context, pool *pgxpool.Pool) string {
	t.Helper()
	var state string
	err := pool.QueryRow(ctx, `SELECT jsonb_build_array(
		(SELECT jsonb_agg(t ORDER BY id) FROM tests t),
		(SELECT jsonb_agg(s ORDER BY id) FROM test_sections s),
		(SELECT jsonb_agg(i ORDER BY id) FROM test_questions i),
		(SELECT jsonb_agg(q ORDER BY id) FROM questions q),
		(SELECT jsonb_agg(v ORDER BY id) FROM test_versions v),
		`+assignmentHistorySQL+`
	)::text`).Scan(&state)
	if err != nil {
		t.Fatal(err)
	}
	return state
}
