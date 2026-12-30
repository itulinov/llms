import { parseTestInteger } from './numbers.js'

export function getSelectionModes() {
    return { all: 'all', random: 'random' }
}

export function getPassingModes() {
    return { none: 'none', percent: 'percent', points: 'points' }
}

export function getSectionName(section) {
    return section.name.trim() ? section.name : 'Без названия'
}

// Старая форма передаёт только поле процентов. Явно выбранный
// режим из data имеет приоритет, в том числе при пустом пороге.
export function changeTestFields(row, fields) {
    const next = { ...row, ...fields }
    if (fields.passing_percent === undefined || fields.data) {
        return next
    }
    const modes = getPassingModes()
    if (fields.passing_percent.trim()) {
        next.data = { ...row.data, passing_mode: modes.percent }
        return next
    }

    if (row.items && row.data.schema_version === 1) {
        next.data = { ...row.data, passing_mode: modes.none }
    }
    return next
}

export function changeSection(sections, id, fields) {
    const modes = getSelectionModes()
    const changes = fields.selection_mode === modes.all
        ? { ...fields, selection_count: '' }
        : fields
    return sections.map(row => {
        if (row.id !== id) {
            return row
        }
        return changeTestFields(row, changes)
    })
}

export function moveSection(sections, id, offset) {
    const index = sections.findIndex(row => row.id === id)
    const target = index + offset
    if (index < 0 || target < 0 || target >= sections.length) {
        return sections
    }

    const next = [...sections]
    const [section] = next.splice(index, 1)
    next.splice(target, 0, section)
    return next
}

export function removeSection(sections, id) {
    if (sections.length <= 1) {
        return sections
    }
    return sections.filter(row => row.id !== id)
}

export function getSectionRemoval(section) {
    const name = getSectionName(section)
    const count = section.items.length
    const title = 'Удалить раздел «' + name + '»?'
    const message = count
        ? 'Из теста удалятся все размещения раздела (' + count + '). ' +
            'Вопросы останутся в банке.'
        : 'Раздел не содержит вопросов.'
    return { title, message, confirm: 'Удалить' }
}

export function parseSelectionCount(section, field) {
    const modes = getSelectionModes()
    const count = parseTestInteger(section.selection_count, field)
    const all = section.selection_mode === modes.all
    const random = section.selection_mode === modes.random
    if (all && count === null || random && count !== null) {
        return count
    }

    const message = all
        ? 'Для выдачи всех вопросов оставьте размер выборки пустым'
        : 'Укажите количество выдаваемых вопросов'
    const error = new RangeError(message)
    error.field = field
    throw error
}

// Общая выборка уже включает обязательные вопросы. Даже в незавершённом
// разделе показываем заданное количество, как в v_tests.
export function getSectionSummary(section) {
    const total = section.items.length
    const mandatory = section.items.filter(item => item.is_required)
    const required = mandatory.length
    const warnings = []
    if (!total) {
        warnings.push('В разделе нет вопросов')
    }

    let selected
    try {
        selected = parseSelectionCount(section, 'selection_count') ?? total
    } catch (error) {
        if (!(error instanceof RangeError)) {
            throw error
        }
        warnings.push(error.message)
        return { total, required, selected: null, warnings }
    }
    if (selected > total) {
        warnings.push('Размер выборки превышает число вопросов')
    }
    if (required > selected) {
        warnings.push('Обязательных вопросов больше размера выборки')
    }
    return { total, required, selected, warnings }
}

export function getEffectiveNavigation(parent, overrides) {
    const mode = overrides.mode ?? parent.mode
    const map = overrides.show_question_map ?? parent.show_question_map
    return {
        mode,
        allow_back: overrides.allow_back ?? parent.allow_back,
        allow_skip: overrides.allow_skip ?? parent.allow_skip,
        show_question_map: map ?? mode === 'free'
    }
}
