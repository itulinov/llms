package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestSnapshotRevisionInput(t *testing.T) {
	const entry = `{"question_id":"AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA","revision":9007199254740993}`
	const body = `{"revision":7,"question_revisions":[` + entry + `]}`
	expected, problem := readSnapshotRevisions(readTestRoot([]byte(body)))
	if problem != nil || expected.Revision != 7 || len(expected.QuestionRevisions) != 1 ||
		expected.QuestionRevisions[0] != (testQuestionRevision{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", 9007199254740993}) {
		t.Fatalf("разбор редакций: %+v, %v", expected, problem)
	}
	for _, tc := range []struct{ from, to, field string }{
		{`"revision":7,`, "", "revision"},
		{`"revision":7`, `"revision":0`, "revision"},
		{`"revision":7`, `"revision":"7"`, "revision"},
		{`,"question_revisions":[` + entry + `]`, "", "question_revisions"},
		{`[` + entry + `]`, "null", "question_revisions"},
		{`[` + entry + `]`, "{}", "question_revisions"},
		{entry, "null", "question_revisions[0]"},
		{entry, `{"question_id":"x","revision":1}`, "question_revisions[0].question_id"},
		{entry, `{"revision":1}`, "question_revisions[0].question_id"},
		{`,"revision":9007199254740993`, "", "question_revisions[0].revision"},
		{"9007199254740993", "-1", "question_revisions[0].revision"},
		{"9007199254740993", "1.5", "question_revisions[0].revision"},
		{"9007199254740993", `1,"revision":2`, "question_revisions[0].revision"},
		{"9007199254740993", `1,"title":"чужой"`, "question_revisions[0].title"},
		{`"revision":7`, `"revision":7,"data":{}`, "data"},
	} {
		raw := strings.Replace(body, tc.from, tc.to, 1)
		_, problem := readSnapshotRevisions(readTestRoot([]byte(raw)))
		checkTestProblem(t, problem, "test_validation_failed", tc.field)
		if tc.to == "1.5" && problem.QuestionID != expected.QuestionRevisions[0].QuestionID {
			t.Fatal("в ошибке редакции потерян UUID вопроса")
		}
	}
	// Повтор UUID с другим регистром — конфликт состава даже при равных редакциях.
	raw := strings.Replace(body, entry, entry+","+strings.ToLower(entry), 1)
	duplicate, problem := readSnapshotRevisions(readTestRoot([]byte(raw)))
	if problem != nil || checkSnapshotRevisions(duplicate.QuestionRevisions, []snapshotSourceQuestion{{
		ID: expected.QuestionRevisions[0].QuestionID, Revision: expected.QuestionRevisions[0].Revision,
	}}) == nil {
		t.Fatal("не обнаружен повтор UUID")
	}
}

func TestSnapshotQuestionConflicts(t *testing.T) {
	a, b := testQuestionRevision{answerID1, 5}, testQuestionRevision{answerID2, 6}
	current := []snapshotSourceQuestion{
		{ID: a.QuestionID, Revision: a.Revision, questionInput: questionSamples()[2]},
		{ID: b.QuestionID, Revision: b.Revision, questionInput: questionSamples()[3]},
	}
	first := changedTestQuestion{a.QuestionID, current[0].Title, a.Revision}
	second := changedTestQuestion{b.QuestionID, current[1].Title, b.Revision}
	if conflict := checkSnapshotRevisions([]testQuestionRevision{b, a}, current); conflict != nil {
		t.Fatal(conflict)
	}
	for _, tc := range []struct {
		expected []testQuestionRevision
		changed  []changedTestQuestion
	}{
		{nil, []changedTestQuestion{first, second}},
		{[]testQuestionRevision{b}, []changedTestQuestion{first}},
		{[]testQuestionRevision{a, b, b}, []changedTestQuestion{second}},
		{[]testQuestionRevision{{a.QuestionID, 4}, a, b}, []changedTestQuestion{first}},
		{[]testQuestionRevision{{b.QuestionID, 1}, {a.QuestionID, 2}}, []changedTestQuestion{first, second}},
		{[]testQuestionRevision{a, b, {answerID3, 42}}, []changedTestQuestion{{QuestionID: answerID3}}},
		{[]testQuestionRevision{a, {answerID3, 42}}, []changedTestQuestion{second, {QuestionID: answerID3}}},
	} {
		conflict := checkSnapshotRevisions(tc.expected, current)
		if conflict == nil {
			t.Fatalf("приняты несовпадающие редакции: %+v", tc.expected)
		}
		w := httptest.NewRecorder()
		writeTestError(w, conflict)
		checkQuestionHTTPError(t, w, 409, "test_question_revision_conflict", "question_revisions")
		got := questionResult[testConflict](t, w, 409)
		if got.QuestionID != tc.changed[0].QuestionID || !slices.Equal(got.ChangedQuestions, tc.changed) {
			t.Fatalf("неверный список конфликтов: %s", w.Body)
		}
		// В ответе допускаются только идентификаторы, заголовки и редакции.
		var allowed []map[string]any
		for _, q := range tc.changed {
			fields := map[string]any{"question_id": q.QuestionID}
			if q.Revision != 0 {
				fields["title"], fields["revision"] = q.Title, q.Revision
			}
			allowed = append(allowed, fields)
		}
		checkBuilderJSON(t, map[string]any{
			"error": got.Code, "field": got.Field, "message": got.Message,
			"question_id": got.QuestionID, "changed_questions": allowed,
		}, w.Body.String())
	}
}

func TestSnapshotSource(t *testing.T) {
	for _, status := range []string{"draft", "active", "closed", "archive"} {
		card, questions := snapshotFixture(t)
		card.Status = status
		card.CanPublish = false
		var source []snapshotSourceQuestion
		for _, section := range card.Sections {
			for _, item := range section.Items {
				q := questions[item.QuestionID]
				item.QuestionStatus = q.Status
				source = append(source, snapshotSourceQuestion{q.ID, q.Revision,
					questionInput{q.questionFields, builderJSON(t, q.Data)}})
			}
		}
		slices.Reverse(source)
		got, problem := validateSnapshotSource(card, source)
		if problem != nil {
			t.Fatal(problem)
		}
		want, err := buildTestSnapshot(card, questions)
		if err != nil || !bytes.Equal(builderJSON(t, got), want) {
			t.Fatalf("потеряны настройки или вопросы при статусе %s: %v", status, err)
		}
	}
}

func TestSnapshotLockedPoints(t *testing.T) {
	card := &testCard{testInput: *checkBuilderInput(t, []byte(builderInputJSON), "")}
	section := &card.Sections[0]
	card.Data.SchemaVersion, card.Data.PassingMode, card.PassingPercent = 2, "points", nil
	section.Data.SchemaVersion, section.Data.PassingMode, section.PassingPercent = 2, "points", nil
	threshold := testNumber("6.25")
	card.PassingPoints, section.PassingPoints = &threshold, &threshold
	var source []snapshotSourceQuestion
	for i, item := range section.Items {
		section.Items[i].TestQuestionInfo = &TestQuestionInfo{
			QuestionStatus: questionActive, DefaultPoints: "10", EffectivePoints: "10",
		}
		source = append(source, snapshotSourceQuestion{item.QuestionID, 2, questionSamples()[i]})
	}
	// Первое размещение стоит 1,25 независимо от банка, второе наследует баллы.
	source[0].DefaultPoints, source[1].DefaultPoints = "0.0001", "4.9999"
	before := builderJSON(t, card)
	if got, problem := validateSnapshotSource(card, source); got != nil || problem == nil || problem.Field != "passing_points" {
		t.Fatalf("принят недостижимый общий порог при изменении банка: %v", problem)
	}
	card.PassingPoints = nil
	card.Data.PassingMode = "none"
	if got, problem := validateSnapshotSource(card, source); got != nil || problem == nil || problem.Field != "sections[0].passing_points" {
		t.Fatalf("принят недостижимый порог раздела: %v", problem)
	}
	card.PassingPoints, card.Data.PassingMode = &threshold, "points"
	source[1].DefaultPoints = "5"
	got, problem := validateSnapshotSource(card, source)
	if problem != nil || got.Sections[0].Items[0].EffectivePoints != "1.25" || got.Sections[0].Items[1].EffectivePoints != "5" {
		t.Fatalf("ошибка проверки границы по заблокированным редакциям: %v", problem)
	}
	if !bytes.Equal(before, builderJSON(t, card)) {
		t.Fatal("проверка изменила сведения карточки")
	}
}

func TestSnapshotInvalidSource(t *testing.T) {
	const second = "sections[0].items[1]."
	for _, tc := range []struct {
		field  string
		change func(*testCard, *snapshotSourceQuestion)
	}{
		{"name", func(c *testCard, _ *snapshotSourceQuestion) { c.Name = " \t" }},
		{"passing_percent", func(c *testCard, _ *snapshotSourceQuestion) { c.PassingPercent = nil }},
		{"time_limit_seconds", func(c *testCard, _ *snapshotSourceQuestion) { *c.TimeLimitSeconds = 0 }},
		{"sections", func(c *testCard, _ *snapshotSourceQuestion) { c.Sections = nil }},
		{"sections[0].items", func(c *testCard, _ *snapshotSourceQuestion) { c.Sections[0].Items = nil }},
		{"sections[0].selection_count", func(c *testCard, _ *snapshotSourceQuestion) {
			n := 1
			s := &c.Sections[0]
			s.SelectionMode, s.SelectionCount, s.Items[1].IsRequired = "random", &n, true
		}},
		{second + "question_id", func(c *testCard, q *snapshotSourceQuestion) { c.Sections[0].Items[1].QuestionID = q.ID }},
		{builderFirstItem + "points", func(c *testCard, _ *snapshotSourceQuestion) { *c.Sections[0].Items[0].Points = "0.00001" }},
		{builderFirstItem + "points", func(c *testCard, _ *snapshotSourceQuestion) { *c.Sections[0].Items[0].Points = "0" }},
		{builderFirstItem + "question_id", func(_ *testCard, q *snapshotSourceQuestion) { q.ID = answerID1 }},
		{builderFirstItem + "question.status", func(_ *testCard, q *snapshotSourceQuestion) { q.Status = questionDraft }},
		{builderFirstItem + "question.default_points", func(c *testCard, q *snapshotSourceQuestion) {
			c.Sections[0].Items[0].Points, q.DefaultPoints = nil, "1.00001"
		}},
		{builderFirstItem + "question.data.answers[0].tolerance", func(_ *testCard, q *snapshotSourceQuestion) {
			q.Data = json.RawMessage(`{"schema_version":1,"answers":[{"id":"` + answerID1 + `","value":2}]}`)
		}},
	} {
		card := &testCard{testInput: *checkBuilderInput(t, []byte(builderInputJSON), ""), CanPublish: true}
		var source []snapshotSourceQuestion
		for i, item := range card.Sections[0].Items {
			card.Sections[0].Items[i].TestQuestionInfo = &TestQuestionInfo{QuestionStatus: questionActive}
			source = append(source, snapshotSourceQuestion{item.QuestionID, 1, questionSamples()[3]})
		}
		id := source[0].ID
		tc.change(card, &source[0])
		got, problem := validateSnapshotSource(card, source)
		checkTestProblem(t, problem, "test_validation_failed", tc.field)
		if got != nil || (strings.Contains(tc.field, ".items[") && problem.QuestionID != id) {
			t.Fatalf("ошибка поля %s: %+v, снимок %+v", tc.field, problem, got)
		}
	}
}
