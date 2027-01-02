import { isAssignmentTime, isEarlier } from '../TestAssignments/dates.js'
import {
    getTestNumberText,
    isTestInteger,
    positiveInt64
} from '../Tests/numbers.js'
import { isTestUUID } from '../Tests/testResponse.js'
import {
    analyticsCount,
    getDetailParts,
    isAnalyticsPeriod
} from './helpers.js'

function unreadable() {
    throw new Error('Не удалось прочитать ответ аналитики.')
}

function isText(value) {
    return typeof value === 'string' && value.trim() !== ''
}

function isNumber(value) {
    if (Number.isFinite(value)) {
        return true
    }
    return JSON.isRawJSON(value) && /^-?\d+(\.\d+)?$/.test(value.rawJSON)
}

function isObject(value) {
    return value !== null && typeof value === 'object' &&
        !Array.isArray(value) && !JSON.isRawJSON(value)
}

function sameInstant(left, right) {
    return isAssignmentTime(left) && isAssignmentTime(right) &&
        !isEarlier(left, right) && !isEarlier(right, left)
}

// Параметры возвращаются в UTC. Списки уже нормализованы, у границ
// гистограммы порядок значим. Не превращаем точные литералы в Number.
function matches(value, expected, key) {
    if (value === expected) {
        return true
    }
    if (key === 'from' || key === 'to') {
        return sameInstant(value, expected)
    }
    if (isNumber(expected)) {
        const text = getTestNumberText(expected)
        return isNumber(value) && getTestNumberText(value) === text
    }
    if (Array.isArray(expected)) {
        return Array.isArray(value) && value.length === expected.length &&
            expected.every((item, i) => matches(value[i], item))
    }
    if (!isObject(expected) || !isObject(value)) {
        return false
    }
    const keys = Object.keys(value)
    const fields = Object.keys(expected)
    return keys.every(name => Object.hasOwn(expected, name)) &&
        fields.every(name => matches(value[name], expected[name], name))
}

function hasValue(value) {
    return value === null || isNumber(value)
}

function hasFields(row, names, validate) {
    return names.every(key => !(key in row) || validate(row[key]))
}

function isFlag(value) {
    return typeof value === 'boolean'
}

function hasMetric(metric) {
    if (!isObject(metric) || !isText(metric.id) || !isText(metric.unit) ||
        !isText(metric.basis) || !hasValue(metric.value) ||
        analyticsCount(metric.sample_size) === null ||
        analyticsCount(metric.excluded) === null) {
        return false
    }
    const parts = getDetailParts()
    const available = metric.detail_parts
    const numbers = ['sum', 'cumulative', 'numerator', 'denominator']
    if (!Array.isArray(available) || !hasFields(metric, numbers, isNumber) ||
        !available.every(part => isText(part) && Object.hasOwn(parts, part))) {
        return false
    }
    const change = metric.comparison
    const optional = ['percentage_points']
    return change === undefined || isObject(change) &&
        hasValue(change.previous) && hasValue(change.absolute) &&
        hasValue(change.relative) && hasFields(change, optional, isNumber)
}

function checkMetrics(metrics) {
    if (!Array.isArray(metrics)) {
        unreadable()
    }
    const ids = new Set()
    for (const metric of metrics) {
        if (!hasMetric(metric) || ids.has(metric.id)) {
            unreadable()
        }
        ids.add(metric.id)
    }
    return ids
}

