package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type assignmentPreviewQuery struct {
	limit, offset      int
	decision, revision string
}

// Счётчики относятся ко всей выборке. Наличие закрытых назначений
// учитываем и у тех, кому сейчас нельзя выдать тест повторно.
func (p *assignmentPreview) add(r assignmentRecipient, q assignmentPreviewQuery) {
	c := &p.Counts
	c.Matches += r.matches
	c.Unique++
	c.Duplicates += r.matches - 1
	if r.eligibility.dismissed {
		c.Dismissed++
	}
	if r.eligibility.openID != "" {
		c.Unfinished++
	}
	if r.eligibility.closedID != "" {
		c.Previous++
	}
	switch r.Decision {
	case "first":
		c.First++
	case "reassign":
		c.Reassignments++
	}
	c.Recipients = c.First + c.Reassignments

	excluded := r.Decision == "excluded"
	if q.decision == "recipients" && excluded || q.decision == "excluded" && !excluded {
		return
	}
	p.Total++
	if p.Total > int64(q.offset) && len(p.Items) < q.limit {
		p.Items = append(p.Items, r.assignmentCandidate)
	}
}

// Кадровая выборка стабильна под разделяемой adminLock. Блокируем всех
// кандидатов, включая исключённых. Историю читаем отдельной командой,
// чтобы видеть выдачи, завершившиеся во время ожидания сотрудника.
func (in assignmentPreviewInput) lockRecipients(ctx context.Context, tx pgx.Tx) error {
	args := in.matchArgs()
	_, err := tx.Exec(ctx, assignmentMatchesSQL+`
		SELECT 1 FROM collaborators WHERE id IN (SELECT collaborator_id FROM matches)
		ORDER BY id FOR NO KEY UPDATE`, args...)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, assignmentMatchesSQL+`
		SELECT 1 FROM test_assignments WHERE test_id=$7 AND collaborator_id IN (SELECT collaborator_id FROM matches)
		ORDER BY collaborator_id, assigned_at DESC, id DESC FOR SHARE`, append(args, in.TestID)...)
	return err
}

type assignmentBatch struct {
	ids, previous []string
	at            time.Time
}

// При просмотре храним только запрошенную страницу. При подтверждении
// собираем только UUID для INSERT. Редакция в обоих случаях охватывает
// нормализованный запрос с UUID неизменяемой публикации и всех кандидатов.
func (in assignmentPreviewInput) calculate(ctx context.Context, tx pgx.Tx, q assignmentPreviewQuery, batch *assignmentBatch) (assignmentPreview, error) {
	var page assignmentPreview
	var p assignmentPublication
	if err := p.readTest(ctx, tx, in.TestID, batch != nil); err != nil {
		return page, err
	}
	if batch != nil {
		if err := in.lockRecipients(ctx, tx); err != nil {
			return page, err
		}
	}
	snapshot, err := p.readVersion(ctx, tx, in.TestID, in.assignmentVersion, batch != nil)
	if err != nil {
		return page, err
	}

	page.Items = make([]assignmentCandidate, 0, q.limit)
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	if err := enc.Encode(in); err != nil {
		return page, err
	}
	var encodeErr error
	err = in.eachRecipient(ctx, tx, func(r assignmentRecipient) {
		if encodeErr != nil {
			return
		}
		encodeErr = enc.Encode(struct {
			assignmentCandidate
			State string
		}{r.assignmentCandidate, r.state})
		page.add(r, q)
		if batch != nil && r.Decision != "excluded" {
			batch.ids = append(batch.ids, r.CollaboratorID)
			batch.previous = append(batch.previous, r.eligibility.closedID)
		}
	})
	if err != nil {
		return page, err
	}
	if encodeErr != nil {
		return page, encodeErr
	}
	page.PreviewRevision = hex.EncodeToString(hash.Sum(nil))
	now, err := in.assignmentTime(ctx, tx, snapshot)
	if err != nil {
		return page, err
	}
	if batch != nil {
		batch.at = now
	}
	return page, nil
}

// На первой странице объясняем причину отказа. Если состав уже
// показывали, исчезновение объекта или утрата доступности требуют
// нового расчёта, как и изменение самой выборки.
func (p assignmentPreview) verify(revision string, err error) error {
	var problem *assignmentError
	if revision != "" && (errors.As(err, &problem) || err == nil && revision != p.PreviewRevision) {
		return errAssignmentPreviewChanged
	}
	return err
}

func (s pgAssignmentStore) bulkPreview(ctx context.Context, in assignmentPreviewInput, q assignmentPreviewQuery) (assignmentPreview, error) {
	var page assignmentPreview
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, opts, func(tx pgx.Tx) error {
		var err error
		page, err = in.calculate(ctx, tx, q, nil)
		return page.verify(q.revision, err)
	})
	return page, err
}

func (s pgAssignmentStore) createBulk(ctx context.Context, key string, in assignmentBulkInput) (*assignmentBulkResult, error) {
	result, err := s.transact(ctx, key, "", &in, func(tx pgx.Tx, op assignmentOperation) (assignmentChange, error) {
		var batch assignmentBatch
		page, err := in.calculate(ctx, tx, assignmentPreviewQuery{}, &batch)
		if err := page.verify(in.PreviewRevision, err); err != nil {
			return assignmentChange{}, err
		}
		if page.Counts.Recipients != in.ExpectedCount {
			return assignmentChange{}, errAssignmentPreviewChanged
		}
		keys := make([]string, len(batch.ids))
		for i, id := range batch.ids {
			keys[i] = op.assignmentKey(id)
		}
		change := assignmentChange{after: &in.assignmentPeriod, excludedCount: page.Counts.Unique - page.Counts.Recipients}
		// Считаем фактически возвращённые UUID. До регистрации операции
		// op.record сверит их количество с подтверждённым.
		err = tx.QueryRow(ctx, `WITH created AS (
			INSERT INTO test_assignments
				(test_id, test_version_id, collaborator_id, source_type, creation_method, assigned_by,
				 creation_operation_id, assignment_key, previous_assignment_id, available_from, due_at,
				 time_limit_seconds, assigned_at, created_at, updated_at)
			SELECT $1,$2,r.person::uuid,'manual','manual',$3,$4,r.key,nullif(r.previous,'')::uuid,
				$5,$6,$7,$8,$8,$8
			FROM unnest($9::text[], $10::text[], $11::text[]) AS r(person,key,previous)
			RETURNING id
		) SELECT count(id) FROM created`,
			in.TestID, in.TestVersionID, op.accountID, op.id, in.AvailableFrom, in.DueAt,
			in.TimeLimitSeconds, batch.at, batch.ids, keys, batch.previous).Scan(&change.createdCount)
		return change, err
	})
	if err != nil {
		return nil, err
	}
	return result.bulk, nil
}
