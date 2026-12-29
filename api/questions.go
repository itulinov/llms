package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const questionsPath = "/admin/questions"

// csrf читает тело до того, как ServeMux заполнит параметры маршрута.
func isQuestionWrite(r *http.Request) bool {
	if r.Method == http.MethodPost {
		return r.URL.Path == questionsPath
	}
	id, ok := strings.CutPrefix(r.URL.Path, questionsPath+"/")
	return r.Method == http.MethodPut && ok && id != "" && !strings.Contains(id, "/")
}

type questionPage struct {
	Items []questionListItem `json:"items"`
	Total int64              `json:"total"`
}

type questionStore interface {
	list(context.Context, string, int, int) (questionPage, error)
	read(context.Context, string) (*questionCard, error)
	create(context.Context, questionFields, *questionData, string) (*questionCard, error)
	update(context.Context, string, questionUpdateInput) (*questionCard, error)
	usage(context.Context, string, string, int, int) (questionUsagePage, error)
}

func questionListParams(r *http.Request) (string, int, int, *questionError) {
	limit, offset, err := pagination(r)
	if err != nil {
		return "", 0, 0, invalidQuestionField("pagination", "Укажите limit от 1 до 100 и неотрицательный offset")
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
		return "", 0, 0, invalidQuestionField("q", "Некорректная поисковая строка")
	}
	return q, limit, offset, nil
}

func registerQuestions(mux *http.ServeMux, a *authService, store questionStore) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, a.RequireAuth(RequireRole("admin", h)))
	}
	handleID := func(pattern string, h func(http.ResponseWriter, *http.Request, string)) {
		handle(pattern, func(w http.ResponseWriter, r *http.Request) {
			id := r.PathValue("id")
			if !questionUUID.MatchString(id) {
				invalidQuestionField("id", "Требуется полный UUID вопроса").writeBadRequest(w)
				return
			}
			h(w, r, id)
		})
	}
	handle("GET "+questionsPath, func(w http.ResponseWriter, r *http.Request) {
		q, limit, offset, problem := questionListParams(r)
		if problem != nil {
			problem.writeBadRequest(w)
			return
		}
		page, err := store.list(r.Context(), q, limit, offset)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusOK, page)
	})
	handleID("GET "+questionsPath+"/{id}/tests", func(w http.ResponseWriter, r *http.Request, id string) {
		q, limit, offset, problem := questionListParams(r)
		if problem != nil {
			problem.writeBadRequest(w)
			return
		}
		page, err := store.usage(r.Context(), id, q, limit, offset)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusOK, page)
	})
	handleID("GET "+questionsPath+"/{id}", func(w http.ResponseWriter, r *http.Request, id string) {
		card, err := store.read(r.Context(), id)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusOK, card)
	})
	handle("POST "+questionsPath, func(w http.ResponseWriter, r *http.Request) {
		key, ok := creationKey(r)
		if !ok {
			invalidQuestionField("Idempotency-Key", "Укажите один UUID операции создания").writeBadRequest(w)
			return
		}
		var in questionUpdateInput
		if problem := decodeQuestion(r, &in); problem != nil {
			problem.writeBadRequest(w)
			return
		}
		data, problem := validateQuestion(in.questionInput)
		if problem != nil {
			problem.writeBadRequest(w)
			return
		}
		card, err := store.create(r.Context(), in.questionFields, data, key)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusCreated, card)
	})
	handleID("PUT "+questionsPath+"/{id}", func(w http.ResponseWriter, r *http.Request, id string) {
		var in questionUpdateInput
		if problem := decodeQuestion(r, &in); problem != nil {
			problem.writeBadRequest(w)
			return
		}
		card, err := store.update(r.Context(), id, in)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusOK, card)
	})
}

func creationKey(r *http.Request) (string, bool) {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) == 0 {
		return "", true
	}
	if len(keys) != 1 || !questionUUID.MatchString(keys[0]) {
		return "", false
	}
	return strings.ToLower(keys[0]), true
}

func (o *questionObject) readRequired(key string, target any) {
	if _, ok := o.fields[key]; !ok && o.problem == nil {
		o.problem = invalidQuestionField(o.field(key), "Обязательное поле отсутствует")
		return
	}
	o.read(key, target)
}

