package main

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Ошибки чтения не должны раскрывать документ вопроса, эталоны или ответ.
var errAttemptData = &testError{Code: "test_attempt_invalid_data", Field: "attempt",
	Message: "Не удалось восстановить сохранённое прохождение теста"}

// В sections храним закрытые разделы по порядку прохождения. Текущий
// раздел задают колонки попытки. Итоги включают даже не открытые из-за
// общего тайм-аута разделы и появляются только при завершении попытки.
type attemptData struct {
	SchemaVersion int                    `json:"schema_version"`
	Legacy        bool                   `json:"legacy,omitempty"`
	Sections      []attemptSectionData   `json:"sections"`
	Results       []attemptSectionResult `json:"results,omitempty"`
}

type attemptSectionData struct {
	SectionID    string              `json:"section_id"`
	StartedAt    time.Time           `json:"started_at"`
	FinishedAt   time.Time           `json:"finished_at"`
	FinishReason attemptFinishReason `json:"finish_reason"`
}

type attemptSectionResult struct {
	SectionID    string     `json:"section_id"`
	Score        testNumber `json:"score"`
	MaxScore     testNumber `json:"max_score"`
	ScorePercent testNumber `json:"score_percent"`
	IsPassed     *bool      `json:"is_passed"`
}

// Тот же документ используется для текущего ответа и события истории.
type attemptAnswerData struct {
	SchemaVersion int `json:"schema_version"`
	testAnswer
}

func (d *attemptData) UnmarshalJSON(raw []byte) error {
	o, version, problem := readTestDocument(raw, "data", 1)
	if problem != nil {
		return errAttemptData
	}
	data := attemptData{SchemaVersion: version}
	var sections, results []json.RawMessage
	if _, migrated := o.fields["legacy"]; migrated {
		// Триггер 013 различает отсутствие ключа и неизменяемую метку true.
		o.read("legacy", &data.Legacy)
		if !data.Legacy {
			return errAttemptData
		}
		// У перенесённой попытки в первом разделе массива может ещё не быть.
		o.read("sections", &sections)
	} else {
		o.readRequired("sections", &sections)
	}
	o.read("results", &results)
	if o.finish() != nil || results != nil && len(results) == 0 {
		return errAttemptData
	}
	data.Sections = make([]attemptSectionData, len(sections))
	for i, section := range sections {
		part := &data.Sections[i]
		obj := readQuestionObject(section, "sections")
		obj.readRequired("section_id", &part.SectionID)
		obj.readRequired("started_at", &part.StartedAt)
		obj.readRequired("finished_at", &part.FinishedAt)
		obj.readRequired("finish_reason", &part.FinishReason)
		if obj.finish() != nil || !questionUUID.MatchString(part.SectionID) {
			return errAttemptData
		}
	}
	for _, result := range results {
		var score attemptSectionResult
		obj := readQuestionObject(result, "results")
		obj.readRequired("section_id", &score.SectionID)
		obj.readRequired("score", &score.Score)
		obj.readRequired("max_score", &score.MaxScore)
		obj.readRequired("score_percent", &score.ScorePercent)
		if string(obj.fields["is_passed"]) == "null" {
			delete(obj.fields, "is_passed")
		} else {
			obj.readRequired("is_passed", &score.IsPassed)
		}
		if obj.finish() != nil || !questionUUID.MatchString(score.SectionID) {
			return errAttemptData
		}
		data.Results = append(data.Results, score)
	}
	*d = data
	return nil
}

// Колонки прохождения, необходимые для восстановления движка. Идентификаторы,
// редакции строк и номер запуска относятся к транзакции хранилища.
type attemptRecord struct {
	status                       string
	startedAt, lastActivityAt    time.Time
	effectiveDueAt               *time.Time
	expiresAt, finishedAt        *time.Time
	finishReason                 attemptFinishReason
	currentSectionID             string
	currentPosition, issuedCount int
	sectionStartedAt             time.Time
	sectionDeadline              *time.Time
	data                         attemptData
	questions                    []attemptQuestionRecord
}

