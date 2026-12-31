package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (p *portalPlaySession) getResult(suffix string) *httptest.ResponseRecorder {
	return p.client.request(p.ctx, "GET", portalPlayerPath+"/"+strings.ToUpper(p.id)+"/result"+suffix, nil)
}

func (p *portalPlaySession) noResult(t *testing.T) {
	t.Helper()
	for _, path := range []string{"", "/attempts", "/review"} {
		checkPlayError(t, p.getResult(path), 404, errResultMissing)
	}
}

func TestPortalResultRoutes(t *testing.T) {
	const path = portalPlayerPath + "/" + answerID1 + "/result"
	handler := portalPlayerHandler(&fakeStore{u: user{ID: answerID2}}, nil)
	client := questionAdmin{handler: handler, cookie: &http.Cookie{Name: "lms_portal_session", Value: strings.Repeat("A", 43)}}
	for _, suffix := range []string{"", "/attempts", "/review"} {
		for _, name := range []string{"", "lms_session"} {
			req := httptest.NewRequest("GET", path+suffix, nil)
			if name != "" {
				req.AddCookie(&http.Cookie{Name: name, Value: client.cookie.Value})
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			checkPlayError(t, w, 401, map[string]string{"error": "Unauthorized"})
		}
		for _, field := range []string{"collaborator_id", "attempt_id"} {
			w := client.request(context.Background(), "GET", path+suffix+"?"+field+"="+answerID3, nil)
			checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", field)
		}
	}
	for _, tc := range []struct{ url, field string }{
		{portalPlayerPath + "/bad/result", "id"}, {path + "?limit=1", "limit"},
		{path + "/attempts?section_id=" + answerID2, "section_id"}, {path + "/attempts?limit=101", "pagination"},
		{path + "/review?offset=-1", "pagination"}, {path + "/review?section_id=bad", "section_id"},
	} {
		w := client.request(context.Background(), "GET", tc.url, nil)
		checkQuestionHTTPError(t, w, 400, "test_assignment_validation_failed", tc.field)
	}
}

func testPostgresPortalResults(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	c, db := resultClients(t, ctx, pool)
	t.Run("Matrix", func(t *testing.T) {
		f := newPortalReader(t, ctx, pool)
		for mask := 0; mask < 64; mask++ {
			t.Run(fmt.Sprintf("%06b", mask), func(t *testing.T) {
				testPortalResultFlags(t, f, mask)
			})
		}
	})
	t.Run("Access", func(t *testing.T) { testPortalResultAccess(t, db) })
	t.Run("Attempts", func(t *testing.T) { testPortalResultAttempts(t, db) })
	t.Run("Review", func(t *testing.T) { testPortalResultReview(t, db) })
	t.Run("Invalidate", func(t *testing.T) { testPortalResultInvalidation(t, c, db) })
}

// Для каждого набора флагов создаём отдельную публикацию и проверяем весь
// JSON трёх маршрутов, включая отсутствие скрытых полей даже со значением null.
func testPortalResultFlags(t *testing.T, f portalReadFixture, mask int) {
	s := storedSnapshot(t, 3)
	s.Sections = s.Sections[1:]
	part := &s.Sections[0]
	part.Items = part.Items[:1]
	q := &part.Items[0].Question
	q.Data.Feedback = questionFeedback{Correct: "Верно!", Incorrect: "Ошибка!", Explanation: ptr("Пояснение")}
	d := &s.Test.Data
	d.Attempts.Limit = 1
	d.Results = testResults{
		ShowResult: mask&1 != 0, ShowPoints: mask&2 != 0, ShowPercent: mask&4 != 0,
		ShowGrade: mask&8 != 0, ShowCorrectAnswers: mask&16 != 0, ShowFeedback: mask&32 != 0,
	}
	d.Display.ShowSectionName = mask&4 == 0
	d.Display.ShowQuestionNumber = mask&2 == 0
	if mask == 0 {
		d.CompletionMessage = " "
	}
	s.Test.ResultValidityDays = nil
	version := mask + 1
	p := startResultPlayer(t, f, f.publish(t, s, version), f.now)
	start := p.out.ServerTime
	p.now = p.now.Add(time.Second)
	p.send(t, finishStep(`{"value":-24.560001}`))
	card, history, review := p.getResult(""), p.getResult("/attempts"), p.getResult("/review")
	settings := d.Results
	if !settings.ShowResult {
		message := "Готово"
		if mask == 0 {
			message = "Тест завершён."
		}
		checkPlayError(t, card, 200, portalResult{CompletionMessage: message})
		checkPlayError(t, history, 404, errResultMissing)
		checkPlayError(t, review, 404, errResultMissing)
		return
	}
	passed := true
	totals := playerTotals{playerScore: playerScore{IsPassed: &passed}}
	if settings.ShowPoints {
		totals.Score, totals.MaxScore = "9.8765", "9.8765"
	}
	if settings.ShowPercent {
		totals.ScorePercent = "100.00"
	}
	if settings.ShowGrade {
		totals.Grade = "Зачёт"
	}
	section := portalResultSection{SectionID: part.ID, playerScore: totals.playerScore}
	section.IsPassed = nil
	if d.Display.ShowSectionName {
		section.Name = part.Name
	}
	canReview := settings.ShowCorrectAnswers || settings.ShowFeedback
	checkPlayError(t, card, 200, portalResult{CompletionMessage: "Готово", Summary: &portalResultSummary{
		TestName: s.Test.Name, Version: version, FinishedAt: p.now, CreditedAttemptNumber: 1,
		Validity: "current", CanReview: canReview, Sections: []portalResultSection{section}, playerTotals: totals,
	}})
	checkPlayError(t, history, 200, testPage[portalResultAttempt]{Total: 1, Items: []portalResultAttempt{{
		AttemptNumber: 1, IsCredited: true, StartedAt: start, FinishedAt: p.now, playerTotals: totals,
	}}})
	if !canReview {
		checkPlayError(t, review, 404, errResultMissing)
		return
	}
	item := map[string]any{"item_id": part.Items[0].ID, "section_id": part.ID, "type": q.Type, "content": *q.Content}
	if d.Display.ShowQuestionNumber {
		item["question_number"] = 1
	}
	if settings.ShowCorrectAnswers {
		item["is_correct"] = true
		item["answer"] = json.RawMessage(`{"value":-24.560001}`)
		item["correct_conditions"] = json.RawMessage(`[{"operator":"range","value":-24.560001,"upper_bound":999999999.999999},
			{"operator":"tolerance","value":-50,"tolerance":0.000007}]`)
		if settings.ShowFeedback {
			item["explanation"] = "Пояснение"
		}
	}
	if settings.ShowFeedback {
		item["feedback"] = "Верно!"
	}
	checkPlayError(t, review, 200, testPage[map[string]any]{Items: []map[string]any{item}, Total: 1})
	checkPlayerSecrets(t, review.Body.Bytes(), settings.ShowCorrectAnswers, settings.ShowFeedback)
}

func testPortalResultAccess(t *testing.T, db portalPlayDB) {
	p := db.assign(t, singleQuestionAssignment(t), assignmentPeriod{})
	p.noResult(t)
	p.send(t, attemptCommand{action: startAttempt})
	p.noResult(t)
	p.send(t, finishStep(wrongChoice))
	if p.out.Status != "in_progress" || p.out.CreditedResult == nil {
		t.Fatal("ожидалась разрешённая сводка между попытками")
	}
	before := p.history(t)
	p.noResult(t)
	if p.history(t) != before {
		t.Fatal("чтение результата изменило незавершённое назначение")
	}
	p.send(t, attemptCommand{action: finalizeAssignment})
	other := *p
	other.client, _ = p.portalEmployee(t, "other.results")
	other.client.handler = p.client.handler
	other.noResult(t)
	other.id = answerID1
	other.noResult(t)
	stale := *p
	stale.client.handler = portalPlayerHandler(&fakeStore{u: user{ID: p.owner, Login: p.client.login}}, db.pool)
	p.exec(t, "DELETE FROM portal_sessions WHERE collaborator_id=$1", p.owner)
	for _, suffix := range []string{"", "/attempts", "/review"} {
		checkPlayError(t, stale.getResult(suffix), 401, map[string]string{"error": "Unauthorized"})
	}
}

func testPortalResultAttempts(t *testing.T, db portalPlayDB) {
	for _, tc := range []struct {
		name, policy string
		diagnostic   bool
		credit       int
	}{
		{"Best", "best", false, 1}, {"Last", "last", false, 2}, {"Diagnostic", "best", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts = &testAttempts{Limit: 2, AllowAfterPass: true, ResultPolicy: tc.policy}
			if tc.diagnostic {
				s.Test.Data.PassingMode, s.Test.Data.RequireAllSections, s.Test.PassingPercent = "none", false, nil
			}
			f := newPortalReader(t, db.ctx, db.pool)
			days := 1
			s.Test.ResultValidityDays = &days
			p := startResultPlayer(t, f, f.publish(t, s, 1), f.now.Add(-48*time.Hour))
			first := p.send(t, finishStep(rightChoice))
			p.now = p.now.Add(time.Minute)
			p.send(t, attemptCommand{action: nextAttempt})
			last := p.send(t, finishStep(wrongChoice))
			changed := singleQuestionAssignment(t)
			changed.Test.Name, changed.Test.Data.Results = "Другая версия", testResults{}
			p.publish(t, changed, 2)
			before := preservedOnInvalidate(t, db.ctx, db.pool, p.id)
			want := []portalPlayerReceipt{first, last}
			credit := want[tc.credit-1]
			card := questionResult[portalResult](t, p.getResult(""), 200).Summary
			until := credit.ServerTime.Add(24 * time.Hour)
			if card == nil || card.TestName != s.Test.Name || card.Version != 1 || !card.FinishedAt.Equal(last.ServerTime) ||
				!sameAttemptTime(card.ValidUntil, &until) || card.Validity != "expired" || card.CreditedAttemptNumber != tc.credit ||
				(card.IsPassed == nil) != tc.diagnostic || !reflect.DeepEqual(card.playerTotals, credit.Result.playerTotals) ||
				len(card.Sections) != 1 || card.Sections[0].Score != credit.Result.Score || card.Sections[0].IsPassed == nil ||
				*card.Sections[0].IsPassed != (tc.credit == 1) {
				t.Fatalf("изменены показатели засчитанной попытки: %+v", card)
			}
			for i, r := range want {
				page := testPage[portalResultAttempt]{Total: 2, Items: []portalResultAttempt{{
					AttemptNumber: i + 1, IsCredited: i+1 == tc.credit, StartedAt: r.ServerTime, FinishedAt: r.ServerTime, playerTotals: r.Result.playerTotals,
				}}}
				checkPlayError(t, p.getResult(fmt.Sprintf("/attempts?limit=1&offset=%d", i)), 200, page)
			}
			checkPlayError(t, p.getResult("/attempts?offset=2"), 200, testPage[portalResultAttempt]{Total: 2, Items: []portalResultAttempt{}})
			got := questionResult[testPage[resultQuestion]](t, p.getResult("/review"), 200)
			if got.Total != 1 || len(got.Items) != 1 || got.Items[0].Answer == nil || got.Items[0].IsCorrect == nil ||
				*got.Items[0].IsCorrect != (tc.credit == 1) || got.Items[0].Answer.OptionID != []string{answerID1, answerID2}[tc.credit-1] ||
				preservedOnInvalidate(t, db.ctx, db.pool, p.id) != before {
				t.Fatal("разбор относится к другому запуску или изменил историю")
			}
		})
	}
}

