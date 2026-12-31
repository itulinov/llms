package main

// Поиск только по JSON-значениям: ключи, пароли и сессии не входят в документ.
func cardSearch(document, parameter string) string {
	return `EXISTS (SELECT FROM jsonb_path_query((` + document + `), 'strict $.** ? (@.type() != "object" && @.type() != "array")') AS search_leaf(value) WHERE (value #>> '{}') ILIKE ` + parameter + ` ESCAPE '\' OR (CASE WHEN (value #>> '{}') ~ '^\d{4}-\d{2}-\d{2}' THEN substring(value #>> '{}' FROM 9 FOR 2)||'.'||substring(value #>> '{}' FROM 6 FOR 2)||'.'||substring(value #>> '{}' FROM 1 FOR 4) WHEN value='true'::jsonb THEN 'да' WHEN value='false'::jsonb THEN 'нет' ELSE '' END) ILIKE ` + parameter + ` ESCAPE '\')`
}

const employeeSearchDocument = `to_jsonb(c) || jsonb_build_object('employment_label',CASE WHEN c.is_dismiss THEN 'Уволен' ELSE 'Работает' END,'cost_center',(SELECT name FROM cost_centers WHERE id=c.cost_center_id),'account',(SELECT jsonb_build_object('id',a.id,'login',a.login,'role',a.role,'role_label','Администратор','state',CASE WHEN a.is_active THEN 'Активна' ELSE 'Заблокирована' END,'is_active',a.is_active) FROM accounts a WHERE a.collaborator_id=c.id),'positions',(SELECT coalesce(jsonb_agg(to_jsonb(p)||jsonb_build_object('subdivision',s.name,'org_id',o.id,'org',o.name,'common',pc.name)), '[]'::jsonb) FROM positions p JOIN subdivisions s ON s.id=p.subdivision_id JOIN orgs o ON o.id=s.org_id LEFT JOIN position_commons pc ON pc.id=p.position_common_id WHERE p.collaborator_id=c.id))`

func structureSearchDocument(table string) string {
	base := `to_jsonb(t)`
	if table != "orgs" {
		base += ` || jsonb_build_object('status_label',CASE t.status WHEN 'active' THEN 'Действует Активна' WHEN 'plan' THEN 'План' WHEN 'archive' THEN 'Архив' WHEN 'project' THEN 'Проект' WHEN 'close' THEN 'Закрыто' WHEN 'cancel' THEN 'Отменено' ELSE '' END)`
	}
	switch table {
	case "subdivisions":
		base += ` || jsonb_build_object('org',(SELECT name FROM orgs WHERE id=t.org_id),'parent',(SELECT name FROM subdivisions WHERE id=t.parent_id),'cost_center',(SELECT name FROM cost_centers WHERE id=t.cost_center_id))`
	case "positions":
		base += ` || jsonb_build_object('employee',(SELECT fullname FROM collaborators WHERE id=t.collaborator_id),'subdivision',(SELECT name FROM subdivisions WHERE id=t.subdivision_id),'org_id',(SELECT org_id FROM subdivisions WHERE id=t.subdivision_id),'org',(SELECT o.name FROM orgs o JOIN subdivisions s ON s.org_id=o.id WHERE s.id=t.subdivision_id),'common',(SELECT name FROM position_commons WHERE id=t.position_common_id),'occupancy',CASE WHEN t.collaborator_id IS NULL THEN 'Вакантна Вакантная' ELSE 'Занята' END)`
	}
	return base
}

