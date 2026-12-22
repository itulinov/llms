package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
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
	create(context.Context, questionFields, *questionData) (*questionCard, error)
}

func registerQuestions(mux *http.ServeMux, a *authService, store questionStore) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, a.RequireAuth(RequireRole("admin", h)))
	}
	handle("GET "+questionsPath, func(w http.ResponseWriter, r *http.Request) {
		limit, offset, err := pagination(r)
		if err != nil {
			invalidQuestionField("pagination", "Укажите limit от 1 до 100 и неотрицательный offset").writeBadRequest(w)
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if !utf8.ValidString(q) || strings.ContainsRune(q, 0) {
			invalidQuestionField("q", "Некорректная поисковая строка").writeBadRequest(w)
			return
		}
		page, err := store.list(r.Context(), q, limit, offset)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusOK, page)
	})
	handle("GET "+questionsPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !questionUUID.MatchString(id) {
			invalidQuestionField("id", "Требуется полный UUID вопроса").writeBadRequest(w)
			return
		}
		card, err := store.read(r.Context(), id)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusOK, card)
	})
	handle("POST "+questionsPath, func(w http.ResponseWriter, r *http.Request) {
		var in questionInput
		if problem := decodeQuestion(r, &in); problem != nil {
			problem.writeBadRequest(w)
			return
		}
		data, problem := validateQuestion(in)
		if problem != nil {
			problem.writeBadRequest(w)
			return
		}
		card, err := store.create(r.Context(), in.questionFields, data)
		if err != nil {
			writeQuestionError(w, err)
			return
		}
		reply(w, http.StatusCreated, card)
	})
}

func decodeQuestion(r *http.Request, in *questionInput) *questionError {
	var raw json.RawMessage
	if decode(r, &raw) != nil || raw[0] != '{' {
		return invalidQuestionField("body", "Ожидается один объект JSON")
	}
	obj := readQuestionObject(raw, "")
	obj.read("code", &in.Code)
	obj.read("title", &in.Title)
	obj.read("type", &in.Type)
	obj.read("status", &in.Status)
	obj.read("content", &in.Content)
	obj.read("default_points", &in.DefaultPoints)
	obj.read("data", &in.Data)
	if in.Code != nil && strings.TrimSpace(*in.Code) == "" {
		in.Code = nil
	}
	return obj.finish()
}

func writeQuestionError(w http.ResponseWriter, err error) {
	var problem *questionError
	switch {
	case errors.As(err, &problem):
		problem.writeBadRequest(w)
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

func (s pgQuestionStore) list(ctx context.Context, q string, limit, offset int) (questionPage, error) {
	var page questionPage
	if q != "" {
		q = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	}
	err := s.pool.QueryRow(ctx, questionListSQL, q, limit, offset).Scan(&page.Items, &page.Total)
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
	data, problem := parseQuestionData(card.Type, raw)
	if problem != nil {
		return nil, problem
	}
	card.Data = data
	return &card, nil
}

func (s pgQuestionStore) read(ctx context.Context, id string) (*questionCard, error) {
	return scanQuestion(s.pool.QueryRow(ctx, questionCardSQL, id))
}

func (s pgQuestionStore) create(ctx context.Context, fields questionFields, data *questionData) (*questionCard, error) {
	var card *questionCard
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		actor := ctx.Value(userKey{}).(user)
		if _, err := tx.Exec(ctx, "SELECT set_config('lms.actor_login', $1, true)", actor.Login); err != nil {
			return err
		}
		var id string
		err := tx.QueryRow(ctx, `INSERT INTO questions (code, title, type, status, content, default_points, data)
			VALUES ($1, $2, $3, $4, $5, $6::text::numeric, $7) RETURNING id::text`,
			fields.Code, fields.Title, fields.Type, fields.Status, fields.Content, string(fields.DefaultPoints), data).Scan(&id)
		if err != nil {
			return err
		}
		card, err = scanQuestion(tx.QueryRow(ctx, questionCardSQL, id))
		return err
	})
	return card, err
}
