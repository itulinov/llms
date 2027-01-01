import { getQuestionTypeLabels } from '../../Questions/helpers.js'
import {
    getAvailabilityLabels,
    getSourceLabels,
    getStatusLabels
} from '../../TestAssignments/AssignmentCard/helpers.js'
import { getOutcomeLabels, getValidityLabels } from '../../TestResults/helpers.js'
import { getRulesByReport } from '../helpers.js'

export function getReportLabels(active) {
    const labels = {
        summary: 'Обзор', assignments: 'Назначения', results: 'Результаты',
        tests: 'Тесты', publications: 'Публикации', employees: 'Сотрудники',
        organizations: 'Организации', subdivisions: 'Подразделения',
        positions: 'Должности', attempts: 'Попытки', sections: 'Разделы',
        questions: 'Вопросы', dynamics: 'Динамика'
    }
    if (active === 'distribution') {
        labels.distribution = 'Распределение ответов'
    }
    if (active === 'events') {
        labels.events = 'История отправок'
    }
    return labels
}

export function getBasisLabels() {
    return {
        assigned_at: 'По дате назначения', event: 'По дате события',
        finished_at: 'По дате завершения', due_at: 'По сроку назначения',
        invalidated_at: 'По дате аннулирования',
        attempt_started_at: 'По началу попытки',
        attempt_finished_at: 'По завершению попытки'
    }
}

function restrict(labels, keys) {
    const result = {}
    for (const key of keys) {
        result[key] = labels[key]
    }
    return result
}

export function getGroupLabels() {
    return {
        status: 'Статус', availability: 'Доступность',
        source_type: 'Источник', issuance: 'Выдача',
        outcome: 'Результат', validity: 'Действительность',
        grade: 'Оценка', max_score: 'Максимальный балл',
        percent_bin: 'Процент', duration_bin: 'Длительность',
        attempt_number: 'Номер попытки', attempt_count: 'Число попыток',
        finish_reason: 'Причина завершения', question: 'Редакция вопроса',
        placement: 'Размещение', event_type: 'Тип события'
    }
}

export function getReportFields(draft) {
    const { report, period, group_by, attempt_scope, interval, metric } = draft
    const rules = getRulesByReport(report)
    const bases = getBasisLabels()
    const labels = restrict(bases, rules.bases)
    const fields = [
        { name: 'basis', label: 'Основание периода', labels, value: period.basis }
    ]
    if (rules.summary || rules.dynamics) {
        fields.push({
            name: 'interval', label: 'Шаг времени', value: interval ?? 'day',
            labels: {
                day: 'День', week: 'Неделя', month: 'Месяц',
                quarter: 'Квартал', year: 'Год'
            }
        })
    }
    if (rules.groups.length > 1) {
        const groups = getGroupLabels()
        const allowed = restrict(groups, rules.groups)
        fields.push({
            name: 'group_by', label: 'Группировка', labels: allowed,
            value: group_by ?? rules.groups[0]
        })
    }
    if (rules.scope) {
        fields.push({
            name: 'attempt_scope', label: 'Попытки',
            value: attempt_scope ?? rules.scope,
            labels: { credited: 'Засчитанные', all_completed: 'Все завершённые' }
        })
    }
    if (rules.dynamics) {
        fields.push({
            name: 'metric', label: 'Показатель', value: metric ?? 'assigned',
            labels: {
                assigned: 'Назначения', launches: 'Запуски',
                completed: 'Завершения', passed_rate: 'Успешность',
                average_percent: 'Средний процент',
                average_duration: 'Средняя длительность',
                retries: 'Повторные запуски', expired: 'Истёкшие назначения',
                invalidated: 'Аннулирования', participants: 'Участники'
            }
        })
    }
    return fields
}

export function getLookups() {
    return {
        test_ids: { label: 'Тесты', report: 'tests' },
        test_version_ids: { label: 'Публикации', report: 'publications' },
        section_ids: { label: 'Разделы', report: 'sections' },
        question_ids: { label: 'Вопрос и редакция', report: 'questions' },
        org_ids: { label: 'Организации', report: 'organizations' },
        subdivision_ids: { label: 'Подразделения', report: 'subdivisions' },
        position_ids: { label: 'Должности', report: 'positions' },
        collaborator_ids: { label: 'Сотрудники', report: 'employees' }
    }
}

export function getStaffLabels() {
    return { current: 'Текущие сведения', snapshot: 'Исторический снимок' }
}