func decodeQuestion(r *http.Request, in *questionUpdateInput) *questionError {
	var raw json.RawMessage
	if decode(r, &raw) != nil || raw[0] != '{' {
		return invalidQuestionField("body", "Ожидается один объект JSON")
	}
	obj := readQuestionObject(raw, "")
	read := obj.read
	var confirmation json.RawMessage
	if r.Method == http.MethodPut {
		// В PUT даже очищенные code и content передаются явно.
		read = obj.readRequired
		read("revision", &in.Revision)
		obj.read("confirmation", &confirmation)
	}
	read("code", &in.Code)
	read("title", &in.Title)
	read("type", &in.Type)
	read("status", &in.Status)
	read("content", &in.Content)
	read("default_points", &in.DefaultPoints)
	read("data", &in.Data)
	if problem := obj.finish(); problem != nil {
		return problem
	}
	if in.Code != nil && strings.TrimSpace(*in.Code) == "" {
		in.Code = nil
	}
	if r.Method == http.MethodPut && in.Revision <= 0 {
		return invalidQuestionField("revision", "Укажите положительный целый номер редакции")
	}
	if confirmation != nil {
		c := readQuestionObject(confirmation, "confirmation")
		in.Confirmation = &questionConfirmation{}
		c.readRequired("tests_count", &in.Confirmation.TestsCount)
		if problem := c.finish(); problem != nil {
			return problem
		}
		if in.Confirmation.TestsCount < 0 {
			return invalidQuestionField("confirmation.tests_count", "Количество тестов не может быть отрицательным")
		}
	}
	return nil
}

type questionConflict struct {
	Code       string `json:"error"`
	TestsCount int64  `json:"tests_count,omitempty"`
	ID         string `json:"id,omitempty"`
}

func (e *questionConflict) Error() string { return e.Code }

var errQuestionRevisionConflict = &questionConflict{Code: "question_revision_conflict"}

func writeQuestionError(w http.ResponseWriter, err error) {
	var problem *questionError
	var conflict *questionConflict
	switch {
	case errors.As(err, &problem):
		problem.writeBadRequest(w)
	case errors.As(err, &conflict):
		reply(w, http.StatusConflict, conflict)
	case errors.Is(err, pgx.ErrNoRows):
		reply(w, http.StatusNotFound, questionError{Code: "question_not_found", Message: "Вопрос не найден", Field: "id"})
	default:
		fail(w, http.StatusInternalServerError)
	}
}

type pgQuestionStore struct{ pool *pgxpool.Pool }

// Одна выборка даёт общий снимок для total и страницы, даже если offset
// выходит за последнюю запись. В matches нет данных с эталонами ответов.
var questionListSQL = `WITH matches AS (
	SELECT v.id, v.title, v.type, v.status
	FROM v_questions v JOIN questions q ON q.id = v.id
	WHERE $1 = '' OR ` + cardSearch(questionSearchDocument, "$1") + `
), page AS (
	SELECT * FROM matches ORDER BY lower(title), id LIMIT $2 OFFSET $3
)
SELECT coalesce(jsonb_agg(page ORDER BY lower(title), id), '[]'::jsonb),
	(SELECT count(*) FROM matches)
FROM page`

func questionSearchPattern(q string) string {
	if q == "" {
		return ""
	}
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
}

func (s pgQuestionStore) list(ctx context.Context, q string, limit, offset int) (questionPage, error) {
	var page questionPage
	err := s.pool.QueryRow(ctx, questionListSQL, questionSearchPattern(q), limit, offset).Scan(&page.Items, &page.Total)
	return page, err
}

const questionCardSQL = `SELECT v.id::text, v.code, v.title, v.type, v.status, q.content,
	v.default_points::text, v.revision, v.answers_count, v.tests_count,
	v.created_at, v.updated_at, v.created_by, v.updated_by, q.data
FROM v_questions v JOIN questions q ON q.id = v.id WHERE v.id = $1`

func scanQuestion(row pgx.Row) (*questionCard, error) {
	var card questionCard
	var raw json.RawMessage
	err := row.Scan(&card.ID, &card.Code, &card.Title, &card.Type, &card.Status, &card.Content,
		&card.DefaultPoints, &card.Revision, &card.AnswersCount, &card.TestsCount,
		&card.CreatedAt, &card.UpdatedAt, &card.CreatedBy, &card.UpdatedBy, &raw)
	if err != nil {
		return nil, err
	}
	data, problem := readStoredQuestionData(card.Type, card.Status, raw)
	if problem != nil {
		return nil, problem
	}
	card.Data = data
	return &card, nil
}

func (s pgQuestionStore) read(ctx context.Context, id string) (*questionCard, error) {
	return scanQuestion(s.pool.QueryRow(ctx, questionCardSQL, id))
}

// Автор и повторное чтение карточки после триггеров общие для POST и PUT.
// Даже при запросе подтверждения транзакция завершается до отправки ответа.
func (s pgQuestionStore) write(ctx context.Context, save func(pgx.Tx) (string, error)) (*questionCard, error) {
	var card *questionCard
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		actor := ctx.Value(userKey{}).(user)
		if _, err := tx.Exec(ctx, "SELECT set_config('lms.actor_login', $1, true)", actor.Login); err != nil {
			return err
		}
		id, err := save(tx)
		if err != nil {
			return err
		}
		card, err = scanQuestion(tx.QueryRow(ctx, questionCardSQL, id))
		return err
	})
	return card, err
}

