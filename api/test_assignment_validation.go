package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

type assignmentInput interface {
	readFields(*assignmentFields)
}

// Пока не проверен журнал повторов, проверяем только сам запрос. Доступность,
// редакцию и окно запуска сверяем с состоянием БД уже после поиска операции.
func readAssignmentRequest(r *http.Request, in assignmentInput) (string, *assignmentError) {
	var key string
	if _, preview := in.(*assignmentPreviewInput); !preview {
		var ok bool
		key, ok = creationKey(r)
		if !ok || key == "" {
			return "", invalidAssignmentField("Idempotency-Key", "Укажите один UUID операции")
		}
	}
	var raw json.RawMessage
	if decode(r, &raw) != nil {
		return "", invalidAssignmentField("body", "Ожидается один объект JSON")
	}
	o := assignmentFields{questionObject: readTestRoot(raw)}
	in.readFields(&o)
	if o.invalid != nil {
		return "", o.invalid
	}
	if p := o.problem; p != nil {
		return "", invalidAssignmentField(p.Field, p.Message)
	}
	for field := range o.fields {
		return "", invalidAssignmentField(field, "Неизвестное поле назначения")
	}
	return key, nil
}

type assignmentFields struct {
	*questionObject
	invalid *assignmentError
}

func (o *assignmentFields) reject(p *assignmentError) {
	if p != nil && o.problem == nil && o.invalid == nil {
		o.invalid = p
	}
}

func assignmentUUID(field, value string) (string, *assignmentError) {
	if !questionUUID.MatchString(value) {
		return "", invalidAssignmentField(field, "Укажите полный UUID")
	}
	return strings.ToLower(value), nil
}

func (o *assignmentFields) uuid(field string) string {
	var value string
	o.readRequired(field, &value)
	id, problem := assignmentUUID(field, value)
	o.reject(problem)
	return id
}

func (o *assignmentFields) ids(field string) []string {
	var values []string
	o.read(field, &values)
	for i, value := range values {
		id, problem := assignmentUUID(field, value)
		if problem != nil {
			problem.Field = fmt.Sprintf("%s[%d]", field, i)
			o.reject(problem)
			break
		}
		values[i] = id
	}
	// Внутри одного критерия порядок и повторы UUID не меняют ни
	// предварительный расчёт, ни отпечаток подтверждённой операции.
	slices.Sort(values)
	return slices.Compact(values)
}

func (o *assignmentFields) revision() int64 {
	var n int64
	o.readRequired("revision", &n)
	if n <= 0 {
		o.reject(invalidAssignmentField("revision", "Укажите положительный целый номер редакции"))
	}
	return n
}

func (o *assignmentFields) positiveInt(field string) int {
	var n int
	o.readRequired(field, &n)
	if !validTestInteger(n) {
		o.reject(invalidAssignmentField(field, "Укажите целое число от 1 до 2147483647"))
	}
	return n
}

func (o *assignmentFields) version() assignmentVersion {
	return assignmentVersion{
		TestVersionID:            o.uuid("test_version_id"),
		ExpectedPublishedVersion: o.positiveInt("expected_published_version"),
	}
}

// time.Parse допускает однозначный час, запятую и смещение +24:00.
// Проверяем форму RFC 3339 до разбора календарной даты и перехода в UTC.
var assignmentTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)

func (o *assignmentFields) date(field string, required bool) *time.Time {
	var value *string
	if required {
		o.readRequired(field, &value)
	} else {
		o.read(field, &value)
	}
	if value == nil {
		return nil
	}
	at, problem := parseAssignmentDate(field, *value)
	o.reject(problem)
	return at
}

func parseAssignmentDate(field, value string) (*time.Time, *assignmentError) {
	date, err := time.Parse(time.RFC3339, value)
	at := attemptInstant(date)
	if err != nil || !assignmentTimestamp.MatchString(value) || date.Year() < 1 ||
		at.IsZero() || at.Year() < 1 || at.Year() > 9999 {
		return nil, invalidAssignmentPeriod(field, "Укажите дату и время в формате RFC 3339 с часовым поясом")
	}
	return &at, nil
}