function hasSelectionByGroup(key, group) {
    if (!isObject(key)) {
        return false
    }
    const staff = ['organizations', 'subdivisions', 'positions']
    if (key.missing === true) {
        return group === 'grade' || staff.includes(group)
    }
    if (key.other === true) {
        return ['tests', 'publications', 'organizations', 'subdivisions',
            'attempt_number'].includes(group)
    }
    if (staff.includes(group) || group === 'employees' ||
        group === 'tests' || group === 'publications') {
        return isTestUUID(key.id)
    }
    if (group === 'question') {
        return isTestUUID(key.question_id) && positiveInt64(key.question_revision)
    }
    if (group === 'placement' || group === 'section') {
        const placed = isTestUUID(key.item_id) && isNumber(key.max_score)
        return isTestUUID(key.test_version_id) && isTestUUID(key.section_id) &&
            (group === 'section' || placed)
    }
    if (group === 'max_score') {
        return isNumber(key.max_score)
    }
    if (group === 'interval') {
        return isAnalyticsPeriod(key)
    }
    if (group === 'attempt_number' || group === 'attempt_count') {
        return isTestInteger(key.number)
    }
    const bin = Number.isSafeInteger(key.bin) && key.bin >= 0
    if (group === 'answer') {
        return bin || isText(key.value) || isTestInteger(key.number) ||
            isTestUUID(key.id) ||
            isTestUUID(key.left_id) && isTestUUID(key.right_id)
    }
    if (group === 'percent_bin' || group === 'duration_bin') {
        return bin
    }
    return isText(key.value)
}

function hasMetadata(row) {
    const names = [
        'right_label', 'section_name', 'staff_source', 'test_code',
        'result_policy', 'passing_mode', 'question_type', 'question_content'
    ]
    return hasFields(row, names, value => typeof value === 'string') &&
        hasFields(row, ['published_at'], isAssignmentTime) &&
        hasFields(row, ['test_id'], isTestUUID) &&
        hasFields(row, ['version', 'previous_version'], isTestInteger) &&
        hasFields(row, ['previous_period'], isAnalyticsPeriod) &&
        hasFields(row, ['min_possible_score', 'max_possible_score'], isNumber)
}

function checkGroup(row, group, metric) {
    const flags = [
        'partial', 'future', 'other', 'limited_comparability',
        'small_sample', 'incomplete'
    ]
    if (!isObject(row) || typeof row.label !== 'string' ||
        !hasSelectionByGroup(row.selection, group) || !hasMetadata(row) ||
        !hasFields(row, flags, isFlag)) {
        unreadable()
    }
    if (group === 'placement' || 'question_id' in row) {
        if (!isTestUUID(row.question_id) ||
            !positiveInt64(row.question_revision)) {
            unreadable()
        }
    }
    const ids = checkMetrics(row.metrics)
    if (!ids.size || metric && !ids.has(metric) ||
        row.future && row.metrics.some(item => item.value !== null)) {
        unreadable()
    }
}

function checkSeries(data, query) {
    const dynamics = query.report === 'dynamics'
    if (!Array.isArray(data.series) || !data.series.length) {
        unreadable()
    }
    for (const line of data.series) {
        if (!isText(line?.group_by) || !isText(line.metric) ||
            !Array.isArray(line.points)) {
            unreadable()
        }
        if (dynamics && (line.metric !== query.metric ||
            line.group_by !== 'interval' || line.points.length !== data.total)) {
            unreadable()
        }
        for (const point of line.points) {
            checkGroup(point, line.group_by, line.metric)
        }
    }
}

function checkOption(row, report) {
    if (!isTestUUID(row?.id) || !isText(row.name) || !hasMetadata(row) ||
        report === 'questions' && !positiveInt64(row.revision)) {
        unreadable()
    }
}

function isOffset(value) {
    const offset = analyticsCount(value)
    return offset !== null && offset % 50n === 0n
}

function hasQuestionLink(row) {
    const fields = [
        'item_id', 'position', 'section_position', 'question_offset',
        'section_offset', 'protocol_section_id'
    ]
    if (!fields.some(key => key in row)) {
        return true
    }
    if ('protocol_section_id' in row &&
        (row.protocol_section_id !== row.section_id ||
        !matches(row.question_offset, row.section_offset))) {
        return false
    }
    return row.result_id && isTestUUID(row.section_id) &&
        isTestUUID(row.item_id) && isTestInteger(row.position) &&
        isTestInteger(row.section_position) && isOffset(row.question_offset) &&
        isOffset(row.section_offset)
}