func testPortalResultReview(t *testing.T, db portalPlayDB) {
	for _, version := range []int{1, 3} {
		t.Run(fmt.Sprintf("V%d", version), func(t *testing.T) {
			s := storedSnapshot(t, version)
			if version == 3 {
				s.Test.Data.Attempts.Limit = 1
			}
			p := db.assign(t, s, assignmentPeriod{})
			p.connect(db.pool, rotateVariant)
			start := p.send(t, attemptCommand{action: startAttempt})
			p.send(t, sectionStep("null"))
			p.send(t, finishStep("null"))
			all := questionResult[testPage[resultQuestion]](t, p.getResult("/review"), 200)
			if all.Total != 6 || len(all.Items) != 6 || !reflect.DeepEqual(all.Items[0].Options, start.State.Question.Options) {
				t.Fatal("отличаются порядок вариантов или состав разбора")
			}
			for i, row := range all.Items {
				src := s.Sections[i/3].Items[i%3]
				conditions := version == 3 && (i == 2 || i == 3)
				if row.ItemID != src.ID || row.Type != src.Question.Type || row.SectionID != s.Sections[i/3].ID ||
					(row.CorrectConditions != nil) != conditions || (row.CorrectAnswers == nil) != conditions ||
					row.Answer != nil || row.IsCorrect != nil || row.Feedback != "Пропущено" {
					t.Fatalf("ошибка разбора вопроса %d", i+1)
				}
			}
			path := "/review?section_id=" + strings.ToUpper(s.Sections[1].ID)
			page := questionResult[testPage[struct {
				Number int    `json:"question_number"`
				ID     string `json:"item_id"`
			}]](t, p.getResult(path+"&limit=1&offset=1"), 200)
			if page.Total != 3 || len(page.Items) != 1 || page.Items[0].Number != 5 || page.Items[0].ID != all.Items[4].ItemID {
				t.Fatal("фильтр раздела или страница изменили сквозную нумерацию")
			}
			checkPlayError(t, p.getResult(path+"&offset=3"), 200, testPage[portalResultReview]{Total: 3, Items: []portalResultReview{}})
			checkPlayError(t, p.getResult("/review?section_id="+answerID3), 200, testPage[portalResultReview]{Items: []portalResultReview{}})
		})
	}
}

