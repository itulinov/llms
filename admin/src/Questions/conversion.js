import { getQuestionTypes } from './answers.js'
import { getQuestionOptionsByType } from './helpers.js'

function getTypeLosses() {
    return {
        answers: 'answers',
        marks: 'marks',
        order: 'order',
        settings: 'settings'
    }
}

function hasLimit(settings) {
    const limit = String(settings.max_choices ?? '')
    return limit.trim() !== ''
}

function hasCustomOptions({ settings, grading }) {
    return settings.shuffle_answers || hasLimit(settings) ||
        grading.case_sensitive || grading.trim_spaces === false
}

function uncheck({ id, text }) {
    return { id, text, is_correct: false }
}

function getSingleChoice(data) {
    const losses = getTypeLosses()
    const settings = { shuffle_answers: data.settings.shuffle_answers }
    const marked = data.answers.filter(item => item.is_correct)
    if (marked.length > 1) {
        const answers = data.answers.map(uncheck)
        return { answers, settings, loss: losses.marks }
    }

    const loss = hasLimit(data.settings) ? losses.settings : null
    return { answers: data.answers, settings, loss }
}

function getConversionByType(card, type) {
    const types = getQuestionTypes()
    const losses = getTypeLosses()
    const { data } = card
    const choice = card.type === types.single || card.type === types.multiple
    const toChoice = type === types.single || type === types.multiple
    if (card.type === types.single && type === types.multiple) {
        const { shuffle_answers } = data.settings
        const settings = { shuffle_answers, max_choices: null }
        return { answers: data.answers, settings, loss: null }
    }

    if (card.type === types.multiple && type === types.single) {
        return getSingleChoice(data)
    }

    if (card.type === types.order && toChoice) {
        const answers = data.answers.map(uncheck)
        const ordered = data.answers.some(item => item.correct_order)
        return { answers, loss: ordered ? losses.order : null }
    }

    const lostOptions = hasCustomOptions(data) ? losses.settings : null
    if (choice && type === types.order) {
        const answers = data.answers.map(({ id, text }, index) => ({
            id, text, correct_order: index + 1
        }))
        const marked = data.answers.some(item => item.is_correct)
        return { answers, loss: marked ? losses.marks : lostOptions }
    }

    const loss = data.answers.length ? losses.answers : lostOptions
    return { answers: [], loss }
}

// Пока администратор не подтвердил потерю данных, карточка остаётся прежней.
export function getTypeChange(card, type) {
    if (card.type === type) {
        return { card, loss: null }
    }

    const options = getQuestionOptionsByType(type)
    const { loss, ...changes } = getConversionByType(card, type)
    const { max_attempts, time_limit_seconds } = card.data.settings
    const specific = changes.settings ?? options.settings
    const settings = { ...specific, max_attempts, time_limit_seconds }
    const data = { ...card.data, ...options, ...changes, settings }
    return { card: { ...card, type, data }, loss }
}

export function getTypeWarningByLoss({ loss, card }) {
    if (!loss) {
        return ''
    }

    const losses = getTypeLosses()
    if (loss === losses.answers) {
        return 'При изменении типа существующие варианты ответов и связанные ' +
            'с ними настройки будут удалены.\n\nПродолжить?'
    }

    const keepText = 'Тексты вариантов ответов сохранятся.\n\n'
    const kept = card.data.answers.length ? keepText : ''
    if (loss === losses.marks) {
        return kept + 'Отметки правильных ответов и настройки, недоступные ' +
            'для нового типа, будут удалены.'
    }

    if (loss === losses.order) {
        return kept + 'Порядок вариантов больше не будет определять ' +
            'правильный ответ.'
    }

    return kept + 'Настройки, недоступные для нового типа, будут удалены.\n\n' +
        'Продолжить?'
}
