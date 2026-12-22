export function getQuestionTypeLabels() {
    return {
        multiple_choice: 'Единственный выбор',
        multiple_response: 'Множественный выбор',
        gap_fill: 'Текстовый ввод',
        numerical_fill_in_blank: 'Цифровой ввод',
        match_item: 'Соответствие',
        order: 'Ранжирование'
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
    if (type === 'multiple_choice') {
        return { settings: { shuffle_answers: false }, grading: {} }
    }

    if (type === 'multiple_response') {
        return {
            settings: { shuffle_answers: false, max_choices: null },
            grading: {}
        }
    }

    if (type === 'gap_fill') {
        return {
            settings: {},
            grading: { case_sensitive: false, trim_spaces: true }
        }
    }

    return { settings: {}, grading: {} }
}

export function newQuestion() {
    const type = 'multiple_choice'
    const options = getQuestionOptionsByType(type)
    return {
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

export function checkQuestionResponse(record, expectedId) {
    const data = record?.data
    const types = getQuestionTypeLabels()
    const statuses = getQuestionStatusLabels()
    const validId = record?.id && (!expectedId || record.id === expectedId)
    const validCard = validId && Number.isSafeInteger(record.revision) &&
        record.revision > 0 && Object.hasOwn(types, record.type) &&
        Object.hasOwn(statuses, record.status) &&
        typeof record.title === 'string' && Number.isFinite(record.default_points)
    const validData = data?.schema_version === 1 && Array.isArray(data.answers) &&
        data.settings && data.grading && data.feedback &&
        typeof data.comment === 'string'
    if (!validCard || !validData) {
        throw new Error('Не удалось прочитать карточку вопроса.')
    }
}

export function getQuestionDraft(record) {
    const points = String(record.default_points)
    return {
        code: record.code ?? '',
        title: record.title,
        type: record.type,
        status: record.status,
        default_points: points,
        content: record.content ?? '',
        data: record.data
    }
}

export function isQuestionChanged(original, draft) {
    const keys = Object.keys(original)
    for (const key of keys) {
        if (key !== 'data' && original[key] !== draft[key]) {
            return true
        }
    }
    if (original.data === draft.data) {
        return false
    }
    const before = JSON.stringify(original.data)
    const after = JSON.stringify(draft.data)
    return before !== after
}

// Без преобразования ответов можно сменить тип только у пустого набора
// с исходными настройками. Не теряем сохранённые варианты и параметры.
export function canChangeQuestionType(data) {
    const { answers, settings, grading } = data
    return !answers.length && !settings.shuffle_answers &&
        settings.max_choices == null && !grading.case_sensitive &&
        grading.trim_spaces !== false
}

function parsePoints(input) {
    const source = input.trim()
    const decimal = source.replace(',', '.')
    const valid = /^\+?(?:\d+(?:\.\d{0,4})?|\.\d{1,4})$/.test(decimal)
    const points = Number(decimal)
    if (!valid || points < 0.0001 || points > 99999999.9999) {
        throw new RangeError(
            'Укажите баллы от 0,0001 до 99999999,9999 ' +
            'с точностью до 4 знаков после запятой'
        )
    }
    return points
}

export function getQuestionBody(draft, saved) {
    const { code, title, type, status, content, data } = draft
    const points = parsePoints(draft.default_points)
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

export function getUsageMessage(record) {
    if (!record.id) {
        return 'Сохраните вопрос для просмотра связанных тестов'
    }
    if (!record.tests_count) {
        return 'Вопрос не используется в тестах'
    }
    return 'Количество связанных тестов — ' + record.tests_count
}
