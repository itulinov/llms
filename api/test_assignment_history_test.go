package main

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testPostgresAssignmentHistory(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, admin := versionAdmins(t, ctx, store)
	card, _ := singleSnapshotTest(t, ctx, store, author)
	card.Status = "active"
	saved := putBuilderCard(t, ctx, author, *card)
	v := publishForRestore(t, ctx, author, &saved, saved.ID)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	author.handler = admin.handler
	f := bulkFixture{recipientFixture{ctx, pool, v.TestID}, admin, assignmentPreviewInput{
		TestID: v.TestID, assignmentVersion: assignmentVersion{v.ID, v.Version},
	}}

	history := func(t *testing.T, id, query string, total int64, actions ...string) []assignmentHistoryItem {
		t.Helper()
		w := admin.request(ctx, "GET", testAssignmentsPath+"/"+id+"/history"+query, nil)
		page := questionResult[testPage[assignmentHistoryItem]](t, w, 200)
		// Повторное кодирование отбрасывает все неизвестные поля, включая
		// внутренние данные журнала и лишние ключи вложенных параметров.
		checkBuilderJSON(t, page, w.Body.String())
		if page.Items == nil || page.Total != total || len(page.Items) != len(actions) {
			t.Fatalf("неверная страница истории: %s", w.Body)
		}
		for i, item := range page.Items {
			if item.Action != actions[i] || item.CreatedAt.IsZero() || item.ActorLogin == "" ||
				!questionUUID.MatchString(item.OperationID) || (item.AcceptedRevision != nil) != (item.Action == "invalidate") ||
				(item.Reason != nil) != (item.Action == "cancel" || item.Action == "invalidate") {
				t.Fatalf("неверная операция: %s", w.Body)
			}
			if i > 0 && item.CreatedAt.After(page.Items[i-1].CreatedAt) {
				t.Fatal("история не упорядочена по убыванию времени")
			}
		}
		return page.Items
	}
	checkQuestionHTTPError(t, admin.request(ctx, "GET", testAssignmentsPath+"/"+answerID1+"/history", nil),
		404, "test_assignment_not_found", "id")

	t.Run("Operations", func(t *testing.T) {
		in := assignmentCreateInput{TestID: v.TestID, CollaboratorID: f.person(t), assignmentVersion: f.in.assignmentVersion}
		created := assignmentAccepted(t, assignmentPost(t, author, "", in.CollaboratorID, in)(ctx))
		id := created.AssignmentID
		client := scheduleClient{admin, ctx}
		due := time.Now().UTC().Truncate(time.Microsecond).Add(time.Hour)
		limit := 600
		update := &assignmentUpdateInput{created.Revision, assignmentPeriod{DueAt: &due, TimeLimitSeconds: &limit}}
		updated := checkAssignmentChange(t, client.send(t, id, "update", update), id, created.Revision+1)
		started, err := (pgAttemptStore{pool: pool}).start(ctx, in.CollaboratorID, id, answerID1, updated.Revision)
		if err != nil {
			t.Fatal(err)
		}
		extend := &assignmentExtendInput{started.revision, due.Add(time.Hour)}
		extended := checkAssignmentChange(t, client.send(t, id, "extend", extend), id, started.revision+1)
		reason := "Смена программы обучения"
		cancel := assignmentCancelInput{extended.Revision, reason}
		cancelled := checkAssignmentChange(t, assignmentPost(t, author, "/"+id+"/cancel", id, cancel)(ctx), id, extended.Revision+1)
		repeat := assignmentReassignInput{Revision: cancelled.Revision, assignmentVersion: in.assignmentVersion}
		next := assignmentAccepted(t, assignmentPost(t, admin, "/"+id+"/reassign", id, repeat)(ctx))

		items := history(t, id, "", 4, "cancel", "extend", "update", "create")
		for i, op := range []assignmentConfirmation{cancelled, extended, updated, created} {
			if items[i].OperationID != op.OperationID || items[i].PreviousAssignmentID != nil {
				t.Fatalf("операция не соответствует подтверждению: %+v", items[i])
			}
		}
		if items[0].ActorLogin != author.login || *items[0].Reason != reason || items[0].After != nil ||
			items[1].ActorLogin != admin.login || items[2].ActorLogin != admin.login ||
			items[3].ActorLogin != author.login || items[3].Before != nil {
			t.Fatalf("неверное авторство или причина: %s", builderJSON(t, items))
		}
		after := assignmentPeriod{DueAt: &extend.DueAt, TimeLimitSeconds: &limit}
		for i, period := range []assignmentPeriod{after, update.assignmentPeriod, in.assignmentPeriod} {
			for _, got := range []*assignmentPeriod{items[i].Before, items[i+1].After} {
				if got == nil || !sameAttemptTime(got.AvailableFrom, period.AvailableFrom) ||
					!sameAttemptTime(got.DueAt, period.DueAt) || !reflect.DeepEqual(got.TimeLimitSeconds, period.TimeLimitSeconds) {
					t.Fatalf("неверный переход параметров: %s", builderJSON(t, items))
				}
			}
		}
		first := history(t, strings.ToUpper(id), "?limit=2", 4, "cancel", "extend")
		last := history(t, id, "?limit=2&offset=2", 4, "update", "create")
		if !reflect.DeepEqual(append(first, last...), items) {
			t.Fatal("разбиение на страницы изменило историю")
		}
		history(t, id, "?offset=5", 4)
		item := history(t, next.AssignmentID, "", 1, "reassign")[0]
		if item.OperationID != next.OperationID || item.PreviousAssignmentID == nil || *item.PreviousAssignmentID != id {
			t.Fatal("потеряна ссылка на предыдущее назначение")
		}
	})
	t.Run("Bulk", func(t *testing.T) {
		first, repeat := f.person(t), f.person(t)
		old := f.legacy(t, repeat)
		f.exec(t, "UPDATE test_assignments SET status='cancelled', finished_at=now(), finish_reason='cancelled' WHERE id=$1", old)
		f.in.CollaboratorIDs, f.in.IncludeReassignments = []string{first, repeat}, true
		page := f.preview(t, "")
		result := questionResult[assignmentBulkResult](t, f.confirm(t, f.request(page))(ctx), 201)
		history(t, old, "", 0)
		for _, person := range []string{first, repeat} {
			var id string
			err := pool.QueryRow(ctx, `SELECT id::text FROM test_assignments
				WHERE creation_operation_id=$1 AND collaborator_id=$2`, result.OperationID, person).Scan(&id)
			if err != nil {
				t.Fatal(err)
			}
			item := history(t, id, "", 1, "bulk_create")[0]
			if item.OperationID != result.OperationID || item.ActorLogin != admin.login || item.After == nil ||
				(person == first && item.PreviousAssignmentID != nil) ||
				(person == repeat && (item.PreviousAssignmentID == nil || *item.PreviousAssignmentID != old)) {
				t.Fatalf("неверная связь с массовой выдачей: %+v", item)
			}
			if person == first {
				checkAssignmentChange(t, assignmentPost(t, admin, "/"+id+"/cancel", id, assignmentCancelInput{1, "Перенос"})(ctx), id, 2)
				history(t, id, "", 2, "cancel", "bulk_create")
			}
		}
	})
	t.Run("Legacy", func(t *testing.T) {
		id := f.legacy(t, f.person(t))
		history(t, id, "", 0)
		// Совпадение времён не должно нарушать порядок страниц. Поля вне
		// контракта и текущий логин автора не подменяют сохранённый снимок.
		f.exec(t, `INSERT INTO test_assignment_operations
			(id, action, actor_account_id, actor_login, idempotency_key, request_hash,
			 assignment_id, accepted_revision, created_count, data, created_at)
			SELECT op, 'update', a.id, 'old.login', gen_random_uuid(), repeat('x',32)::bytea, $1, n, 0,
				'{"schema_version":1,"answer":"private","reason":"private","before":{"score":1},
				"after":{"time_limit_seconds":60,"answer":"private"}}'::jsonb, now()
			FROM accounts a CROSS JOIN (VALUES ($2::uuid,2), ($3::uuid,3)) v(op,n)
			WHERE a.login=$4`, id, answerID1, answerID2, admin.login)
		for _, tc := range []struct{ query, op string }{
			{"?limit=1", max(answerID1, answerID2)},
			{"?limit=1&offset=1", min(answerID1, answerID2)},
		} {
			item := history(t, id, tc.query, 2, "update")[0]
			if item.OperationID != tc.op || item.ActorLogin != "old.login" || item.After == nil ||
				item.After.TimeLimitSeconds == nil || *item.After.TimeLimitSeconds != 60 {
				t.Fatalf("неверная история старой записи: %+v", item)
			}
		}
	})
	t.Run("Invalidate", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		s.Test.Data.Attempts.Limit = 1
		p := (portalPlayDB{ctx, pool, author}).assign(t, s, assignmentPeriod{})
		p.send(t, attemptCommand{action: startAttempt})
		done := p.send(t, finishStep(rightChoice))
		c := resultReader{admin, ctx}
		c.handler = resultHandler(pool, pgAuthStore{pool})
		const reason = "Повторная выдача теста"
		saved := checkAssignmentChange(t, c.invalidate(t, p.id, p.id, done.Revision, reason), p.id, done.Revision+1)
		f.exec(t, "UPDATE accounts SET login='renamed.editor' WHERE login=$1", admin.login)
		card := c.card(t, p.id)
		item := history(t, p.id, "?limit=1", 2, "invalidate")[0]
		if item.OperationID != saved.OperationID || *item.AcceptedRevision != saved.Revision ||
			item.ActorLogin != admin.login || *item.Reason != reason ||
			card.InvalidatedAt == nil || !item.CreatedAt.Equal(*card.InvalidatedAt) ||
			item.Before != nil || item.After != nil || item.PreviousAssignmentID != nil {
			t.Fatalf("история не соответствует аннулированию: %+v", item)
		}
		// Вторая страница не должна приписывать назначению старое аннулирование.
		history(t, p.id, "?limit=1&offset=1", 2, "create")
		history(t, p.id, "?offset=2", 2)
	})
}

