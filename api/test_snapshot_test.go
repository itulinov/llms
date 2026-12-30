package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	snapshotTestID = "09000000-0000-4000-8000-000000000001"
	snapshotExtra  = `{"values":[null,9007199254740993,0.000000000000000000123456789],"flag":false}`
)

func readmeTestExamples(t *testing.T, group string, names ...string) map[string]json.RawMessage {
	t.Helper()
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?ms)^```json " + group + " ([a-z-]+)\\r?\\n(.+?)^```\\r?$")
	examples := make(map[string]json.RawMessage)
	for _, block := range blocks.FindAllSubmatch(readme, -1) {
		name, raw := string(block[1]), block[2]
		if examples[name] != nil || !json.Valid(raw) {
			t.Fatalf("повторный или некорректный пример %s %s в README.md", group, name)
		}
		examples[name] = raw
	}
	for _, name := range names {
		if examples[name] == nil {
			t.Fatalf("в README.md нет примера %s %s", group, name)
		}
	}
	return examples
}

func publicationExamples(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	return readmeTestExamples(t, "test-publication", "publish", "published", "versions",
		"version", "snapshot", "restore", "questions-conflict", "version-conflict")
}

func TestSnapshotREADME(t *testing.T) {
	examples := publicationExamples(t)
	var published testPublication
	if err := json.Unmarshal(examples["published"], &published); err != nil {
		t.Fatal(err)
	}
	snapshot, problem := published.readSnapshot(examples["snapshot"])
	if problem != nil {
		t.Fatal(problem)
	}
	checkBuilderJSON(t, snapshot, string(examples["snapshot"]))
	// Сверяем всю выдачу, включая отсутствие эталонов и параметров размещений.
	first := testVersionInfo{testPublication: published, IsLatest: true}
	checkBuilderJSON(t, first.details(snapshot), string(examples["version"]))
	page := testVersionPage{
		testPage:         testPage[testVersionInfo]{Items: []testVersionInfo{first}, Total: 1},
		PublishedVersion: &first.Version, PublishedAt: &first.PublishedAt, CanPublish: true,
	}
	checkBuilderJSON(t, page, string(examples["versions"]))
}

// Повторяем правку из README на составе «Разминки». Формат нового снимка
// выбирает тот же код, что и при публикации сохранённого конструктора.
func readmeMixedPublication(t *testing.T) readmePreviewSource {
	t.Helper()
	examples := readmeTestExamples(t, "test-publication", "snapshot", "mixed-publish")
	var original struct {
		Test     json.RawMessage
		Sections []json.RawMessage
	}
	if err := json.Unmarshal(examples["snapshot"], &original); err != nil {
		t.Fatal(err)
	}
	if len(original.Sections) != 1 {
		t.Fatal("в первом снимке «Разминки» ожидается один раздел")
	}
	var card testCard
	if problem := readSnapshotTest(original.Test, &card, 1); problem != nil {
		t.Fatal(problem)
	}
	questions := make(map[string]snapshotQuestion)
	var section testSection
	if problem := readSnapshotSection(original.Sections[0], "sections[0]", &section, questions, 1); problem != nil {
		t.Fatal(problem)
	}
	if len(section.Items) != 2 {
		t.Fatal("для смешанной публикации нужны два размещения")
	}
	card.Sections = []testSection{section}
	old := questions[section.Items[1].QuestionID]
	next := readmeQuestionV2(t, "text")
	if !slices.EqualFunc(old.Data.Answers, next.Data.Answers, func(a, b questionAnswer) bool {
		return a.answerID() == b.answerID()
	}) {
		t.Fatal("переход на версию 2 должен сохранить UUID эталонов")
	}
	next.ID, next.Revision = old.ID, old.Revision+1
	questions[next.ID] = next
	snapshot, problem := assembleTestSnapshot(&card, questions)
	if problem != nil {
		t.Fatal(problem)
	}
	var in testPublishInput
	if err := json.Unmarshal(examples["mixed-publish"], &in); err != nil {
		t.Fatal(err)
	}
	checkBuilderJSON(t, in, string(examples["mixed-publish"]))
	publication := testPublication{TestID: card.ID, PublishedBy: answerID1, Version: 2, SourceRevision: card.Revision}
	if !publication.matchesPublish(card.ID, answerID1, in, builderJSON(t, snapshot)) {
		t.Fatal("запрос второй публикации не согласован со смешанным снимком")
	}
	return readmePreviewSource{snapshot, in.snapshotRevisions}
}

func TestMixedSnapshotREADME(t *testing.T) {
	s := readmeMixedPublication(t).snapshot
	items := s.Sections[0].Items
	if s.SchemaVersion != 2 || s.GradingEngineVersion != 2 || s.Test.Revision != 7 ||
		items[0].Question.Data.SchemaVersion != 1 || items[1].Question.Data.SchemaVersion != 2 ||
		items[1].QuestionRevision != 2 || items[1].PointsSource != "test" || items[1].EffectivePoints != "2.0000" {
		t.Fatal("после правки вопроса ожидался снимок 2/2 с прежней стоимостью размещения")
	}
}