// В конструкторе ищем только по полям списков. Эталоны и настройки
// проверки из questions.data остаются доступны только в банке вопросов.
const testSearchDocument = `jsonb_build_array(
	v.code, v.name,
	CASE v.status
		WHEN 'draft' THEN 'Черновик'
		WHEN 'active' THEN 'Активный'
		WHEN 'closed' THEN 'Закрытый'
		WHEN 'archive' THEN 'Архивный'
	END,
	v.sections_count, v.questions_count, v.selected_questions_count,
	CASE v.passing_mode
		WHEN 'none' THEN 'Без общего порога'
		WHEN 'percent' THEN 'В процентах'
		WHEN 'points' THEN 'В баллах'
	END,
	CASE WHEN v.passing_mode IN ('percent','points') AND v.passing_percent IS NULL
		AND v.passing_points IS NULL THEN 'Не задан' END,
	trim_scale(v.passing_percent)::text, replace(trim_scale(v.passing_percent)::text, '.', ','),
	trim_scale(v.passing_points)::text, replace(trim_scale(v.passing_points)::text, '.', ','),
	v.published_version, v.published_at
)`

const questionOptionSearchDocument = `jsonb_build_array(
	v.code, v.title,
	CASE v.type
		WHEN 'multiple_choice' THEN 'Единственный выбор'
		WHEN 'multiple_response' THEN 'Множественный выбор'
		WHEN 'gap_fill' THEN 'Текстовый ввод'
		WHEN 'numerical_fill_in_blank' THEN 'Цифровой ввод'
		WHEN 'match_item' THEN 'Соответствие'
		WHEN 'order' THEN 'Ранжирование'
	END,
	CASE v.status
		WHEN 'draft' THEN 'Черновик'
		WHEN 'active' THEN 'Активный'
		WHEN 'archive' THEN 'Архивный'
	END,
	trim_scale(v.default_points)::text, replace(trim_scale(v.default_points)::text, '.', ',')
)`

// В первой версии условия неявные. В поиске используем только названия
// применимых операторов, без внутренних кодов.
const questionOperatorLabels = `CASE
	WHEN q.data->>'schema_version' = '1' AND v.answers_count > 0 THEN
		CASE v.type
			WHEN 'gap_fill' THEN to_jsonb('Равно'::text)
			WHEN 'numerical_fill_in_blank' THEN to_jsonb('С допустимой погрешностью'::text)
		END
	WHEN q.data->>'schema_version' = '2' AND v.type IN ('gap_fill', 'numerical_fill_in_blank') THEN (
		SELECT jsonb_agg(CASE v.type
			WHEN 'gap_fill' THEN CASE a->>'operator'
				WHEN 'eq' THEN 'Равно'
				WHEN 'contains' THEN 'Содержит'
			END
			WHEN 'numerical_fill_in_blank' THEN CASE a->>'operator'
				WHEN 'eq' THEN 'Равно'
				WHEN 'gt' THEN 'Больше'
				WHEN 'lt' THEN 'Меньше'
				WHEN 'gte' THEN 'Больше или равно'
				WHEN 'lte' THEN 'Меньше или равно'
				WHEN 'range' THEN 'В диапазоне'
				WHEN 'tolerance' THEN 'С допустимой погрешностью'
			END
		END)
		FROM jsonb_array_elements(q.data->'answers') AS a)
END`

