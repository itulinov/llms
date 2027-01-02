package main

// Подписи показателей соответствуют TestAnalytics/Metric/labels.js в Admin.
var pdfMetrics = map[string]string{
	"assigned":                "Назначено",
	"recipients":              "Получатели",
	"primary":                 "Первичные",
	"reassigned":              "Повторные назначения",
	"unknown_issuance":        "Выдача не определена",
	"self_assigned":           "Самостоятельные",
	"bulk_assigned":           "Массовые",
	"bulk_operations":         "Массовые операции",
	"reassigned_rate":         "Доля повторных назначений",
	"started":                 "Начато",
	"not_started":             "Без запуска",
	"active":                  "С активной попыткой",
	"between_attempts":        "Между попытками",
	"in_progress":             "В процессе",
	"completed":               "Завершено",
	"cancelled":               "Отменено",
	"expired":                 "Срок истёк",
	"open":                    "Открыто",
	"unfinished":              "Незавершено",
	"started_rate":            "Доля начатых",
	"completed_rate":          "Доля завершения",
	"unfinished_rate":         "Доля незавершённых",
	"cancelled_rate":          "Доля отменённых",
	"waiting_start":           "Ожидают начала",
	"can_start":               "Можно начать",
	"can_continue":            "Можно продолжить",
	"waiting_next_attempt":    "Ожидают повтора",
	"can_start_next_attempt":  "Можно повторить",
	"window_closed":           "Окно закрыто",
	"overdue_unstarted":       "Просрочено без запуска",
	"after_due":               "После срока",
	"soft_continuations":      "Продолжают при мягком сроке",
	"pending_expiration":      "Ожидают фиксации просрочки",
	"missed_deadline":         "Не выполнено к сроку",
	"missed_deadline_rate":    "Доля невыполненных к сроку",
	"completed_after_due":     "Завершено после срока",
	"participants":            "Участники",
	"completed_recipients":    "Завершили назначение",
	"passed_participants":     "Успешные участники",
	"open_recipients":         "С открытыми назначениями",
	"overdue_recipients":      "С просрочкой",
	"results_per_participant": "Результатов на участника",
	"participant_rate":        "Доля получателей с результатом",
	"results":                 "Учтено результатов",
	"current":                 "Действующие",
	"expired_results":         "Истёкшие",
	"invalidated":             "Аннулировано",
	"invalidated_rate":        "Доля аннулирований",
	"graded":                  "С оценкой",
	"grade_rate":              "Доля оценки",
	"ungraded":                "Без оценки",
	"passed":                  "Пройдено",
	"failed":                  "Не пройдено",
	"diagnostic":              "Без порога",
	"passed_rate":             "Успешность",
	"failed_rate":             "Доля неуспешных",
	"diagnostic_rate":         "Доля без порога",
	"average_percent":         "Средний процент",
	"min_percent":             "Мин. процент",
	"max_percent":             "Макс. процент",
	"median_percent":          "Медиана процентов",
	"average_score":           "Средний балл",
	"average_max_score":       "Средний возможный максимум",
	"min_score":               "Мин. набранный балл",
	"max_score":               "Макс. набранный балл",
	"weighted_percent":        "Взвешенный процент",
	"percent_count":           "Результаты",
	"percent_rate":            "Доля результатов",
	"average_duration":        "Средняя продолжительность",
	"median_duration":         "Медиана времени",
	"p90_duration":            "90-й перцентиль",
	"min_duration":            "Мин. время",
	"max_duration":            "Макс. время",
	"total_duration":          "Суммарное время",
	"attempts_duration":       "Время всех попыток",
	"calendar_duration":       "Календарное время",
	"duration_count":          "Результаты",
	"duration_rate":           "Доля результатов",
	"launches":                "Запуски",
	"active_attempts":         "Активные попытки",
	"completed_attempts":      "Завершённые попытки",
	"cancelled_attempts":      "Отменённые попытки",
	"attempt_count":           "Итоговые назначения",
	"credited":                "Засчитанные",
	"uncredited":              "Незасчитанные",
	"submitted":               "Завершены сотрудником",
	"timeout":                 "Время вышло",
	"deadline":                "Срок истёк",
	"finish_reason_rate":      "Доля причины завершения",
	"retries":                 "Повторные попытки",
	"retried_assignments":     "Назначения с повторами",
	"retried_rate":            "Доля повторных прохождений",
	"average_attempts":        "Попыток на назначение",
	"first_passed":            "Успех с первой попытки",
	"first_passed_rate":       "Успешность первой попытки",
	"retry_passed":            "Успех после неудачи",
	"retry_passed_rate":       "Успешность после неудачи",
	"average_change":          "Изменение от первой к последней",
	"improved":                "Улучшение",
	"worsened":                "Ухудшение",
	"unchanged":               "Без изменения",
	"results_change":          "Изменение числа результатов",
	"passed_rate_change":      "Изменение успешности",
	"average_percent_change":  "Изменение среднего процента",
	"average_duration_change": "Изменение среднего времени",
	"sections":                "Результаты разделов",
	"issued":                  "Выдано",
	"opened":                  "Открыто",
	"answered":                "Отвечено",
	"skipped":                 "Пропущено",
	"opened_skipped":          "Пропущено после открытия",
	"not_opened":              "Не открыто",
	"answered_rate":           "Доля ответов",
	"skipped_rate":            "Доля пропусков",
	"not_opened_rate":         "Доля неоткрытых",
	"time_expired":            "Время истекло",
	"time_expired_rate":       "Доля с истёкшим временем",
	"cleared":                 "Очищено",
	"average_answer_duration": "Время до ответа",
	"difficulty":              "Сложность",
	"sample_size":             "Оценено ответов",
	"correct":                 "Верно",
	"incorrect":               "Неверно",
	"correct_total_rate":      "Верных среди выдач",
	"correct_answered_rate":   "Верных среди ответов",
	"correct_graded_rate":     "Верных среди оценённых",
	"choices":                 "Выбрано",
	"choice_rate":             "Доля ответов",
	"average_choices":         "Среднее число вариантов",
	"average_position":        "Средняя позиция",
	"bin_count":               "Ответы в группе",
	"bin_rate":                "Доля ответов в группе",
	"min_value":               "Минимум",
	"max_value":               "Максимум",
	"average_value":           "Среднее",
	"median_value":            "Медиана",
	"legacy":                  "Перенесено",
	"with_submissions":        "Выдачи с отправками",
	"with_repeats":            "Выдачи с повторами",
	"average_submissions":     "Отправок на отвеченный вопрос",
	"submissions_per_issue":   "Отправок на выдачу",
	"repeat_rate":             "Доля повторов",
	"first_correct":           "Верно с первого раза",
	"first_correct_rate":      "Доля верных первых ответов",
	"corrected":               "Исправлено",
	"corrected_rate":          "Доля исправлений",
}

