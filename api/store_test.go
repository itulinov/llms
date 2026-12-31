package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Создаём отдельную БД для теста, не меняя таблицы служебной БД.
func newEmptyTestDatabase(t *testing.T, ctx context.Context, raw string) *pgxpool.Pool {
	t.Helper()
	admin, e := pgx.Connect(ctx, raw)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if err := admin.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	b := make([]byte, 8)
	if _, e = rand.Read(b); e != nil {
		t.Fatal(e)
	}
	name := "lms_auth_test_" + hex.EncodeToString(b)
	if _, e = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		_, e := admin.Exec(context.Background(), "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		if e != nil {
			t.Error(e)
		}
	})
	cfg, e := pgxpool.ParseConfig(raw)
	if e != nil {
		t.Fatal(e)
	}
	cfg.ConnConfig.Database = name
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newTestDatabase(t *testing.T, ctx context.Context, raw string) *pgxpool.Pool {
	t.Helper()
	pool := newEmptyTestDatabase(t, ctx, raw)
	schema, e := os.ReadFile("../postgres/schema.sql")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = pool.Exec(ctx, string(schema)); e != nil {
		t.Fatal(e)
	}
	return pool
}

// Каждая группа создаёт свои БД. Медленное создание и удаление баз
// предыдущих групп не должно расходовать время следующей проверки.
func postgresTestContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// AUTH_TEST_DATABASE_URL должен указывать на служебную БД с правом CREATE DATABASE.
func TestPostgresSessions(t *testing.T) {
	raw := os.Getenv("AUTH_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("AUTH_TEST_DATABASE_URL is not set")
	}
	ctx := postgresTestContext(t)
	pool := newTestDatabase(t, ctx, raw)
	testEmployeeLifecycle(t, pool)
	testSplitAccess(t, pool)
	testStructureLifecycle(t, pool)
	testFullCardSearch(t, pool)
	// Два отдельных процесса используют разные пулы и общую advisory-блокировку.
	childURL, err := url.Parse(raw)
	if err != nil || childURL.Scheme == "" {
		t.Fatal("integration test requires PostgreSQL URL")
	}
	childURL.Path = "/" + pool.Config().ConnConfig.Database
	query := childURL.Query()
	query.Del("dbname")
	childURL.RawQuery = query.Encode()
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBootstrapProcess$")
			cmd.Env = append(os.Environ(), "LMS_BOOTSTRAP_TEST_URL="+childURL.String())
			output, err := cmd.CombinedOutput()
			if err != nil {
				results <- fmt.Errorf("bootstrap subprocess failed: %s", output)
				return
			}
			if strings.Contains(string(output), "ADMIN_ALREADY_EXISTS") {
				results <- errAdminExists
			} else {
				results <- nil
			}
		}()
	}
	success, refused := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			success++
		} else if errors.Is(err, errAdminExists) {
			refused++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || refused != 1 {
		t.Fatal("concurrent bootstrap", success, refused)
	}
	var saved string
	if err := pool.QueryRow(ctx, "SELECT password_hash FROM accounts WHERE login='bootstrap'").Scan(&saved); err != nil || !checkPassword(saved, "bootstrap-password-123") {
		t.Fatal("bootstrap password", err)
	}
	if err := createFirstAdmin(ctx, pool, "second", "bootstrap-password-123"); !errors.Is(err, errAdminExists) {
		t.Fatal("repeat bootstrap", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM accounts WHERE login='bootstrap'"); err != nil {
		t.Fatal(err)
	}
	var c, id string
	if e := pool.QueryRow(ctx, "INSERT INTO collaborators(lastname,firstname) VALUES('Иванов','Иван') RETURNING id::text").Scan(&c); e != nil {
		t.Fatal(e)
	}
	hash, err := hashPassword("test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	if e := pool.QueryRow(ctx, "INSERT INTO accounts(login,password_hash,role,collaborator_id) VALUES('tester',$1,'admin',$2) RETURNING id::text", hash, c).Scan(&id); e != nil {
		t.Fatal(e)
	}
	s := pgAuthStore{pool}
	u, h, active, e := s.credentials(ctx, "tester")
	if e != nil || h != hash || !active || u.Fullname == nil || *u.Fullname != "Иванов Иван" {
		t.Fatal(u, e)
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		t.Fatal(err)
	}
	if e = s.create(ctx, id, token, time.Hour); e != nil {
		t.Fatal(e)
	}
	other, e := pgxpool.NewWithConfig(ctx, pool.Config())
	if e != nil {
		t.Fatal(e)
	}
	defer other.Close()
	if _, e = (pgAuthStore{other}).session(ctx, token); e != nil {
		t.Fatal("session not shared", e)
	}
	if _, e = pool.Exec(ctx, "UPDATE accounts SET role='admin' WHERE id=$1", id); e != nil {
		t.Fatal(e)
	}
	u, e = s.session(ctx, token)
	if e != nil || u.Role != "admin" {
		t.Fatal(u, e)
	}
	if _, err := pool.Exec(ctx, "UPDATE accounts SET is_active=false WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if _, e = s.session(ctx, token); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal(e)
	}
	if _, err := pool.Exec(ctx, "UPDATE accounts SET is_active=true WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if e = s.revoke(ctx, token); e != nil {
		t.Fatal(e)
	}
	if _, e = s.session(ctx, token); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal(e)
	}
	if e = s.create(ctx, id, token, time.Microsecond); e != nil {
		t.Fatal(e)
	}

	activeToken := slices.Clone(token)
	activeToken[0] ^= 1
	if err := s.create(ctx, id, activeToken, time.Hour); err != nil {
		t.Fatal(err)
	}
	count, err := cleanupSessions(ctx, pool)
	if err != nil || count != 1 {
		t.Fatal("cleanup", count, err)
	}
	if _, err := s.session(ctx, activeToken); err != nil {
		t.Fatal("active session deleted", err)
	}
	count, err = cleanupSessions(ctx, pool)
	if err != nil || count != 0 {
		t.Fatal("repeat cleanup", count, err)
	}
	// Ожидание срока не требуется: следующий запрос начинается после INSERT.
	if _, e = s.session(ctx, token); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal(e)
	}

	t.Run("Questions", func(t *testing.T) {
		ctx := postgresTestContext(t)
		testPostgresQuestions(t, ctx, pool, raw)
	})
	t.Run("Tests", func(t *testing.T) {
		ctx := postgresTestContext(t)
		testPostgresTests(t, ctx, newTestDatabase(t, ctx, raw))
	})
	t.Run("Snapshots", func(t *testing.T) {
		ctx := postgresTestContext(t)
		testPostgresSnapshots(t, ctx, newTestDatabase(t, ctx, raw))
	})
	t.Run("Publications", func(t *testing.T) {
		ctx := postgresTestContext(t)
		testPostgresPublications(t, ctx, newTestDatabase(t, ctx, raw))
	})
	t.Run("Versions", func(t *testing.T) {
		ctx := postgresTestContext(t)
		testPostgresVersions(t, ctx, newTestDatabase(t, ctx, raw))
	})
	t.Run("Restore", func(t *testing.T) {
		ctx := postgresTestContext(t)
		testPostgresRestore(t, ctx, newTestDatabase(t, ctx, raw))
	})
	t.Run("Preview", func(t *testing.T) {
		ctx := postgresTestContext(t)
		testPostgresPreview(t, ctx, newTestDatabase(t, ctx, raw))
	})
	t.Run("Attempts", func(t *testing.T) {
		ctx := postgresTestContext(t)
		t.Run("Upgrade013", func(t *testing.T) {
			testAttemptUpgrade(t, ctx, newEmptyTestDatabase(t, ctx, raw))
		})
		testPostgresAttempts(t, ctx, newTestDatabase(t, ctx, raw))
	})
	t.Run("TestAssignments", func(t *testing.T) {
		ctx := postgresTestContext(t)
		t.Run("Upgrade014", func(t *testing.T) {
			testAssignmentUpgrade(t, ctx, newEmptyTestDatabase(t, ctx, raw))
		})
		testPostgresAssignmentOperations(t, ctx, newTestDatabase(t, ctx, raw))
		t.Run("Create", func(t *testing.T) {
			testPostgresAssignmentCreate(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Self", func(t *testing.T) {
			testPostgresAssignmentSelf(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Bulk", func(t *testing.T) {
			testPostgresAssignmentBulk(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Cancel", func(t *testing.T) {
			testPostgresAssignmentCancel(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("History", func(t *testing.T) {
			testPostgresAssignmentHistory(t, ctx, newTestDatabase(t, ctx, raw))
			t.Run("LegacyInvalidation", func(t *testing.T) {
				testLegacyInvalidationHistory(t, ctx, newEmptyTestDatabase(t, ctx, raw))
			})
		})
		t.Run("Read", func(t *testing.T) {
			testPostgresAssignmentRead(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Schedule", func(t *testing.T) {
			testPostgresAssignmentSchedule(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Recipients", func(t *testing.T) {
			testPostgresAssignmentRecipients(t, ctx, newTestDatabase(t, ctx, raw))
		})
	})
	t.Run("PortalPlayer", func(t *testing.T) {
		ctx := postgresTestContext(t)
		t.Run("HTTP", func(t *testing.T) {
			testPostgresPortalPlayerHTTP(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Read", func(t *testing.T) {
			testPostgresPortalPlayerRead(t, ctx, newTestDatabase(t, ctx, raw))
		})
		testPostgresPortalPlayer(t, ctx, newTestDatabase(t, ctx, raw))
		t.Run("Legacy", func(t *testing.T) {
			testPortalLegacy(t, ctx, newEmptyTestDatabase(t, ctx, raw))
		})
	})
	t.Run("TestResults", func(t *testing.T) {
		ctx := postgresTestContext(t)
		t.Run("Upgrade015", func(t *testing.T) {
			testResultsUpgrade(t, ctx, newEmptyTestDatabase(t, ctx, raw))
		})
		t.Run("Read", func(t *testing.T) {
			testPostgresResultsRead(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Attempts", func(t *testing.T) {
			testPostgresResultAttempts(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Sections", func(t *testing.T) {
			testPostgresResultSections(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Protocol", func(t *testing.T) {
			testPostgresResultProtocol(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Events", func(t *testing.T) {
			testPostgresResultEvents(t, ctx, newTestDatabase(t, ctx, raw))
			t.Run("Legacy", func(t *testing.T) {
				testResultLegacyEvents(t, ctx, newEmptyTestDatabase(t, ctx, raw))
			})
		})
		t.Run("Legacy", func(t *testing.T) {
			testPostgresResultLegacy(t, ctx, newEmptyTestDatabase(t, ctx, raw))
		})
		t.Run("Invalidate", func(t *testing.T) {
			testPostgresResultInvalidate(t, ctx, newTestDatabase(t, ctx, raw))
		})
		t.Run("Portal", func(t *testing.T) {
			testPostgresPortalResults(t, ctx, newTestDatabase(t, ctx, raw))
			t.Run("Legacy", func(t *testing.T) {
				testLegacyPortalResults(t, ctx, newEmptyTestDatabase(t, ctx, raw))
			})
		})
	})
}

// Выполняется только как дочерний процесс интеграционного теста.
func TestBootstrapProcess(t *testing.T) {
	raw := os.Getenv("LMS_BOOTSTRAP_TEST_URL")
	if raw == "" {
		t.Skip("subprocess helper")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	err = createFirstAdmin(ctx, pool, "bootstrap", "bootstrap-password-123")
	if errors.Is(err, errAdminExists) {
		fmt.Println("ADMIN_ALREADY_EXISTS")
		return
	}
	if err != nil {
		t.Fatal(err)
	}
}
