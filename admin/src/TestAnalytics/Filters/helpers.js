import { dateLimits, describeDates } from './period.js'
import { getQuestionTypes } from '../../Questions/answers.js'
import { getTestNumberText } from '../../Tests/numbers.js'
import { analyticsCount } from '../helpers.js'
import { getFieldsByReport, getLookups, getStaffLabels } from './fields.js'

function getStaffFields() {
    return ['org_ids', 'subdivision_ids', 'position_ids', 'collaborator_ids']
}

// Для поиска прежних названий не ограничиваем период. В запрос попадают
// только родители, иначе уже выбранные строки исключат остальные варианты.
export function getOptionsQuery(draft, name, q, offset = 0) {
    const lookups = getLookups()
    const { report } = lookups[name]
    const source = draft.filters
    const filters = {}
    const staff = getStaffFields()
    const content = name === 'question_ids' || name === 'section_ids'
    if ((name === 'test_version_ids' || content) && source.test_ids) {
        filters.test_ids = source.test_ids
    }
    if (content && source.test_version_ids) {
        filters.test_version_ids = source.test_version_ids
    }
    if (staff.includes(name)) {
        if (source.staff_sources) {
            filters.staff_sources = source.staff_sources
        }
        const missing = []
        for (const parent of staff) {
            if (parent === name) {
                break
            }
            if (source[parent]) {
                filters[parent] = source[parent]
            }
            const key = parent.slice(0, -1)
            if (source.missing?.includes(key)) {
                missing.push(key)
            }
        }
        if (missing.length) {
            filters.missing = missing
        }
    }
    return { report, filters, q, offset, limit: 50 }
}

export function getOptionKey(row) {
    if (row.revision) {
        return row.id + '/' + getTestNumberText(row.revision)
    }
    return row.id
}

export function getOptionEntry(row) {
    const key = getOptionKey(row)
    return { key, row }
}

export function getSelectedRows(draft, name) {
    const ids = draft.filters[name]
    if (!ids) {
        return []
    }
    const rows = draft.choices?.[name] ?? []
    if (name !== 'question_ids') {
        return rows
    }
    const id = ids[0]
    const revision = draft.filters.question_revision
    const selected = { id, name: id, revision }
    const key = getOptionKey(selected)
    return [rows.find(row => getOptionKey(row) === key) ?? selected]
}

export function getOptionTitle(row) {
    const staff = getStaffLabels()
    const fields = [row.name]
    if (row.revision) {
        const revision = getTestNumberText(row.revision)
        fields.push('Редакция ' + revision)
    }
    if (row.test_code) {
        fields.push(row.test_code)
    }
    if (row.version) {
        fields.push('Версия ' + row.version)
    }
    if (staff[row.staff_source]) {
        fields.push(staff[row.staff_source])
    }
    return fields.join(' · ')
}

export function getOptionPage(query, data) {
    const limit = BigInt(query.limit)
    const offset = getTestNumberText(query.offset)
    const start = BigInt(offset)
    const total = analyticsCount(data.total)
    const end = start + limit
    const previous = start >= limit ? start - limit : null
    const next = end < total ? end : null
    const last = next ? end : total
    const range = (start + 1n) + '–' + last + ' из ' + total
    const label = start >= total ? 'Совпадений на странице нет' : range
    return { previous, next, label }
}

function sameList(left = [], right = []) {
    return left.length === right.length && left.every(id => right.includes(id))
}

function removeChildren(filters, choices, name) {
    const staff = getStaffFields()
    const index = staff.indexOf(name)
    const children = staff.slice(index + 1)
    for (const child of children) {
        delete filters[child]
        delete choices[child]
    }
}

export function changeFilter(draft, name, value) {
    const filters = { ...draft.filters }
    const choices = { ...draft.choices }
    const old = filters[name]
    if (value === '' || Array.isArray(value) && !value.length) {
        delete filters[name]
    } else {
        filters[name] = value
    }
    if (name === 'missing') {
        const staff = getStaffFields()
        for (const field of staff) {
            const key = field.slice(0, -1)
            const before = old?.includes(key) ?? false
            const after = filters.missing?.includes(key) ?? false
            if (before !== after) {
                removeChildren(filters, choices, field)
                break
            }
        }
    }
    if (name === 'staff_sources' && !sameList(old, filters[name])) {
        removeChildren(filters, choices, name)
    }
    return { filters, choices }
}

function setRows(fields, name, rows) {
    if (!rows.length) {
        delete fields.choices[name]
        delete fields.filters[name]
        return
    }
    fields.choices[name] = rows
    fields.filters[name] = rows.map(row => row.id)
}

