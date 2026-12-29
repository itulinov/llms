import {
    canEditAnswers,
    getAnswerDataByType,
    getAnswerDraftByType,
    getQuestionTypes,
    hasExtendedConditions,
    newAnswerId as newUUID
} from './answers.js'
import { isTestInteger, parseTestInteger } from '../Tests/numbers.js'

export function getQuestionTypeLabels() {
    const types = getQuestionTypes()
    return {
        [types.single]: 'Единственный выбор',
        [types.multiple]: 'Множественный выбор',
        [types.gap]: 'Текстовый ввод',
        [types.numerical]: 'Цифровой ввод',
        [types.match]: 'Соответствие',
        [types.order]: 'Ранжирование'
    }
}

export function getQuestionStatusLabels() {
    return {
        draft: 'Черновик',
        active: 'Активный',
        archive: 'Архивный'
    }
}

export function getQuestionOptionsByType(type) {
    const types = getQuestionTypes()
    if (type === types.single) {
        return { settings: { shuffle_answers: false }, grading: {} }
    }

    if (type === types.multiple) {
        return {
            settings: { shuffle_answers: false, max_choices: null },
            grading: {}
        }
    }

    if (type === types.gap) {
        return {
            settings: {},
            grading: { case_sensitive: false, trim_spaces: true }
        }
    }

    return { settings: {}, grading: {} }
}

export function getQuestionFlagsByType(type) {
    const types = getQuestionTypes()
    if (type === types.single || type === types.multiple) {
        return {
            group: 'settings',
            labels: { shuffle_answers: 'Перемешивать варианты' }
        }
    }

    if (type === types.gap) {
        return {
            group: 'grading',
            labels: {
                case_sensitive: 'Учитывать регистр',
                trim_spaces: 'Удалять пробелы по краям'
            }
        }
    }

    return { labels: {} }
}

export function newQuestion() {
    const createKey = newUUID()
    const types = getQuestionTypes()
    const type = types.single
    const options = getQuestionOptionsByType(type)
    return {
        createKey,
        code: '',
        title: '',
        type,
        status: 'draft',
        default_points: 1,
        content: '',
        data: {
            schema_version: 1,
            answers: [],
            ...options,
            feedback: { correct: '', incorrect: '' },
            comment: ''
        }
    }
}