// Используем именно ту редакцию «Единицы длины», которая вошла в снимок 2/2.
func readmeExtendedPublication(t *testing.T) readmePreviewSource {
	t.Helper()
	card := testCard{testInput: *readmeExtendedBuilder(t), ID: "40000000-0000-4000-8000-000000000015", Revision: 3}
	q := readmeMixedPublication(t).snapshot.Sections[0].Items[1].Question
	source := snapshotSourceQuestion{ID: q.ID, Revision: q.Revision,
		questionInput: questionInput{questionFields: q.questionFields, Data: builderJSON(t, q.Data)}}
	snapshot, problem := validateSnapshotSource(&card, []snapshotSourceQuestion{source})
	if problem != nil {
		t.Fatal(problem)
	}
	var in testPublishInput
	raw := readmeTestExamples(t, "test-publication", "extended-publish")["extended-publish"]
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	return readmePreviewSource{snapshot, in.snapshotRevisions}
}

func TestExtendedSnapshotREADME(t *testing.T) {
	s := readmeExtendedPublication(t).snapshot
	examples := readmeTestExamples(t, "test-publication", "extended-published", "extended-version")
	var published testPublication
	if err := json.Unmarshal(examples["extended-published"], &published); err != nil {
		t.Fatal(err)
	}
	historical, problem := published.readSnapshot(builderJSON(t, s))
	if problem != nil {
		t.Fatal(problem)
	}
	item := historical.Sections[0].Items[0]
	if historical.SchemaVersion != 3 || historical.GradingEngineVersion != 3 ||
		item.Question.defaultMaxAnswerAttempts() != 3 || item.EffectiveMaxAnswerAttempts != 1 {
		t.Fatal("ожидался снимок 3/3 с лимитом банка 3 и лимитом размещения 1")
	}
	info := testVersionInfo{testPublication: published, IsLatest: true}
	checkBuilderJSON(t, info.details(historical), string(examples["extended-version"]))
}

func snapshotFixture(t *testing.T) (*testCard, map[string]snapshotQuestion) {
	t.Helper()
	in := checkBuilderInput(t, []byte(builderInputJSON), "")
	in.Status, in.AccessMode = "draft", "open"
	in.Data.Description = "Описание"
	in.Data.Instructions = " До начала\nтеста "
	in.Data.CompletionMessage = "Готово"
	in.Data.Navigation.Mode = "free"
	in.Data.Display.ShowTimer = false
	in.Data.Results.ShowCorrectAnswers = true
	in.Data.Results.ShowFeedback = true
	in.Data.DeadlinePolicy = "soft"
	in.Data.RequireAllSections = true
	in.Data.GradingScale = testGradingScale{Enabled: true, Boundaries: []testGradeBoundary{
		{Percent: "0", Grade: "Повторить"}, {Percent: "74.99", Grade: "Зачёт"},
	}}
	count, back := 2, false
	first := &in.Sections[0]
	first.SelectionMode, first.SelectionCount = "random", &count
	first.Data.Instructions = "Часть 1"
	first.Data.Navigation.AllowBack = &back
	first.Items = nil
	in.Sections = append(in.Sections, testSection{
		ID: "10000000-0000-4000-8000-000000000002", Name: "Ещё раздел", Code: ptr("Р-2"),
		SortOrder: 20, SelectionMode: "all", OrderMode: "sequential", Data: testSectionData{SchemaVersion: 1},
	})
	questions := make(map[string]snapshotQuestion)
	for i, input := range questionSamples() {
		id := fmt.Sprintf("30000000-0000-4000-8000-%012d", i+1)
		if input.Type == questionNumerical {
			input.Data = bytes.ReplaceAll(input.Data, []byte("-48.670089"), []byte("-999999999.999999"))
			input.Data = bytes.ReplaceAll(input.Data, []byte("0.5"), []byte("0.000001"))
		}
		q := snapshotQuestion{
			ID: id, Revision: int64(i + 11), questionFields: input.questionFields,
			Data: checkQuestionValidation(t, input, "", ""),
		}
		questions[id] = q
		item := testItem{
			ID: fmt.Sprintf("20000000-0000-4000-8000-%012d", i+1), QuestionID: id,
			SortOrder: (i + 1) * 10, IsRequired: i == 0,
			Data:             testQuestionData{"schema_version": json.RawMessage("1")},
			TestQuestionInfo: &TestQuestionInfo{QuestionRevision: 1, EffectivePoints: "42"},
		}
		if i == 0 {
			points := testNumber("99999999.9999")
			item.Points = &points
			item.Data["extra"] = json.RawMessage(snapshotExtra)
		}
		s := &in.Sections[i/3]
		s.Items = append(s.Items, item)
	}
	card := &testCard{ID: snapshotTestID, Revision: 9007199254740993, testInput: *in, UpdatedBy: ptr("редактор")}
	return card, questions
}