var pdfLabels = map[string]string{
	"key": "Показатель", "value": "Значение", "unit": "Ед.", "basis": "Основание",
	"metric_sample_size": "Выборка", "numerator": "Числитель", "denominator": "Знаменатель",
	"sum": "Сумма", "metric_excluded": "Исключено", "previous": "Ранее", "absolute": "Изменение",
	"relative": "Изменение, %", "percentage_points": "Разница, п.п.", "cumulative": "Накоплено",
	"group_by": "Группировка", "label": "Группа", "group_id": "UUID группы", "staff_source": "Источник сведений",
	"missing": "Нет связи", "test_id": "UUID теста", "test_code": "Код теста", "version": "Версия",
	"previous_version": "Предыдущая версия", "min_possible_score": "Мин. максимум баллов",
	"max_possible_score": "Макс. максимум баллов", "published_at": "Опубликовано",
	"passing_mode": "Порог", "result_policy": "Правило зачёта", "limited_comparability": "Сравнение ограничено",
	"from": "С", "to": "До", "previous_from": "Ранее с", "previous_to": "Ранее до",
	"future": "Будущий период", "partial": "Неполный период", "other": "Остальные",
	"test_version_id": "UUID публикации", "section_id": "UUID раздела", "item_id": "UUID размещения",
	"section_name": "Раздел", "question_id": "UUID вопроса", "question_type": "Тип вопроса",
	"incomplete": "Неполные данные", "question_revision": "Редакция", "possible_score": "Возможный балл",
	"small_sample": "Малая выборка", "left_id": "UUID слева", "right_id": "UUID справа",
	"right_label": "Справа", "number": "Номер", "bin": "Интервал", "assignment_id": "UUID назначения",
	"result_id": "UUID результата", "collaborator_id": "UUID сотрудника", "operation_id": "UUID операции",
	"attempt_id": "UUID попытки", "attempt_number": "Попытка", "position": "Позиция",
	"section_position": "В разделе", "sequence_number": "Событие", "staff_label": "Название",
	"report": "Код отчёта", "server_time": "Сформировано", "period.from": "Начало периода",
	"period.to": "Конец периода (не включён)", "period.basis": "Основание периода", "timezone": "Часовой пояс",
	"total": "Строк данных", "attempt_scope": "Учёт попыток", "interval": "Шаг", "observed_to": "Наблюдение до",
	"metric": "Показатель", "detail_part": "Часть показателя", "comparison_side": "Сторона сравнения",
	"include_personal_data": "Персональные данные", "validity": "Состояние результатов",
	"previous_period.from": "Предыдущий период с", "previous_period.to": "Предыдущий период до",
	"sort": "Сортировка", "filters.collaborator_count": "Выбрано сотрудников",
	"filters.test_ids": "Тесты", "filters.test_version_ids": "Публикации",
	"filters.collaborator_ids": "Сотрудники", "filters.org_ids": "Организации",
	"filters.subdivision_ids": "Подразделения", "filters.position_ids": "Должности",
	"legacy_missing_sections":    "Нет итогов разделов до переноса",
	"legacy_unrecognized_answer": "Нераспознанный ответ до переноса",
	"legacy_incomplete_history":  "Неполная история до переноса",
	"outside_percent_bounds":     "Вне границ гистограммы",
}

