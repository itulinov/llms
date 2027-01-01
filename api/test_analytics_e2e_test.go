package main

import (
	"os"
	"testing"
)

// Только для пустой БД дочернего процесса. Переносим старые выдачи штатными
// миграциями и сохраняем две попытки с точными датами команд из README.
// До запуска Nginx и обработчика сроков эти даты не зависят от часов стенда.
func TestAnalyticsHistoryProcess(t *testing.T) {
	url := os.Getenv("LMS_ANALYTICS_HISTORY_URL")
	if url == "" {
		t.Skip("subprocess helper")
	}
	ctx, pool := openE2EDatabase(t, url)
	testAnalyticsLegacy(t, ctx, pool)
	_, db := resultClients(t, ctx, pool)
	db.readmePlayer(t, false)

	// Миграция уже создала автора исторических публикаций.
	hash, err := hashPassword("bootstrap-password-123")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "INSERT INTO accounts(login,password_hash,role) VALUES ('bootstrap',$1,'admin')", hash); err != nil {
		t.Fatal(err)
	}
}
