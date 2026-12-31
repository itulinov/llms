import { getPassingModes, getSectionName } from '../../../Tests/sections.js'
import { getSavedThresholdByMode } from '../../../Tests/summary.js'
import { getScoreFields, getTimeFields } from '../helpers.js'

export function getSectionTitle(row) {
    const name = getSectionName(row)
    return 'Раздел ' + row.section_number + '. ' + name
}

export function getSectionRule(attempt) {
    const { sections, require_all_sections } = attempt
    if (!sections.length) {
        return 'Для этой перенесённой попытки результаты разделов не сохранены.'
    }

    const hasThreshold = sections.some(row => row.is_passed !== null)
    if (!hasThreshold) {
        return 'Для разделов не заданы проходные пороги.'
    }

    return require_all_sections
        ? 'Для зачёта нужно пройти все разделы с заданным порогом.'
        : 'Для зачёта не требуется проходить каждый раздел с заданным порогом.'
}

function getConditionByStatus(passed) {
    if (passed === null) {
        return 'Нет самостоятельного условия'
    }

    return passed ? 'Порог достигнут' : 'Порог не достигнут'
}

export function getSectionFields(row) {
    const times = getTimeFields(row)
    const totals = getScoreFields(row)
    const modes = getPassingModes()
    const points = row.passing_points !== null
    const passing_mode = points ? modes.points : undefined
    const threshold = getSavedThresholdByMode({ ...row, passing_mode }, true)
    const condition = getConditionByStatus(row.is_passed)
    const issued = String(row.issued_count)
    const answered = String(row.answered_count)
    return [
        ...totals,
        ['Проходной порог', threshold],
        ['Выполнение условия', condition],
        ...times,
        ['Выдано вопросов', issued],
        ['Вопросов с ответом', answered]
    ]
}
