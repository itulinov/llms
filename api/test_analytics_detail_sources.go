package main

import (
	"slices"
	"strconv"
	"strings"
)

// У доли без явного переключения показываем наблюдения знаменателя.
// Знаменатели распределений охватывают весь отчёт, включая значения за
// пределами заданных границ. Остальные доли считаются внутри группы.
func (q *analyticsDetailQuery) records(in analyticsRequest) detailRows {
	id := in.Metric
	den := in.DetailPart != "numerator"
	if den && slices.Contains([]analyticsMetricID{"grade_rate", "percent_rate", "duration_rate", "finish_reason_rate"}, id) {
		in.Selection = nil
	}
	switch in.Report {
	case analyticsDistribution:
		return detailRows{from: "answers", answer: "answer_id", value: "observation"}
	case analyticsSummary, analyticsDynamics:
		return q.periodRecords(in)
	}
	if in.Report == analyticsAssignments || in.grouped() && (slices.Contains(assignmentMetrics, id) ||
		id == "completed_recipients" || id == "open_recipients" || id == "overdue_recipients" || id == "participant_rate" && den) {
		return q.assignmentRecords(in)
	}
	if in.Report == analyticsQuestions || in.Report == analyticsEvents {
		return q.issueRecords(in)
	}
	condition := in.selectionSQL(q.args)
	if in.Report == analyticsAttempts || in.grouped() && slices.Contains(attemptMetrics, id) {
		return q.attemptRecords(in, condition)
	}
	var r detailRows
	if in.Report == analyticsSections {
		r = detailRows{from: "observations c JOIN test_assignment_attempts run ON run.id=c.id",
			assignment: "run.assignment_id", attempt: "c.id", section: "c.key[2]", where: condition,
			score: "c.score", percent: "c.score_percent", duration: "c.duration_seconds"}
		if id == "issued" || id == "answered" || id == "answered_rate" {
			r.from += " JOIN test_assignment_answers b ON b.attempt_id=run.id AND b.assignment_id=run.assignment_id AND b.section_id=c.key[2]"
			r.answer = "b.id"
			if id == "answered" || id == "answered_rate" && !den {
				r.where += " AND b.answer IS NOT NULL"
			}
			return r
		}
	} else {
		r = detailRows{from: "cohort c JOIN test_assignments a ON a.id=c.id LEFT JOIN retries t ON t.assignment_id=c.id",
			assignment: "c.id", attempt: "a.credited_attempt_id", where: condition}
		if id != "invalidated" && id != "invalidated_rate" {
			r.where += " AND c.included"
		}
	}
	if slices.Contains(publicationChanges, id) {
		id = analyticsMetricID(strings.TrimSuffix(string(id), "_change"))
	}
	switch id {
	case "participants", "passed_participants", "participant_rate", "results_per_participant":
		r.unique = "collaborator_id"
		if id == "passed_participants" {
			r.where += " AND c.is_passed"
		}
	case "attempts_duration":
		r.value = "CASE WHEN c.attempts_started=1 THEN c.duration_seconds ELSE t.seconds END"
	case "calendar_duration":
		r.value = "c.calendar_seconds"
	case "invalidated", "invalidated_rate":
		if id == "invalidated" || !den {
			r.where += " AND c.validity='invalidated'"
		}
	case "current":
		r.where += " AND c.validity='current'"
	case "expired_results":
		r.where += " AND c.validity='expired'"
	case "graded", "grade_rate":
		r.where += " AND c.grade IS NOT NULL"
	case "ungraded":
		r.where += " AND c.grade IS NULL"
	case "opened":
		r.where += " AND c.duration_seconds IS NOT NULL"
	case "not_opened":
		r.where += " AND c.duration_seconds IS NULL"
	default:
		r.scoreRecords(id, den)
	}
	return r
}

func (r *detailRows) scoreRecords(id analyticsMetricID, den bool) {
	switch id {
	case "passed_rate", "failed_rate":
		r.where += " AND c.is_passed IS NOT NULL"
		if !den {
			r.where += " AND c.is_passed=" + strconv.FormatBool(id == "passed_rate")
		}
	case "passed":
		r.where += " AND c.is_passed"
	case "failed":
		r.where += " AND NOT c.is_passed"
	case "diagnostic", "diagnostic_rate":
		if id == "diagnostic" || !den {
			r.where += " AND c.is_passed IS NULL"
		}
	case "weighted_percent":
		r.value = "c.score"
		if den {
			r.value = "c.max_score"
		}
	case "average_max_score":
		r.value = "c.max_score"
	case "average_score", "min_score", "max_score":
		r.value = "c.score"
	case "average_percent", "median_percent", "min_percent", "max_percent", "percent_count", "percent_rate":
		r.value = "c.score_percent"
	case "average_duration", "median_duration", "min_duration", "max_duration", "p90_duration", "total_duration", "duration_count", "duration_rate":
		r.value = "c.duration_seconds"
	}
	if r.value != "" {
		r.where += " AND " + r.value + " IS NOT NULL"
	}
}

