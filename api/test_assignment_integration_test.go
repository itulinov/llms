package main

import (
	"context"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (c scheduleClient) card(t *testing.T, id string) assignmentCard {
	t.Helper()
	w := c.request(c.ctx, "GET", testAssignmentsPath+"/"+id, nil)
	card := questionResult[assignmentCard](t, w, 200)
	// Повторная сериализация исключает дополнительные поля из ответа.
	checkBuilderJSON(t, card, w.Body.String())
	if card.ID != strings.ToLower(id) || card.ServerTime.IsZero() || card.Revision < 1 || card.CreatedAt.IsZero() || card.UpdatedAt.IsZero() {
		t.Fatalf("неполная карточка: %s", w.Body)
	}
	return card
}

func (c scheduleClient) page(t *testing.T, query string, total int64, count int) []assignmentListItem {
	t.Helper()
	w := c.request(c.ctx, "GET", testAssignmentsPath+"?"+query, nil)
	page := questionResult[testPage[assignmentListItem]](t, w, 200)
	checkBuilderJSON(t, page, w.Body.String())
	if page.Total != total || page.Items == nil || len(page.Items) != count {
		t.Fatalf("запрос %q, ожидалось %d из %d, получено %s", query, count, total, w.Body)
	}
	for i, item := range page.Items {
		if item.ServerTime.IsZero() || !item.ServerTime.Equal(page.Items[0].ServerTime) {
			t.Fatal("строки страницы рассчитаны в разные моменты")
		}
		if i > 0 {
			prev := page.Items[i-1]
			if item.AssignedAt.After(prev.AssignedAt) || item.AssignedAt.Equal(prev.AssignedAt) && item.ID >= prev.ID {
				t.Fatalf("нарушен порядок назначений: %s", w.Body)
			}
		}
	}
	return page.Items
}

func testPostgresAssignmentRead(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	store := pgTestStore{pool}
	author, admin := versionAdmins(t, ctx, store)
	admin.handler = assignmentHandler(pool, pgAuthStore{pool})
	c := scheduleClient{admin, ctx}
	c.page(t, "", 0, 0)
	checkQuestionHTTPError(t, admin.request(ctx, "GET", testAssignmentsPath+"/"+answerID1, nil),
		404, "test_assignment_not_found", "id")
	t.Run("Directory", func(t *testing.T) {
		card, _ := singleSnapshotTest(t, ctx, store, author)
		card.Status, card.Name, card.Code = "active", "Промышленная безопасность", ptr("SAFETY%_")
		saved := putBuilderCard(t, ctx, author, *card)
		v := publishForRestore(t, ctx, author, &saved, saved.ID)
		f := bulkFixture{recipientFixture{ctx, pool, v.TestID}, admin, assignmentPreviewInput{
			TestID: v.TestID, assignmentVersion: assignmentVersion{v.ID, v.Version},
		}}
		first, repeat := f.person(t), f.person(t)
		previous := f.legacy(t, repeat)
		f.exec(t, "UPDATE test_assignments SET status='cancelled',finished_at=now() WHERE id=$1", previous)
		from := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
		due, limit := from.Add(time.Hour), 300
		f.in.assignmentPeriod = assignmentPeriod{&from, &due, &limit}
		f.in.CollaboratorIDs, f.in.IncludeReassignments = []string{first, repeat}, true
		op := questionResult[assignmentBulkResult](t, f.confirm(t, f.request(f.preview(t, "")))(ctx), 201)
		f.exec(t, "UPDATE collaborators SET lastname='Воронова',login='login77',code='staff42' WHERE id=$1", first)
		f.exec(t, "UPDATE tests SET name='Новая редакция',code='новый код',status='closed' WHERE id=$1", v.TestID)
		rows := c.page(t, "", 3, 3)
		if rows[2].ID != previous || !rows[0].AssignedAt.Equal(rows[1].AssignedAt) {
			t.Fatal("неверная хронология массовой выдачи")
		}
		for i, row := range rows {
			part := c.page(t, "limit=1&offset="+strconv.Itoa(i), 3, 1)
			if part[0].ID != row.ID {
				t.Fatal("нарушена пагинация при совпадении времени выдачи")
			}
			got := c.card(t, strings.ToUpper(row.ID))
			got.ServerTime = row.ServerTime
			if !reflect.DeepEqual(got.assignmentListItem, row) || got.TestName != saved.Name || got.Version != v.Version ||
				got.TestID != v.TestID || got.TestVersionID != v.ID || got.AttemptsLimit != 1 {
				t.Fatalf("список и карточка расходятся: %+v, %+v", got, row)
			}
			if row.ID == previous {
				if got.CreationOperationID != nil || got.AssignedByLogin != nil || got.AssignedBy != nil ||
					got.Availability != "cancelled" || got.AttemptsRemaining != 0 {
					t.Fatalf("неверные данные старой записи: %+v", got)
				}
				continue
			}
			if got.CreationOperationID == nil || *got.CreationOperationID != op.OperationID ||
				got.AssignedByLogin == nil || *got.AssignedByLogin != admin.login || got.AssignedBy == nil ||
				got.CreationMethod != "manual" || got.Availability != "waiting_start" || got.CanStart ||
				!sameAttemptTime(got.AvailableFrom, &from) || !sameAttemptTime(got.DueAt, &due) ||
				got.TimeLimitSeconds == nil || *got.TimeLimitSeconds != limit ||
				(row.CollaboratorID == first && (got.PreviousAssignmentID != nil || got.CollaboratorFullname != "Воронова")) ||
				(row.CollaboratorID == repeat && (got.PreviousAssignmentID == nil || *got.PreviousAssignmentID != previous)) {
				t.Fatalf("потеряны связи или настройки: %+v", got)
			}
		}
		c.page(t, "offset=3", 3, 0)
		c.page(t, "test_id="+v.TestID+"&test_version_id="+v.ID+"&collaborator_id="+repeat, 2, 2)
		c.page(t, "test_version_id="+answerID1, 0, 0)
		c.page(t, "operation_id="+op.OperationID+"&status=assigned&source_type=manual", 2, 2)
		c.page(t, "operation_id="+op.OperationID+"&collaborator_id="+repeat, 1, 1)
		c.page(t, "status=cancelled&source_type=api", 1, 1)
		at := func(at time.Time) string { return url.QueryEscape(at.Format(time.RFC3339Nano)) }
		c.page(t, "available_from="+at(from)+"&due_from="+at(due)+"&due_to="+at(due), 2, 2)
		c.page(t, "available_from="+at(from.Add(time.Microsecond)), 0, 0)
		c.page(t, "due_from="+at(due.Add(time.Microsecond)), 0, 0)
		c.page(t, "due_to="+at(due.Add(-time.Microsecond)), 0, 0)
		f.exec(t, "INSERT INTO portal_credentials(collaborator_id,password_hash) VALUES ($1,'portal-secret')", first)
		f.exec(t, `UPDATE test_assignments SET data='{"schema_version":1,"extra":"internal-secret"}' WHERE id=$1`, rows[0].ID)
		var key string
		if err := pool.QueryRow(ctx, "SELECT assignment_key FROM test_assignments WHERE id=$1", rows[0].ID).Scan(&key); err != nil {
			t.Fatal(err)
		}
		// Журнал хранит логин на дату выдачи, и переименование администратора
		// не должно его подменить ни в карточке, ни в поиске.
		f.exec(t, "UPDATE accounts SET login='renamed.admin' WHERE login=$1", admin.login)
		if login := c.card(t, rows[0].ID).AssignedByLogin; login == nil || *login != admin.login {
			t.Fatal("утрачен снимок логина автора массовой выдачи")
		}
		for q, n := range map[string]int{
			"воронова": 1, "LOGIN77": 1, "staff42": 1, "промышленная": 3, "safety%_": 3,
			"назначен": 2, "отменён": 1, "вручную": 2, admin.login: 2, "manual": 2, "api": 1,
			"новая редакция": 0, "новый код": 0, "Эталон": 0, "Заметка": 0, "unused": 0, v.TestID: 0,
			"portal-secret": 0, "internal-secret": 0, "renamed.admin": 0, key: 0, op.OperationID: 0,
		} {
			c.page(t, "q="+url.QueryEscape(q), int64(n), n)
		}
	})
	if _, err := pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role) VALUES ('attempts','test','admin')"); err != nil {
		t.Fatal(err)
	}
	t.Run("Versions", func(t *testing.T) {
		old := storedSnapshot(t, 1)
		old.Test.Name, old.Test.Code = "Первая редакция", ptr("ABC-1")
		first := seedAssignment(t, ctx, pool, old, false)
		f := recipientFixture{ctx, pool, old.Test.ID}
		add := func(version int, data []byte) string {
			t.Helper()
			return f.insert(t, `WITH publication AS (
				INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
				SELECT $1,$2,$3,id,login,$4 FROM accounts WHERE login='attempts' RETURNING id,test_id
			) INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,assignment_key)
				SELECT test_id,id,$5,'self','self',gen_random_uuid()::text FROM publication`,
				f.testID, version, old.Test.Revision, data, first.owner)
		}
		current := singleQuestionAssignment(t)
		current.Test.ID, current.Test.Revision, current.Test.Name = f.testID, old.Test.Revision, "Вторая редакция"
		second := add(2, builderJSON(t, current))
		// Документ неизвестной версии не должен ломать всю страницу или
		// превращать вложенный объект вместо названия в текст для поиска.
		bad := add(3, []byte(`{"schema_version":99,"test":{"name":{"answer":"secret-name"},"code":["secret-code"]}}`))
		query := "test_id=" + f.testID
		rows := c.page(t, query, 3, 3)
		if rows[0].ID != bad || rows[0].TestName != "" || rows[0].CanStart ||
			rows[1].ID != second || rows[1].TestName != current.Test.Name || rows[1].AttemptsRemaining != 3 ||
			rows[2].ID != first.id || rows[2].TestName != old.Test.Name || rows[2].AttemptsRemaining != 1 {
			t.Fatalf("смешаны настройки публикаций: %+v", rows)
		}
		c.page(t, query+"&source_type=self", 2, 2)
		c.page(t, query+"&q=secret", 0, 0)
		c.page(t, query+"&q=ABC-1", 1, 1)
		c.page(t, query+"&test_version_id="+rows[1].TestVersionID, 1, 1)

		// Движок не запускает попытку, если документ не соответствует
		// идентификатору теста или редакции строки публикации.
		current.Test.Revision++
		wrongRevision := add(4, builderJSON(t, current))
		current.Test.Revision, current.Test.ID = old.Test.Revision, answerID2
		wrongTest := add(5, builderJSON(t, current))
		for _, id := range []string{wrongRevision, wrongTest} {
			card := c.card(t, id)
			if card.CanStart || card.Availability != "window_closed" {
				t.Errorf("разрешён запуск несовместимого снимка: %+v", card)
			}
		}
		for _, row := range c.page(t, query, 5, 5) {
			if row.CanStart != (row.ID == first.id || row.ID == second) {
				t.Errorf("неверная доступность публикации в списке: %+v", row)
			}
		}
	})
	t.Run("Progress", func(t *testing.T) { c.readProgress(t, pool) })
}

