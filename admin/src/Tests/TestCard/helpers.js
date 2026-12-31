import { getSectionName } from '../sections.js'

export function getTestPages(card, savedId) {
    const pages = {
        attempts: { label: 'Прохождение' },
        display: { label: 'Отображение' },
        navigation: { label: 'Навигация' },
        sections: { label: 'Разделы' }
    }
    for (const [index, section] of card.sections.entries()) {
        const label = getSectionName(section)
        pages[section.id] = {
            label,
            section,
            index,
            nested: true,
            description: 'Раздел теста'
        }
    }
    const results = savedId ? { results: { label: 'Результаты' } } : {}
    return {
        ...pages,
        structure: { label: 'Структура теста' },
        scale: { label: 'Шкалы' },
        feedback: { label: 'Обратная связь' },
        description: { label: 'Описание' },
        publications: { label: 'Публикации' },
        assignments: { label: 'Назначения' },
        ...results
    }
}

export function getAssignmentRestriction(saved) {
    if (!saved?.id) {
        return 'Сохраните тест, чтобы назначить его сотрудникам.'
    }

    if (!saved.published_version) {
        return 'Чтобы назначить тест, опубликуйте его первую версию.'
    }

    if (saved.status !== 'active') {
        return 'Назначить можно только активный тест.'
    }

    return ''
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

    if (field === 'passing_percent' || field === 'passing_points' ||
        /^data\.(grading_scale|require_all_sections|passing_mode)/.test(field)) {
        return 'scale'
    }

    const time = field === 'time_limit_seconds' ||
        field === 'completion_period_days' || field === 'result_validity_days'
    if (time || /^data\.(attempts|deadline_policy)/.test(field)) {
        return 'attempts'
    }

    if (field.startsWith('data.navigation')) {
        return 'navigation'
    }

    if (/^data\.(results|completion_message)/.test(field)) {
        return 'feedback'
    }

    if (/^data\.(description|instructions)/.test(field)) {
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
            // У отключённого поля переводим фокус на управляющую настройку.
            if (id === 'attempts' && control.matches(':disabled')) {
                return page.querySelector('[data-field="limit"]')
            }

            if (id === 'feedback' && control.matches(':disabled')) {
                return page.querySelector('[name="show_result"]')
            }

            return control
        }
    }
    if (key === 'passing_percent' || key === 'passing_points') {
        return page.querySelector('[name="passing_mode"]')
    }
    return page.hasAttribute('tabindex') ? page : null
}