function checkRecord(row) {
    const ids = ['assignment_id', 'collaborator_id', 'test_id', 'test_version_id']
    if (!isObject(row) || !ids.every(key => isTestUUID(row[key])) ||
        !hasFields(row, ['staff_label', 'staff_source'], isText) ||
        !hasValue(row.value) || !hasQuestionLink(row) ||
        !hasFields(row, ['operation_id', 'section_id'], isTestUUID) ||
        'result_id' in row && row.result_id !== row.assignment_id) {
        unreadable()
    }
    const attempt = [
        'attempt_id', 'attempt_number', 'attempt_offset', 'section_id'
    ]
    if (attempt.some(key => key in row) &&
        (!isTestUUID(row.attempt_id) || !isTestInteger(row.attempt_number) ||
        !Number.isSafeInteger(row.attempt_offset) ||
        !isOffset(row.attempt_offset))) {
        unreadable()
    }
    if (row.item_id && !Number.isSafeInteger(row.question_offset)) {
        unreadable()
    }
    if (('sequence_number' in row || 'event_offset' in row) &&
        (!row.item_id || !positiveInt64(row.sequence_number) ||
        !isOffset(row.event_offset))) {
        unreadable()
    }
}

function matchesSelection(key, query) {
    const selection = query.selection
    if (matches(key, selection)) {
        return true
    }
    // За время между запросами конец незакрытого интервала сдвигается.
    if (query.group_by === 'interval') {
        return sameInstant(key?.from, selection?.from) &&
            isAnalyticsPeriod(key) && !isEarlier(key.to, selection.to) &&
            !isEarlier(query.period.to, key.to)
    }

    // У предыдущей публикации сервер возвращает её собственный UUID.
    return query.report === 'publications' &&
        query.comparison_side === 'previous' && isTestUUID(selection?.id) &&
        isTestUUID(key?.id)
}

function checkDetails(data, query) {
    if (!hasMetric(data.metric) || data.metric.id !== query.metric ||
        data.detail_part !== query.detail_part ||
        data.comparison_side !== query.comparison_side ||
        !matchesSelection(data.selection, query)) {
        unreadable()
    }
    data.items.forEach(checkRecord)
}

function matchesQuery(data, query, mode) {
    // В options доступны только общие фильтры. Для дат аннулирования
    // сервер самостоятельно добавляет признак действительности в ответ.
    const invalidated = query.period?.basis === 'invalidated_at'
    const filters = invalidated && mode === 'options'
        ? { ...query.filters, validity: 'invalidated' } : query.filters
    return isAssignmentTime(data?.server_time) && data.report === query.report &&
        data.timezone === query.timezone && data.interval === query.interval &&
        data.attempt_scope === query.attempt_scope &&
        data.group_by === query.group_by && matches(data.period, query.period) &&
        matches(data.filters, filters)
}

function hasPage(data, query) {
    const total = analyticsCount(data.total)
    const offset = analyticsCount(query.offset ?? 0)
    if (total === null || !Array.isArray(data.items)) {
        return false
    }
    const length = BigInt(data.items.length)
    const limit = BigInt(query.limit ?? 0)
    const remaining = total > offset ? total - offset : 0n
    return length === (remaining > limit ? limit : remaining)
}

function hasExclusion(item) {
    return isText(item?.reason) && analyticsCount(item.count) !== null
}

export function checkAnalyticsResponse(data, query, mode) {
    if (!matchesQuery(data, query, mode) || !hasPage(data, query) ||
        !hasFields(data, ['future'], isFlag) ||
        !hasFields(data, ['observed_to'], isAssignmentTime) ||
        !hasFields(data, ['previous_period'], isAnalyticsPeriod) ||
        !Array.isArray(data.warnings) || !data.warnings.every(isText) ||
        !Array.isArray(data.excluded) || !data.excluded.every(hasExclusion)) {
        unreadable()
    }
    const totals = checkMetrics(data.totals)
    if (mode === 'options') {
        data.items.forEach(row => checkOption(row, query.report))
        return
    }
    if (!totals.size) {
        unreadable()
    }
    if (mode === 'details') {
        checkDetails(data, query)
        return
    }
    if (query.interval) {
        checkSeries(data, query)
    }
    data.items.forEach(row => checkGroup(row, query.group_by, query.metric))
}
