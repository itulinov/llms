package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

func restoreTestHandler(store testVersionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := testPathID(w, r)
		if id == "" {
			return
		}
		version := testPathVersion(w, r)
		if version == 0 {
			return
		}
		key, ok := creationKey(r)
		if !ok || key == "" {
			writeTestError(w, invalidTestField("Idempotency-Key", "Укажите один UUID операции восстановления"))
			return
		}
		var raw json.RawMessage
		if decode(r, &raw) != nil {
			writeTestError(w, invalidTestField("body", "Ожидается один объект JSON"))
			return
		}
		var expected int
		root := readTestRoot(raw)
		root.readRequired("expected_published_version", &expected)
		if problem := finishTestObject(root); problem != nil {
			writeTestError(w, problem)
			return
		}
		if !validTestInteger(expected) {
			writeTestError(w, invalidTestField("expected_published_version", "Укажите номер публикации от 1 до 2147483647"))
			return
		}
		publication, err := store.restore(r.Context(), id, version, expected, key)
		if errors.Is(err, errTestVersionNotFound) {
			reply(w, http.StatusNotFound, errTestVersionNotFound)
			return
		}
		if err != nil {
			writeTestError(w, err)
			return
		}
		reply(w, http.StatusCreated, publication)
	}
}

func (s pgTestStore) restore(ctx context.Context, id string, version, expected int, key string) (*testPublication, error) {
	actor := ctx.Value(userKey{}).(user)
	operation := creationID("test_versions", actor.ID, key)
	var publication testPublication
	err := s.withLockedTest(ctx, id, testForUpdate, func(current *lockedTest) error {
		// Ключ общий с публикацией конструктора. При повторе сверяем источник
		// и предшественника операции до проверки текущего номера версии.
		var restoredFrom *int
		err := current.tx.QueryRow(ctx, "SELECT "+testVersionColumns+" FROM test_versions p WHERE p.id=$1",
			operation).Scan(append(publication.targets(), &restoredFrom)...)
		if err == nil {
			if publication.TestID != current.card.ID || publication.PublishedBy != actor.ID ||
				restoredFrom == nil || *restoredFrom != version || publication.Version-1 != expected {
				return errTestPublicationConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		source := testPublication{TestID: current.card.ID}
		var raw json.RawMessage
		err = current.tx.QueryRow(ctx, `SELECT id::text, source_revision, data FROM test_versions
			WHERE test_id=$1 AND version=$2`, source.TestID, version).Scan(&source.ID, &source.SourceRevision, &raw)
		if errors.Is(err, pgx.ErrNoRows) {
			return errTestVersionNotFound
		}
		if err != nil {
			return err
		}
		next, err := current.nextPublicationVersion(ctx, &expected)
		if err != nil {
			return err
		}
		if _, problem := source.readSnapshot(raw); problem != nil {
			return problem
		}

		// Неизменяемый документ копируем из выбранной строки без повторной
		// сериализации, даже если она сама была результатом восстановления.
		err = current.tx.QueryRow(ctx, `INSERT INTO test_versions
			(id, test_id, version, source_revision, restored_from_version_id, published_by, published_by_login, data)
			SELECT $1, test_id, $2, source_revision, id, $3, $4, data
			FROM test_versions WHERE test_id=$5 AND id=$6
			ON CONFLICT (id) DO NOTHING RETURNING `+publicationColumns,
			operation, next, actor.ID, actor.Login, source.TestID, source.ID).Scan(publication.targets()...)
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
