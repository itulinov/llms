import { getPointLabel } from '../Charts/helpers.js'
import { getDistributionTitle } from '../Distribution/helpers.js'
import { getFieldsByReport, getStaffLabels } from '../Filters/fields.js'
import { formatAmount } from '../Metric/helpers.js'
import { getPeriodTitle } from '../Periods/helpers.js'
import { getQuestionTitle } from '../Questions/helpers.js'

function getPublication(point, fields) {
    const { version, previous_version, result_policy, passing_mode } = point
    const modes = {
        none: 'Без порога', percent: 'Порог в процентах', points: 'Порог в баллах'
    }
    const policy = fields.result_policies.labels[result_policy]
    const parts = [point.test_code, policy, modes[passing_mode]]
    if (point.min_possible_score != null && point.max_possible_score != null) {
        const min = formatAmount(point.min_possible_score)
        const max = formatAmount(point.max_possible_score)
        const value = min === max ? max : min + '–' + max
        parts.push('Максимум баллов ' + value)
    }
    const comparison = previous_version
        ? 'Сравнение версий ' + previous_version + ' → ' + version
        : 'Нет предыдущей версии в выборке'
    parts.push(comparison)
    if (point.limited_comparability) {
        parts.push('Сопоставимость ограничена')
    }
    const details = parts.filter(Boolean)
    const note = details.join(' · ')
    return { label: point.label, note }
}

export function getTitleByGroup(point, context) {
    const { group, clock, fields } = context
    const { selection, staff_source } = point
    if (group === 'interval') {
        return getPeriodTitle(point, clock)
    }

    if (group === 'publications') {
        return getPublication(point, fields)
    }

    if (group === 'question' || group === 'placement') {
        return getQuestionTitle(point, group)
    }

    if (group === 'answer') {
        return getDistributionTitle(point)
    }

    if (group === 'max_score') {
        const label = formatAmount(selection.max_score, 'points')
        return { label }
    }

    const field = {
        validity: 'validity', source_type: 'source_types',
        availability: 'availability', issuance: 'issuance',
        finish_reason: 'finish_reasons', event_type: 'event_types'
    }
    const names = fields[field[group]]?.labels
    const label = names?.[selection.value] ?? getPointLabel(group, point)
    const staff = getStaffLabels()
    const note = selection.missing ? '' : staff[staff_source] ?? point.test_code
    return { label, note }
}

export function getRowContext(data, clock, labels) {
    const fields = getFieldsByReport(data.report)
    return { group: data.group_by, report: data.report, clock, labels, fields }
}

export function getIdentifiers(point) {
    const { selection } = point
    if (!selection) {
        return []
    }
    const ids = {
        'UUID': selection.id,
        'Тест': point.test_id,
        'Публикация': selection.test_version_id,
        'Раздел': selection.section_id,
        'Размещение': selection.item_id,
        'Вопрос': selection.question_id ?? point.question_id,
        'Левый элемент': selection.left_id,
        'Правый элемент': selection.right_id
    }
    const identifiers = []
    for (const [label, value] of Object.entries(ids)) {
        if (value) {
            identifiers.push(label + ' · ' + value)
        }
    }
    return identifiers
}