// При создании пропущенные ограничения наследуются. PUT передаёт все
// три поля явно, в том числе null для снятия прежнего ограничения.
func (o *assignmentFields) period(required bool) assignmentPeriod {
	p := assignmentPeriod{AvailableFrom: o.date("available_from", required), DueAt: o.date("due_at", required)}
	if required {
		o.readRequired("time_limit_seconds", &p.TimeLimitSeconds)
	} else {
		o.read("time_limit_seconds", &p.TimeLimitSeconds)
	}
	if p.TimeLimitSeconds != nil && !validTestInteger(*p.TimeLimitSeconds) {
		o.reject(invalidAssignmentPeriod("time_limit_seconds", "Укажите длительность от 1 до 2147483647 целых секунд"))
	}
	if p.AvailableFrom != nil && p.DueAt != nil && !p.AvailableFrom.Before(*p.DueAt) {
		o.reject(invalidAssignmentPeriod("due_at", "Окончание должно быть позже начала доступности"))
	}
	return p
}

func (in *assignmentCreateInput) readFields(o *assignmentFields) {
	in.CollaboratorID = o.uuid("collaborator_id")
	in.TestID = o.uuid("test_id")
	in.assignmentVersion = o.version()
	in.assignmentPeriod = o.period(false)
}

func (in *assignmentReassignInput) readFields(o *assignmentFields) {
	in.Revision = o.revision()
	in.assignmentVersion = o.version()
	in.assignmentPeriod = o.period(false)
}

func (in *assignmentSelfInput) readFields(o *assignmentFields) {
	in.ExpectedPublishedVersion = o.positiveInt("expected_published_version")
}

func (in *assignmentPreviewInput) readFields(o *assignmentFields) {
	in.TestID = o.uuid("test_id")
	in.assignmentVersion = o.version()
	in.assignmentPeriod = o.period(false)
	in.assignmentCriteria = assignmentCriteria{
		CollaboratorIDs:         o.ids("collaborator_ids"),
		OrgIDs:                  o.ids("org_ids"),
		SubdivisionIDs:          o.ids("subdivision_ids"),
		PositionIDs:             o.ids("position_ids"),
		PositionCommonIDs:       o.ids("position_common_ids"),
		ExcludedCollaboratorIDs: o.ids("excluded_collaborator_ids"),
		IncludeDescendants:      true,
	}
	o.read("include_descendants", &in.IncludeDescendants)
	o.read("include_reassignments", &in.IncludeReassignments)
	if len(in.CollaboratorIDs)+len(in.OrgIDs)+len(in.SubdivisionIDs)+len(in.PositionIDs)+len(in.PositionCommonIDs) == 0 {
		o.reject(errAssignmentEmptySelection)
	}
}

// Как и для расчёта переноса подразделения, редакция — SHA-256 в hex.
var assignmentPreviewDigest = regexp.MustCompile(`(?i)^[0-9a-f]{64}$`)

func (in *assignmentBulkInput) readFields(o *assignmentFields) {
	in.assignmentPreviewInput.readFields(o)
	o.readRequired("preview_revision", &in.PreviewRevision)
	if !assignmentPreviewDigest.MatchString(in.PreviewRevision) {
		o.reject(invalidAssignmentField("preview_revision", "Укажите редакцию предварительного расчёта"))
	}
	in.PreviewRevision = strings.ToLower(in.PreviewRevision)
	in.ExpectedCount = o.positiveInt("expected_count")
}

func (in *assignmentUpdateInput) readFields(o *assignmentFields) {
	in.Revision = o.revision()
	in.assignmentPeriod = o.period(true)
}

func (in *assignmentExtendInput) readFields(o *assignmentFields) {
	in.Revision = o.revision()
	if due := o.date("due_at", true); due != nil {
		in.DueAt = *due
	} else {
		o.reject(invalidAssignmentPeriod("due_at", "Укажите новый срок окончания"))
	}
}

func (in *assignmentCancelInput) readFields(o *assignmentFields) {
	in.Revision = o.revision()
	o.readRequired("reason", &in.Reason)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		o.reject(invalidAssignmentField("reason", "Укажите причину отмены"))
	}
}

// Текущий статус и режим доступа берём из tests. Состав и настройки
// прохождения определяет только выбранная строка test_versions.
type assignmentPublication struct {
	status, accessMode string
	latest             int
	publication        testPublication
	data               json.RawMessage
}

func (p assignmentPublication) forAdmin(testID string, selected assignmentVersion) (*testSnapshot, *assignmentError) {
	if p.status != "active" || p.latest <= 0 {
		return nil, errAssignmentUnavailable
	}
	if p.latest != selected.ExpectedPublishedVersion {
		return nil, errAssignmentVersion
	}
	v := p.publication
	if v.TestID != testID || v.ID != selected.TestVersionID || v.Version < 1 || v.Version > p.latest {
		return nil, errAssignmentUnavailable
	}
	snapshot, problem := v.readSnapshot(p.data)
	if problem != nil || !supportedAttemptSnapshot(snapshot) {
		return nil, errAssignmentUnavailable
	}
	return snapshot, nil
}

