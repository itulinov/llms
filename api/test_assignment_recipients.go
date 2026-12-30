package main

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Проверяем существование независимо от пригодности для выдачи. Например,
// вакансия — корректный критерий с пустой выборкой. Исключения не расширяют её.
const missingAssignmentCriterionSQL = `
	SELECT 'collaborator_ids' AS field, r.id::text FROM unnest($1::text[]::uuid[]) r(id)
		LEFT JOIN collaborators c USING (id) WHERE c.id IS NULL
	UNION ALL
	SELECT 'org_ids', r.id::text FROM unnest($2::text[]::uuid[]) r(id)
		LEFT JOIN orgs o USING (id) WHERE o.id IS NULL
	UNION ALL
	SELECT 'subdivision_ids', r.id::text FROM unnest($3::text[]::uuid[]) r(id)
		LEFT JOIN subdivisions s USING (id) WHERE s.id IS NULL
	UNION ALL
	SELECT 'position_ids', r.id::text FROM unnest($4::text[]::uuid[]) r(id)
		LEFT JOIN positions p USING (id) WHERE p.id IS NULL
	UNION ALL
	SELECT 'position_common_ids', r.id::text FROM unnest($5::text[]::uuid[]) r(id)
		LEFT JOIN position_commons pc USING (id) WHERE pc.id IS NULL
	UNION ALL
	SELECT 'excluded_collaborator_ids', r.id::text FROM unnest($6::text[]::uuid[]) r(id)
		LEFT JOIN collaborators c USING (id) WHERE c.id IS NULL
	LIMIT 1`

// UNION ограничивает обход каждой выбранной ветки даже при цикле. Одно
// основание — пара (группа, выбранный UUID), независимо от числа должностей.
// В строке показываем основную должность среди совпавших, иначе первую
// по UUID. При прямом выборе без кадровых совпадений берём основную.
const assignmentMatchesSQL = `WITH RECURSIVE branch(root_id, id) AS (
	SELECT id, id FROM unnest($3::text[]::uuid[]) r(id)
	UNION
	SELECT b.root_id, s.id FROM subdivisions s JOIN branch b ON b.id=s.parent_id WHERE $6
), jobs AS NOT MATERIALIZED (
	SELECT p.id, p.name, p.collaborator_id, p.position_common_id, p.subdivision_id,
		s.name AS subdivision_name, s.org_id,
		ROW(p.id, extract(epoch FROM p.updated_at), s.id, extract(epoch FROM s.updated_at), s.org_id)::text AS state
	FROM positions p JOIN subdivisions s ON s.id=p.subdivision_id
	WHERE p.collaborator_id IS NOT NULL AND p.status='active' AND s.status='active' AND NOT s.is_disbanded
), matches(collaborator_id, kind, selected_id, position_id, job_state) AS (
	SELECT id, 'collaborator', id, NULL::uuid, NULL::text FROM unnest($1::text[]::uuid[]) r(id)
	UNION ALL
	SELECT collaborator_id, 'org', org_id, id, state FROM jobs WHERE org_id IN (SELECT unnest($2::text[]::uuid[]))
	UNION ALL
	SELECT j.collaborator_id, 'subdivision', b.root_id, j.id, j.state FROM jobs j JOIN branch b ON b.id=j.subdivision_id
	UNION ALL
	SELECT collaborator_id, 'position', id, id, state FROM jobs WHERE id IN (SELECT unnest($4::text[]::uuid[]))
	UNION ALL
	SELECT collaborator_id, 'position_common', position_common_id, id, state FROM jobs
		WHERE position_common_id IN (SELECT unnest($5::text[]::uuid[]))
)`

