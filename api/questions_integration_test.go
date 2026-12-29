package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// В ответе data оставляем в исходном JSON, чтобы следующий PUT отправлял
// именно то, что получил клиент, включая UUID, null и точные числа.
type savedQuestion struct {
	questionUpdateInput
	ID           string    `json:"id"`
	AnswersCount int       `json:"answers_count"`
	TestsCount   int64     `json:"tests_count"`
	CreatedBy    string    `json:"created_by"`
	UpdatedBy    string    `json:"updated_by"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (q savedQuestion) path() string { return questionsPath + "/" + q.ID }

type questionAdmin struct {
	handler http.Handler
	login   string
	cookie  *http.Cookie
}

func questionAdmins(t *testing.T, ctx context.Context, pool *pgxpool.Pool) (questionAdmin, questionAdmin) {
	t.Helper()
	auth := &authService{store: pgAuthStore{pool}, config: authConfig{origins: map[string]bool{questionOrigin: true}}}
	mux := http.NewServeMux()
	registerQuestions(mux, auth, pgQuestionStore{pool})
	admin := func(login string) questionAdmin {
		t.Helper()
		var id string
		err := pool.QueryRow(ctx, `INSERT INTO accounts(login,password_hash,role)
			VALUES ($1,'unused','admin') RETURNING id::text`, login).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		token := make([]byte, 32)
		if _, err := rand.Read(token); err != nil {
			t.Fatal(err)
		}
		if err := auth.store.create(ctx, id, token, time.Hour); err != nil {
			t.Fatal(err)
		}
		return questionAdmin{auth.csrf(mux), login, &http.Cookie{
			Name: auth.cookieName(), Value: base64.RawURLEncoding.EncodeToString(token),
		}}
	}
	return admin("bank.author"), admin("bank.editor")
}

func testPostgresQuestions(t *testing.T, ctx context.Context, pool *pgxpool.Pool, raw string) {
	author, editor := questionAdmins(t, ctx, pool)
	t.Run("CreateRetry", func(t *testing.T) { testQuestionCreateRetry(t, ctx, pool, author, editor) })
	t.Run("Lifecycle", func(t *testing.T) { testQuestionLifecycle(t, ctx, pool, author, editor) })
	t.Run("Version2", func(t *testing.T) { testQuestionVersion2(t, ctx, pool, author, editor) })
	t.Run("Search", func(t *testing.T) {
		// Поиск проверяет total всего банка независимо от остальных сценариев.
		searchDB := newTestDatabase(t, ctx, raw)
		author, editor := questionAdmins(t, ctx, searchDB)
		testQuestionSearch(t, ctx, author, editor)
	})
	t.Run("SearchV2", func(t *testing.T) {
		searchDB := newTestDatabase(t, ctx, raw)
		author, _ := questionAdmins(t, ctx, searchDB)
		testQuestionSearchV2(t, ctx, searchDB, author)
	})
	t.Run("StoredDocument", func(t *testing.T) { testStoredQuestion(t, ctx, pool, editor) })
	t.Run("StoredConditions", func(t *testing.T) { testStoredConditions(t, ctx, pool, editor) })
	t.Run("Usage", func(t *testing.T) { testQuestionUsage(t, ctx, pool, author) })
	t.Run("ConcurrentEditors", func(t *testing.T) { testQuestionEditors(t, ctx, pool, author, editor) })
	t.Run("ConcurrentPlacements", func(t *testing.T) { testQuestionPlacements(t, ctx, pool, author) })
}

func questionBody(t *testing.T, in any) []byte {
	t.Helper()
	body, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func (a questionAdmin) request(ctx context.Context, method, path string, body []byte) *httptest.ResponseRecorder {
	return a.requestWithKey(ctx, method, path, body, "")
}

func (a questionAdmin) requestWithKey(ctx context.Context, method, path string, body []byte, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", questionOrigin)
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	r.AddCookie(a.cookie)
	w := httptest.NewRecorder()
	a.handler.ServeHTTP(w, r)
	return w
}

func questionResult[T any](t *testing.T, w *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var result T
	if w.Code != status {
		t.Fatalf("ожидался HTTP %d, получен HTTP %d %s", status, w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("разбор ответа %s: %v", w.Body, err)
	}
	return result
}

func (a questionAdmin) create(t *testing.T, ctx context.Context, in questionInput) savedQuestion {
	t.Helper()
	w := a.request(ctx, "POST", questionsPath, questionBody(t, in))
	q := questionResult[savedQuestion](t, w, 201)
	if !questionUUID.MatchString(q.ID) || q.Revision != 1 || q.CreatedBy != a.login || q.UpdatedBy != a.login ||
		q.CreatedAt.IsZero() || q.UpdatedAt.IsZero() || q.TestsCount != 0 {
		t.Fatalf("метаданные нового вопроса: %s", w.Body)
	}
	return q
}

func (a questionAdmin) read(t *testing.T, ctx context.Context, id string) savedQuestion {
	t.Helper()
	return questionResult[savedQuestion](t, a.request(ctx, "GET", questionsPath+"/"+id, nil), 200)
}

func (a questionAdmin) save(t *testing.T, ctx context.Context, q savedQuestion) savedQuestion {
	t.Helper()
	w := a.request(ctx, "PUT", q.path(), questionBody(t, q.questionUpdateInput))
	got := questionResult[savedQuestion](t, w, 200)
	if got.ID != q.ID || got.Revision != q.Revision+1 || got.CreatedBy != q.CreatedBy || got.UpdatedBy != a.login ||
		!got.CreatedAt.Equal(q.CreatedAt) || !got.UpdatedAt.After(q.UpdatedAt) || !reflect.DeepEqual(got.questionFields, q.questionFields) {
		t.Fatalf("ошибка повторного сохранения: %s", w.Body)
	}
	return got
}

func questionSamples() []questionInput {
	const first = `{"id":"` + answerID1 + `","text":"  Берёза\nбелая  ","is_correct":true},`
	samples := []questionInput{
		validationInput(questionMultipleChoice, first+`{"id":"`+answerID2+`","text":"Дуб","is_correct":false}`,
			`,"settings":{"shuffle_answers":true}`),
		validationInput(questionMultipleResponse, first+`{"id":"`+answerID2+`","text":"Осина","is_correct":true}`,
			`,"settings":{"shuffle_answers":false,"max_choices":2}`),
		validationInput(questionGapFill, textElement(answerID1, "  Эталон  с пробелами "),
			`,"grading":{"case_sensitive":true,"trim_spaces":false},
			"feedback":{"correct":"Отлично","incorrect":"Попробуйте ещё"},"comment":"Заметка"`),
		validationInput(questionNumerical, `{"id":"`+answerID1+`","value":-48.670089,"tolerance":0.5},
			{"id":"`+answerID2+`","value":0,"tolerance":0}`, ""),
		validationInput(questionMatchItem, `{"id":"`+answerID1+`","left":{"id":"`+answerID2+`","text":"Казань"},
			"right":{"id":"`+answerID3+`","text":"Россия"}},
			{"id":"c76e5e77-8a94-4da6-ac40-f5183fa08df0",
			"left":{"id":"5512b787-dd5b-4bfc-a0bc-226cb53abb1c","text":"Москва"},
			"right":{"id":"178aecb1-46b9-4ebe-ab89-978749f76b9f","text":"Россия"}}`, ""),
		validationInput(questionOrder, `{"id":"`+answerID1+`","text":"Старт","correct_order":1},
			{"id":"`+answerID2+`","text":"Финиш","correct_order":2}`, ""),
	}
	for i := range samples {
		samples[i].Code = ptr("00077")
		samples[i].DefaultPoints = "9.8765"
	}
	return samples
}

func testQuestionCreateRetry(t *testing.T, ctx context.Context, pool *pgxpool.Pool, author, editor questionAdmin) {
	in := questionSamples()[0]
	in.Title = "Повтор создания после обрыва"
	body := questionBody(t, in)
	post := func(a questionAdmin, key string, b []byte) *httptest.ResponseRecorder {
		return a.requestWithKey(ctx, "POST", questionsPath, b, key)
	}
	// Первая транзакция завершилась, но клиент не получил тело ответа.
	first := questionResult[savedQuestion](t, post(author, answerID1, body), 201)
	retry := questionResult[savedQuestion](t, post(author, strings.ToUpper(answerID1), body), 201)
	var count int
	err := pool.QueryRow(ctx, "SELECT count(*) FROM questions WHERE title=$1", in.Title).Scan(&count)
	if err != nil || count != 1 || !reflect.DeepEqual(first, retry) {
		t.Fatalf("повтор POST: строк %d, UUID %s и %s, ошибка %v", count, first.ID, retry.ID, err)
	}
	checkQuestionHTTPError(t, post(author, "не UUID", body), 400, "question_validation_failed", "Idempotency-Key")
	other := questionResult[savedQuestion](t, post(editor, answerID1, body), 201)
	separate := questionResult[savedQuestion](t, post(author, answerID2, body), 201)
	if first.ID == answerID1 || first.ID == other.ID || first.ID == separate.ID {
		t.Fatal("сервер должен различать учётные записи и отдельные карточки")
	}
	checkConflict := func(b []byte, want savedQuestion) {
		t.Helper()
		conflict := questionResult[questionConflict](t, post(author, answerID1, b), 409)
		if conflict.Code != "question_creation_conflict" || conflict.ID != first.ID {
			t.Fatalf("конфликт создания: %+v", conflict)
		}
		if got := author.read(t, ctx, first.ID); !reflect.DeepEqual(got, want) {
			t.Fatal("повтор POST изменил ранее созданный вопрос")
		}
	}
	in.Title = "Локальные правки после обрыва"
	checkConflict(questionBody(t, in), first)
	// Новая редакция конфликтует даже при тех же значениях полей.
	checkConflict(body, editor.save(t, ctx, first))

	// Повтор может прийти ещё до получения результата первого запроса.
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { results <- post(author, answerID3, []byte(draftRequest)) }()
	}
	left, right := <-results, <-results
	draft := questionResult[savedQuestion](t, left, 201)
	duplicate := questionResult[savedQuestion](t, right, 201)
	if draft.Revision != 1 || draft.Code != nil || !reflect.DeepEqual(draft, duplicate) {
		t.Fatal("параллельное создание черновика вернуло разные карточки или изменило редакцию")
	}
}

func testQuestionLifecycle(t *testing.T, ctx context.Context, pool *pgxpool.Pool, author, editor questionAdmin) {
	for _, sample := range questionSamples() {
		t.Run(string(sample.Type), func(t *testing.T) {
			checkData := func(q savedQuestion, original json.RawMessage) {
				t.Helper()
				var matches bool
				// @> допускает добавленные значения по умолчанию. Массив ответов
				// сравниваем отдельно, с учётом порядка и всех полей.
				err := pool.QueryRow(ctx, `SELECT data @> $2::jsonb AND data = $3::jsonb
					AND data->'answers' = $2::jsonb->'answers'
					AND jsonb_array_length(data->'answers') = $4 AND code = '00077'
					FROM questions WHERE id = $1`, q.ID, original, q.Data, q.AnswersCount).Scan(&matches)
				if err != nil || !matches {
					t.Fatalf("изменились данные %s: %s, %v", q.Status, q.Data, err)
				}
			}
			draft := sample
			draft.Status, draft.Content, draft.Data = questionDraft, nil, json.RawMessage(`{"schema_version":1}`)
			q := author.create(t, ctx, draft)
			if !reflect.DeepEqual(q.questionFields, draft.questionFields) || q.AnswersCount != 0 {
				t.Fatalf("неполный черновик: %+v", q)
			}
			q = editor.save(t, ctx, q)
			if sample.Type == questionNumerical {
				blank := validationInput(questionNumerical, `{"id":"`+answerID1+`","value":null,"tolerance":null}`, "")
				q.Data = blank.Data
				q = editor.save(t, ctx, q)
				checkData(q, blank.Data)
			}
			q.Status = questionActive
			w := editor.request(ctx, "PUT", q.path(), questionBody(t, q.questionUpdateInput))
			checkQuestionHTTPError(t, w, 400, "question_validation_failed", "content")

			q.questionInput = sample
			for _, status := range []questionStatus{questionActive, questionArchive, questionActive} {
				q.Status = status
				q = editor.save(t, ctx, q)
				if got := author.read(t, ctx, q.ID); !reflect.DeepEqual(got, q) {
					t.Fatalf("GET после PUT %s: %+v", status, got)
				}
				checkData(q, sample.Data)
				if status == questionArchive {
					// Восстановление требует полной проверки даже при заполненной формулировке.
					invalid := q.questionUpdateInput
					invalid.Status = questionActive
					invalid.Data = json.RawMessage(`{"schema_version":1,"answers":[]}`)
					w := author.request(ctx, "PUT", q.path(), questionBody(t, invalid))
					checkQuestionHTTPError(t, w, 400, "question_validation_failed", "data.answers")
					if got := editor.read(t, ctx, q.ID); !reflect.DeepEqual(got, q) {
						t.Fatalf("отклонённое восстановление изменило архивный вопрос: %+v", got)
					}
				}
			}
		})
	}
}

func testQuestionVersion2(t *testing.T, ctx context.Context, pool *pgxpool.Pool, author, editor questionAdmin) {
	in := questionWithData(questionGapFill, gapDocumentV2)
	post := func(in questionInput) *httptest.ResponseRecorder {
		t.Helper()
		return author.requestWithKey(ctx, "POST", questionsPath, questionBody(t, in), "a6ca7360-0988-4502-aa53-03155fde1153")
	}
	q := questionResult[savedQuestion](t, post(in), 201)
	checkQuestionJSON(t, q.Data, gapDocumentV2)
	if q.Revision != 1 || q.CreatedBy != author.login || !reflect.DeepEqual(q, questionResult[savedQuestion](t, post(in), 201)) {
		t.Fatal("Повтор создания изменил карточку версии 2")
	}
	changed := in
	changed.Data = bytes.Replace(in.Data, []byte("оглавлением"), []byte("указателем"), 1)
	conflict := questionResult[questionConflict](t, post(changed), 409)
	if conflict.Code != "question_creation_conflict" || conflict.ID != q.ID {
		t.Fatalf("Изменение только подсказки не вызвало ожидаемый конфликт: %+v", conflict)
	}
	if got := editor.read(t, ctx, q.ID); !reflect.DeepEqual(got, q) {
		t.Fatal("Повтор POST с другой подсказкой изменил исходный вопрос")
	}

	q.Title = "Новое название"
	q = editor.save(t, ctx, q)
	checkQuestionJSON(t, q.Data, gapDocumentV2)
	q.Type, q.Data = questionNumerical, json.RawMessage(numericDocumentV2)
	q = editor.save(t, ctx, q)
	checkQuestionJSON(t, q.Data, numericDocumentV2)
	old := q.questionUpdateInput
	old.Data = validationInput(questionNumerical, `{"id":"`+answerID1+`","value":-50,"tolerance":0.000007}`, "").Data
	w := author.request(ctx, "PUT", q.path(), questionBody(t, old))
	checkQuestionHTTPError(t, w, 400, "question_validation_failed", "data.schema_version")
	if got := author.read(t, ctx, q.ID); !reflect.DeepEqual(got, q) {
		t.Fatal("Попытка понижения версии изменила вопрос")
	}
	var matches bool
	err := pool.QueryRow(ctx, `SELECT data = $2::jsonb AND revision = $3 AND created_by = $4 AND updated_by = $5
		FROM questions WHERE id = $1`, q.ID, numericDocumentV2, q.Revision, author.login, editor.login).Scan(&matches)
	if err != nil || !matches {
		t.Fatalf("В БД изменились условия, редакция или авторство: %v", err)
	}
}

func testStoredQuestion(t *testing.T, ctx context.Context, pool *pgxpool.Pool, editor questionAdmin) {
	in := validationInput(questionGapFill, textElement(answerID1, "Ответ"), "")
	in.Code = ptr(" ")
	q := editor.create(t, ctx, in)
	if q.Code != nil {
		t.Fatal("пустой код не преобразован в NULL")
	}
	const future = `{"schema_version":3,"future":"сохранить"}`
	if err := pool.QueryRow(ctx, `UPDATE questions SET data=$2 WHERE id=$1 AND code IS NULL RETURNING revision`,
		q.ID, future).Scan(&q.Revision); err != nil {
		t.Fatal(err)
	}
	body := questionBody(t, q.questionUpdateInput)
	checkQuestionHTTPError(t, editor.request(ctx, "GET", q.path(), nil), 400, "question_unsupported_schema_version", "data.schema_version")
	checkQuestionHTTPError(t, editor.request(ctx, "PUT", q.path(), body), 400, "question_unsupported_schema_version", "data.schema_version")
	q.Data = json.RawMessage(gapDocumentV2)
	w := editor.request(ctx, "PUT", q.path(), questionBody(t, q.questionUpdateInput))
	checkQuestionHTTPError(t, w, 400, "question_unsupported_schema_version", "data.schema_version")
	var unchanged bool
	if err := pool.QueryRow(ctx, `SELECT data=$2::jsonb AND revision=$3 FROM questions WHERE id=$1`,
		q.ID, future, q.Revision).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("несовместимый документ перезаписан: %v", err)
	}
	for _, path := range []string{questionURL, questionURL + "/tests"} {
		checkQuestionHTTPError(t, editor.request(ctx, "GET", path, nil), 404, "question_not_found", "id")
	}
	checkQuestionHTTPError(t, editor.request(ctx, "PUT", questionURL, body), 404, "question_not_found", "id")
}

func testStoredConditions(t *testing.T, ctx context.Context, pool *pgxpool.Pool, editor questionAdmin) {
	for _, tc := range []struct {
		kind                 questionType
		document, key, field string
	}{
		{questionNumerical, numericDocumentV2, "upper_bound", "data.answers[0].upper_bound"},
		{questionGapFill, gapDocumentV2, "text", "data.answers[0].text"},
	} {
		q := editor.create(t, ctx, questionWithData(tc.kind, tc.document))
		var damaged json.RawMessage
		err := pool.QueryRow(ctx, `UPDATE questions SET data = data #- ARRAY['answers','0',$2]
			WHERE id=$1 RETURNING revision, data`, q.ID, tc.key).Scan(&q.Revision, &damaged)
		if err != nil {
			t.Fatal(err)
		}
		checkQuestionHTTPError(t, editor.request(ctx, "GET", q.path(), nil), 400, "question_validation_failed", tc.field)
		// Входной документ корректен. Даже смена статуса не должна позволить
		// перезаписать повреждённые условия сохранённой активной редакции.
		q.Status = questionDraft
		body := questionBody(t, q.questionUpdateInput)
		checkQuestionHTTPError(t, editor.request(ctx, "PUT", q.path(), body), 400, "question_validation_failed", tc.field)
		var unchanged bool
		err = pool.QueryRow(ctx, `SELECT data=$2::jsonb AND revision=$3 AND status='active'
			FROM questions WHERE id=$1`, q.ID, damaged, q.Revision).Scan(&unchanged)
		if err != nil || !unchanged {
			t.Fatalf("изменился повреждённый документ: %v", err)
		}
		q.Data = damaged
		draft := editor.create(t, ctx, q.questionInput)
		editor.save(t, ctx, editor.read(t, ctx, draft.ID))
	}
}

func testQuestionSearch(t *testing.T, ctx context.Context, author, editor questionAdmin) {
	// У двух заголовков одинаковый lower(title). Порядок пары определяет UUID.
	titles := []string{"Zulu", "alpha", "ALPHA", "Beta", "Echo", "Charlie"}
	var items []questionListItem
	for i, in := range questionSamples() {
		in.Title = titles[i]
		if in.Type == questionGapFill {
			in.Content = ptr("Вопрос со знаками % _ \\ и апострофом '")
		}
		q := author.create(t, ctx, in)
		if i == 0 {
			q.Status = questionDraft
			q = editor.save(t, ctx, q)
		}
		if i == 1 {
			q.Status = questionArchive
			q = author.save(t, ctx, q)
		}
		items = append(items, questionListItem{q.ID, in.Title, in.Type, q.Status})
	}
	pair := slices.Clone(items[1:3])
	if pair[0].ID > pair[1].ID {
		pair[0], pair[1] = pair[1], pair[0]
	}
	all := append(pair, items[3], items[5], items[4], items[0])
	check := func(query string, limit, offset, total int, want []questionListItem) {
		t.Helper()
		path := fmt.Sprintf("%s?q=%s&limit=%d&offset=%d", questionsPath, url.QueryEscape(query), limit, offset)
		got := questionResult[questionPage](t, editor.request(ctx, "GET", path, nil), 200)
		if got.Total != int64(total) || got.Items == nil || !slices.Equal(got.Items, want) {
			t.Errorf("%s: получено %+v, ожидалось %d, %+v", path, got, total, want)
		}
	}
	for i, queries := range [][]string{
		{"Единственный выбор", "Дуб", "Черновик", "bank.editor", "zULu"},
		{"Множественный выбор", "Осина", "Архивный"},
		{"Текстовый ввод", "Равно", "Эталон  с пробелами", "Вопрос со знаками", "Отлично", "Попробуйте ещё", "Заметка", "%", "_", `\`, "'"},
		{"Цифровой ввод", "С допустимой погрешностью", "-48.670089", "-48,670089", "0.5", "0,5"},
		{"Соответствие", "Казань", "Москва", "Россия"},
		{"Ранжирование", "Старт", "Финиш"},
	} {
		for _, query := range queries {
			check(query, 50, 0, 1, items[i:i+1])
		}
	}
	for _, query := range []string{"", "00077", "bank.author", "9.8765", "9,8765"} {
		check(query, 50, 0, 6, all)
	}
	check("Активный", 50, 0, 4, []questionListItem{items[2], items[3], items[5], items[4]})
	check("00077", 1, 0, 6, all[:1])
	check("00077", 3, 1, 6, all[1:4])
	check("00077", 3, 4, 6, all[4:])
	check("00077", 3, 9, 6, nil)
	// 1 и 2 встречаются только в служебных значениях (версия, редакция,
	// порядок, max_choices), UUID и датах, но не в поисковых полях.
	for _, query := range []string{items[0].ID, answerID1, answerID3, "schema_version", "answers", "is_correct",
		"shuffle_answers", "max_choices", "correct_order", "case_sensitive", "trim_spaces", "true", "false",
		"multiple_choice", "draft", "revision", "1", "2", "' OR 'x'='x"} {
		check(query, 50, 0, 0, nil)
	}
}

func testQuestionSearchV2(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	builder := admin
	builder.handler = builderHandler(pgTestStore{pool}, pgAuthStore{pool})
	create := func(title string, in questionInput) questionListItem {
		t.Helper()
		in.Title = title
		q := admin.create(t, ctx, in)
		return questionListItem{q.ID, q.Title, q.Type, q.Status}
	}
	gap := create("A", questionWithData(questionGapFill, gapDocumentV2))
	number := create("B", questionWithData(questionNumerical, numericDocumentV2))
	comparison := func(title, operator string) questionListItem {
		return create(title, validationInputV2(questionNumerical,
			`{"id":"`+answerID1+`","operator":"`+operator+`","value":42}`, ""))
	}
	eq, gt, lt := comparison("C", "eq"), comparison("D", "gt"), comparison("E", "lt")
	gte, lte := comparison("F", "gte"), comparison("G", "lte")

	check := func(query string, want ...questionListItem) {
		t.Helper()
		filter := "?q=" + url.QueryEscape(query)
		page := questionPage{Items: append([]questionListItem{}, want...), Total: int64(len(want))}
		w := admin.request(ctx, "GET", questionsPath+filter, nil)
		checkQuestionResponse(t, w, 200, string(questionBody(t, page)))
		// В конструкторе по этому же запросу нельзя найти сведения из data.
		w = builder.request(ctx, "GET", optionsPath+filter, nil)
		checkQuestionResponse(t, w, 200, `{"items":[],"total":0}`)
	}
	for _, query := range []string{"Сверьтесь\nс оглавлением", "в ПРЕДИСЛОВИИ", "73", "481", "Содержит", "Книг\nдля"} {
		check(query, gap)
	}
	for _, query := range []string{"В диапазоне", "С допустимой погрешностью", "-24.560001", "-24,560001",
		"999999999.999999", "999999999,999999", "0.000007", "0,000007"} {
		check(query, number)
	}
	check("Равно", gap, eq, gte, lte)
	check("Больше", gt, gte)
	check("Меньше", lt, lte)
	check("Больше или равно", gte)
	check("Меньше или равно", lte)
	for _, query := range []string{answerID1, "operator", "contains", "range", "tolerance", "upper_bound",
		"max_attempts", "time_limit_seconds", "hint", "explanation", "case_sensitive", "false"} {
		check(query)
	}

	// После блокировки учётной записи та же сессия не даёт искать или читать эталоны.
	if _, err := pool.Exec(ctx, "UPDATE accounts SET is_active=false WHERE login=$1", admin.login); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{questionsPath + "?q=481", questionsPath + "/" + gap.ID} {
		if w := admin.request(ctx, "GET", path, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("Заблокированная учётная запись получила HTTP %d для %s", w.Code, path)
		}
	}
}

func newQuestionTest(t *testing.T, ctx context.Context, pool *pgxpool.Pool, code, name, status string) questionUsageItem {
	t.Helper()
	item := questionUsageItem{Code: &code, Name: name, Status: status, SectionName: "Раздел " + status}
	err := pool.QueryRow(ctx, `INSERT INTO tests(code,name,status,passing_percent)
		VALUES ($1,$2,$3,80) RETURNING id::text`, code, name, status).Scan(&item.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, `INSERT INTO test_sections(test_id,code,name,sort_order)
		VALUES ($1,$2,$3,1) RETURNING id::text`, item.ID, "section-"+status, item.SectionName).Scan(&item.SectionID)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

const insertPlacement = `INSERT INTO test_questions(test_id,section_id,question_id,sort_order,points)
	VALUES ($1,$2,$3,1,$4::text::numeric)`

func testQuestionUsage(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	in := validationInput(questionGapFill, textElement(answerID1, "Столица"), "")
	in.DefaultPoints = "1.2345"
	q := admin.create(t, ctx, in)
	checkUsage := func(query string, limit, offset, total int, want []questionUsageItem) {
		t.Helper()
		path := fmt.Sprintf("%s/tests?q=%s&limit=%d&offset=%d", q.path(), url.QueryEscape(query), limit, offset)
		got := questionResult[questionUsagePage](t, admin.request(ctx, "GET", path, nil), 200)
		if got.Total != int64(total) || got.Items == nil || !reflect.DeepEqual(got.Items, want) {
			t.Fatalf("%s: получено %+v, ожидалось %d, %+v", path, got, total, want)
		}
	}
	checkUsage("", 50, 0, 0, []questionUsageItem{})
	tests := []questionUsageItem{
		newQuestionTest(t, ctx, pool, "T-A", "алгебра", "active"),
		newQuestionTest(t, ctx, pool, "T_B", "Биология", "closed"),
		newQuestionTest(t, ctx, pool, "T%B", "География", "archive"),
		newQuestionTest(t, ctx, pool, "T-D", "Химия", "draft"),
	}
	for i := range tests {
		item := &tests[i]
		var override *string
		item.Points, item.PointsSource = in.DefaultPoints, "question"
		if i == 1 {
			override = ptr("7.4321")
			item.Points, item.PointsSource = questionPoints(*override), "test"
		}
		if _, err := pool.Exec(ctx, insertPlacement, item.ID, item.SectionID, q.ID, override); err != nil {
			t.Fatal(err)
		}
	}
	q = admin.read(t, ctx, q.ID)
	if q.TestsCount != 4 {
		t.Fatalf("число тестов в карточке: %d", q.TestsCount)
	}
	checkUsage("", 50, 0, 4, tests)
	checkUsage("раздел", 2, 1, 4, tests[1:3])
	checkUsage("", 1, 4, 4, []questionUsageItem{})
	for _, query := range []string{"T_B", "биология", "section-closed", "РАЗДЕЛ closed"} {
		checkUsage(query, 50, 0, 1, tests[1:2])
	}
	checkUsage("%", 50, 0, 1, tests[2:3])

	// В публикацию попадают редакция вопроса, эталоны и баллы на момент выдачи.
	testID := tests[0].ID
	var versionID string
	err := pool.QueryRow(ctx, `INSERT INTO test_versions(test_id,version,source_revision,published_by,published_by_login,data)
		SELECT t.id,1,t.revision,a.id,a.login,jsonb_build_object('schema_version',1,'grading_engine_version',1,
			'test',jsonb_build_object('id',t.id,'name',t.name),'sections',jsonb_build_array(
				jsonb_build_object('id',i.section_id,'items',jsonb_build_array(jsonb_build_object(
					'id',i.id,'question_id',q.id,'question_revision',q.revision,'data',q.data,
					'points',coalesce(i.points,q.default_points))))))
		FROM tests t JOIN test_questions i ON i.test_id=t.id JOIN questions q ON q.id=i.question_id
		JOIN accounts a ON a.login=$2 WHERE t.id=$1 RETURNING id::text`, testID, admin.login).Scan(&versionID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `WITH person AS (INSERT INTO collaborators(lastname) VALUES ('Ученик') RETURNING id)
		INSERT INTO test_assignments(test_id,test_version_id,collaborator_id,source_type,creation_method,assignment_key)
		SELECT $1,$2,id,'manual','manual','bank-assignment' FROM person`, testID, versionID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var result string
		err := pool.QueryRow(ctx, `SELECT jsonb_build_array(to_jsonb(v),to_jsonb(a))::text
			FROM test_versions v JOIN test_assignments a ON a.test_version_id=v.id
			WHERE a.assignment_key='bank-assignment'`).Scan(&result)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := snapshot()
	checkPublication := func(publishable, changed, archived bool) {
		t.Helper()
		var canPublish, hasChanges, hasArchive, unpublished bool
		err := pool.QueryRow(ctx, `SELECT can_publish,has_changed_questions,has_archived_questions,has_unpublished_changes
			FROM v_tests WHERE id=$1`, testID).Scan(&canPublish, &hasChanges, &hasArchive, &unpublished)
		if err != nil || canPublish != publishable || hasChanges != changed || hasArchive != archived || unpublished {
			t.Fatalf("v_tests: публикация=%t, изменения вопросов=%t, архив=%t, изменения теста=%t, %v",
				canPublish, hasChanges, hasArchive, unpublished, err)
		}
		if snapshot() != before {
			t.Fatal("изменилась публикация или назначение теста")
		}
	}
	checkPublication(true, false, false)
	q.DefaultPoints = "6.7891"
	q.Data = json.RawMessage(gapDocumentV2)
	q = admin.save(t, ctx, q)
	checkQuestionJSON(t, q.Data, gapDocumentV2)
	for i := range tests {
		if tests[i].PointsSource == "question" {
			tests[i].Points = q.DefaultPoints
		}
	}
	checkUsage("", 50, 0, 4, tests)
	checkPublication(true, true, false)
	for _, status := range []questionStatus{questionArchive, questionDraft} {
		q.Status = status
		w := admin.request(ctx, "PUT", q.path(), questionBody(t, q.questionUpdateInput))
		checkConfirmation(t, w, 4)
		current := admin.read(t, ctx, q.ID)
		if current.Revision != q.Revision || current.Status != questionActive {
			t.Fatalf("статус изменён без подтверждения: %+v", current)
		}
		q.Confirmation = &questionConfirmation{TestsCount: 4}
		q = admin.save(t, ctx, q)
		checkQuestionJSON(t, q.Data, gapDocumentV2)
		checkPublication(false, true, status == questionArchive)
		checkUsage("", 50, 0, 4, tests)
		q.Status = questionActive
		q = admin.save(t, ctx, q)
		checkPublication(true, true, false)
	}
}

func checkConfirmation(t *testing.T, w *httptest.ResponseRecorder, count int64) {
	t.Helper()
	conflict := questionResult[questionConflict](t, w, 409)
	if conflict.Code != "question_status_confirmation_required" || conflict.TestsCount != count {
		t.Fatalf("ожидалось подтверждение для %d тестов, получено %s", count, w.Body)
	}
}

type questionEdit struct {
	admin questionAdmin
	q     savedQuestion
}

func blockedQuestionEdits(t *testing.T, ctx context.Context, pool *pgxpool.Pool, stmt string, args []any, edits ...questionEdit) []*httptest.ResponseRecorder {
	t.Helper()
	requests := make([]func(context.Context) *httptest.ResponseRecorder, len(edits))
	for i, edit := range edits {
		body := questionBody(t, edit.q.questionUpdateInput)
		requests[i] = func(ctx context.Context) *httptest.ResponseRecorder {
			return edit.admin.request(ctx, "PUT", edit.q.path(), body)
		}
	}
	return blockedRequests(t, ctx, pool, stmt, args, requests...)
}

// Фиксируем отдельную транзакцию только после того, как все запросы ждут
// блокировку в PostgreSQL. Второй редактор может ждать первого в очереди.
func blockedRequests(t *testing.T, ctx context.Context, pool *pgxpool.Pool, stmt string, args []any, requests ...func(context.Context) *httptest.ResponseRecorder) []*httptest.ResponseRecorder {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	tag, err := tx.Exec(ctx, stmt, args...)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("подготовка конкурирующей транзакции: %s, %v", tag, err)
	}

	done := make(chan *httptest.ResponseRecorder, len(requests))
	for _, request := range requests {
		go func() { done <- request(ctx) }()
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var n int
		err := tx.QueryRow(ctx, `WITH waiting AS (
				SELECT pid, pg_blocking_pids(pid) AS blockers FROM pg_locks WHERE NOT granted
			)
			SELECT count(DISTINCT pid) FROM waiting WHERE pg_backend_pid() = ANY(blockers)
				OR blockers && ARRAY(SELECT pid FROM waiting WHERE pg_backend_pid() = ANY(blockers))`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		if n == len(requests) {
			break
		}
		select {
		case w := <-done:
			t.Fatalf("Запрос завершился до освобождения блокировки: HTTP %d %s", w.Code, w.Body)
		case <-ctx.Done():
			t.Fatalf("блокировку ожидают %d из %d запросов: %v", n, len(requests), ctx.Err())
		case <-ticker.C:
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	results := make([]*httptest.ResponseRecorder, len(requests))
	for i := range results {
		select {
		case results[i] = <-done:
		case <-ctx.Done():
			t.Fatal("Запрос не завершился после снятия блокировки", ctx.Err())
		}
	}
	return results
}

func testQuestionEditors(t *testing.T, ctx context.Context, pool *pgxpool.Pool, author, editor questionAdmin) {
	first := author.create(t, ctx, validationInput(questionGapFill, textElement(answerID1, "Ответ"), ""))
	second := editor.read(t, ctx, first.ID)
	first.Title, second.Title = author.login, editor.login
	second.Data = json.RawMessage(gapDocumentV2)
	results := blockedQuestionEdits(t, ctx, pool, "SELECT id FROM questions WHERE id=$1 FOR UPDATE", []any{first.ID},
		questionEdit{author, first}, questionEdit{editor, second})
	ok, failed := results[0], results[1]
	if ok.Code != 200 {
		ok, failed = failed, ok
	}
	winner := questionResult[savedQuestion](t, ok, 200)
	conflict := questionResult[questionConflict](t, failed, 409)
	if conflict.Code != "question_revision_conflict" || winner.Revision != first.Revision+1 ||
		(winner.Title != first.Title && winner.Title != second.Title) || winner.Title != winner.UpdatedBy ||
		!reflect.DeepEqual(author.read(t, ctx, first.ID), winner) {
		t.Fatalf("результаты одновременного редактирования: %s, %s", ok.Body, failed.Body)
	}
	want := first.Data
	if winner.UpdatedBy == editor.login {
		want = second.Data
	}
	checkQuestionJSON(t, winner.Data, string(want))
}

func testQuestionPlacements(t *testing.T, ctx context.Context, pool *pgxpool.Pool, admin questionAdmin) {
	in := validationInput(questionGapFill, textElement(answerID1, "Эталон"), "")
	q := admin.create(t, ctx, in)
	other := admin.create(t, ctx, in)
	first := newQuestionTest(t, ctx, pool, "P-A", "Первый", "active")
	second := newQuestionTest(t, ctx, pool, "P-B", "Второй", "draft")
	if _, err := pool.Exec(ctx, insertPlacement, first.ID, first.SectionID, q.ID, nil); err != nil {
		t.Fatal(err)
	}

	q.Status = questionArchive
	checkConfirmation(t, admin.request(ctx, "PUT", q.path(), questionBody(t, q.questionUpdateInput)), 1)
	confirm := func(count int64, stmt string, args ...any) *httptest.ResponseRecorder {
		t.Helper()
		q.Confirmation = &questionConfirmation{TestsCount: count}
		return blockedQuestionEdits(t, ctx, pool, stmt, args, questionEdit{admin, q})[0]
	}
	checkActive := func(count int64) {
		t.Helper()
		current := admin.read(t, ctx, q.ID)
		if current.Status != questionActive || current.Revision != q.Revision || current.TestsCount != count {
			t.Fatalf("после конфликта подтверждения: %+v", current)
		}
	}
	// Вставка удерживает ключ вопроса через FK, замена и удаление —
	// строку размещения, которую PUT должен прочитать с FOR SHARE.
	checkConfirmation(t, confirm(1, insertPlacement, second.ID, second.SectionID, q.ID, nil), 2)
	checkActive(2)
	checkConfirmation(t, confirm(2, "UPDATE test_questions SET question_id=$2 WHERE test_id=$1", second.ID, other.ID), 1)
	checkActive(1)
	if admin.read(t, ctx, other.ID).TestsCount != 1 {
		t.Fatal("размещение не перешло к другому вопросу")
	}
	w := confirm(1, "DELETE FROM test_questions WHERE test_id=$1", first.ID)
	archived := questionResult[savedQuestion](t, w, 200)
	if archived.Status != questionArchive || archived.Revision != q.Revision+1 || archived.TestsCount != 0 ||
		!reflect.DeepEqual(admin.read(t, ctx, q.ID), archived) {
		t.Fatalf("после удаления последнего размещения: %s", w.Body)
	}

	// Подтверждается количество, даже если за время диалога сменился сам тест.
	archived.Status = questionActive
	q = admin.save(t, ctx, archived)
	if _, err := pool.Exec(ctx, insertPlacement, first.ID, first.SectionID, q.ID, nil); err != nil {
		t.Fatal(err)
	}
	q.Status = questionDraft
	checkConfirmation(t, admin.request(ctx, "PUT", q.path(), questionBody(t, q.questionUpdateInput)), 1)
	third := newQuestionTest(t, ctx, pool, "P-C", "Третий", "draft")
	w = confirm(1, `WITH removed AS (
			DELETE FROM test_questions WHERE test_id=$1 RETURNING question_id, sort_order
		)
		INSERT INTO test_questions(test_id,section_id,question_id,sort_order)
		SELECT $2,$3,question_id,sort_order FROM removed`, first.ID, third.ID, third.SectionID)
	draft := questionResult[savedQuestion](t, w, 200)
	if draft.Status != questionDraft || draft.Revision != q.Revision+1 || draft.TestsCount != 1 {
		t.Fatalf("после смены теста с сохранением количества размещений: %s", w.Body)
	}
	usage := questionResult[questionUsagePage](t, admin.request(ctx, "GET", q.path()+"/tests", nil), 200)
	if len(usage.Items) != 1 || usage.Items[0].ID != third.ID {
		t.Fatalf("ожидалось размещение только в третьем тесте: %+v", usage)
	}
}