// Проверки типов не дают вложенному объекту из несовместимой версии
// документа попасть в поиск.
const questionSearchDocument = `jsonb_build_array(
	` + questionOptionSearchDocument + `,
	q.content, v.created_by, v.updated_by,
	` + questionOperatorLabels + `,
	CASE WHEN q.data->>'schema_version' = '2' THEN jsonb_build_array(
		jsonb_path_query_array(q.data, '$.hint ? (@.type() == "string")'),
		jsonb_path_query_array(q.data, '$.feedback.explanation ? (@.type() == "string")'),
		jsonb_path_query_array(q.data, '$.settings.max_attempts ? (@.type() == "number")'),
		jsonb_path_query_array(q.data, '$.settings.time_limit_seconds ? (@.type() == "number")')
	) END,
	jsonb_path_query_array(q.data, '$.feedback.correct ? (@.type() == "string")'),
	jsonb_path_query_array(q.data, '$.feedback.incorrect ? (@.type() == "string")'),
	jsonb_path_query_array(q.data, '$.comment ? (@.type() == "string")'),
	CASE v.type
		WHEN 'match_item' THEN jsonb_build_array(
			jsonb_path_query_array(q.data, '$.answers[*].left.text ? (@.type() == "string")'),
			jsonb_path_query_array(q.data, '$.answers[*].right.text ? (@.type() == "string")'))
		WHEN 'numerical_fill_in_blank' THEN (
			SELECT jsonb_agg(jsonb_build_array(n, replace(n::text, '.', ',')))
			FROM jsonb_array_elements(q.data->'answers') AS a
			CROSS JOIN LATERAL (VALUES (a->'value'), (a->'tolerance'),
				(CASE WHEN q.data->>'schema_version' = '2' AND a->>'operator' = 'range' THEN a->'upper_bound' END)
			) AS numbers(n)
			WHERE jsonb_typeof(n) = 'number')
		ELSE jsonb_path_query_array(q.data, '$.answers[*].text ? (@.type() == "string")')
	END
)`

// После первого запуска ФИО берём только из v_test_assignments. Кадровый
// логин и код не входят в снимок. У версии ищем только строки имени и кода,
// даже если в базе остался документ неизвестного формата.
const assignmentSearchDocument = `jsonb_build_array(
	v.collaborator_fullname, c.login, c.code, coalesce(o.actor_login, author.login),
	v.status, CASE v.status
		WHEN 'assigned' THEN 'Назначен'
		WHEN 'in_progress' THEN 'В процессе'
		WHEN 'completed' THEN 'Завершён'
		WHEN 'expired' THEN 'Срок истёк'
		WHEN 'cancelled' THEN 'Отменён'
	END,
	v.source_type, CASE v.source_type
		WHEN 'manual' THEN 'Вручную администратором'
		WHEN 'self' THEN 'Самостоятельно'
		WHEN 'adaptation' THEN 'Адаптация'
		WHEN 'course' THEN 'Курс'
		WHEN 'learning_program' THEN 'Программа обучения'
		WHEN 'assessment' THEN 'Оценка'
		WHEN 'rule' THEN 'Правило'
		WHEN 'schedule' THEN 'Расписание'
	END
)`

const assignmentTestSearchSQL = `v.test_version_id IN (
	SELECT p.id FROM test_versions p
	WHERE (jsonb_typeof(p.data #> '{test,name}')='string' AND p.data #>> '{test,name}' ILIKE @q)
		OR (jsonb_typeof(p.data #> '{test,code}')='string' AND p.data #>> '{test,code}' ILIKE @q)
)`

// Ищем по снимку первого запуска и сохранённым показателям зачёта.
// Название и код публикации проверяет assignmentTestSearchSQL. Внутренние
// документы, технические ключи и причина аннулирования в поиск не входят.
const resultSearchDocument = `jsonb_build_array(
	v.collaborator_fullname, v.position_name, v.subdivision_name, v.org_name,
	v.version, v.source_type, v.assigned_at, v.started_at, v.finished_at, v.valid_until,
	v.attempts_started, p.attempt_number, p.started_at, p.finished_at, p.finish_reason, p.grade,
	state.duration_seconds, replace(state.duration_seconds::text, '.', ','),
	p.score, replace(p.score::text, '.', ','),
	p.max_score, replace(p.max_score::text, '.', ','),
	p.score_percent, replace(p.score_percent::text, '.', ','),
	state.outcome, CASE state.outcome
		WHEN 'passed' THEN 'Пройден'
		WHEN 'failed' THEN 'Не пройден'
		WHEN 'diagnostic' THEN 'Диагностический тест'
	END,
	state.validity, CASE state.validity
		WHEN 'current' THEN 'Действует'
		WHEN 'expired' THEN 'Срок истёк'
		WHEN 'invalidated' THEN 'Аннулирован'
	END
)`