// Для редакции сохраняем все совпавшие закрепления и всю историю пары.
// У двух одинаковых строк просмотра могут различаться основания выдачи.
const assignmentRecipientsSQL = assignmentMatchesSQL + `, selected AS (
	SELECT c.id AS collaborator_id, c.fullname, c.is_dismiss, nullif(btrim(c.login),'') IS NOT NULL AS has_login,
		array_agg(DISTINCT m.kind ORDER BY m.kind) AS matched_by,
		count(DISTINCT (m.kind, m.selected_id)) AS matches,
		extract(epoch FROM c.updated_at) AS employee_version,
		array_agg((m.kind,m.selected_id,m.job_state) ORDER BY m.kind,m.selected_id,m.position_id)::text AS grounds,
		coalesce((array_agg(m.position_id ORDER BY (m.position_id=c.main_position_id) DESC NULLS LAST,
			m.position_id))[1], c.main_position_id) AS position_id
	FROM matches m JOIN collaborators c ON c.id=m.collaborator_id
	GROUP BY c.id
), history AS (
	SELECT a.collaborator_id,
		array_agg((a.id,a.revision,a.status) ORDER BY a.assigned_at DESC, a.id DESC)::text AS versions,
		(array_agg(a.id ORDER BY a.assigned_at DESC, a.id DESC)
			FILTER (WHERE a.status IN ('assigned','in_progress')))[1] AS open_id,
		(array_agg(a.id ORDER BY a.assigned_at DESC, a.id DESC)
			FILTER (WHERE a.status IN ('completed','expired','cancelled')))[1] AS closed_id
	FROM test_assignments a JOIN selected s USING (collaborator_id)
	WHERE a.test_id=$8 GROUP BY a.collaborator_id
)
SELECT s.collaborator_id::text, s.fullname, j.name, j.subdivision_name, o.name, s.matched_by, s.matches,
	NOT s.is_dismiss AND s.has_login AND pc.is_active IS TRUE,
	s.is_dismiss, coalesce(h.open_id::text,''), coalesce(h.closed_id::text,''),
	s.collaborator_id IN (SELECT unnest($7::text[]::uuid[])),
	ROW(s.employee_version,s.grounds,j.state,h.versions)::text
FROM selected s
LEFT JOIN jobs j ON j.id=s.position_id
LEFT JOIN orgs o ON o.id=j.org_id
LEFT JOIN portal_credentials pc ON pc.collaborator_id=s.collaborator_id
LEFT JOIN history h ON h.collaborator_id=s.collaborator_id
ORDER BY s.collaborator_id`

type assignmentRecipient struct {
	assignmentCandidate
	eligibility assignmentEligibility
	matches     int
	state       string
}

func (r *assignmentRecipient) decide(includeReassignments, excluded bool) {
	reassign := includeReassignments && r.eligibility.closedID != ""
	if problem := r.eligibility.forAdmin(reassign); problem != nil {
		reason := problem.Code
		r.Decision, r.ExclusionReason = "excluded", &reason
	} else if excluded {
		reason := "excluded_by_admin"
		r.Decision, r.ExclusionReason = "excluded", &reason
	} else if reassign {
		r.Decision = "reassign"
	} else {
		r.Decision = "first"
	}
}

func (in assignmentCriteria) matchArgs() []any {
	return []any{in.CollaboratorIDs, in.OrgIDs, in.SubdivisionIDs, in.PositionIDs,
		in.PositionCommonIDs, in.IncludeDescendants}
}

// Читаем в одном снимке для просмотра или под кадровой блокировкой при
// записи. Передаём по одному кандидату в порядке UUID, включая исключённых.
func (in assignmentPreviewInput) eachRecipient(ctx context.Context, tx pgx.Tx, visit func(assignmentRecipient)) error {
	args := []any{in.CollaboratorIDs, in.OrgIDs, in.SubdivisionIDs, in.PositionIDs,
		in.PositionCommonIDs, in.ExcludedCollaboratorIDs}
	var field, id string
	err := tx.QueryRow(ctx, missingAssignmentCriterionSQL, args...).Scan(&field, &id)
	if err == nil {
		return &assignmentError{Code: "test_assignment_not_found", Field: field, ID: id,
			Message: "Выбранная запись кадрового справочника не найдена"}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	rows, err := tx.Query(ctx, assignmentRecipientsSQL, append(in.matchArgs(), in.ExcludedCollaboratorIDs, in.TestID)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r assignmentRecipient
		var excluded bool
		if err := rows.Scan(&r.CollaboratorID, &r.CollaboratorFullname, &r.PositionName, &r.SubdivisionName,
			&r.OrgName, &r.MatchedBy, &r.matches, &r.CanLogin, &r.eligibility.dismissed,
			&r.eligibility.openID, &r.eligibility.closedID, &excluded, &r.state); err != nil {
			return err
		}
		r.decide(in.IncludeReassignments, excluded)
		visit(r)
	}
	return rows.Err()
}