func testPortalResultInvalidation(t *testing.T, c resultReader, db portalPlayDB) {
	s := singleQuestionAssignment(t)
	p := db.assign(t, s, assignmentPeriod{})
	var commands [][]byte
	var receipts []PortalPlayerConfirmation
	for _, step := range []attemptCommand{{action: startAttempt}, finishStep(wrongChoice), {action: nextAttempt}, finishStep(rightChoice)} {
		key, body := p.command(t, step)
		out := p.accept(t, step, key, p.post(body))
		commands = append(commands, body)
		receipts = append(receipts, *out.PortalPlayerConfirmation)
	}
	if p.out.Status != "completed" || questionResult[portalResult](t, p.getResult(""), 200).Summary == nil {
		t.Fatal("ожидался открытый результат")
	}
	before := preservedOnInvalidate(t, db.ctx, db.pool, p.id)
	checkAssignmentChange(t, c.invalidate(t, p.id, answerID2, p.out.Revision, "Закрыто для сотрудника"), p.id, p.out.Revision+1)
	checkPlayError(t, p.getResult(""), 200, portalResult{CompletionMessage: "Результат аннулирован"})
	for _, path := range []string{"/attempts", "/review"} {
		checkPlayError(t, p.getResult(path), 404, errResultMissing)
	}
	want := p.out
	want.PortalPlayerConfirmation, want.CreditedResult = nil, nil
	want.Result = &portalPlayerResult{CompletionMessage: "Результат аннулирован"}
	want.Revision++
	p.read(t)
	checkBuilderJSON(t, p.out, string(builderJSON(t, want)))
	for i, body := range commands {
		p.replay(t, body, receipts[i])
	}
	if preservedOnInvalidate(t, db.ctx, db.pool, p.id) != before {
		t.Fatal("чтение или повтор команды изменили сохранённую историю")
	}
}

