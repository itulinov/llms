package main

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Проверяем только вход операции. Состояние назначения и совпадение
// редакции проверяются после поиска подтверждения в журнале.
func (in *resultInvalidateInput) readFields(o *assignmentFields) {
	in.Revision = o.revision()
	o.readRequired("reason", &in.Reason)
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		o.reject(invalidAssignmentField("reason", "Укажите причину аннулирования"))
	}
}

// Идентификаторы попытки и вопроса задаются только сегментами пути Admin.
// Для Portal путь указывает лишь на назначение.
type resultPath struct {
	id, attemptID, itemID string
}

func resultPathParams(r *http.Request) (resultPath, *assignmentError) {
	var path resultPath
	var problem *assignmentError
	path.id, problem = assignmentUUID("id", r.PathValue("id"))
	if problem == nil && (r.PathValue("attempt_id") != "" || r.PathValue("item_id") != "") {
		path.attemptID, problem = assignmentUUID("attempt_id", r.PathValue("attempt_id"))
	}
	if problem == nil && r.PathValue("item_id") != "" {
		path.itemID, problem = assignmentUUID("item_id", r.PathValue("item_id"))
	}
	return path, problem
}

// URL.Query молча отбрасывает ошибки декодирования. Повреждённый или
// неоднозначный фильтр не должен расширять выборку до всех результатов.
func resultQueryParams(r *http.Request, allowed ...string) (url.Values, *assignmentError) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, invalidAssignmentField("query", "Некорректная строка запроса")
	}
	for name, values := range params {
		if !slices.Contains(allowed, name) {
			return nil, invalidAssignmentField(name, "Неизвестный параметр запроса")
		}
		if len(values) != 1 {
			return nil, invalidAssignmentField(name, "Параметр указан несколько раз")
		}
	}
	return params, nil
}

type resultListQuery struct {
	search, outcome, validity         string
	collaboratorID, testID, versionID string
	orgID, subdivisionID              string
	finishedFrom, finishedTo          *time.Time
	limit, offset                     int
}

func resultListParams(r *http.Request) (resultListQuery, *assignmentError) {
	var q resultListQuery
	params, problem := resultQueryParams(r, "q", "limit", "offset", "collaborator_id", "test_id",
		"test_version_id", "org_id", "subdivision_id", "outcome", "validity", "finished_from", "finished_to")
	if problem != nil {
		return q, problem
	}
	search, limit, offset, invalid := questionListParams(r)
	if invalid != nil {
		return q, invalidAssignmentField(invalid.Field, invalid.Message)
	}
	q.search, q.limit, q.offset = questionSearchPattern(search), limit, offset
	q.outcome, q.validity = params.Get("outcome"), params.Get("validity")
	switch q.outcome {
	case "", "passed", "failed", "diagnostic":
	default:
		return q, invalidAssignmentField("outcome", "Неизвестный результат прохождения")
	}
	switch q.validity {
	case "", "current", "expired", "invalidated":
	default:
		return q, invalidAssignmentField("validity", "Неизвестное состояние результата")
	}
	for _, field := range []struct {
		name string
		id   *string
	}{
		{"collaborator_id", &q.collaboratorID}, {"test_id", &q.testID}, {"test_version_id", &q.versionID},
		{"org_id", &q.orgID}, {"subdivision_id", &q.subdivisionID},
	} {
		if value := params.Get(field.name); value != "" {
			*field.id, problem = assignmentUUID(field.name, value)
			if problem != nil {
				return q, problem
			}
		}
	}
	if value := params.Get("finished_from"); value != "" {
		q.finishedFrom, problem = parseAssignmentDate("finished_from", value)
		if problem != nil {
			return q, problem
		}
	}
	if value := params.Get("finished_to"); value != "" {
		q.finishedTo, problem = parseAssignmentDate("finished_to", value)
		if problem != nil {
			return q, problem
		}
	}
	if q.finishedFrom != nil && q.finishedTo != nil && q.finishedFrom.After(*q.finishedTo) {
		return q, invalidAssignmentPeriod("finished_to", "Конец периода раньше начала")
	}
	return q, nil
}

type resultPageQuery struct {
	limit, offset int
	sectionID     string
}

// Фильтр раздела доступен в протоколе Admin и разборе Portal.
// История попыток и события вопроса принимают только параметры страницы.
func resultPageParams(r *http.Request, allowSection bool) (resultPageQuery, *assignmentError) {
	var q resultPageQuery
	fields := []string{"limit", "offset"}
	if allowSection {
		fields = append(fields, "section_id")
	}
	params, problem := resultQueryParams(r, fields...)
	if problem != nil {
		return q, problem
	}
	limit, offset, err := pagination(r)
	if err != nil {
		return q, invalidAssignmentField("pagination", "Укажите limit от 1 до 100 и неотрицательный offset")
	}
	q.limit, q.offset = limit, offset
	if id := params.Get("section_id"); id != "" {
		q.sectionID, problem = assignmentUUID("section_id", id)
	}
	return q, problem
}