func buildTestSnapshot(card *testCard, questions map[string]snapshotQuestion) (json.RawMessage, error) {
	s, problem := assembleTestSnapshot(card, questions)
	if problem != nil {
		return nil, problem
	}
	return json.Marshal(s)
}

func snapshotJSON(t *testing.T) json.RawMessage {
	t.Helper()
	card, questions := snapshotFixture(t)
	raw, err := buildTestSnapshot(card, questions)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSnapshotRoundTrip(t *testing.T) {
	card, questions := snapshotFixture(t)
	before := builderJSON(t, card)
	raw, err := buildTestSnapshot(card, questions)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, builderJSON(t, card)) {
		t.Fatal("сборка снимка изменила карточку конструктора")
	}
	s, problem := parseTestSnapshot(raw)
	if problem != nil {
		t.Fatal(problem)
	}
	checkBuilderJSON(t, s, string(raw))
	if s.SchemaVersion != 1 || s.GradingEngineVersion != 1 || s.Test.ID != card.ID ||
		s.Test.Revision != card.Revision || s.Test.Status != "draft" || s.Test.AccessMode != "open" ||
		*s.Test.PassingPercent != "0" || *s.Test.TimeLimitSeconds != 90 || *s.Test.ResultValidityDays != 365 ||
		*s.Test.CompletionPeriodDays != 7 || !reflect.DeepEqual(s.Test.Data.testData, card.Data) {
		t.Fatalf("изменились сведения о тесте: %+v", s.Test)
	}
	if len(s.Sections) != 2 || s.Sections[0].SelectionMode != "random" || *s.Sections[0].SelectionCount != 2 ||
		s.Sections[0].OrderMode != "random" || *s.Sections[0].PassingPercent != "65.25" ||
		*s.Sections[0].TimeLimitSeconds != 30 || s.Sections[1].SelectionCount != nil ||
		s.Sections[1].PassingPercent != nil || *s.Sections[1].Code != "Р-2" {
		t.Fatalf("потеряны настройки разделов: %+v", s.Sections)
	}
	var types []questionType
	for i, section := range s.Sections {
		want := card.Sections[i]
		if section.ID != want.ID || section.SortOrder != want.SortOrder || section.Name != want.Name ||
			!reflect.DeepEqual(section.Data.testSectionData, want.Data) || len(section.Items) != 3 {
			t.Fatalf("раздел %d: %+v", i, section)
		}
		for j, item := range section.Items {
			w := want.Items[j]
			q := questions[w.QuestionID]
			types = append(types, item.Question.Type)
			if item.ID != w.ID || item.SortOrder != w.SortOrder || item.IsRequired != w.IsRequired ||
				item.QuestionID != q.ID || item.QuestionRevision != q.Revision ||
				!reflect.DeepEqual(item.Question, q) || !reflect.DeepEqual(item.Data, w.Data) ||
				!reflect.DeepEqual(item.Points, w.Points) {
				t.Fatalf("размещение %d.%d: %+v", i, j, item)
			}
			if w.Points == nil {
				if item.PointsSource != "question" || item.EffectivePoints != q.DefaultPoints {
					t.Fatalf("ошибка наследования: %+v", item)
				}
			} else if item.PointsSource != "test" || item.EffectivePoints != "99999999.9999" {
				t.Fatalf("ошибка переопределения: %+v", item)
			}
		}
	}
	if !slices.Equal(types, []questionType{questionMultipleChoice, questionMultipleResponse, questionGapFill,
		questionNumerical, questionMatchItem, questionOrder}) {
		t.Fatalf("состав или порядок вопросов изменился: %v", types)
	}
	// Снимок не зависит от дальнейших правок связанных объектов и исходного буфера.
	q := questions[s.Sections[0].Items[0].QuestionID]
	*q.Content = "Поздняя правка"
	q.Data.Answers[0].(*choiceAnswer).IsCorrect = false
	card.Data.GradingScale.Boundaries[0].Grade = "Поздняя правка"
	clear(card.Sections[0].Items[0].Data["extra"])
	clear(raw)
	if got := builderJSON(t, s); !bytes.Equal(got, snapshotJSON(t)) {
		t.Fatal("изменился документ публикации после правки исходных данных")
	}
}

