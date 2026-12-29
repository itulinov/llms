package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type testPublishInput struct {
	snapshotRevisions
	ExpectedPublishedVersion *int `json:"expected_published_version"`
}

// В ответ операции входят только метаданные. Снимок с эталонами остаётся в БД.
type testPublication struct {
	ID                    string    `json:"id"`
	TestID                string    `json:"test_id"`
	Version               int       `json:"version"`
	SourceRevision        int64     `json:"source_revision"`
	PublishedAt           time.Time `json:"published_at"`
	PublishedBy           string    `json:"published_by"`
	PublishedByLogin      string    `json:"published_by_login"`
	RestoredFromVersionID *string   `json:"restored_from_version_id"`
}

type testPublisher interface {
	publish(context.Context, string, testPublishInput, string) (*testPublication, error)
}

func registerTestPublish(mux *http.ServeMux, a *authService, store testPublisher) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := testPathID(w, r)
		if id == "" {
			return
		}
		key, ok := creationKey(r)
		if !ok || key == "" {
			writeTestError(w, invalidTestField("Idempotency-Key", "Укажите один UUID операции публикации"))
			return
		}
		var raw json.RawMessage
		if decode(r, &raw) != nil {
			writeTestError(w, invalidTestField("body", "Ожидается один объект JSON"))
			return
		}
		root := readTestRoot(raw)
		var in testPublishInput
		root.readRequired("expected_published_version", &in.ExpectedPublishedVersion)
		revisions, problem := readSnapshotRevisions(root)
		if problem != nil {
			writeTestError(w, problem)
			return
		}
		if v := in.ExpectedPublishedVersion; v != nil && (*v < 1 || *v > math.MaxInt32) {
			writeTestError(w, invalidTestField("expected_published_version", "Укажите номер публикации от 1 до 2147483647 или null"))
			return
		}
		in.snapshotRevisions = revisions
		publication, err := store.publish(r.Context(), id, in, key)
		if err != nil {
			writeTestError(w, err)
			return
		}
		reply(w, http.StatusCreated, publication)
	})
	mux.Handle("POST "+testsPath+"/{id}/publish", a.RequireAuth(RequireRole("admin", handler)))
}

var errTestPublicationConflict = &testConflict{testError: testError{
	Code: "test_publication_conflict", Field: "Idempotency-Key",
	Message: "Этот ключ уже использован для другой операции публикации",
}}

const publicationColumns = `id::text, test_id::text, version, source_revision, published_at,
	published_by::text, published_by_login, restored_from_version_id::text`

func (p *testPublication) targets() []any {
	return []any{&p.ID, &p.TestID, &p.Version, &p.SourceRevision, &p.PublishedAt,
		&p.PublishedBy, &p.PublishedByLogin, &p.RestoredFromVersionID}
}

func matchesPublishedVersion(expected *int, latest int) bool {
	if expected == nil {
		return latest == 0
	}
	return *expected == latest
}

// Под блокировкой tests FOR UPDATE номер предшествующей публикации
// остаётся неизменным до фиксации новой версии.
func (current *lockedTest) nextPublicationVersion(ctx context.Context, expected *int) (int, error) {
	var latest int
	err := current.tx.QueryRow(ctx, "SELECT coalesce(max(version), 0) FROM test_versions WHERE test_id=$1",
		current.card.ID).Scan(&latest)
	if err != nil {
		return 0, err
	}
	if !matchesPublishedVersion(expected, latest) {
		return 0, &testConflict{testError: testError{
			Code: "test_published_version_conflict", Field: "expected_published_version",
			Message: "Последняя публикация изменилась. Обновите сведения о тесте",
		}}
	}
	if latest == math.MaxInt32 {
		return 0, invalidTestField("expected_published_version", "Достигнут предел числа публикаций теста")
	}
	return latest + 1, nil
}

// Сравниваем с первой записью операции, даже если с тех пор появились
// другие версии, изменился конструктор или вопросы стали неактивными.
func (p *testPublication) matchesPublish(testID, actorID string, in testPublishInput, raw json.RawMessage) bool {
	if p.TestID != testID || p.PublishedBy != actorID || p.RestoredFromVersionID != nil ||
		p.SourceRevision != in.Revision || !matchesPublishedVersion(in.ExpectedPublishedVersion, p.Version-1) {
		return false
	}
	snapshot, problem := parseTestSnapshot(raw)
	if problem != nil || snapshot.Test.ID != testID || snapshot.Test.Revision != in.Revision {
		return false
	}
	var questions []snapshotSourceQuestion
	for _, section := range snapshot.Sections {
		for _, item := range section.Items {
			questions = append(questions, snapshotSourceQuestion{ID: item.QuestionID, Revision: item.QuestionRevision})
		}
	}
	return checkSnapshotRevisions(in.QuestionRevisions, questions) == nil
}

func (s pgTestStore) publish(ctx context.Context, id string, in testPublishInput, key string) (*testPublication, error) {
	actor := ctx.Value(userKey{}).(user)
	operation := creationID("test_versions", actor.ID, key)
	var publication testPublication
	err := s.withLockedTest(ctx, id, testForUpdate, func(current *lockedTest) error {
		var raw json.RawMessage
		err := current.tx.QueryRow(ctx, "SELECT "+publicationColumns+", data FROM test_versions WHERE id=$1",
			operation).Scan(append(publication.targets(), &raw)...)
		if err == nil {
			if !publication.matchesPublish(current.card.ID, actor.ID, in, raw) {
				return errTestPublicationConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		version, err := current.nextPublicationVersion(ctx, in.ExpectedPublishedVersion)
		if err != nil {
			return err
		}
		snapshot, err := current.snapshot(ctx, in.snapshotRevisions)
		if err != nil {
			return err
		}
		raw, err = snapshot.marshalWithLimit()
		if err != nil {
			return err
		}
		err = current.tx.QueryRow(ctx, `INSERT INTO test_versions
			(id, test_id, version, source_revision, published_by, published_by_login, data)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (id) DO NOTHING RETURNING `+publicationColumns,
			operation, current.card.ID, version, snapshot.Test.Revision, actor.ID, actor.Login, raw).Scan(publication.targets()...)
		// В другом тесте тот же ключ мог быть занят параллельно.
		if errors.Is(err, pgx.ErrNoRows) {
			return errTestPublicationConflict
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &publication, nil
}