// Аннулирование сохранено ещё на схеме 012. В истории оно доступно
// отдельно от реальных операций и не занимает место на странице журнала.
func testLegacyInvalidationHistory(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	prepareLegacyResults(t, ctx, pool)
	c, db := resultClients(t, ctx, pool)
	var id string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM test_assignments WHERE assignment_key='invalidated'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	card := c.card(t, id)
	if card.InvalidationReason == nil || *card.InvalidationReason != "Ошибка назначения" ||
		card.InvalidatedBy == nil || card.InvalidatedAt == nil || card.InvalidatedByLogin == nil || *card.InvalidatedByLogin != "examiner" {
		t.Fatal("потеряны сведения об аннулировании до 015")
	}
	w := db.admin.request(ctx, "GET", testAssignmentsPath+"/"+id+"/history", nil)
	want := map[string]any{
		"items": []assignmentHistoryItem{}, "total": 0,
		"legacy_invalidation": map[string]any{
			"invalidated_at": card.InvalidatedAt, "invalidated_by": card.InvalidatedBy,
			"invalidated_by_login": card.InvalidatedByLogin, "invalidation_reason": card.InvalidationReason,
			"revision": card.Revision,
		},
	}
	checkPlayError(t, w, 200, want)
	checkPlayError(t, c.invalidate(t, id, answerID1, card.Revision, "Повтор"), 409, errResultAlreadyInvalidated)
	checkAttemptRows(t, ctx, pool, "SELECT NOT EXISTS (SELECT FROM test_assignment_operations WHERE assignment_id=$1)", id)
}