func attemptInstant(t time.Time) time.Time {
	return t.UTC().Truncate(time.Microsecond)
}

func attemptTimestamp(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	utc := attemptInstant(t)
	return &utc
}

func attemptDeadlineTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	return attemptTimestamp(*t)
}

func sameAttemptTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func (a *testAttempt) record(lastActivity time.Time, legacy bool) (*attemptRecord, error) {
	rows, err := a.variant.questionRecords()
	if err != nil {
		return nil, err
	}
	current := a.currentSection()
	r := &attemptRecord{
		status: "in_progress", startedAt: attemptInstant(a.sections[0].startedAt), lastActivityAt: attemptInstant(lastActivity),
		effectiveDueAt: attemptDeadlineTime(a.effectiveDueAt), expiresAt: attemptDeadlineTime(a.testDeadline),
		currentSectionID: a.variant.sections[a.section].source.ID,
		sectionStartedAt: attemptInstant(current.startedAt), sectionDeadline: attemptDeadlineTime(current.deadline),
		data:      attemptData{SchemaVersion: 1, Legacy: legacy, Sections: []attemptSectionData{}},
		questions: rows, issuedCount: len(rows),
	}
	if a.result != nil {
		r.status, r.finishedAt, r.finishReason = "completed", attemptTimestamp(current.finishedAt), current.reason
	}
	n := 0
	for i, part := range a.sections {
		section := &a.variant.sections[i]
		if i == a.section {
			r.currentPosition = n + a.position + 1
		}
		if !part.finishedAt.IsZero() {
			r.data.Sections = append(r.data.Sections, attemptSectionData{
				SectionID: section.source.ID, StartedAt: attemptInstant(part.startedAt),
				FinishedAt: attemptInstant(part.finishedAt), FinishReason: part.reason,
			})
		}
		if a.result != nil {
			score := a.result.sections[i]
			r.data.Results = append(r.data.Results, attemptSectionResult{
				SectionID: section.source.ID, Score: pointsForPlayer(score.score), MaxScore: pointsForPlayer(score.maxScore),
				ScorePercent: scorePercentNumber(score.percent), IsPassed: score.passed,
			})
		}
		for j := range section.items {
			row := &rows[n]
			n++
			q, opened := part.questions[j]
			grade, evaluated := a.answers[row.itemID]
			row.startedAt, row.answeredAt = attemptTimestamp(q.startedAt), attemptTimestamp(q.answeredAt)
			row.deadline, row.expired = attemptDeadlineTime(q.deadline), q.expired
			row.attemptsUsed, row.locked = grade.attemptsUsed, grade.answerLocked
			// У пропущенного вопроса ноль баллов, но нет ответа и правильности.
			// При первом открытии до отправки или перехода оценки ещё нет.
			if evaluated || opened && row.position != r.currentPosition || a.result != nil {
				row.score, row.correct = &grade.score, grade.correct
			}
			if grade.answer != nil {
				row.answer, err = json.Marshal(attemptAnswerData{SchemaVersion: 1, testAnswer: *grade.answer})
				if err != nil {
					return nil, errAttemptData
				}
			}
		}
	}
	return r, nil
}

