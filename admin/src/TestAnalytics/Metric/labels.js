// Тематические наборы столбцов. Наличие показателя определяет ответ API.
export function getMetricGroups() {
    return {
        'Выдача': {
            assigned: 'Назначено', recipients: 'Получатели',
            primary: 'Первичные', reassigned: 'Повторные назначения',
            unknown_issuance: 'Выдача не определена',
            self_assigned: 'Самостоятельные', bulk_assigned: 'Массовые',
            bulk_operations: 'Массовые операции',
            reassigned_rate: 'Доля повторных назначений'
        },
        'Прохождение': {
            started: 'Начато', not_started: 'Без запуска',
            active: 'С активной попыткой', between_attempts: 'Между попытками',
            in_progress: 'В процессе', completed: 'Завершено',
            cancelled: 'Отменено', expired: 'Срок истёк', open: 'Открыто',
            unfinished: 'Незавершено', started_rate: 'Доля начатых',
            completed_rate: 'Доля завершения',
            unfinished_rate: 'Доля незавершённых',
            cancelled_rate: 'Доля отменённых'
        },
        'Доступность и сроки': {
            waiting_start: 'Ожидают начала', can_start: 'Можно начать',
            can_continue: 'Можно продолжить',
            waiting_next_attempt: 'Ожидают повтора',
            can_start_next_attempt: 'Можно повторить',
            window_closed: 'Окно закрыто',
            overdue_unstarted: 'Просрочено без запуска',
            after_due: 'После срока',
            soft_continuations: 'Продолжают при мягком сроке',
            pending_expiration: 'Ожидают фиксации просрочки',
            missed_deadline: 'Не выполнено к сроку',
            missed_deadline_rate: 'Доля невыполненных к сроку',
            completed_after_due: 'Завершено после срока'
        },
        'Участники': {
            recipients: 'Получатели', participants: 'Участники',
            completed_recipients: 'Завершили назначение',
            passed_participants: 'Успешные участники',
            open_recipients: 'С открытыми назначениями',
            overdue_recipients: 'С просрочкой',
            results_per_participant: 'Результатов на участника',
            participant_rate: 'Доля получателей с результатом'
        },
        'Результаты': {
            results: 'Учтено результатов', current: 'Действующие',
            expired_results: 'Истёкшие', invalidated: 'Аннулировано',
            invalidated_rate: 'Доля аннулирований', graded: 'С оценкой',
            grade_rate: 'Доля оценки', ungraded: 'Без оценки'
        },
        'Успешность': {
            passed: 'Пройдено', failed: 'Не пройдено',
            diagnostic: 'Без порога', passed_rate: 'Успешность',
            failed_rate: 'Доля неуспешных',
            diagnostic_rate: 'Доля без порога'
        },
        'Баллы и проценты': {
            average_percent: 'Средний процент', min_percent: 'Мин. процент',
            max_percent: 'Макс. процент', median_percent: 'Медиана процентов',
            average_score: 'Средний балл',
            average_max_score: 'Средний возможный максимум',
            min_score: 'Мин. набранный балл', max_score: 'Макс. набранный балл',
            weighted_percent: 'Взвешенный процент',
            percent_count: 'Результаты', percent_rate: 'Доля результатов'
        },
        'Время': {
            average_duration: 'Средняя продолжительность',
            median_duration: 'Медиана времени', p90_duration: '90-й перцентиль',
            min_duration: 'Мин. время', max_duration: 'Макс. время',
            total_duration: 'Суммарное время',
            attempts_duration: 'Время всех попыток',
            calendar_duration: 'Календарное время',
            duration_count: 'Результаты', duration_rate: 'Доля результатов'
        },
        'Запуски': {
            launches: 'Запуски', active_attempts: 'Активные попытки',
            completed_attempts: 'Завершённые попытки',
            cancelled_attempts: 'Отменённые попытки',
            attempt_count: 'Итоговые назначения', credited: 'Засчитанные',
            uncredited: 'Незасчитанные', submitted: 'Завершены сотрудником',
            timeout: 'Время вышло', deadline: 'Срок истёк',
            finish_reason_rate: 'Доля причины завершения'
        },
        'Повторные попытки': {
            retries: 'Повторные попытки',
            retried_assignments: 'Назначения с повторами',
            retried_rate: 'Доля повторных прохождений',
            average_attempts: 'Попыток на назначение',
            first_passed: 'Успех с первой попытки',
            first_passed_rate: 'Успешность первой попытки',
            retry_passed: 'Успех после неудачи',
            retry_passed_rate: 'Успешность после неудачи',
            average_change: 'Изменение от первой к последней',
            improved: 'Улучшение', worsened: 'Ухудшение',
            unchanged: 'Без изменения'
        },
        'Сравнение публикаций': {
            results_change: 'Изменение числа результатов',
            passed_rate_change: 'Изменение успешности',
            average_percent_change: 'Изменение среднего процента',
            average_duration_change: 'Изменение среднего времени'
        },
        'Выдача вопросов': {
            sections: 'Результаты разделов', issued: 'Выдано', opened: 'Открыто',
            answered: 'Отвечено', skipped: 'Пропущено',
            opened_skipped: 'Пропущено после открытия', not_opened: 'Не открыто',
            answered_rate: 'Доля ответов', skipped_rate: 'Доля пропусков',
            not_opened_rate: 'Доля неоткрытых',
            time_expired: 'Время истекло',
            time_expired_rate: 'Доля с истёкшим временем',
            cleared: 'Очищено', average_answer_duration: 'Время до ответа'
        },
        'Сложность': {
            difficulty: 'Сложность', sample_size: 'Оценено ответов',
            correct: 'Верно', incorrect: 'Неверно',
            correct_total_rate: 'Верных среди выдач',
            correct_answered_rate: 'Верных среди ответов',
            correct_graded_rate: 'Верных среди оценённых'
        },
        'Ответы': {
            choices: 'Выбрано', choice_rate: 'Доля ответов',
            average_choices: 'Среднее число вариантов',
            average_position: 'Средняя позиция',
            bin_count: 'Ответы в группе', bin_rate: 'Доля ответов в группе',
            min_value: 'Минимум', max_value: 'Максимум',
            average_value: 'Среднее', median_value: 'Медиана'
        },
        'Отправки': {
            legacy: 'Перенесено', with_submissions: 'Выдачи с отправками',
            with_repeats: 'Выдачи с повторами',
            average_submissions: 'Отправок на отвеченный вопрос',
            submissions_per_issue: 'Отправок на выдачу',
            repeat_rate: 'Доля повторов', first_correct: 'Верно с первого раза',
            first_correct_rate: 'Доля верных первых ответов',
            corrected: 'Исправлено', corrected_rate: 'Доля исправлений'
        }
    }
}

export function getMetricLabels(report) {
    const groups = getMetricGroups()
    const sets = Object.values(groups)
    const labels = Object.assign({}, ...sets)
    if (report === 'events') {
        labels.submitted = 'Отправки'
        labels.cleared = 'Очистки'
    }
    if (report === 'attempts') {
        labels.percent_count = 'Попытки'
        labels.duration_count = 'Попытки'
        labels.percent_rate = 'Доля попыток'
        labels.duration_rate = 'Доля попыток'
    }
    return labels
}