func snapshotFixtureV2(t *testing.T, all bool) (*testCard, map[string]snapshotQuestion) {
	t.Helper()
	card, questions := snapshotFixture(t)
	for id, q := range questions {
		in := questionInput{questionFields: q.questionFields}
		switch q.Type {
		case questionGapFill:
			in.Data = json.RawMessage(gapDocumentV2)
		case questionNumerical:
			in.Data = json.RawMessage(numericDocumentV2)
		default:
			if !all {
				continue
			}
			// В банке у этих вопросов нет явно заданных новых настроек.
			q.Data.SchemaVersion = 2
			in.Data = builderJSON(t, q.Data)
		}
		q.Data = checkQuestionValidation(t, in, "", "")
		questions[id] = q
	}
	return card, questions
}

func snapshotJSONV2(t *testing.T, all bool) json.RawMessage {
	t.Helper()
	card, questions := snapshotFixtureV2(t, all)
	raw, err := buildTestSnapshot(card, questions)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSnapshotRoundTripV2(t *testing.T) {
	for _, all := range []bool{false, true} {
		raw := snapshotJSONV2(t, all)
		s, problem := parseTestSnapshot(raw)
		if problem != nil {
			t.Fatal(problem)
		}
		checkBuilderJSON(t, s, string(raw))
		if s.SchemaVersion != 2 || s.GradingEngineVersion != 2 || s.Test.Data.SchemaVersion != 1 {
			t.Fatal("неверная версия снимка, алгоритма или документа конструктора")
		}
		for _, section := range s.Sections {
			for _, item := range section.Items {
				if section.Data.SchemaVersion != 1 || string(item.Data["schema_version"]) != "1" {
					t.Fatal("изменилась версия документа раздела или размещения")
				}
				data := item.Question.Data
				switch {
				case item.Question.Type == questionGapFill:
					checkBuilderJSON(t, data, gapDocumentV2)
				case item.Question.Type == questionNumerical:
					checkBuilderJSON(t, data, numericDocumentV2)
				case all:
					if data.SchemaVersion != 2 || data.Settings.attemptSettings == nil || data.Settings.MaxAttempts != 1 ||
						data.Settings.TimeLimitSeconds != nil || data.Hint == nil || data.Feedback.Explanation == nil {
						t.Fatalf("потеряны начальные настройки %s", item.Question.Type)
					}
				default:
					if data.SchemaVersion != 1 || data.Settings.attemptSettings != nil || data.Hint != nil || data.Feedback.Explanation != nil {
						t.Fatalf("изменён формат вопроса версии 1 типа %s", item.Question.Type)
					}
				}
			}
		}
	}
}

func TestSnapshotRejectsInconsistentComposition(t *testing.T) {
	const v1 = `"schema_version":1,"grading_engine_version":1`
	const v2 = `"schema_version":2,"grading_engine_version":2`
	for _, raw := range [][]byte{
		bytes.Replace(snapshotJSON(t), []byte(v1), []byte(v2), 1),
		bytes.Replace(snapshotJSONV2(t, false), []byte(v2), []byte(v1), 1),
	} {
		s, problem := parseTestSnapshot(raw)
		checkTestProblem(t, problem, "test_validation_failed", "schema_version")
		if s != nil {
			t.Fatal("вместо отказа выполнена смена версии снимка")
		}
	}
}

func TestSnapshotRejectsDamagedConditions(t *testing.T) {
	const gap = "sections[0].items[2].question.data."
	const number = "sections[1].items[0].question.data."
	raw := snapshotJSONV2(t, false)
	for _, tc := range []struct{ from, to, field string }{
		{`"max_attempts":73,`, "", gap + "settings.max_attempts"},
		{`"max_attempts":73`, `"max_attempts":0`, gap + "settings.max_attempts"},
		{`,"time_limit_seconds":481`, "", gap + "settings.time_limit_seconds"},
		{`"max_attempts":3,"time_limit_seconds":null`, `"max_attempts":3`, number + "settings.time_limit_seconds"},
		{`"hint":"",`, "", number + "hint"},
		{`,"explanation":""`, "", number + "feedback.explanation"},
		{`,"operator":"contains"`, "", gap + "answers[0].operator"},
		{`"operator":"eq"`, `"operator":"gt"`, gap + "answers[1].operator"},
		{`"operator":"range",`, "", number + "answers[0].operator"},
		{`"upper_bound":999999999.999999`, `"upper_bound":-24.560002`, number + "answers[0].upper_bound"},
		{`"operator":"range"`, `"operator":"eq"`, number + "answers[0].upper_bound"},
		{`"tolerance":0.000007`, `"tolerance":null`, number + "answers[1].tolerance"},
	} {
		broken := bytes.Replace(raw, []byte(tc.from), []byte(tc.to), 1)
		s, problem := parseTestSnapshot(broken)
		checkTestProblem(t, problem, "test_validation_failed", tc.field)
		if s != nil {
			t.Fatalf("получен частичный снимок с ошибкой в %s", tc.field)
		}
	}
}

func TestSnapshotContract(t *testing.T) {
	raw := snapshotJSON(t)
	// Проверяем JSON-пути v_tests независимо от тегов внутренней модели Go.
	var stored struct {
		Test     struct{ Name string } `json:"test"`
		Sections []struct {
			ID    string `json:"id"`
			Items []struct {
				ID         string `json:"id"`
				QuestionID string `json:"question_id"`
				Revision   int64  `json:"question_revision"`
			} `json:"items"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Test.Name != " Основы " || len(stored.Sections) != 2 ||
		stored.Sections[0].ID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" || len(stored.Sections[0].Items) != 3 {
		t.Fatal("нарушены пути test.name, sections[].id или sections[].items")
	}
	item := stored.Sections[0].Items[0]
	if item.ID != "20000000-0000-4000-8000-000000000001" ||
		item.QuestionID != "30000000-0000-4000-8000-000000000001" || item.Revision != 11 {
		t.Fatal("изменились пути размещения для v_tests")
	}
	for _, key := range []string{"created_at", "updated_by", "published_version", "can_publish", "question_title", "tests_count"} {
		if bytes.Contains(raw, []byte(`"`+key+`":`)) {
			t.Errorf("лишнее поле карточки %s", key)
		}
	}
}

func TestSnapshotBuildRequiresQuestion(t *testing.T) {
	card, questions := snapshotFixture(t)
	id := card.Sections[0].Items[0].QuestionID
	questions[id].Data.SchemaVersion = 3
	s, problem := assembleTestSnapshot(card, questions)
	checkTestProblem(t, problem, "test_validation_failed", builderFirstItem+"question.data.schema_version")
	if s != nil || problem.QuestionID != id {
		t.Fatal("неверный результат сборки снимка с неизвестной версией вопроса")
	}
	delete(questions, id)
	if raw, err := buildTestSnapshot(card, questions); err == nil || raw != nil {
		t.Fatal("вопрос восстановлен из неполных сведений конструктора")
	}
}

func TestSnapshotNullableFieldsAndPointsSource(t *testing.T) {
	card, questions := snapshotFixture(t)
	card.Code, card.TimeLimitSeconds, card.CompletionPeriodDays, card.ResultValidityDays = nil, nil, nil, nil
	item := &card.Sections[0].Items[1]
	q := questions[item.QuestionID]
	q.Code, q.Data.Settings.MaxChoices = nil, nil
	questions[q.ID] = q
	// Равные баллы при явном переопределении по-прежнему принадлежат тесту.
	points := testNumber(q.DefaultPoints)
	item.Points = &points
	raw, err := buildTestSnapshot(card, questions)
	if err != nil {
		t.Fatal(err)
	}
	s, problem := parseTestSnapshot(raw)
	if problem != nil {
		t.Fatal(problem)
	}
	got := s.Sections[0].Items[1]
	if got.PointsSource != "test" || got.EffectivePoints != q.DefaultPoints || got.Points == nil ||
		got.Question.Code != nil || got.Question.Data.Settings.MaxChoices != nil ||
		s.Test.Code != nil || s.Test.TimeLimitSeconds != nil || s.Test.CompletionPeriodDays != nil || s.Test.ResultValidityDays != nil {
		t.Fatal("изменились пустые поля или источник баллов")
	}
}

func TestSnapshotErrorPaths(t *testing.T) {
	raw := snapshotJSON(t)
	for _, tc := range []struct{ from, to, path string }{
		{`"name":" Основы "`, `"name":" "`, "test.name"},
		{`"effective_points":99999999.9999`, `"effective_points":"1"`, builderFirstItem + "effective_points"},
		{`"default_points":9.8765`, `"default_points":true`, builderFirstItem + "question.default_points"},
		{`,"is_correct":false`, "", builderFirstItem + "question.data.answers[1].is_correct"},
	} {
		broken := bytes.Replace(raw, []byte(tc.from), []byte(tc.to), 1)
		_, problem := parseTestSnapshot(broken)
		checkTestProblem(t, problem, "test_validation_failed", tc.path)
	}
}

func TestSnapshotRejectsUnknownVersions(t *testing.T) {
	for _, tc := range []struct{ raw, code, field string }{
		{`{"schema_version":4,"grading_engine_version":1,"future":true}`, "test_unsupported_schema_version", "schema_version"},
		{`{"schema_version":3,"grading_engine_version":2}`, "test_unsupported_grading_engine_version", "grading_engine_version"},
		{`{"schema_version":3,"grading_engine_version":1}`, "test_unsupported_grading_engine_version", "grading_engine_version"},
		{`{"schema_version":2,"grading_engine_version":3}`, "test_unsupported_grading_engine_version", "grading_engine_version"},
		{`{"schema_version":2,"grading_engine_version":1}`, "test_unsupported_grading_engine_version", "grading_engine_version"},
		{`{"schema_version":1,"grading_engine_version":2}`, "test_unsupported_grading_engine_version", "grading_engine_version"},
		{`{"schema_version":1,"grading_engine_version":0}`, "test_unsupported_grading_engine_version", "grading_engine_version"},
		{`{"schema_version":1}`, "test_validation_failed", "grading_engine_version"},
		{`{"schema_version":1.0,"grading_engine_version":1}`, "test_validation_failed", "schema_version"},
		{`{"schema_version":1,"grading_engine_version":"1"}`, "test_validation_failed", "grading_engine_version"},
		{`{"schema_version":1,"schema_version":1}`, "test_validation_failed", "schema_version"},
	} {
		s, problem := parseTestSnapshot([]byte(tc.raw))
		checkTestProblem(t, problem, tc.code, tc.field)
		if s != nil {
			t.Fatal("возвращён частичный снимок")
		}
	}
}

func TestSnapshotRejectsDamagedDocuments(t *testing.T) {
	reject := func(t *testing.T, raw []byte) {
		t.Helper()
		s, problem := parseTestSnapshot(raw)
		if s != nil || problem == nil || problem.Code == "" || problem.Field == "" || problem.Message == "" {
			t.Fatalf("ожидалась контролируемая ошибка без снимка, получено %#v", problem)
		}
	}
	doc := snapshotJSON(t)
	for _, raw := range []string{"", "\xff", "null", "[]", "{}", "{", string(doc) + "{}", `{"schema_version":1,"grading_engine_version":1,"test":null,"sections":[]}`} {
		reject(t, []byte(raw))
	}

	for _, tc := range []struct{ name, from, to string }{
		{"extra field", `"test":`, `"extra":null,"test":`},
		{"wrong case", `"sections":`, `"Sections":`},
		{"test id", snapshotTestID, "bad"},
		{"revision", `"revision":9007199254740993`, `"revision":0`},
		{"missing nullable", `"result_validity_days":365,`, ""},
		{"percent", `"passing_percent":0`, `"passing_percent":null`},
		{"settings version", `"schema_version":1,"description"`, `"schema_version":9,"description"`},
		{"missing instructions", `"instructions":"Часть 1",`, ""},
		{"missing policy", `"deadline_policy":"soft",`, ""},
		{"missing timer", `,"show_timer":false`, ""},
		{"timer", `"show_timer":false`, `"show_timer":null`},
		{"result flag", `"show_result":true,`, ""},
		{"invalid scale", `"percent":74.99`, `"percent":74.999`},
		{"missing items", `"items":[`, `"ignored":[`},
		{"section order", `"sort_order":1,`, `"sort_order":21,`},
		{"selection", `"selection_count":2`, `"selection_count":4`},
		{"section settings", `"allow_back":false`, `"allow_back":42`},
		{"lost override", `"allow_back":false,`, ""},
		{"item order", `"sort_order":10`, `"sort_order":25`},
		{"item id", "20000000-0000-4000-8000-000000000001", "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"},
		{"item fields", `"is_required":false,`, ""},
		{"missing points", `"points":null,`, ""},
		{"item data", `"extra":` + snapshotExtra + `,"schema_version":1`, `"schema_version":2`},
		{"duplicate keys", `"points":null`, `"points":1,"points":null`},
		{"unknown key", `"question":{`, `"question":{"tests_count":1,`},
		{"id mismatch", `"question_id":"30000000`, `"question_id":"40000000`},
		{"revision mismatch", `"question_revision":11`, `"question_revision":12`},
		{"points source", `"points_source":"test"`, `"points_source":"question"`},
		{"inherited points", `"effective_points":9.8765`, `"effective_points":9.8764`},
		{"custom points", `"effective_points":99999999.9999`, `"effective_points":99999999.99991`},
		{"points type", `"effective_points":9.8765`, `"effective_points":"9.8765"`},
		{"question status", `"status":"active"`, `"status":"archive"`},
		{"question version", `"schema_version":1,"answers"`, `"schema_version":3,"answers"`},
		{"v2 question in v1 snapshot", `"schema_version":1,"answers"`, `"schema_version":2,"answers"`},
		{"missing feedback", `"feedback":{"correct":"","incorrect":""},`, ""},
		{"missing feedback text", `"correct":"",`, ""},
		{"missing shuffle", `"shuffle_answers":true`, ""},
		{"missing limit", `,"max_choices":2`, ""},
		{"answer", `"is_correct":true`, `"is_correct":false`},
		{"missing flag", `,"is_correct":false`, ""},
		{"tolerance", `,"tolerance":0.000001`, ""},
		{"duplicate answer id", answerID2, answerID1},
		{"choice limit", `"max_choices":2`, `"max_choices":1`},
		{"grading", `"case_sensitive":true,`, ""},
		{"ranking", `"correct_order":1`, `"correct_order":2`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			broken := bytes.Replace(doc, []byte(tc.from), []byte(tc.to), 1)
			if bytes.Equal(doc, broken) || !json.Valid(broken) {
				t.Fatal("не удалось подготовить документ для проверки")
			}
			reject(t, broken)
		})
	}
}

func extendSnapshotFixture(card *testCard) {
	total, part := testNumber("100000039.5059"), testNumber("100000009.8764")
	card.Data.SchemaVersion, card.Data.PassingMode = 2, "points"
	card.PassingPercent, card.PassingPoints = nil, &total
	card.Data.Attempts = &testAttempts{
		Limit: 4, AllowAfterPass: true, IntervalSeconds: 7200, ResultPolicy: "last", ReselectQuestions: false,
	}
	first := &card.Sections[0]
	first.Data.SchemaVersion, first.Data.PassingMode = 2, "points"
	first.PassingPercent, first.PassingPoints = nil, &part
	show, limit := false, 7
	first.Data.Navigation.ShowQuestionMap = &show
	first.Items[0].MaxAnswerAttempts = &limit
	// Второй раздел остаётся в версии 1. Лимит принадлежит размещению.
	one := 1
	card.Sections[1].Items[0].MaxAnswerAttempts = &one
}

func TestSnapshotRoundTripV3(t *testing.T) {
	for _, kind := range []string{"v1", "mixed", "v2"} {
		t.Run(kind, func(t *testing.T) {
			card, questions := snapshotFixture(t)
			if kind != "v1" {
				card, questions = snapshotFixtureV2(t, kind == "v2")
			}
			extendSnapshotFixture(card)
			stale := 42
			card.Sections[0].Items[2].DefaultMaxAnswerAttempts = &stale
			before := builderJSON(t, card)
			raw, err := buildTestSnapshot(card, questions)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, builderJSON(t, card)) {
				t.Fatal("сборка снимка изменила настройки конструктора")
			}
			s, problem := parseTestSnapshot(raw)
			if problem != nil {
				t.Fatal(problem)
			}
			checkBuilderJSON(t, s, string(raw))
			if s.SchemaVersion != 3 || s.GradingEngineVersion != 3 || !reflect.DeepEqual(s.Test.Data.testData, card.Data) ||
				len(s.Sections) != 2 || len(s.Sections[0].Items) != 3 || len(s.Sections[1].Items) != 3 {
				t.Fatal("ожидался снимок 3/3 со всеми настройками и вопросами до выборки")
			}
			var limits []int
			for i, section := range s.Sections {
				if !reflect.DeepEqual(section.Data.testSectionData, card.Sections[i].Data) {
					t.Fatalf("изменены настройки раздела %d", i)
				}
				for j, item := range section.Items {
					src := card.Sections[i].Items[j]
					if !reflect.DeepEqual(item.Question, questions[src.QuestionID]) || !reflect.DeepEqual(item.Data, src.Data) {
						t.Fatalf("изменён документ вопроса или размещения %d.%d", i, j)
					}
					if item.snapshotAnswerAttempts == nil || !reflect.DeepEqual(item.MaxAnswerAttempts, src.MaxAnswerAttempts) {
						t.Fatalf("изменено переопределение в размещении %d.%d", i, j)
					}
					limits = append(limits, item.EffectiveMaxAnswerAttempts)
				}
			}
			want := []int{7, 1, 73, 1, 1, 1}
			if kind == "v1" {
				want[2] = 1
			}
			if !slices.Equal(limits, want) || !reflect.DeepEqual(s.Test.PassingPoints, card.PassingPoints) ||
				!reflect.DeepEqual(s.Sections[0].PassingPoints, card.Sections[0].PassingPoints) {
				t.Fatalf("потеряны пороги или лимиты попыток %v", limits)
			}
		})
	}
}

func TestSnapshotV3NullableSettings(t *testing.T) {
	for _, mode := range []string{"none", "percent", "points"} {
		card, questions := snapshotFixture(t)
		card.Data.SchemaVersion, card.Data.PassingMode = 2, mode
		section := &card.Sections[0]
		section.Data.SchemaVersion, section.Data.PassingMode = 2, mode
		zero := testNumber("0")
		card.PassingPercent, section.PassingPercent = nil, nil
		switch mode {
		case "points":
			card.PassingPoints, section.PassingPoints = &zero, &zero
		case "percent":
			card.PassingPercent, section.PassingPercent = &zero, &zero
		}
		raw, err := buildTestSnapshot(card, questions)
		if err != nil {
			t.Fatal(err)
		}
		s, problem := parseTestSnapshot(raw)
		if problem != nil || s.SchemaVersion != 3 || s.Test.Data.Attempts == nil ||
			bytes.Count(raw, []byte(`"show_question_map":null`)) != 2 {
			t.Fatalf("потеряны начальные настройки или режим %s: %v", mode, problem)
		}
		checkBuilderJSON(t, s.Test.Data.Attempts, builderAttemptsJSON)
		checkBuilderJSON(t, s, string(raw))
	}
}

func TestSnapshotV3RejectsDamage(t *testing.T) {
	card, questions := snapshotFixtureV2(t, false)
	extendSnapshotFixture(card)
	raw, err := buildTestSnapshot(card, questions)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, to string }{
		{`"schema_version":3,"grading_engine_version":3`, `"schema_version":2,"grading_engine_version":2`},
		{`"passing_points":100000039.5059`, `"passing_points":100000039.5060`},
		{`"passing_points":100000009.8764`, `"passing_points":100000009.8765`},
		{`"passing_points":100000009.8764`, `"passing_points":null`},
		{`,"passing_points":null`, ""},
		{`"passing_percent":null`, `"passing_percent":0`},
		{`"passing_mode":"points"`, `"passing_mode":"none"`},
		{`"attempts":` + string(builderJSON(t, card.Data.Attempts)) + ",", ""},
		{`"limit":4,`, ""},
		{`"allow_after_pass":true,`, ""},
		{`"interval_seconds":7200,`, ""},
		{`"result_policy":"last",`, ""},
		{`,"reselect_questions":false`, ""},
		{`"limit":4`, `"limit":0`},
		{`"result_policy":"last"`, `"result_policy":"first"`},
		{`,"show_question_map":null`, ""},
		{`,"show_question_map":false`, ""},
		{`"max_answer_attempts":null,`, ""},
		{`,"effective_max_answer_attempts":7`, ""},
		{`"effective_max_answer_attempts":7`, `"effective_max_answer_attempts":null`},
		{`"max_answer_attempts":7`, `"max_answer_attempts":null`},
		{`"effective_max_answer_attempts":7`, `"effective_max_answer_attempts":1`},
		{`"effective_max_answer_attempts":73`, `"effective_max_answer_attempts":1`},
		{`"max_attempts":73`, `"max_attempts":74`},
		{`"max_answer_attempts":7,"effective_max_answer_attempts":7`, `"max_answer_attempts":0,"effective_max_answer_attempts":0`},
	} {
		broken := bytes.Replace(raw, []byte(tc.from), []byte(tc.to), 1)
		if bytes.Equal(raw, broken) || !json.Valid(broken) {
			t.Fatalf("не удалось подготовить проверку %s", tc.from)
		}
		if s, problem := parseTestSnapshot(broken); s != nil || problem == nil {
			t.Errorf("принят повреждённый документ после замены %s на %s", tc.from, tc.to)
		}
	}
}

func TestSnapshotV3SizeLimit(t *testing.T) {
	card, questions := snapshotFixture(t)
	extendSnapshotFixture(card)
	s, problem := assembleTestSnapshot(card, questions)
	if problem != nil {
		t.Fatal(problem)
	}
	s.Test.Data.Description = ""
	s.Test.Data.Description = strings.Repeat("x", maxSnapshotBytes-len(builderJSON(t, s)))
	raw, err := s.marshalWithLimit()
	if err != nil || len(raw) != maxSnapshotBytes {
		t.Fatalf("снимок ровно 8 МиБ не принят: %v", err)
	}
	// При чтении JSONB пробелы между ключами и значениями не входят в лимит.
	if _, problem := parseTestSnapshot(bytes.Replace(raw, []byte(":"), []byte(": "), 1)); problem != nil {
		t.Fatal(problem)
	}
	s.Test.Data.Description += "x"
	if _, err := s.marshalWithLimit(); err != errSnapshotSize {
		t.Fatalf("при выпуске не обнаружено превышение на один байт: %v", err)
	}
	if _, problem := parseTestSnapshot(bytes.Replace(raw, []byte("xxx"), []byte("xxxx"), 1)); problem != errSnapshotSize {
		t.Fatalf("при чтении не обнаружено превышение на один байт: %v", problem)
	}
}

func TestSnapshotV3RequiresExactSource(t *testing.T) {
	card, questions := snapshotFixture(t)
	extendSnapshotFixture(card)
	var source []snapshotSourceQuestion
	for _, section := range card.Sections {
		for _, item := range section.Items {
			q := questions[item.QuestionID]
			source = append(source, snapshotSourceQuestion{q.ID, q.Revision,
				questionInput{q.questionFields, builderJSON(t, q.Data)}})
		}
	}
	// В первом разделе выбираются два вопроса из трёх. Источник должен
	// содержать ровно все размещённые вопросы, каждый в одной редакции.
	extra := source[2]
	extra.ID = answerID1
	for name, rows := range map[string][]snapshotSourceQuestion{
		"missing":   slices.Delete(slices.Clone(source), 2, 3),
		"duplicate": append(slices.Clone(source), source[2]),
		"extra":     append(slices.Clone(source), extra),
	} {
		if s, problem := validateSnapshotSource(card, rows); s != nil || problem == nil {
			t.Errorf("принят неверный состав вопросов %s", name)
		}
	}
}