// Индивидуальный лимит неизменяем. Срок берём из самой попытки, даже
// если после её завершения назначение продлевали для следующих запусков.
// Сроки, наступившие после записи, вызывающий код обрабатывает через advance.
func (r *attemptRecord) restore(s *testSnapshot, limit *int) (*testAttempt, error) {
	completed := r.status == "completed"
	if r.data.SchemaVersion != 1 || r.issuedCount != len(r.questions) || r.currentPosition < 1 ||
		r.currentPosition > r.issuedCount || r.startedAt.IsZero() || r.lastActivityAt.Before(r.startedAt) ||
		(!completed && r.status != "in_progress") || completed != (r.finishedAt != nil) {
		return nil, errAttemptData
	}
	v, err := restoreAttemptVariant(s, r.questions, r.data.Legacy)
	if err != nil {
		return nil, err
	}
	if limit == nil {
		limit = s.Test.TimeLimitSeconds
	}
	if limit != nil && !validTestInteger(*limit) || r.effectiveDueAt != nil && r.effectiveDueAt.IsZero() {
		return nil, errAttemptData
	}
	dueAt := attemptDeadlineTime(r.effectiveDueAt)
	before, problem := storedAttemptStartBefore(dueAt, s.Test.Data.DeadlinePolicy, limit)
	if problem != nil || dueAt != nil && !r.startedAt.Before(before) {
		return nil, errAttemptData
	}
	a := newTestAttempt(v, r.startedAt.UTC(), limit, dueAt)
	if !sameAttemptTime(a.testDeadline, r.expiresAt) {
		return nil, errAttemptData
	}
	n := 0
	for i, part := range v.sections {
		count := len(part.items)
		rows := r.questions[n : n+count]
		n += count
		current := strings.EqualFold(part.source.ID, r.currentSectionID)
		if i > a.section {
			// Разделы после текущего не открывались, в том числе при общем тайм-ауте.
			for _, row := range rows {
				if !row.unopened() || completed && row.score == nil {
					return nil, errAttemptData
				}
			}
			continue
		}
		if !r.restoreSection(a, rows, current, completed) {
			return nil, errAttemptData
		}
	}
	if !strings.EqualFold(v.sections[a.section].source.ID, r.currentSectionID) {
		return nil, errAttemptData
	}
	if completed {
		result := calculateTestResult(v, a.answers)
		if !r.data.matchesResults(v, result) {
			return nil, errAttemptData
		}
		a.result = &result
	} else if len(r.data.Results) != 0 {
		return nil, errAttemptData
	}
	return a, nil
}

func (r *attemptRecord) restoreSection(a *testAttempt, rows []attemptQuestionRecord, current, completed bool) bool {
	i, part := a.section, a.currentSection()
	end, reason, endTest := a.sectionBoundary()
	if current {
		a.position = r.currentPosition - rows[0].position
		if a.position < 0 || a.position >= len(rows) || !r.sectionStartedAt.Equal(part.startedAt) ||
			!sameAttemptTime(r.sectionDeadline, part.deadline) {
			return false
		}
	}
	active := current && !completed
	if active {
		if len(r.data.Sections) != i || r.finishReason != "" || end != nil && !r.lastActivityAt.Before(*end) {
			return false
		}
	} else {
		if i >= len(r.data.Sections) {
			return false
		}
		saved := r.data.Sections[i]
		if !strings.EqualFold(saved.SectionID, rows[0].sectionID) || !saved.StartedAt.Equal(part.startedAt) ||
			saved.FinishedAt.Before(saved.StartedAt) {
			return false
		}
		if saved.FinishReason == attemptSubmitted {
			if end != nil && !saved.FinishedAt.Before(*end) || saved.FinishedAt.After(r.lastActivityAt) {
				return false
			}
		} else if end == nil || !saved.FinishedAt.Equal(*end) || saved.FinishReason != reason {
			return false
		}
		final := i+1 == len(a.sections) || endTest && saved.FinishReason != attemptSubmitted
		if final != current || current && (len(r.data.Sections) != i+1 ||
			r.finishReason != saved.FinishReason || !r.finishedAt.Equal(saved.FinishedAt)) {
			return false
		}
		part.finishedAt, part.reason = saved.FinishedAt.UTC(), saved.FinishReason
	}
	nav := a.variant.sections[i].navigation
	for j := range rows {
		row := &rows[j]
		if !row.restoreQuestion(a, j, end, r.lastActivityAt, completed) {
			return false
		}
		if active && row.startedAt != nil {
			// При лимите 1 ответ сохраняется только при уходе с вопроса.
			// Увидеть такой ответ на текущей позиции можно лишь после возврата.
			if !nav.AllowBack && (j > a.position || j == a.position && row.maxAttempts == 1 && row.answer != nil) {
				return false
			}
			// Запрет пропуска действует и при движении назад. Фоновое
			// истечение таймера после последнего действия не разрешает этот переход.
			if !nav.AllowSkip && j != a.position && !row.canLeaveWithoutSkip(r.lastActivityAt) {
				return false
			}
		}
		// При сдаче без пропусков правило действует на весь раздел, в том
		// числе на последний вопрос. Тайм-аут не требует сдачи раздела.
		if !nav.AllowSkip && part.reason == attemptSubmitted && !row.canLeaveWithoutSkip(part.finishedAt) {
			return false
		}
	}
	if !validQuestionOpenings(rows, nav) {
		return false
	}
	// Только фоновая смена раздела допускает позицию до первой выдачи.
	if current && rows[a.position].startedAt == nil &&
		(i == 0 || a.position != 0 || len(part.questions) != 0 || a.sections[i-1].reason != attemptTimeout) {
		return false
	}
	if !current {
		a.beginSection(i+1, part.finishedAt)
	}
	return true
}