export function getFieldsByReport(report) {
    const { filters } = getRulesByReport(report)
    const lookups = getLookups()
    const fields = {}
    for (const [name, lookup] of Object.entries(lookups)) {
        if (filters[name]) {
            fields[name] = lookup
        }
    }
    function list(name, label, labels) {
        if (filters[name]) {
            fields[name] = { label, labels, multiple: true }
        }
    }
    const missing = {
        org_id: 'Организация', subdivision_id: 'Подразделение',
        position_id: 'Должность'
    }
    if (filters.grades) {
        missing.grade = 'Оценка'
    }
    const staff = getStaffLabels()
    const sources = getSourceLabels()
    const statuses = getStatusLabels()
    const availability = getAvailabilityLabels()
    const outcomes = getOutcomeLabels()
    list('staff_sources', 'Кадровые данные', staff)
    list('missing', 'Нет данных', missing)
    list('statuses', 'Статус назначения', statuses)
    list('availability', 'Доступность', availability)
    list('outcomes', 'Результат прохождения', outcomes)
    if (filters.validity) {
        const validity = getValidityLabels()
        const labels = { '': 'Действующие и истёкшие', ...validity }
        fields.validity = { label: 'Состояние результата', labels }
    }
    list('issuance', 'Выдача', {
        primary: 'Первичная', repeat: 'Повторная', unknown: 'Не определена'
    })
    list('source_types', 'Источник назначения', sources)
    list('creation_methods', 'Способ создания', {
        manual: 'Вручную', automatic: 'Автоматически',
        self: 'Самостоятельно', api: 'API'
    })
    list('creation_actions', 'Операция создания', {
        create: 'Индивидуальная', bulk_create: 'Массовая',
        reassign: 'Повторная', self_assign: 'Самостоятельная'
    })
    fields.creation_operation_ids = { label: 'UUID операции' }
    list('deadline_policies', 'Политика срока', {
        hard: 'Строгий срок', soft: 'Мягкий срок',
        require_full_time: 'Требуется полное время'
    })
    list('result_policies', 'Правило зачёта', {
        best: 'Лучшая попытка', last: 'Последняя попытка'
    })
    list('finish_reasons', 'Причина завершения', {
        submitted: 'Отправка', timeout: 'Время вышло', deadline: 'Срок истёк'
    })
    list('correctness', 'Правильность ответа', {
        correct: 'Верный', incorrect: 'Неверный', ungraded: 'Без оценки'
    })
    const types = getQuestionTypeLabels()
    list('question_types', 'Тип вопроса', types)
    if (filters.numeric_bounds) {
        fields.numeric_bounds = { label: 'Границы чисел через пробел' }
    }
    if (filters.percent_bounds) {
        fields.percent_bounds = { label: 'Границы процентов через пробел' }
    }
    list('event_types', 'Тип события', {
        submitted: 'Отправка', cleared: 'Очистка', legacy: 'Перенос'
    })
    if (filters.available_from) {
        fields.available_from = { label: 'Дата открытия', dates: true }
    }
    if (filters.due_at) {
        fields.due_at = { label: 'Срок завершения', dates: true }
    }
    if (filters.grades) {
        fields.grades = { label: 'Оценка по шкале' }
        fields.score = { label: 'Набранные баллы', range: true }
        fields.percent = { label: 'Результат, %', range: true }
        fields.duration_seconds = { label: 'Длительность, с', range: true }
        fields.attempt_count = { label: 'Количество попыток', range: true }
    }
    if (filters.attempt_number) {
        fields.attempt_number = { label: 'Номер попытки', range: true }
    }
    if (filters.item_ids) {
        fields.item_ids = { label: 'UUID размещений через пробел' }
    }
    if (filters.min_sample) {
        fields.min_sample = { label: 'Минимум оценённых ответов' }
        fields.difficulty = { label: 'Сложность, %', range: true }
    }
    const flags = {
        started: 'Был первый запуск', active: 'Активная попытка',
        open: 'Открытое назначение', unfinished: 'Не завершено',
        overdue_unstarted: 'Просрочено без запуска',
        after_due: 'Продолжение после срока', has_due: 'Есть срок',
        has_retry: 'Был повторный запуск', legacy: 'Перенесённые данные',
        credited: 'Попытка засчитана', skipped: 'Вопрос пропущен',
        not_opened: 'Вопрос не открыт', cleared: 'Ответ очищен',
        time_expired: 'Таймер вопроса истёк'
    }
    const labels = { '': 'Все', true: 'Да', false: 'Нет' }
    const names = Object.keys(flags)
    for (const name of names) {
        if (filters[name]) {
            fields[name] = { label: flags[name], labels, flag: true }
        }
    }
    return fields
}