func (p assignmentPublication) forSelf(testID string, in assignmentSelfInput) (*testSnapshot, *assignmentError) {
	if p.accessMode != "open" || p.publication.Version != p.latest {
		return nil, errAssignmentSelf
	}
	snapshot, problem := p.forAdmin(testID, assignmentVersion{
		TestVersionID: p.publication.ID, ExpectedPublishedVersion: in.ExpectedPublishedVersion,
	})
	if problem == errAssignmentVersion {
		return nil, problem
	}
	if problem != nil || snapshot.Test.AccessMode != "open" {
		return nil, errAssignmentSelf
	}
	return snapshot, nil
}

// Учитываем и назначения без creation_operation_id. В портал не выдаём
// идентификаторы и причины отказа, относящиеся к другим назначениям.
type assignmentEligibility struct {
	dismissed        bool
	openID, closedID string
	versionAssigned  bool
}

func (e assignmentEligibility) forAdmin(reassign bool) *assignmentError {
	switch {
	case e.dismissed:
		return errAssignmentDismissed
	case e.openID != "":
		return &assignmentError{Code: "test_assignment_already_exists", ID: e.openID,
			Field: "collaborator_id", Message: "У сотрудника уже есть незавершённое назначение этого теста"}
	case reassign && e.closedID == "":
		return errAssignmentMissing
	case !reassign && e.closedID != "":
		return &assignmentError{Code: "test_assignment_reassignment_required", ID: e.closedID,
			Field: "collaborator_id", Message: "Откройте предыдущее назначение и выберите «Назначить повторно»"}
	}
	return nil
}

func (e assignmentEligibility) forSelf() *assignmentError {
	if e.dismissed || e.openID != "" || e.versionAssigned {
		return errAssignmentSelf
	}
	return nil
}

// Самый ранний возможный запуск учитывает и будущую дату, и время
// сервера после блокировок. Выдача вопросов и выборка варианта не нужны.
func (p assignmentPeriod) validate(snapshot *testSnapshot, now time.Time) *assignmentError {
	if !supportedAttemptSnapshot(snapshot) {
		return errAssignmentUnavailable
	}
	start := attemptInstant(now)
	if p.AvailableFrom != nil && p.AvailableFrom.After(start) {
		start = *p.AvailableFrom
	}
	a := lockedAssignment{snapshot: snapshot, now: start, dueAt: p.DueAt, timeLimitSeconds: p.TimeLimitSeconds}
	due, err := a.firstDueAt()
	if err != nil {
		if problem, ok := err.(*testError); ok && problem.Field == "time_limit_seconds" {
			return invalidAssignmentPeriod(problem.Field, problem.Message)
		}
		return invalidAssignmentPeriod("due_at", "С выбранными сроками и лимитом времени невозможно запустить попытку")
	}
	// Для верхней границы действия результата достаточно таймеров разделов.
	v := testVariant{variantSelection: variantSelection{snapshot: snapshot}, sections: make([]variantSection, len(snapshot.Sections))}
	for i := range v.sections {
		v.sections[i].source = &snapshot.Sections[i]
	}
	v.sortSections()
	attempt := newTestAttempt(&v, start, a.attemptLimit(), due)
	if _, err := attempt.nextTimeout(); err != nil {
		return invalidAssignmentPeriod("available_from", "Окончание попытки выходит за допустимый диапазон дат")
	}
	if _, err := a.resultValidUntil(attempt.latestFinish(start)); err != nil {
		return invalidAssignmentPeriod("available_from", "Срок действия результата выходит за допустимый диапазон дат")
	}
	return nil
}

// После запуска продление должно увеличить именно фактический срок.
// Период публикации по-прежнему отсчитывается от первого запуска.
func (in assignmentExtendInput) effectiveDeadline(a *lockedAssignment) (*time.Time, *assignmentError) {
	if a.status != "in_progress" || a.startedAt == nil || a.startedAt.IsZero() || a.dueAt == nil || !in.DueAt.After(*a.dueAt) ||
		a.effectiveDueAt == nil || !a.now.Before(*a.effectiveDueAt) {
		return nil, errAssignmentExtension
	}
	due, problem := a.snapshot.Test.assignmentDueAt(*a.startedAt, &in.DueAt)
	if problem != nil || !due.After(*a.effectiveDueAt) {
		return nil, errAssignmentExtension
	}
	return due, nil
}