func testLegacyPortalResults(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	prepareLegacyResults(t, ctx, pool)
	p := &portalPlaySession{portalReadFixture: portalReadFixture{recipientFixture: recipientFixture{ctx: ctx, pool: pool}}}
	if err := pool.QueryRow(ctx, "UPDATE collaborators SET login='old.player' RETURNING id::text").Scan(&p.owner); err != nil {
		t.Fatal(err)
	}
	p.exec(t, "INSERT INTO portal_credentials(collaborator_id,password_hash) VALUES ($1,'unused')", p.owner)
	p.client = p.portalSession(t, p.owner, "old.player")
	p.connect(pool, keepVariantOrder)
	for _, key := range []string{"current", "outdated", "invalidated"} {
		if err := pool.QueryRow(ctx, "SELECT id::text FROM test_assignments WHERE assignment_key=$1", key).Scan(&p.id); err != nil {
			t.Fatal(err)
		}
		card := p.getResult("")
		checkPlayError(t, p.getResult("/review"), 404, errResultMissing)
		if key == "invalidated" {
			checkPlayError(t, card, 200, portalResult{CompletionMessage: "Результат аннулирован"})
			checkPlayError(t, p.getResult("/attempts"), 404, errResultMissing)
			continue
		}
		got := questionResult[portalResult](t, card, 200).Summary
		page := questionResult[testPage[portalResultAttempt]](t, p.getResult("/attempts"), 200)
		if got == nil || !got.Legacy || got.CanReview || got.Sections == nil || len(got.Sections) != 0 ||
			(got.Validity == "expired") != (key == "outdated") || got.IsPassed == nil || *got.IsPassed != (key == "current") ||
			page.Total != 1 || len(page.Items) != 1 || !page.Items[0].IsCredited || !reflect.DeepEqual(page.Items[0].playerTotals, got.playerTotals) {
			t.Fatalf("нарушена выдача перенесённого результата %s", key)
		}
	}
}