// Вход в раздел всегда начинается с первого вопроса. В последовательном
// режиме и при запрете пропусков до каждой позиции нужно открыть соседнюю
// слева. В свободном режиме без возврата учитываем последнюю открытую
// позицию, даже если между ними остались невыданные вопросы.
func validQuestionOpenings(rows []attemptQuestionRecord, nav testNavigation) bool {
	last := 0
	for j := 1; j < len(rows); j++ {
		start := rows[j].startedAt
		if start == nil {
			continue
		}
		prev := &rows[0]
		switch {
		case nav.Mode == "sequential" || !nav.AllowSkip:
			prev = &rows[j-1]
		case !nav.AllowBack:
			prev = &rows[last]
		}
		if prev.startedAt == nil || start.Before(*prev.startedAt) {
			return false
		}
		if !nav.AllowBack && prev.answeredAt != nil && prev.answeredAt.After(*start) {
			return false
		}
		if !nav.AllowSkip && !prev.canLeaveWithoutSkip(*start) {
			return false
		}
		last = j
	}
	return true
}

// После restoreQuestion известны срок истёкшего вопроса и время принятого
// ответа. Только при одной расходуемой отправке answeredAt однозначно задаёт
// время первой отправки. При возврате более поздний ответ мог заменить первый.
func (r *attemptQuestionRecord) canLeaveWithoutSkip(at time.Time) bool {
	if r.answer == nil {
		return r.expired && !r.deadline.After(at)
	}
	return r.attemptsUsed != 1 || !r.answeredAt.After(at)
}

func (r *attemptQuestionRecord) unopened() bool {
	return r.startedAt == nil && r.answeredAt == nil && r.deadline == nil && !r.expired && !r.locked &&
		r.attemptsUsed == 0 && r.answer == nil && r.correct == nil && (r.score == nil || *r.score == 0)
}

func (r *attemptQuestionRecord) restoreQuestion(a *testAttempt, j int, end *time.Time, lastActivity time.Time, completed bool) bool {
	if completed && r.score == nil {
		return false
	}
	if r.startedAt == nil {
		return r.unopened()
	}
	part := a.currentSection()
	item := &a.variant.sections[a.section].items[j]
	q, ok := r.restoreQuestionTime(item, part, end, lastActivity)
	if !ok {
		return false
	}
	grade, ok := r.restoreAnswer(item)
	if !ok {
		return false
	}
	if r.score != nil || grade.answerLocked {
		a.answers[item.source.ID] = grade
		a.extraTextBytes += attemptExtraTextBytes(item, grade.answer)
		if a.extraTextBytes > maxAttemptExtraTextBytes {
			return false
		}
	}
	part.questions[j] = q
	return true
}