function isObject(value) {
    return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function isNullableText(value) {
    return value === null || typeof value === 'string'
}

function isTimestamp(value) {
    if (typeof value !== 'string') {
        return false
    }
    const time = Date.parse(value)
    return Number.isFinite(time)
}

function hasQuestionMetadata(record, expectedId) {
    return typeof record?.id === 'string' && record.id !== '' &&
        (!expectedId || record.id === expectedId) &&
        Number.isSafeInteger(record.revision) && record.revision > 0 &&
        Number.isSafeInteger(record.tests_count) && record.tests_count >= 0 &&
        isTimestamp(record.created_at) && isTimestamp(record.updated_at) &&
        isNullableText(record.created_by) && isNullableText(record.updated_by)
}

function checkQuestionVersion(data) {
    if (data?.schema_version !== 1 && data?.schema_version !== 2) {
        throw new Error('Не удалось прочитать карточку вопроса. ' +
            'Поддерживаются только версии 1 и 2 документа вопроса.')
    }
}

function hasVersionFields(data) {
    const { settings, feedback } = data
    if (data.schema_version === 1) {
        return !('hint' in data) && !('explanation' in feedback) &&
            !('max_attempts' in settings) && !('time_limit_seconds' in settings)
    }

    const seconds = settings.time_limit_seconds
    return isTestInteger(settings.max_attempts) &&
        (seconds === null || isTestInteger(seconds)) &&
        typeof data.hint === 'string' && typeof feedback.explanation === 'string'
}

function hasQuestionOptions(type, data) {
    const { settings, grading } = data
    if (!isObject(settings) || !isObject(grading) || !hasVersionFields(data)) {
        return false
    }

    const types = getQuestionTypes()
    if (type === types.gap) {
        return typeof grading.case_sensitive === 'boolean' &&
            typeof grading.trim_spaces === 'boolean'
    }

    const shuffle = typeof settings.shuffle_answers === 'boolean'
    if (type === types.multiple) {
        const limit = settings.max_choices
        return shuffle && (limit === null || Number.isSafeInteger(limit))
    }

    return type !== types.single || shuffle
}

export function checkQuestionResponse(record, expectedId) {
    const data = record?.data
    checkQuestionVersion(data)
    const types = getQuestionTypeLabels()
    const statuses = getQuestionStatusLabels()
    const validCard = hasQuestionMetadata(record, expectedId) &&
        isNullableText(record.code) && isNullableText(record.content) &&
        typeof record.type === 'string' && Object.hasOwn(types, record.type) &&
        typeof record.status === 'string' &&
        Object.hasOwn(statuses, record.status) &&
        typeof record.title === 'string' && Number.isFinite(record.default_points)
    const validData = Array.isArray(data?.answers) &&
        record.answers_count === data.answers.length &&
        isObject(data.feedback) && typeof data.feedback.correct === 'string' &&
        typeof data.feedback.incorrect === 'string' &&
        typeof data.comment === 'string' && hasQuestionOptions(record.type, data)
    if (!validCard || !validData ||
        !canEditAnswers(record.type, data.answers, data.schema_version)) {
        throw new Error('Не удалось прочитать карточку вопроса.')
    }
}

export function getQuestionDraft(record) {
    checkQuestionVersion(record.data)
    const points = String(record.default_points)
    const copy = structuredClone(record.data)
    const source = getAnswerDraftByType(record.type, copy)
    const max_attempts = String(source.settings.max_attempts ?? 1)
    const time_limit_seconds = String(source.settings.time_limit_seconds ?? '')
    const settings = { ...source.settings, max_attempts, time_limit_seconds }
    const explanation = source.feedback.explanation ?? ''
    const feedback = { ...source.feedback, explanation }
    const data = { ...source, settings, feedback, hint: source.hint ?? '' }
    return {
        code: record.code ?? '',
        title: record.title,
        type: record.type,
        status: record.status,
        default_points: points,
        content: record.content ?? '',
        data
    }
}

// Порядок свойств в JSON ответа может отличаться от порядка полей формы.
// У массива ответов значим каждый индекс.
function sameQuestionData(before, after) {
    if (before === after) {
        return true
    }
    if (!before || !after || typeof before !== 'object' ||
        typeof after !== 'object') {
        return false
    }
    if (Array.isArray(before) !== Array.isArray(after)) {
        return false
    }
    const keys = Object.keys(before)
    const next = Object.keys(after)
    return keys.length === next.length && keys.every(key =>
        Object.hasOwn(after, key) && sameQuestionData(before[key], after[key])
    )
}

export function isQuestionChanged(original, draft) {
    return !sameQuestionData(original, draft)
}

// При восстановлении сохраняем незавершённый ввод без разбора чисел.
// После потери ответа POST версия первой записи уже может быть второй.
export function getQuestionState(saved, draft = null) {
    const original = saved && getQuestionDraft(saved)
    if (!draft) {
        return { saved, original, draft: null }
    }

    const data = { ...draft.data, schema_version: saved.data.schema_version }
    const next = { ...draft, data }
    const changed = isQuestionChanged(original, next)
    return { saved, original, draft: changed ? next : null }
}

function parsePoints(input) {
    const source = input.trim()
    const decimal = source.replace(',', '.')
    const valid = /^\+?(?:\d+(?:\.\d{0,4})?|\.\d{1,4})$/.test(decimal)
    const points = Number(decimal)
    if (!valid || points < 0.0001 || points > 99999999.9999) {
        const error = new RangeError(
            'Укажите баллы от 0,0001 до 99999999,9999 ' +
            'с точностью до 4 знаков после запятой'
        )
        error.field = 'default_points'
        throw error
    }
    return points
}

// В форме обе версии редактируются одинаково. Выбираем формат только при
// записи, в том числе после восстановления первой редакции по ключу POST.
function getDocumentByVersion({ type, data }, saved) {
    checkQuestionVersion(data)
    if (saved.data) {
        checkQuestionVersion(saved.data)
    }
    const { settings, feedback, hint, ...document } = data
    const { max_attempts, time_limit_seconds, ...options } = settings
    const { explanation, ...messages } = feedback
    const attempts = parseTestInteger(max_attempts, 'data.settings.max_attempts')
    if (attempts === null) {
        const error = new RangeError('Укажите количество попыток ответа')
        error.field = 'data.settings.max_attempts'
        throw error
    }
    const timeField = 'data.settings.time_limit_seconds'
    const seconds = parseTestInteger(time_limit_seconds, timeField)
    if (data.schema_version === 1 && saved.data?.schema_version !== 2 &&
        attempts === 1 && seconds === null && !hint && !explanation &&
        !hasExtendedConditions(type, data.answers)) {
        return { ...document, settings: options, feedback: messages }
    }

    const extended = {
        ...options,
        max_attempts: attempts,
        time_limit_seconds: seconds
    }
    return { ...data, schema_version: 2, settings: extended }
}

export function getQuestionBody(draft, saved) {
    const { code, title, type, status, content } = draft
    const points = parsePoints(draft.default_points)
    const document = getDocumentByVersion(draft, saved)
    const data = getAnswerDataByType(type, document)
    const storedCode = code.trim() ? code : null
    const body = {
        code: storedCode,
        title,
        type,
        status,
        default_points: points,
        content: content || null,
        data
    }
    if (saved.id) {
        body.revision = saved.revision
    }
    return body
}

export function getUsageMessage(id, list) {
    if (!id) {
        return 'Сохраните вопрос для просмотра связанных тестов'
    }
    if (list.total) {
        return 'Количество связанных тестов — ' + list.total
    }
    return list.error || list.busy ? '' : 'Вопрос не используется в тестах'
}

function getChoiceWarning(answers) {
    const marked = []
    for (const [index, answer] of answers.entries()) {
        if (answer.is_correct) {
            marked.push(index + 1)
        }
    }
    if (marked.length < 2) {
        return ''
    }

    const numbers = marked.join(', ')
    return 'Правильными отмечены варианты ' + numbers +
        '. Выберите один правильный ответ или смените тип на множественный выбор.'
}

export function getAnswerLabelsByType(type, answers) {
    const types = getQuestionTypes()
    if (type === types.numerical) {
        return { add: 'Добавить значение' }
    }

    if (type === types.match) {
        return { add: 'Добавить пару' }
    }

    if (type === types.gap) {
        return { add: 'Добавить допустимый ответ', text: 'Допустимый ответ' }
    }

    if (type === types.order) {
        return { add: 'Добавить элемент', text: 'Элемент' }
    }

    const single = type === types.single
    const control = single ? 'radio' : 'checkbox'
    const warning = single ? getChoiceWarning(answers) : ''
    return { add: 'Добавить ответ', text: 'Ответ', control, warning }
}
