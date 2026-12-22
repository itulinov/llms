import { newAnswerId as newUUID } from '../Questions/answers.js'
import { changeSection } from './sections.js'

export function getPlacedQuestions(sections) {
    const ids = new Set()
    for (const section of sections) {
        for (const item of section.items) {
            ids.add(item.question_id)
        }
    }
    return ids
}

export function canSelectQuestion(placed, current, option) {
    if (option.status !== 'active' || option.id === current?.id) {
        return false
    }
    // Для обмена оба вопроса должны быть доступны для нового размещения.
    return !placed.has(option.id) || current?.status === 'active'
}

export function toggleQuestion(selected, option, single) {
    if (single) {
        return [option]
    }
    if (selected.some(row => row.id === option.id)) {
        return selected.filter(row => row.id !== option.id)
    }
    return [...selected, option]
}

function newPlacement(option) {
    const id = newUUID()
    return {
        id,
        question_id: option.id,
        is_required: false,
        points: '',
        data: { schema_version: 1 }
    }
}

// Меняем только ссылки на вопросы. При обмене обе ссылки обновляются
// одновременно, в том числе у размещений в разных разделах.
function exchangeQuestions(sections, from, to) {
    return sections.map(section => {
        const items = section.items.map(item => {
            if (item.question_id === from) {
                return { ...item, question_id: to }
            }
            if (item.question_id === to) {
                return { ...item, question_id: from }
            }
            return item
        })
        return { ...section, items }
    })
}

export function placeQuestions(sections, { sectionId, current }, options) {
    const placed = getPlacedQuestions(sections)
    const section = sections.find(row => row.id === sectionId)
    if (!section || !options.length) {
        return sections
    }
    for (const option of options) {
        if (!canSelectQuestion(placed, current, option)) {
            return sections
        }
        placed.add(option.id)
    }
    if (current) {
        const exists = section.items.some(row => row.question_id === current.id)
        if (!exists || options.length !== 1) {
            return sections
        }
        return exchangeQuestions(sections, current.id, options[0].id)
    }

    const added = options.map(newPlacement)
    const items = [...section.items, ...added]
    return changeSection(sections, sectionId, { items })
}

export function editPlacement(section, id, fields) {
    if (!fields) {
        return section.items.filter(row => row.id !== id)
    }
    return section.items.map(row => row.id === id ? { ...row, ...fields } : row)
}

export function movePlacement(sections, { section, id, offset, targetId }) {
    const index = section.items.findIndex(row => row.id === id)
    if (index < 0) {
        return sections
    }
    const items = [...section.items]
    const [item] = items.splice(index, 1)
    if (targetId) {
        const target = sections.find(row => row.id === targetId)
        if (!target || target.id === section.id) {
            return sections
        }
        const next = changeSection(sections, section.id, { items })
        const destination = [...target.items, item]
        return changeSection(next, targetId, { items: destination })
    }

    const position = index + offset
    if (position < 0 || position > items.length) {
        return sections
    }
    items.splice(position, 0, item)
    return changeSection(sections, section.id, { items })
}

export function getPlacementPoints(item, question) {
    const inherited = !item.points.trim()
    const source = inherited ? 'Из вопроса' : 'Из теста'
    const value = inherited ? String(question.default_points) : item.points
    return { inherited, source, value }
}