export function changeSelection(draft, name, rows) {
    const filters = { ...draft.filters }
    const choices = { ...draft.choices }
    const fields = { filters, choices }
    setRows(fields, name, rows)
    if (name === 'question_ids') {
        if (rows.length) {
            filters.question_revision = rows[0].revision
        } else {
            delete filters.question_revision
        }
    }
    const ids = filters[name]
    if (sameList(ids, draft.filters[name])) {
        return fields
    }
    const staff = getStaffFields()
    if (staff.includes(name)) {
        removeChildren(filters, choices, name)
    }
    if (name === 'test_ids' && ids && filters.test_version_ids) {
        const versions = choices.test_version_ids ?? []
        const kept = versions.filter(row => ids.includes(row.test_id))
        setRows(fields, 'test_version_ids', kept)
    }
    if (name === 'test_ids' || name === 'test_version_ids') {
        delete filters.section_ids
        delete choices.section_ids
        if (draft.report !== 'distribution') {
            delete filters.question_ids
            delete filters.question_revision
            delete choices.question_ids
        }
    }
    if (['test_ids', 'test_version_ids', 'section_ids'].includes(name)) {
        delete filters.item_ids
    }
    return fields
}

export function describeFilters(
    filters, choices = {}, report = 'summary', timezone = 'UTC'
) {
    const fields = getFieldsByReport(report)
    const entries = Object.entries(filters)
    return entries.map(([name, value]) => {
        if (name === 'question_revision') {
            return 'Редакция вопроса — ' + getTestNumberText(value)
        }
        if (name === 'question_ids') {
            return 'Вопросы — ' + value.join(', ')
        }
        const field = fields[name]
        if (name === 'numeric_bounds' || name === 'percent_bounds') {
            const numbers = value.map(getTestNumberText)
            return field.label + ' — ' + numbers.join(' ')
        }
        if (field?.dates) {
            return field.label + describeDates(value, timezone)
        }
        if (field?.range) {
            const min = getTestNumberText(value.min)
            const max = getTestNumberText(value.max)
            const lower = min ? ' от ' + min : ''
            const upper = max ? ' до ' + max : ''
            return field.label + lower + upper
        }
        if (name === 'min_sample') {
            return field.label + ' — ' + getTestNumberText(value)
        }
        const values = Array.isArray(value) ? value : [value]
        const texts = values.map(id => {
            const row = choices[name]?.find(item => item.id === id)
            if (row) {
                return getOptionTitle(row)
            }
            return field?.labels?.[id] ?? id
        })
        return (field?.label ?? name) + ' — ' + texts.join(', ')
    })
}

export function getControls(draft, expanded, data) {
    const fields = getFieldsByReport(draft.report)
    if (draft.report !== 'summary' && draft.group_by !== 'percent_bin' &&
        !draft.filters.percent_bounds) {
        delete fields.percent_bounds
    }
    if (draft.report === 'distribution') {
        delete fields.question_types
        delete fields.question_ids
        const numeric = data?.totals.some(item => item.id === 'min_value')
        if (!numeric && !draft.filters.numeric_bounds) {
            delete fields.numeric_bounds
        }
    }
    const basic = ['test_ids', 'test_version_ids']
    const names = expanded ? Object.keys(fields) : basic
    const invalidated = draft.period.basis === 'invalidated_at'
    return names.map(name => {
        const field = fields[name]
        const fallback = invalidated && name === 'validity' ? 'invalidated' : ''
        const value = draft.filters[name] ?? fallback
        const selected = getSelectedRows(draft, name)
        const titles = selected.map(getOptionTitle)
        const title = titles.join(', ')
        return { ...field, value, name, title }
    })
}

export function getValueByField(field, value) {
    if (field.flag && value !== '') {
        return value === 'true'
    }

    if (field.name === 'grades') {
        return value ? [value] : []
    }

    if (field.name === 'creation_operation_ids') {
        const id = value.trim()
        return id ? [id] : []
    }

    return value
}

// Пока поле редактируется, сохраняем пробелы и десятичную запятую.
// При отправке каждый литерал проходит общую проверку точных границ.
export function getFilterQuery(draft) {
    const filters = { ...draft.filters }
    for (const name of ['available_from', 'due_at']) {
        if (filters[name]) {
            filters[name] = dateLimits(filters[name], draft.timezone)
        }
    }
    for (const name of ['numeric_bounds', 'percent_bounds', 'item_ids']) {
        const input = filters[name]
        if (typeof input === 'string') {
            const text = input.trim()
            filters[name] = text.split(/\s+/)
        }
    }
    if (filters.numeric_bounds && !filters.question_types) {
        const types = getQuestionTypes()
        filters.question_types = [types.numerical]
    }
    return { ...draft, filters }
}