// UUIDv8 вычисляет сервер. Повтор с тем же ключом и аккаунтом попадает
// на тот же первичный ключ даже после перезапуска API.
func creationID(namespace, ownerID, key string) pgtype.UUID {
	if key == "" {
		return pgtype.UUID{}
	}
	sum := sha256.Sum256([]byte(namespace + ":" + ownerID + ":" + key))
	sum[6] = 0x80 | (sum[6] & 0x0f)
	sum[8] = 0x80 | (sum[8] & 0x3f)
	return pgtype.UUID{Bytes: [16]byte(sum[:16]), Valid: true}
}

func (s pgQuestionStore) create(ctx context.Context, fields questionFields, data *questionData, key string) (*questionCard, error) {
	return s.write(ctx, func(tx pgx.Tx) (string, error) {
		actor := ctx.Value(userKey{}).(user)
		createID := creationID("questions", actor.ID, key)
		args := []any{fields.Code, fields.Title, fields.Type, fields.Status, fields.Content,
			string(fields.DefaultPoints), data, createID}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO questions (code, title, type, status, content, default_points, data, id)
			VALUES ($1, $2, $3, $4, $5, $6::text::numeric, $7, coalesce($8::uuid, gen_random_uuid()))
			ON CONFLICT (id) DO NOTHING RETURNING id::text`, args...).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return id, err
		}
		// Отдельный SELECT видит и параллельный INSERT, завершения которого
		// ждал ON CONFLICT. До перечитывания карточки не даём изменить её.
		var same bool
		err = tx.QueryRow(ctx, `SELECT revision = 1 AND
			(code, title, type, status, content, default_points, data) IS NOT DISTINCT FROM
			($1::text, $2::text, $3::text, $4::text, $5::text, $6::text::numeric, $7::jsonb)
			FROM questions WHERE id = $8 FOR SHARE`, args...).Scan(&same)
		if err != nil {
			return "", err
		}
		if !same {
			return "", &questionConflict{Code: "question_creation_conflict", ID: createID.String()}
		}
		return createID.String(), nil
	})
}

type lockedQuestion struct {
	Revision int64
	Type     questionType
	Status   questionStatus
	Data     json.RawMessage
}

func (current lockedQuestion) prepareUpdate(in questionUpdateInput, lockTests func() (int64, error)) (*questionData, error) {
	if current.Revision != in.Revision {
		return nil, errQuestionRevisionConflict
	}
	// Проверяем сохранённый документ по прежнему типу даже при смене типа.
	saved, problem := readStoredQuestionData(current.Type, current.Status, current.Data)
	if problem != nil {
		return nil, problem
	}
	data, problem := validateQuestion(in.questionInput)
	if problem != nil {
		return nil, problem
	}
	if data.SchemaVersion < saved.SchemaVersion {
		return nil, invalidQuestionField("data.schema_version", "Нельзя понизить версию сохранённого документа вопроса")
	}
	if current.Status == questionActive && (in.Status == questionDraft || in.Status == questionArchive) {
		count, err := lockTests()
		if err != nil {
			return nil, err
		}
		if count > 0 && (in.Confirmation == nil || in.Confirmation.TestsCount != count) {
			return nil, &questionConflict{Code: "question_status_confirmation_required", TestsCount: count}
		}
	}
	return data, nil
}

func (s pgQuestionStore) update(ctx context.Context, id string, in questionUpdateInput) (*questionCard, error) {
	return s.write(ctx, func(tx pgx.Tx) (string, error) {
		var current lockedQuestion
		err := tx.QueryRow(ctx, `SELECT revision, type, status, data FROM questions WHERE id = $1 FOR UPDATE`, id).
			Scan(&current.Revision, &current.Type, &current.Status, &current.Data)
		if err != nil {
			return "", err
		}
		data, err := current.prepareUpdate(in, func() (int64, error) {
			// Внутренняя выборка блокирует сами размещения до подсчёта.
			var count int64
			err := tx.QueryRow(ctx, `SELECT count(*) FROM (
				SELECT test_id FROM test_questions WHERE question_id = $1 ORDER BY test_id FOR SHARE
			) AS placements`, id).Scan(&count)
			return count, err
		})
		if err != nil {
			return "", err
		}
		tag, err := tx.Exec(ctx, `UPDATE questions SET code = $3, title = $4, type = $5, status = $6,
			content = $7, default_points = $8::text::numeric, data = $9 WHERE id = $1 AND revision = $2`,
			id, in.Revision, in.Code, in.Title, in.Type, in.Status, in.Content, string(in.DefaultPoints), data)
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() == 0 {
			return "", errQuestionRevisionConflict
		}
		return id, nil
	})
}
