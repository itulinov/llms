import {
    getQuestionTypes,
    parseAnswerNumber
} from '../../../../Questions/answers.js'
import { hasQuestionText } from '../../../../Questions/conditions.js'

export function getDraftByType(state) {
    const types = getQuestionTypes()
    const { answer, question } = state
    if (question.type === types.numerical) {
        const value = String(answer?.value ?? '')
        return { value }
    }

    if (question.type === types.order && !answer) {
        const ordered_ids = question.options.map(option => option.id)
        return { ordered_ids }
    }

    return answer ?? {}
}

export function getAnswerByType(question, draft) {
    const types = getQuestionTypes()
    if (question.type === types.numerical) {
        const value = parseAnswerNumber(draft.value)
        return value === null ? null : { value }
    }

    if (question.type === types.gap) {
        return hasQuestionText(draft.text) ? draft : null
    }

    if (question.type === types.match) {
        if (!draft.pairs?.length) {
            return null
        }
        if (draft.pairs.length !== question.left.length) {
            throw new RangeError('Составьте все пары.')
        }
        return draft
    }

    if (question.type === types.multiple) {
        return draft.option_ids?.length ? draft : null
    }

    return draft.option_id || draft.ordered_ids ? draft : null
}

export function hasInput(draft) {
    const text = hasQuestionText(draft.text)
    return Boolean(draft.option_id || draft.option_ids?.length ||
        draft.ordered_ids || draft.pairs?.length || text || draft.value?.trim())
}

export function getAttemptMessageByState(state) {
    if (!state.attempts_remaining) {
        return 'Попытки исчерпаны.'
    }

    if (state.answer_locked) {
        return 'Ответ изменить нельзя.'
    }

    return state.attempts_used ? 'Можно ответить ещё раз.' : ''
}

// Сравниваем сам ввод, включая незавершённое число и неполные пары.
// Порядок выбора важен только для ранжирования.
export function hasDraftChanges(state, draft) {
    const saved = getDraftByType(state)
    if (draft.ordered_ids) {
        return draft.ordered_ids.some((id, i) => id !== saved.ordered_ids[i])
    }

    if (draft.option_ids) {
        const selected = new Set(saved.option_ids)
        return draft.option_ids.length !== selected.size ||
            draft.option_ids.some(id => !selected.has(id))
    }

    if (draft.pairs) {
        const pairs = saved.pairs ?? []
        const entries = pairs.map(pair => [pair.left_id, pair.right_id])
        const selected = new Map(entries)
        return draft.pairs.length !== selected.size ||
            draft.pairs.some(pair => selected.get(pair.left_id) !== pair.right_id)
    }

    return draft.option_id !== saved.option_id ||
        draft.value !== saved.value || (draft.text ?? '') !== (saved.text ?? '')
}

export function toggleOption(ids, id) {
    const option_ids = ids.includes(id)
        ? ids.filter(value => value !== id)
        : [...ids, id]
    return { option_ids }
}

export function changePair(previous, left_id, right_id) {
    const pairs = previous.filter(pair => pair.left_id !== left_id)
    if (right_id) {
        pairs.push({ left_id, right_id })
    }
    return { pairs }
}

function indexPairs(right, pairs = []) {
    const entries = right.map(option => [option.id, option])
    const byId = new Map(entries)
    const selected = new Map()
    const used = new Set()
    for (const { left_id, right_id } of pairs) {
        const option = byId.get(right_id)
        selected.set(left_id, option)
        used.add(right_id)
    }
    return { selected, used }
}

export function moveOption(ids, index, direction) {
    const target = index + direction
    const ordered_ids = [...ids]
    ordered_ids[index] = ids[target]
    ordered_ids[target] = ids[index]
    return { ordered_ids }
}

export function getEditorByType(question, draft, editors) {
    const types = getQuestionTypes()
    const { type, options, max_choices } = question
    const { Choice, Match, Ranking, TextAnswer } = editors
    if (type === types.single) {
        return { Editor: Choice, rows: options, hint: 'Выберите один вариант' }
    }

    if (type === types.multiple) {
        const hint = max_choices
            ? 'Выберите не более ' + max_choices + ' вариантов'
            : 'Выберите подходящие варианты'
        return { Editor: Choice, rows: options, hint }
    }

    if (type === types.match) {
        const hint = 'Подберите соответствие для каждой строки'
        const match = indexPairs(question.right, draft.pairs)
        return { Editor: Match, rows: question.left, hint, match }
    }

    if (type === types.order) {
        const entries = options.map(option => [option.id, option])
        const byId = new Map(entries)
        const rows = draft.ordered_ids.map(id => byId.get(id))
        const hint = 'Расположите элементы в правильном порядке'
        return { Editor: Ranking, rows, hint }
    }

    const hint = type === types.numerical
        ? 'Введите число с запятой или точкой'
        : 'Введите ответ'
    const rows = [{ id: question.item_id }]
    return { Editor: TextAnswer, rows, hint }
}