func TestPortalResultInvalidScores(t *testing.T) {
	s := storedSnapshot(t, 1)
	a := resultAttempt{AttemptNumber: 1, resultTotals: resultTotals{
		Score: "10.0000", MaxScore: "10.0000", ScorePercent: "100.00",
	}}
	sections := make([]resultSection, len(s.Sections))
	for i, section := range s.Sections {
		sections[i].attemptSectionResult = attemptSectionResult{
			SectionID: section.ID, Score: "5", MaxScore: "5", ScorePercent: "100",
		}
	}
	summary := portalResultSummary{}
	if card, err := summary.forPortal(s, a, sections); err != nil || card.Summary == nil {
		t.Fatalf("не удалось получить исходную сводку: %v", err)
	}
	checkRejected := func() {
		t.Helper()
		card, err := summary.forPortal(s, a, sections)
		if err != errResultData || card != (portalResult{}) {
			t.Fatalf("при ошибке в баллах выдана частичная сводка: %+v, %v", card, err)
		}
	}
	sections[1].Score = "5.0001"
	checkRejected()
	sections[1].Score = "5"
	a.ScorePercent = "100.001"
	checkRejected()
}

// В старой попытке может сохраниться только итог либо отдельный ответ
// без порядка вариантов и оценки. Настройки публикации разрешают разбор.
func TestPortalResultPartialLegacy(t *testing.T) {
	s := storedSnapshot(t, 1)
	failed := false
	a := resultAttempt{Legacy: true, AttemptNumber: 1, resultTotals: resultTotals{
		Score: "7.4999", MaxScore: "10.0000", ScorePercent: "75.00", IsPassed: &failed,
	}}
	card, err := (portalResultSummary{}).forPortal(s, a, nil)
	if err != nil || card.Summary == nil || card.Summary.CanReview || !card.Summary.Legacy ||
		card.Summary.ScorePercent != "75.00" || card.Summary.IsPassed == nil || *card.Summary.IsPassed {
		t.Fatalf("изменён итог или разрешён отсутствующий разбор: %+v, %v", card.Summary, err)
	}
	_, rows := storedVariant(t, s)
	r := rows[0]
	r.data = []byte(`{"schema_version":1}`)
	r.answer = builderJSON(t, attemptAnswerData{SchemaVersion: 1, testAnswer: testAnswer{OptionID: answerID1}})
	items, err := legacyProtocolItems(s, [][2]string{{r.sectionID, r.itemID}})
	if err != nil {
		t.Fatal(err)
	}
	p := resultProtocol{legacy: true, items: items}
	item, err := p.portalReview(&r, &s.Test.Data)
	if err != nil || item.playerSolution == nil || item.Answer == nil || item.Answer.OptionID != answerID1 ||
		item.IsCorrect != nil || item.Options != nil || item.Feedback != "" || len(item.CorrectAnswers) != 1 {
		t.Fatalf("искажён ответ без оценки или вымышлен порядок вариантов: %+v, %v", item, err)
	}
	s.Test.Data.Results.ShowCorrectAnswers = false
	feedback, err := p.portalReview(&r, &s.Test.Data)
	if err != nil || feedback.playerSolution != nil || feedback.Feedback != "" {
		t.Fatal("при неизвестной оценке раскрыты ответ или подсказка о правильности")
	}
	r.questionRevision++
	if _, err := p.portalReview(&r, &s.Test.Data); err != errResultData {
		t.Fatal("несовпадение редакции принято за отсутствие исторических данных")
	}
}
