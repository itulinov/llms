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
        max_answer_attempts: '',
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

function getPlacementValue(input, fallback) {
    const inherited = !input.trim()
    const source = inherited ? 'Из вопроса' : 'Из теста'
    const value = inherited ? String(fallback ?? '—') : input
    return { inherited, source, value }
}

export function getPlacementPoints(item, question) {
    return getPlacementValue(item.points, question.default_points)
}

export function getPlacementAttempts(item, question) {
    const limit = question.default_max_answer_attempts
    const attempts = getPlacementValue(item.max_answer_attempts, limit)
    if (limit == null && attempts.inherited) {
        return { ...attempts, source: 'Лимит банка неизвестен', limit }
    }
    return { ...attempts, limit }
}

// Сопоставляем вопросы по UUID, даже если размещения обменялись местами.
export function getChangedQuestions(record, questions) {
    const changed = []
    for (const section of record.sections) {
        for (const item of section.items) {
            const previous = questions[item.question_id]
            if (previous && previous.revision !== item.question_revision) {
                const title = '«' + item.question_title + '»'
                const code = item.question_code
                changed.push(code ? code + ' ' + title : title)
            }
        }
    }
    return changed
}

// После обратной замены состав уже прежний, но в банке могли измениться
// и редакция, и тип вопроса. Для запроса и проверки выдачи выбираем их вместе.
export function getNewerQuestion(item, questions) {
    const known = questions?.[item.question_id]
    return known?.revision > item.question_revision ? known : null
}

// В отдельном справочнике могут оставаться удалённые из черновика вопросы.
// Отправляем только сохранённый состав с последними известными редакциями.
export function getQuestionRevisions(record, questions) {
    const revisions = []
    for (const section of record.sections) {
        for (const item of section.items) {
            const { question_id, question_revision } = item
            const newer = getNewerQuestion(item, questions)
            const revision = newer?.revision ?? question_revision
            revisions.push({ question_id, revision })
        }
    }
    return revisions
}

export function getPlacementField(record, id) {
    for (const [index, section] of record.sections.entries()) {
        const row = section.items.findIndex(item => item.question_id === id)
        if (row >= 0) {
            return 'sections[' + index + '].items[' + row + '].question_id'
        }
    }
    return null
}

export function mergeTestQuestions(previous, incoming) {
    const questions = { ...previous }
    for (const question of incoming) {
        const known = questions[question.id]
        if (!known || known.revision <= question.revision) {
            questions[question.id] = question
        }
    }
    return questions
}

export function refreshTestQuestions(state, update) {
    const values = Object.values(update.questions)
    const incoming = values.filter(question => state.questions[question.id])
    const questions = mergeTestQuestions(state.questions, incoming)
    // Редакция теста не меняется при правках в банке. Поздний ответ
    // с прежней редакцией вопроса содержит и устаревшие показатели.
    const current = update.record && update.record.id === state.saved.id &&
        update.record.revision === state.saved.revision &&
        (update.record.published_version ?? 0) >=
            (state.saved.published_version ?? 0) &&
        incoming.every(row => row.revision === questions[row.id].revision)
    const saved = current ? update.record : state.saved
    return { ...state, saved, questions }
}