func (q *analyticsDetailQuery) assignmentRecords(in analyticsRequest) detailRows {
	r := detailRows{from: "observed", assignment: "source_id", where: in.selectionSQL(q.args)}
	id := in.Metric
	if ratio, ok := assignmentRates[id]; ok {
		id = ratio.numerator
		if in.DetailPart != "numerator" {
			id = ratio.denominator
		}
	}
	if id == "recipients" || id == "participant_rate" || strings.HasSuffix(string(id), "_recipients") {
		r.unique = "collaborator_id"
	}
	if id == "bulk_operations" || id == "bulk_assigned" {
		r.operation = "bulk_id"
		if id == "bulk_operations" {
			r.unique = "operation"
		}
	}
	condition := assignmentConditions[id]
	switch id {
	case "assigned", "recipients":
		condition = "id IS NOT NULL"
	case "bulk_operations", "bulk_assigned":
		condition = "bulk_id IS NOT NULL"
	case "kept", "participant_rate":
		condition = "status<>'cancelled'"
	case "known":
		condition = "issuance<>'unknown'"
	case "completed_recipients":
		condition = "completion"
	case "open_recipients":
		condition = assignmentConditions["open"]
	case "overdue_recipients":
		condition = "overdue"
	}
	r.where += " AND (" + condition + ")"
	return r
}

func (q *analyticsDetailQuery) attemptRecords(in analyticsRequest, condition string) detailRows {
	id, den := in.Metric, in.DetailPart != "numerator"
	if in.grouped() {
		// Отбор запусков совпадает с groupAttemptsSQL.
		// Для итоговых показателей требуется подходящий зачёт назначения.
		q.prefix += `, candidates AS (
            SELECT p.*,f.key,f.attempts_started,p.id=f.credited_attempt_id AS is_credited,
                NOT @event OR p.started_at>=@period_from AND p.started_at<@period_to AS launched,
                p.status='completed' AND r.included AS included,r.is_passed AS final_pass
            FROM facts f JOIN test_assignment_attempts p ON p.assignment_id=f.id AND f.include_launches
            LEFT JOIN results r ON r.id=f.id
        )`
	}
	r := detailRows{from: "candidates c", assignment: "c.assignment_id", attempt: "c.id", where: condition}
	if term, ok := map[analyticsMetricID]string{"launches": "true", "active_attempts": "status='in_progress'",
		"completed_attempts": "status='completed'", "cancelled_attempts": "status='cancelled'",
		"retries": "attempt_number>1", "retried_assignments": "attempt_number>1"}[id]; ok {
		r.where += " AND launched AND " + term
		if id == "retried_assignments" {
			r.unique = "aid"
		}
		return r
	}
	r.where += " AND c.included"
	switch id {
	case "credited":
		r.where += " AND is_credited"
	case "uncredited":
		r.where += " AND NOT is_credited"
	case "submitted", "timeout", "deadline":
		q.args["reason"] = string(id)
		r.where += " AND finish_reason=@reason"
	case "attempt_count", "average_attempts", "retried_rate", "first_passed", "first_passed_rate", "retry_passed", "retry_passed_rate", "average_change", "improved", "worsened", "unchanged":
		r.from = `(SELECT DISTINCT assignment_id,attempts_started,final_pass FROM candidates c WHERE ` + r.where + `) m
            JOIN test_assignment_attempts first_run ON first_run.assignment_id=m.assignment_id AND first_run.attempt_number=1
            JOIN test_assignment_attempts last_run ON last_run.assignment_id=m.assignment_id AND last_run.attempt_number=m.attempts_started
            JOIN test_assignments a ON a.id=m.assignment_id`
		r.assignment, r.attempt, r.where = "m.assignment_id", "a.credited_attempt_id", "first_run.status='completed'"
		switch id {
		case "average_attempts":
			r.value = "m.attempts_started"
		case "retried_rate":
			if !den {
				r.where += " AND m.attempts_started>1"
			}
		case "first_passed", "first_passed_rate":
			r.attempt = "first_run.id"
			r.where += " AND first_run.is_passed IS NOT NULL"
			if !den || id == "first_passed" {
				r.where += " AND first_run.is_passed"
			}
		case "retry_passed", "retry_passed_rate":
			r.where += " AND NOT first_run.is_passed AND m.attempts_started>1 AND m.final_pass IS NOT NULL"
			if !den || id == "retry_passed" {
				r.where += " AND m.final_pass"
			}
		case "average_change", "improved", "worsened", "unchanged":
			r.attempt = "last_run.id"
			if in.ComparisonSide == "previous" {
				r.attempt = "first_run.id"
			}
			r.value = "last_run.score_percent-first_run.score_percent"
			r.where += " AND m.attempts_started>1 AND last_run.status='completed'"
			if op := map[analyticsMetricID]string{"improved": ">", "worsened": "<", "unchanged": "="}[id]; op != "" {
				r.where += " AND " + r.value + op + "0"
			}
		}
	default:
		r.scoreRecords(id, den)
	}
	return r
}

