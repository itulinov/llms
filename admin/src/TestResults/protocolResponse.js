import { getQuestionTypes } from '../Questions/answers.js'
import { hasQuestionText } from '../Questions/conditions.js'
import { isAssignmentTime, isEarlier } from '../TestAssignments/dates.js'
import { getTestNumberText, isTestInteger } from '../Tests/numbers.js'
import {
    getValidConditionByType,
    isOperand,
    isTestUUID
} from '../Tests/testResponse.js'
import { getEventTypes, positiveInt64, resultUUID } from './helpers.js'
import { hasResultPage } from './resultResponse.js'

function hasOptions(options, partial) {
    if (partial && options === undefined) {
        return true
    }
    if (!Array.isArray(options) || !options.length) {
        return false
    }
    const ids = new Set()
    for (const option of options) {
        if (!isTestUUID(option?.id) || typeof option.text !== 'string') {
            return false
        }
        const id = option.id.toLowerCase()
        ids.add(id)
    }
    return ids.size === options.length
}

function getOptionsByType(row, partial) {
    const types = getQuestionTypes()
    const { type, options, left, right, max_choices } = row
    if (type === types.match) {
        return options === undefined && max_choices === undefined &&
            hasOptions(left, partial) && hasOptions(right, partial) &&
            left?.length === right?.length
    }

    if (left !== undefined || right !== undefined) {
        return false
    }

    if (type === types.multiple) {
        const limited = isTestInteger(max_choices) &&
            (!options || max_choices <= options.length)
        return hasOptions(options, partial) &&
            (max_choices === undefined || limited)
    }

    if (type === types.single || type === types.order) {
        return max_choices === undefined && hasOptions(options, partial)
    }

    return (type === types.gap || type === types.numerical) &&
        options === undefined && max_choices === undefined
}

// Схема 012 могла сохранить ответ без порядка выдачи. В этом случае
// проверяем UUID и повторы, но не подставляем варианты из решения.
function hasSelection(ids, options, all = false) {
    if (!Array.isArray(ids) || !ids.length || !ids.every(isTestUUID)) {
        return false
    }
    const values = ids.map(id => id.toLowerCase())
    const selected = new Set(values)
    if (selected.size !== ids.length) {
        return false
    }
    if (!options) {
        return true
    }
    const keys = options.map(option => option.id.toLowerCase())
    const issued = new Set(keys)
    return (!all || selected.size === issued.size) &&
        values.every(id => issued.has(id))
}

function hasPairs(row, pairs) {
    if (!Array.isArray(pairs)) {
        return false
    }
    const left = pairs.map(pair => pair?.left_id)
    const right = pairs.map(pair => pair?.right_id)
    return hasSelection(left, row.left, true) &&
        hasSelection(right, row.right, true)
}

function getAnswerValidityByType(row, answer) {
    if (!answer || typeof answer !== 'object') {
        return false
    }
    const keys = Object.keys(answer)
    if (keys.length !== 1) {
        return false
    }
    const types = getQuestionTypes()
    if (row.type === types.numerical) {
        return isOperand(answer.value)
    }

    if (row.type === types.gap) {
        return hasQuestionText(answer.text)
    }

    if (row.type === types.match) {
        return hasPairs(row, answer.pairs)
    }

    if (row.type === types.single) {
        return hasSelection([answer.option_id], row.options)
    }

    if (row.type === types.multiple) {
        return hasSelection(answer.option_ids, row.options) &&
            (!row.max_choices || answer.option_ids.length <= row.max_choices)
    }

    return row.type === types.order &&
        hasSelection(answer.ordered_ids, row.options, true)
}

function hasSolution(row) {
    const { correct_answers, correct_conditions, explanation, feedback } = row
    if (explanation !== undefined && typeof explanation !== 'string' ||
        feedback !== undefined && typeof feedback !== 'string') {
        return false
    }
    if (correct_conditions !== undefined) {
        const valid = value => getValidConditionByType(row.type, value)
        return correct_answers === undefined &&
            Array.isArray(correct_conditions) &&
            correct_conditions.length > 0 && correct_conditions.every(valid)
    }
    return Array.isArray(correct_answers) && correct_answers.length > 0 &&
        correct_answers.every(value => getAnswerValidityByType(row, value))
}

function isQuestionScore(value) {
    return Number.isFinite(value) && value >= 0 && value <= 99999999.9999 &&
        /^\d+(\.\d{1,4})?$/.test(value)
}

function hasGrade(row, question, partial) {
    const { score, answer, is_correct, answered_at } = row
    if (!(partial && score === null) &&
        (!isQuestionScore(score) || score > question.max_score)) {
        return false
    }
    if (answer === null) {
        return is_correct === null && (score === null || score === 0)
    }
    return getAnswerValidityByType(question, answer) &&
        (typeof is_correct === 'boolean' || partial && is_correct === null) &&
        (isAssignmentTime(answered_at) || partial && answered_at === null)
}

