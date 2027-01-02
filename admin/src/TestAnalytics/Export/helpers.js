import { changeAnalyticsReport } from '../helpers.js'
import { getExportFormats, requiresPersonalData } from '../exportApi.js'
import { getReportFields, getReportLabels } from '../Filters/fields.js'
import { describePeriod } from '../Filters/period.js'
import { getMetricLabels } from '../Metric/labels.js'

export function getExportChoices(applied, detail) {
    const report = applied.report
    const names = getReportLabels(report)
    if (detail) {
        const metrics = getMetricLabels(detail.report)
        const metric = metrics[detail.metric] ?? detail.metric
        const labels = {
            detail: 'Детализация · ' + metric,
            report: 'Отчёт целиком · ' + names[report]
        }
        const queries = { detail, report: applied }
        return { label: 'Состав выгрузки', labels, queries, target: 'detail' }
    }

    const labels = { [report]: names[report] }
    const queries = { [report]: applied }
    const keys = Object.keys(applied.filters)
    const entries = Object.entries(names)
    for (const [key, title] of entries) {
        if (key === report) {
            continue
        }
        const removed = new Set()
        const next = changeAnalyticsReport(applied, key, removed)
        // При выходе из распределения редакция вопроса снимается отдельно.
        if (removed.size || keys.some(name => !(name in next.filters))) {
            continue
        }
        if (next.attempt_scope && applied.attempt_scope) {
            next.attempt_scope = applied.attempt_scope
        }
        labels[key] = title
        queries[key] = next
    }
    return { label: 'Тип отчёта', labels, queries, target: report }
}

function getDescriptionByQuery(query) {
    if (query.detail_part) {
        const parts = {
            records: 'Все исходные записи', numerator: 'Числитель',
            denominator: 'Знаменатель'
        }
        const side = query.comparison_side === 'previous'
            ? ' · предыдущая выборка' : ''
        return parts[query.detail_part] + side
    }

    if (query.report === 'summary') {
        return 'Итоги и все ряды обзора'
    }

    return 'Все строки отчёта и итоги'
}

export function getExportSettings(dialog) {
    const { choices, target, query, format } = dialog
    const { label, labels } = choices
    const report = { name: 'target', label, labels, value: target }
    const formats = getExportFormats()
    const file = {
        name: 'format', label: 'Формат', labels: formats, value: format
    }
    const { range } = describePeriod(query)
    const fields = getReportFields(query)
    const parts = fields.map(field => {
        const value = field.labels[field.value]
        return field.name === 'attempt_scope' ? 'Попытки — ' + value : value
    })
    const settings = parts.join(' · ')
    const description = getDescriptionByQuery(query)
    const limit = format === 'pdf' ? '1 000 строк и 200 страниц' : '100 000 строк'
    const required = requiresPersonalData(query)
    const personal = required || Boolean(query.filters.collaborator_ids)
    const warning = required
        ? 'В файл войдут персональные данные сотрудников.'
        : 'По умолчанию в фильтре указано только число сотрудников.'
    const consent = required ? 'Подтверждаю выгрузку персональных данных'
        : 'Включить идентификаторы сотрудников в параметры отчёта'
    return {
        report, file, range, settings, description, limit,
        personal, warning, consent, required
    }
}

export function getExportErrorByStatus(problem) {
    if (problem.status === 422) {
        return 'Превышен лимит документа. Сузьте выборку или смените формат.'
    }

    if (problem.status === 429) {
        return 'Дождитесь завершения другой выгрузки и повторите запрос.'
    }

    if (problem.name === 'AbortError' || problem.status === 504 ||
        problem.code === 'test_analytics_timeout') {
        return 'Время ожидания истекло. Сузьте выборку и повторите запрос.'
    }

    if (problem instanceof TypeError) {
        return 'Не удалось скачать файл. Проверьте связь с сервером.'
    }

    return problem.message
}