// Сверка времени открытого вопроса не запускает таймеры и не меняет попытку.
func (r *attemptQuestionRecord) restoreQuestionTime(item *variantItem, part *attemptSection, end *time.Time, lastActivity time.Time) (attemptQuestion, bool) {
	start := r.startedAt.UTC()
	if start.Before(part.startedAt) || start.After(lastActivity) || end != nil && !start.Before(*end) ||
		!part.finishedAt.IsZero() && start.After(part.finishedAt) {
		return attemptQuestion{}, false
	}
	q := attemptQuestion{startedAt: start, deadline: item.questionDeadline(start), expired: r.expired}
	if !sameAttemptTime(q.deadline, r.deadline) || r.expired && q.deadline == nil {
		return attemptQuestion{}, false
	}
	if q.deadline != nil {
		// При совпадении таймеров раздел или тест закрываются раньше вопроса.
		beforeEnd := q.expiresBefore(end)
		if !part.finishedAt.IsZero() {
			if r.expired != (beforeEnd && !q.deadline.After(part.finishedAt)) {
				return attemptQuestion{}, false
			}
		} else if r.expired && !beforeEnd || !r.expired && !q.deadline.After(lastActivity) {
			return attemptQuestion{}, false
		}
	}
	if r.answeredAt != nil {
		q.answeredAt = r.answeredAt.UTC()
		if q.answeredAt.Before(start) || q.answeredAt.After(lastActivity) ||
			q.deadline != nil && !q.answeredAt.Before(*q.deadline) || end != nil && !q.answeredAt.Before(*end) ||
			!part.finishedAt.IsZero() && q.answeredAt.After(part.finishedAt) {
			return attemptQuestion{}, false
		}
	}
	return q, true
}

func (r *attemptQuestionRecord) restoreAnswer(item *variantItem) (gradedAnswer, bool) {
	if r.answer == nil {
		return gradedAnswer{answerLocked: r.expired}, r.answeredAt == nil && r.correct == nil &&
			(r.score == nil || *r.score == 0) && r.attemptsUsed == 0 && r.locked == r.expired
	}
	if r.answeredAt == nil || r.correct == nil || r.score == nil {
		return gradedAnswer{}, false
	}
	grade, ok := readStoredAnswer(item, r.answer)
	if !ok || *grade.correct != *r.correct || grade.score != *r.score {
		return gradedAnswer{}, false
	}
	used, limit := r.attemptsUsed, item.maxAttempts()
	locked := r.expired || limit > 1 && (*grade.correct || used == limit)
	if locked != r.locked || limit == 1 && used != 0 || limit > 1 && (used < 1 || used > limit) {
		return gradedAnswer{}, false
	}
	grade.attemptsUsed, grade.answerLocked = used, locked
	return grade, true
}

// Проверяем формат и принадлежность ответа выданным вариантам. Расчёт
// нужен для сверки, а в протокол попадает только сохранённая оценка.
func readStoredAnswer(item *variantItem, raw json.RawMessage) (gradedAnswer, bool) {
	o, _, problem := readTestDocument(raw, "answer", 1)
	if problem != nil {
		return gradedAnswer{}, false
	}
	answer, problem := readTestAnswer(item.source.Question.Type, o)
	if problem != nil {
		return gradedAnswer{}, false
	}
	// Проверка приводит UUID к написанию в варианте. Восстанавливаем
	// исходный регистр и порядок из документа сотрудника без изменений.
	check := *answer
	check.OptionIDs = slices.Clone(answer.OptionIDs)
	check.OrderedIDs = slices.Clone(answer.OrderedIDs)
	check.Pairs = slices.Clone(answer.Pairs)
	grade, problem := item.gradeAnswer(&check)
	if problem != nil {
		return gradedAnswer{}, false
	}
	grade.answer = answer
	return *grade, true
}

func (d *attemptData) matchesResults(v *testVariant, result testResult) bool {
	if len(d.Results) != len(result.sections) {
		return false
	}
	for i, part := range result.sections {
		saved := d.Results[i]
		score, valid := testPassingPoints(saved.Score)
		maxScore, validMax := testPassingPoints(saved.MaxScore)
		percent, validPercent := testPercent(saved.ScorePercent)
		if !strings.EqualFold(saved.SectionID, v.sections[i].source.ID) || !valid || !validMax || !validPercent ||
			score != part.score || maxScore != part.maxScore || percent != part.percent ||
			(saved.IsPassed == nil) != (part.passed == nil) || part.passed != nil && *saved.IsPassed != *part.passed {
			return false
		}
	}
	return true
}