function hasQuestionState(row, partial) {
    const { started_at, question_deadline, time_expired, cleared } = row
    const { attempts_used, max_attempts, answer, answered_at } = row
    if (typeof time_expired !== 'boolean' || typeof cleared !== 'boolean' ||
        !Number.isInteger(attempts_used) || attempts_used < 0 ||
        !(isTestInteger(max_attempts) || partial && max_attempts === undefined) ||
        !isQuestionScore(row.max_score) || row.max_score === 0 ||
        !hasGrade(row, row, partial)) {
        return false
    }
    const multiple = max_attempts > 1
    if (multiple && (attempts_used > max_attempts ||
        (attempts_used > 0) !== (answer !== null))) {
        return false
    }
    if (!multiple && attempts_used !== 0) {
        return false
    }
    if (started_at === null) {
        return answer === null && answered_at === null && !cleared &&
            question_deadline === null && !time_expired
    }
    if (!isAssignmentTime(started_at) || cleared && answer !== null ||
        answer === null && answered_at !== null ||
        answered_at !== null && isEarlier(answered_at, started_at)) {
        return false
    }
    if (question_deadline === null) {
        return !time_expired
    }
    return isAssignmentTime(question_deadline) &&
        isEarlier(started_at, question_deadline)
}

function hasQuestion(row, attempt, partial) {
    return isTestUUID(row?.item_id) && isTestUUID(row.question_id) &&
        isTestUUID(row.section_id) && row.attempt_id === attempt.id &&
        positiveInt64(row.question_revision) !== null &&
        isTestInteger(row.position) && isTestInteger(row.section_position) &&
        typeof row.content === 'string' && getOptionsByType(row, partial) &&
        hasSolution(row) && hasQuestionState(row, partial)
}

function sectionIndex(attempt) {
    const sections = new Map()
    let start = 0
    for (const section of attempt.sections) {
        const key = resultUUID(section.section_id)
        const count = section.issued_count
        sections.set(key, { start, count })
        start += count
    }
    return sections
}

export function checkResultQuestions(page, query) {
    const { attempt, sectionId, offset } = query
    const sections = sectionIndex(attempt)
    const partial = attempt.legacy && !sections.size
    const selected = sections.get(sectionId)
    const total = sectionId ? selected?.count : attempt.issued_count
    if (!hasResultPage(page, query, total) || !Number.isInteger(page.total) ||
        page.total > attempt.issued_count) {
        throw new Error('Не удалось прочитать протокол вопросов.')
    }
    const ids = new Set()
    let previous = 0
    for (const [index, row] of page.items.entries()) {
        if (!hasQuestion(row, attempt, partial)) {
            throw new Error('Не удалось прочитать вопрос протокола.')
        }
        const id = resultUUID(row.item_id)
        const key = resultUUID(row.section_id)
        const section = sections.get(key)
        const position = sectionId ? row.section_position : row.position
        const expected = Number(offset) + index + 1
        const matches = section && row.section_position <= section.count &&
            row.position === section.start + row.section_position
        if (ids.has(id) || sectionId && key !== sectionId ||
            row.position <= previous ||
            !partial && (!matches || position !== expected)) {
            throw new Error('Нарушен состав или порядок вопросов протокола.')
        }
        ids.add(id)
        previous = row.position
    }
    const target = query.expected
    if (target?.item_id) {
        const row = page.items.find(item => item.item_id === target.item_id)
        const section = resultUUID(target.section_id)
        if (!row || resultUUID(row.section_id) !== section ||
            row.position !== target.position ||
            row.section_position !== target.section_position) {
            throw new Error('В протоколе нет выбранного вопроса.')
        }
    }
}

function getEventValidityByType(row, question, legacy) {
    const types = getEventTypes()
    const { event_type, attempt_number, answer, answered_at } = row
    if (event_type === types.legacy) {
        return legacy && row.sequence_number === 1 && attempt_number === null &&
            answer !== null && hasGrade(row, question, true)
    }

    if (event_type === types.cleared) {
        return question.max_attempts === 1 && attempt_number === null &&
            answer === null && row.sequence_number !== 1 &&
            isAssignmentTime(answered_at) &&
            hasGrade(row, question, false)
    }

    // До переноса на 013 несколько отправок могли оставить одно событие.
    if (event_type !== types.submitted || answer === null ||
        !hasGrade(row, question, false)) {
        return false
    }
    if (question.max_attempts === 1) {
        return attempt_number === null
    }
    return isTestInteger(attempt_number) &&
        attempt_number <= question.attempts_used &&
        (legacy || attempt_number === row.sequence_number)
}

function matchesLastEvent(row, question) {
    const types = getEventTypes()
    if (question.cleared) {
        return row.event_type === types.cleared
    }
    if (row.attempt_number !== null &&
        row.attempt_number !== question.attempts_used) {
        return false
    }
    const answer = JSON.stringify(question.answer)
    return JSON.stringify(row.answer) === answer &&
        row.is_correct === question.is_correct && row.score === question.score &&
        row.answered_at === question.answered_at
}

// У события нет собственного item_id. Сверяем последовательность, выданные
// варианты и последний ответ с выбранной строкой протокола.
export function checkResultEvents(page, query) {
    const { question, attempt, offset } = query
    const answered = question.answer !== null || question.cleared
    if (!hasResultPage(page, query) || (page.total !== 0) !== answered) {
        throw new Error('Не удалось прочитать историю ответов.')
    }
    const total = positiveInt64(page.total)
    let sequence = BigInt(offset)
    for (const row of page.items) {
        sequence += 1n
        if (positiveInt64(row?.sequence_number) !== sequence ||
            !getEventValidityByType(row, question, attempt.legacy) ||
            sequence === total && !matchesLastEvent(row, question)) {
            throw new Error('Событие не соответствует истории ответов.')
        }
    }
    if (query.sequence && !page.items.some(row =>
        getTestNumberText(row.sequence_number) === query.sequence)) {
        throw new Error('На странице нет выбранного события.')
    }
}