func (q *analyticsDetailQuery) issueRecords(in analyticsRequest) detailRows {
	r := detailRows{from: "observations o", answer: "o.answer_id", where: in.selectionSQL(q.args)}
	id := in.Metric
	if in.Report == analyticsQuestions {
		if ratio, ok := questionRatios[id]; ok {
			id = ratio.numerator
			if in.DetailPart != "numerator" {
				id = ratio.denominator
			}
		}
		term := map[analyticsMetricID]string{
			"opened": "opened", "answered": "answered", "skipped": "NOT answered", "opened_skipped": "opened AND NOT answered",
			"not_opened": "NOT opened", "correct": "is_correct", "incorrect": "NOT is_correct", "ungraded": "answered AND is_correct IS NULL",
			"sample_size": "is_correct IS NOT NULL", "time_expired": "time_expired", "cleared": "cleared",
			"average_score": "score IS NOT NULL", "average_answer_duration": "duration IS NOT NULL", "sum_score": "score IS NOT NULL", "sum_max_score": "score IS NOT NULL",
		}[id]
		r.value = map[analyticsMetricID]string{"average_score": "score", "average_answer_duration": "duration", "sum_score": "score", "sum_max_score": "max_score"}[id]
		if term != "" {
			r.where += " AND " + term
		}
		r.score, r.percent, r.duration = "score", "100.0*score/nullif(max_score,0)", "duration"
		return r
	}
	if in.GroupBy == "event_type" && in.Selection != nil {
		r.from = "event_rows o"
		q.prefix += eventRowsSQL
	}
	if ratio, ok := eventRatios[id]; ok {
		id = ratio.denominator
		if in.DetailPart == "numerator" {
			id = ratio.numerator
		}
	}
	if id == "submitted" || id == "cleared" || id == "legacy" {
		q.args["kind"] = string(id)
		r.from += " JOIN test_answer_attempts e ON e.assignment_answer_id=o.answer_id AND e.event_type=@kind"
		r.sequence = "e.sequence_number"
		r.score, r.percent = "e.score", "100.0*e.score/nullif(o.issued_max,0)"
		r.where += " AND o." + string(id) + ">0"
	} else {
		term := map[analyticsMetricID]string{
			"with_submissions": "submitted>0", "with_repeats": "submitted>1", "complete": "NOT incomplete",
			"first_correct": "NOT incomplete AND first_correct", "first_graded": "NOT incomplete AND first_correct IS NOT NULL",
			"retried_wrong": "NOT incomplete AND NOT first_correct AND submitted>1",
			"corrected":     "NOT incomplete AND NOT first_correct AND submitted>1 AND is_correct",
		}[id]
		r.where += " AND " + term
		if in.Metric == "average_submissions" || in.Metric == "submissions_per_issue" {
			r.value = "submitted"
		}
	}
	return r
}

func (q *analyticsDetailQuery) periodRecords(in analyticsRequest) detailRows {
	id, den := in.Metric, in.DetailPart != "numerator"
	r := detailRows{from: "samples", assignment: "aid", attempt: "pid", where: "key=@bucket"}
	q.args["bucket"] = q.periodKey
	if in.GroupBy != "" && in.GroupBy != "interval" {
		q.args["dimension"] = in.GroupBy
		r = detailRows{from: "members", assignment: "id", attempt: "pid", where: "dim=@dimension AND id IS NOT NULL"}
		if s := in.Selection; s != nil {
			key := s.Value
			switch {
			case s.Other:
				key = "other"
			case s.ID != "":
				key = s.ID
			case s.Number > 0:
				key = strconv.Itoa(s.Number)
			case s.Bin != nil:
				key = strconv.Itoa(*s.Bin)
			}
			q.args["point_key"] = key
			r.where += " AND key=@point_key"
		}
		switch id {
		case "percent_count", "percent_rate", "duration_count", "duration_rate":
			r.from += " JOIN scores c USING(id)"
			r.scoreRecords(id, den)
		case "passed_rate", "passed":
			r.where += " AND is_passed IS NOT NULL"
			if id == "passed" || !den {
				r.where += " AND is_passed"
			}
		case "participants":
			r.unique = "collaborator_id"
		}
		return r
	}
	switch id {
	case "assigned", "completed", "expired", "invalidated":
		q.args["kind"] = string(id)
		r.where += " AND kind=@kind"
	case "unfinished":
		r.where += " AND kind='assigned' AND status IN ('assigned','in_progress','expired')"
	case "overdue_unstarted":
		r.where += " AND kind='assigned' AND overdue"
	case "completed_rate":
		if den {
			r.where += " AND kind='assigned' AND status<>'cancelled'"
		} else {
			r.where += " AND kind='completed'"
		}
	case "launches":
		r.where += " AND kind IN ('launch','retry')"
	case "retries":
		r.where += " AND kind='retry'"
	default:
		r.where += " AND scored"
		switch id {
		case "participants":
			r.unique = "collaborator_id"
		case "passed_rate":
			r.where += " AND is_passed IS NOT NULL"
			if !den {
				r.where += " AND is_passed"
			}
		case "average_percent":
			r.where += " AND score_percent IS NOT NULL"
			r.value = "score_percent"
		case "average_duration":
			r.where += " AND duration_seconds IS NOT NULL"
			r.value = "duration_seconds"
		}
	}
	return r
}