var pdfUnits = map[string]string{
	"percent": "%", "seconds": "с", "percentage_points": "п.п.", "points": "баллы",
	"count": "шт.", "decimal": "число",
}

var pdfBases = map[string]string{
	"assigned_at": "Назначение", "event": "Событие", "finished_at": "Завершение",
	"due_at": "Срок", "invalidated_at": "Аннулирование", "attempt_started_at": "Начало попытки",
	"attempt_finished_at": "Конец попытки",
}

func (d *analyticsPDF) caption(k string) string {
	if d.in.Report == analyticsEvents {
		switch k {
		case "submitted":
			return "Отправки"
		case "cleared":
			return "Очистки"
		}
	}
	if d.in.Report == analyticsAttempts {
		switch k {
		case "duration_count", "percent_count":
			return "Попытки"
		case "duration_rate", "percent_rate":
			return "Доля попыток"
		}
	}
	if s := pdfLabels[k]; s != "" {
		return s
	}
	if s := pdfMetrics[k]; s != "" {
		return s
	}
	return k
}

var pdfGroups = map[string]string{
	"status": "Статус", "outcome": "Исход", "availability": "Доступность", "source_type": "Источник",
	"issuance": "Выдача", "validity": "Действительность", "grade": "Оценка", "max_score": "Максимальный балл",
	"percent_bin": "Диапазон процентов", "duration_bin": "Продолжительность", "attempt_number": "Номер попытки",
	"attempt_count": "Число попыток", "finish_reason": "Причина завершения", "question": "Редакция вопроса",
	"placement": "Размещение", "event_type": "Тип события", "answer": "Ответ", "section": "Раздел", "interval": "Интервал",
}

func pdfGroupName(by string) string {
	if name := pdfGroups[by]; name != "" {
		return name
	}
	if name := exportTitles[analyticsReport(by)]; name != "" {
		return name
	}
	return by
}

var pdfSteps = map[string]string{
	"year": "Год", "quarter": "Квартал", "month": "Месяц", "week": "Неделя", "day": "День",
}
