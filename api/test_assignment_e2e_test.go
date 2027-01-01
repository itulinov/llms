package main

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Дочерний процесс tests/admin-e2e.mjs. До появления проигрывателя Portal
// запускаем назначение из Firefox через внутренний движок этапа 16.
// Без ответа оставляем попытку активной для продления и отмены в Admin.
func TestAssignmentAttemptProcess(t *testing.T) {
	url := os.Getenv("LMS_ASSIGNMENT_TEST_URL")
	if url == "" {
		t.Skip("subprocess helper")
	}
	var in struct {
		Owner        string
		AssignmentID string `json:"assignment_id"`
		Revision     int64
		Answer       json.RawMessage
	}
	if err := json.Unmarshal([]byte(os.Getenv("LMS_ASSIGNMENT_ATTEMPT")), &in); err != nil {
		t.Fatal(err)
	}

	ctx, pool := openE2EDatabase(t, url)
	store := pgAttemptStore{pool: pool}
	id := in.AssignmentID
	start, err := store.start(ctx, in.Owner, id, creationID("e2e", id, "start").String(), in.Revision)
	if err != nil || start.state == nil || start.status != "in_progress" {
		t.Fatalf("запуск назначения %s: %v", id, err)
	}
	if in.Answer == nil {
		return
	}
	finish, err := store.transact(ctx, in.Owner, assignmentCommand{
		assignmentID: id, attemptID: start.attemptID, expectedRevision: start.revision,
		requestID:      creationID("e2e", id, "finish").String(),
		attemptCommand: attemptCommand{action: finishAttempt, itemID: start.state.Question.ItemID, answer: in.Answer},
	})
	if err != nil || finish.status != "completed" {
		t.Fatalf("завершение назначения %s: %v", id, err)
	}
}

func openE2EDatabase(t *testing.T, url string) (context.Context, *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	db := pool.Config().ConnConfig
	if db.Host != "127.0.0.1" || !regexp.MustCompile(`^llms_admin_[0-9a-f]{32}$`).MatchString(db.Database) {
		t.Fatal("для запуска нужна временная база tests/admin-e2e.mjs")
	}
	return ctx, pool
}