func (c scheduleClient) readProgress(t *testing.T, pool *pgxpool.Pool) {
	f := recipientFixture{ctx: c.ctx, pool: pool}
	var now time.Time
	if err := pool.QueryRow(c.ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	start := now.UTC().Add(-5 * time.Minute)
	due := start.Add(time.Hour)
	t.Run("BeforeStart", func(t *testing.T) {
		s := singleQuestionAssignment(t)
		a := seedAssignment(t, c.ctx, pool, s, false)
		card := c.card(t, a.id)
		if !card.CanStart || card.Availability != "available" || card.CanContinue || card.CanStartNextAttempt ||
			card.AttemptsRemaining != 3 || card.AttemptsStarted != 0 || card.EffectiveDueAt != nil {
			t.Fatalf("неверная доступность до запуска: %+v", card)
		}
		a.setWindow(t, c.ctx, pool, start, start.Add(time.Minute), nil)
		card = c.card(t, a.id)
		if card.Status != "assigned" || card.Availability != "window_closed" || card.CanStart {
			t.Fatal("пропущена граница запуска или чтение изменило статус")
		}
		a.checkUnstarted(t, c.ctx, pool)
	})
	for _, tc := range []struct {
		name, availability, answer string
		interval                   int
	}{
		{"Active", "in_progress", "", 0},
		{"Waiting", "waiting_next_attempt", wrongChoice, 600},
		{"Ready", "next_attempt_available", wrongChoice, 60},
		{"Passed", "completed", rightChoice, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := singleQuestionAssignment(t)
			s.Test.Data.Attempts.IntervalSeconds = tc.interval
			s.Test.Data.Attempts.AllowAfterPass = false
			s.Sections[0].TimeLimitSeconds = nil
			p := c.start(t, pool, s, start, due, 1200)
			if tc.answer != "" {
				p.out = p.finish(t, start.Add(time.Second).Sub(attemptStartTime), p.request(finishStep(tc.answer)))
			}
			f.exec(t, "UPDATE collaborators SET lastname='НовоеФИО',is_dismiss=true WHERE id=$1", p.owner)
			v := testPublication{}
			if err := pool.QueryRow(c.ctx, "SELECT test_version_id::text FROM test_assignments WHERE id=$1", p.id).Scan(&v.ID); err != nil {
				t.Fatal(err)
			}
			before := publishedHistory(t, c.ctx, pool, v)
			got := c.card(t, p.id)
			q := "collaborator_id=" + p.owner + "&q="
			row := c.page(t, q+url.QueryEscape("участник"), 1, 1)[0]
			c.page(t, q+url.QueryEscape("НовоеФИО"), 0, 0)
			c.page(t, q+answerID2, 0, 0)
			if before != publishedHistory(t, c.ctx, pool, v) {
				t.Fatal("чтение изменило историю прохождения")
			}
			row.ServerTime = got.ServerTime
			if !reflect.DeepEqual(row, got.assignmentListItem) || got.CollaboratorFullname != "Участник" ||
				got.Availability != tc.availability || got.Revision != p.out.revision || got.CanStart ||
				got.CanContinue != (tc.answer == "") || !sameAttemptTime(got.StartedAt, &start) ||
				!sameAttemptTime(got.EffectiveDueAt, &due) || !sameAttemptTime(got.ExpiresAt, p.out.testDeadline) ||
				got.LastActivityAt == nil || (got.FinishedAt != nil) != (got.Status == "completed") {
				t.Fatalf("неверная карточка прохождения: %+v", got)
			}
			// Сверяем расчёт с движком на то же серверное время, в том числе
			// после окончания ожидания без изменения редакции.
			state, err := fixtureStore(pool, got.ServerTime.Sub(attemptStartTime)).state(c.ctx, p.owner, p.id)
			if err != nil {
				t.Fatal(err)
			}
			a := state.assignment
			if got.Status != state.status || got.AttemptsStarted != a.AttemptNumber || got.AttemptsLimit != a.AttemptLimit ||
				got.AttemptsRemaining != a.AttemptsRemaining || got.CanStartNextAttempt != a.CanStartNext ||
				!sameAttemptTime(got.NextAttemptAt, a.NextAttemptAt) {
				t.Fatalf("расхождение с движком: %+v, %+v", got.assignmentProgress, a)
			}
		})
	}
	for _, tc := range []struct {
		name, policy string
		second       int
		canContinue  bool
	}{
		{"NextSection", "hard", 1800, true},
		{"SectionsClosed", "hard", 60, false},
		{"HardDeadline", "hard", 1800, false},
		{"SoftDeadline", "soft", 1800, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := storedSnapshot(t, 2)
			s.Test.Data.DeadlinePolicy = tc.policy
			first := 60
			s.Sections[0].TimeLimitSeconds, s.Sections[1].TimeLimitSeconds = &first, &tc.second
			end := due
			if strings.HasSuffix(tc.name, "Deadline") {
				end = start.Add(2 * time.Minute)
			}
			p := c.start(t, pool, s, start, end, 1200)
			got := c.card(t, p.id)
			if got.CanContinue != tc.canContinue || got.Status != "in_progress" || got.AttemptsLimit != 1 ||
				got.CanStartNextAttempt || got.CanStart || got.Revision != p.out.revision {
				t.Fatalf("неверное состояние после истечения таймера: %+v", got)
			}
			checkAttemptRows(t, c.ctx, pool, `SELECT p.current_position=1 AND b.started_at IS NULL AND p.revision=1
				FROM test_assignment_attempts p JOIN test_assignment_answers b ON b.attempt_id=p.id
				WHERE p.id=$1 AND b.position=4`, p.attemptID)
		})
	}
}
