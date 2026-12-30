package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

type snapshotRevisions struct {
	Revision          int64                  `json:"revision"`
	QuestionRevisions []testQuestionRevision `json:"question_revisions"`
}

type testQuestionRevision struct {
	QuestionID string `json:"question_id"`
	Revision   int64  `json:"revision"`
}

// Специфичные для операции поля вызывающий код читает из root первым.
func readSnapshotRevisions(root *questionObject) (snapshotRevisions, *testError) {
	var expected snapshotRevisions
	var entries []json.RawMessage
	root.readRequired("revision", &expected.Revision)
	root.readRequired("question_revisions", &entries)
	if problem := finishTestObject(root); problem != nil {
		return snapshotRevisions{}, problem
	}
	if expected.Revision <= 0 {
		return snapshotRevisions{}, invalidTestField("revision", "Укажите положительный целый номер редакции теста")
	}
	expected.QuestionRevisions = make([]testQuestionRevision, len(entries))
	for i, entry := range entries {
		o := readQuestionObject(entry, fmt.Sprintf("question_revisions[%d]", i))
		q := &expected.QuestionRevisions[i]
		o.readRequired("question_id", &q.QuestionID)
		o.readRequired("revision", &q.Revision)
		if problem := finishTestObject(o); problem != nil {
			return snapshotRevisions{}, problem.forQuestion(q.QuestionID)
		}
		if !questionUUID.MatchString(q.QuestionID) {
			return snapshotRevisions{}, invalidTestField(o.field("question_id"), "Укажите полный UUID вопроса")
		}
		q.QuestionID = strings.ToLower(q.QuestionID)
		if q.Revision <= 0 {
			problem := invalidTestField(o.field("revision"), "Укажите положительный целый номер редакции вопроса")
			return snapshotRevisions{}, problem.forQuestion(q.QuestionID)
		}
	}
	return expected, nil
}

// Для лишнего UUID из запроса нет связанного вопроса. В этом случае
// сообщаем только его UUID, не запрашивая сведения из банка.
type changedTestQuestion struct {
	QuestionID string `json:"question_id"`
	Title      string `json:"title,omitempty"`
	Revision   int64  `json:"revision,omitempty"`
}

func checkSnapshotRevisions(expected []testQuestionRevision, current []snapshotSourceQuestion) *testConflict {
	revisions := make(map[string]int64, len(expected))
	for _, q := range expected {
		if _, duplicate := revisions[q.QuestionID]; duplicate {
			// Ноль не может совпасть ни с одной сохранённой редакцией.
			revisions[q.QuestionID] = 0
		} else {
			revisions[q.QuestionID] = q.Revision
		}
	}
	var changed []changedTestQuestion
	for _, q := range current {
		if revisions[q.ID] != q.Revision {
			changed = append(changed, changedTestQuestion{QuestionID: q.ID, Title: q.Title, Revision: q.Revision})
		}
		delete(revisions, q.ID)
	}
	for _, q := range expected {
		if _, extra := revisions[q.QuestionID]; extra {
			changed = append(changed, changedTestQuestion{QuestionID: q.QuestionID})
			delete(revisions, q.QuestionID)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	return &testConflict{
		testError: testError{Code: "test_question_revision_conflict", Field: "question_revisions",
			QuestionID: changed[0].QuestionID, Message: "Состав или редакции вопросов не совпадают. Обновите сведения о вопросах"},
		ChangedQuestions: changed,
	}
}

func validateSnapshotSource(card *testCard, source []snapshotSourceQuestion) (*testSnapshot, *testError) {
	if _, problem := validateParsedTestInput(&card.testInput, false); problem != nil {
		return nil, problem
	}
	byID := make(map[string]*snapshotSourceQuestion, len(source))
	for i := range source {
		byID[source[i].ID] = &source[i]
	}
	questions := make(map[string]snapshotQuestion, len(source))
	for i, section := range card.Sections {
		for j, item := range section.Items {
			q := byID[item.QuestionID]
			if q == nil {
				problem := invalidTestField(fmt.Sprintf("sections[%d].items[%d].question_id", i, j), "Вопрос не найден")
				return nil, problem.forQuestion(item.QuestionID)
			}
			// Проверяем операнды условий в исходном JSONB до выборки вопросов.
			// Баллы размещения уже проверены в validateParsedTestInput,
			// наследуемые баллы проверяет validateActiveQuestion.
			data, invalid := validateActiveQuestion(q.questionInput)
			if invalid != nil {
				field := fmt.Sprintf("sections[%d].items[%d].question.%s", i, j, invalid.Field)
				return nil, invalidTestField(field, invalid.Message).forQuestion(q.ID)
			}
			questions[q.ID] = snapshotQuestion{ID: q.ID, Revision: q.Revision, questionFields: q.questionFields, Data: data}
		}
	}
	if problem := card.validateSnapshotReadiness(questions); problem != nil {
		return nil, problem
	}
	// Для каждого уникального размещённого вопроса уже найдена редакция.
	// Остальные строки источника означают повтор или посторонний вопрос.
	if len(questions) != len(source) {
		return nil, invalidTestField("sections", "Состав вопросов не соответствует размещениям теста")
	}
	return assembleTestSnapshot(card, questions)
}

// Для выпуска и предпросмотра это заблокированные редакции, при чтении
// публикации — проверенные документы из самой версии. Карточка может устареть.
func (in *testInput) validateSnapshotReadiness(questions map[string]snapshotQuestion) *testError {
	warnings := in.readinessWarnings(func(item *testItem) (questionPoints, bool) {
		q := questions[item.QuestionID]
		return q.DefaultPoints, q.Status == questionActive
	})
	if len(warnings) > 0 {
		return invalidTestField(warnings[0].Field, warnings[0].Message)
	}
	return nil
}
