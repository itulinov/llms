import { getSectionName } from '../sections.js'

export function getTestPages(card) {
    const pages = {
        display: { label: 'Отображение' },
        sections: { label: 'Разделы' }
    }
    for (const section of card.sections) {
        const label = getSectionName(section)
        pages[section.id] = {
            label,
            nested: true,
            description: 'Раздел теста'
        }
    }
    return {
        ...pages,
        structure: { label: 'Структура теста' },
        scale: { label: 'Шкалы' },
        description: { label: 'Описание' },
        publications: { label: 'Публикации' }
    }
}

export function getMissingNameError(card) {
    if (!card.name.trim()) {
        return { field: 'name', message: 'Заполните название теста' }
    }
    const index = card.sections.findIndex(section => !section.name.trim())
    if (index >= 0) {
        const field = 'sections[' + index + '].name'
        return { field, message: 'Заполните название раздела' }
    }
    return null
}

export function getTestPageByField(card, field) {
    const section = /^sections\[(\d+)\]/.exec(field)
    if (section && !field.includes('.items')) {
        return card.sections[section[1]]?.id ?? 'sections'
    }

    if (field.startsWith('sections')) {
        return field.includes('.items') ? 'structure' : 'sections'
    }

    if (/^data\.(grading_scale|require_all_sections)/.test(field)) {
        return 'scale'
    }

    if (/^data\.(description|instructions|completion_message)/.test(field)) {
        return 'description'
    }

    return field.startsWith('data.') ? 'display' : 'general'
}

export function findTestField(form, field, card) {
    const id = getTestPageByField(card, field)
    const page = form.querySelector('[data-page="' + id + '"]')
    if (!page) {
        return null
    }
    const empty = /^sections\[(\d+)\]\.items$/.exec(field)
    if (empty) {
        const section = card.sections[empty[1]]
        const add = page.querySelector('[data-add="' + section?.id + '"]')
        return add ?? page
    }
    const question = /^(sections\[\d+\]\.items\[\d+\])\.question\./.exec(field)
    const path = question ? question[1] + '.question_id' : field
    const parts = path.split('.')
    const key = parts.at(-1)
    const name = key === 'time_limit_seconds' ? 'time_limit_minutes' : key
    const controls = page.querySelectorAll('[name], [data-field]')
    for (const control of controls) {
        if (control.type === 'radio' && !control.checked) {
            continue
        }
        if (control.name === path || control.name === name ||
            control.dataset.field === name) {
            return control
        }
    }
    return page.hasAttribute('tabindex') ? page : null
}
