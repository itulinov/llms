export const id = '81000000-0000-4000-8000-000000000001'
export const employee = '81000000-0000-4000-8000-000000000002'
export const testId = '81000000-0000-4000-8000-000000000003'
export const version = '81000000-0000-4000-8000-000000000004'
export const admin = '81000000-0000-4000-8000-000000000005'
export const operation = '81000000-0000-4000-8000-000000000006'
export const first = '81000000-0000-4000-8000-00000000000a'
export const second = '81000000-0000-4000-8000-00000000000b'
export const section = '81000000-0000-4000-8000-00000000000c'
export const item = '81000000-0000-4000-8000-00000000000d'
export const questionId = '81000000-0000-4000-8000-00000000000e'
export const other = '81000000-0000-4000-8000-00000000000f'
export const start = '2026-12-31T12:00:00Z'
export const submitted = '2026-12-31T12:00:01Z'
export const end = '2026-12-31T12:00:12.000001Z'
export const finished = '2026-12-31T14:00:00Z'
export const now = '2026-12-31T14:02:00Z'
export const base = '/api/admin/test-results/' + id
export const attemptsPath = base + '/attempts'
export const questionsPath = attemptsPath + '/' + first + '/questions'
export const reason = 'Ошибочное назначение'
export const paging = { limit: 50, offset: 0 }
export const totals = {
    score: 7.4999, max_score: 10, score_percent: 75, is_passed: false,
    grade: null, finish_reason: 'submitted', duration_seconds: 12.000001
}
export const saved = {
    ...totals, id, revision: 7, collaborator_id: employee,
    collaborator_fullname: 'Петров', test_id: testId, test_name: 'Проверка',
    test_version_id: version, version: 3, finished_at: finished,
    credited_attempt_id: first, credited_attempt_number: 1, valid_until: null,
    validity: 'current', server_time: now, test_code: null, position_id: null,
    position_name: null, org_id: null, org_name: null, subdivision_id: null,
    subdivision_name: null, source_type: 'manual', assigned_at: start,
    started_at: start, result_policy: 'best', attempts_started: 2,
    credited_started_at: start, credited_finished_at: end,
    invalidated_at: null, invalidated_by: null, invalidated_by_login: null,
    invalidation_reason: null
}
export const confirmation = {
    assignment_id: id, operation_id: operation, revision: 8
}
export const invalidated = {
    ...saved, revision: 8, validity: 'invalidated',
    invalidated_at: now, invalidated_by: admin, invalidated_by_login: 'admin',
    invalidation_reason: reason
}
export const credited = {
    ...totals, assignment_id: id, id: first, attempt_number: 1,
    is_credited: true, started_at: start, finished_at: end,
    effective_due_at: null, issued_count: 1, legacy: false
}
export const last = {
    ...credited, id: second, attempt_number: 2, is_credited: false,
    score: 0, score_percent: 0, started_at: end, finished_at: finished,
    finish_reason: 'deadline', effective_due_at: finished,
    duration_seconds: 7187.999999
}
export const part = {
    section_id: section, section_number: 1, name: 'Раздел',
    started_at: start, finished_at: end, finish_reason: 'submitted',
    duration_seconds: 12.000001, issued_count: 1, answered_count: 1,
    score: 7.4999, max_score: 10, score_percent: 75, passing_percent: 75,
    passing_points: null, is_passed: false
}
export const attempt = {
    ...credited, sections: [part], require_all_sections: true
}
export const question = {
    attempt_id: first, section_id: section, question_id: questionId,
    question_revision: 3, item_id: item, position: 1, section_position: 1,
    type: 'numerical_fill_in_blank', content: 'Число', max_attempts: 2,
    started_at: start, question_deadline: '2026-12-31T12:00:10Z',
    answered_at: submitted, attempts_used: 2, cleared: false, time_expired: true,
    answer: { value: 0 }, is_correct: false, score: 0, max_score: 10,
    correct_conditions: [
        { operator: 'range', value: -999999999.999999, upper_bound: -0.000001 }
    ],
    feedback: 'Ошибка', explanation: 'Нужно отрицательное число'
}
export const event = {
    event_type: 'submitted', sequence_number: 2, attempt_number: 2,
    answered_at: submitted, answer: { value: 0 }, is_correct: false, score: 0
}

export const markup = '<img src="x"> & <b>«Ё»</b>\n\'вторая строка\''
export const longAnswer = '  ' + markup + '\n' + 'слово'.repeat(1000) + '  '
const options = [
    { id: second, text: 'Б' }, { id: first, text: 'А' },
    { id: other, text: markup }
]
const match = {
    type: 'match_item', content: 'Сопоставьте значения',
    left: options.slice(0, 2),
    right: [{ id: section, text: ' Да ' }, { id: item, text: 'ДА' }],
    answer: { pairs: [
        { left_id: second, right_id: item },
        { left_id: first, right_id: section }
    ] },
    correct_answers: [{ pairs: [
        { left_id: second, right_id: section },
        { left_id: first, right_id: item }
    ] }],
    is_correct: true, score: 7.4999, max_score: 7.4999
}
const choice = {
    type: 'multiple_choice', content: 'Выберите один вариант', options,
    answer: { option_id: first.toUpperCase() },
    correct_answers: [{ option_id: other }]
}
const textConditions = [
    { operator: 'eq', text: ' Условие\n1 ' },
    { operator: 'contains', text: '<текст>' }
]
const numericConditions = [
    { operator: 'eq', value: -999999999.999999 },
    { operator: 'gt', value: 0 },
    { operator: 'gte', value: 0.000001 },
    { operator: 'lt', value: -1 },
    { operator: 'lte', value: -0.000002 },
    { operator: 'range', value: -10, upper_bound: -0.000002 },
    { operator: 'tolerance', value: 1, tolerance: 0 }
]
const skipped = {
    type: 'gap_fill', content: 'Пропущенный вопрос',
    answer: null, is_correct: null, answered_at: null,
    correct_answers: [{ text: 'Образец' }]
}

export const protocolQuestions = [
    choice,
    {
        type: 'multiple_response', content: 'Несколько вариантов', options,
        answer: { option_ids: [first, second] }, max_choices: 2,
        correct_answers: [{ option_ids: [first, other] }]
    },
    {
        type: 'gap_fill', content: markup, answer: { text: longAnswer },
        correct_conditions: textConditions, feedback: 'Отзыв\n' + markup,
        explanation: 'Разбор\n' + markup
    },
    {
        type: question.type, content: 'Число с условиями', max_attempts: 2,
        answer: question.answer, correct_conditions: numericConditions,
        attempts_used: 2, time_expired: true,
        question_deadline: question.question_deadline
    },
    match,
    {
        type: 'order', content: 'Задайте порядок', options,
        answer: { ordered_ids: [other, second, first] },
        correct_answers: [{ ordered_ids: [first, second, other] }]
    },
    {
        type: 'gap_fill', content: 'Эталоны', answer: { text: 'Ответ' },
        correct_answers: [{ text: 'один' }, { text: 'два' }]
    },
    {
        type: question.type, content: 'Числовые эталоны',
        answer: { value: -0.000001 },
        correct_answers: [{ value: 0 }, { value: 999999999.999999 }]
    },
    { ...skipped, cleared: true, content: 'Очистка' },
    skipped,
    ...Array(41).fill({ ...skipped, started_at: null })
].map((fields, i) => ({
    attempt_id: first, section_id: section, question_id: crypto.randomUUID(),
    question_revision: 1, item_id: crypto.randomUUID(),
    position: i + 1, section_position: i + 1, started_at: start,
    answered_at: submitted, max_attempts: 1, attempts_used: 0,
    question_deadline: null, time_expired: false, cleared: false,
    is_correct: false, score: 0, max_score: i ? 0.05 : 0.0501, ...fields
}))

export function protocolEvents(row) {
    const { answer, answered_at, score, is_correct } = row
    const accepted = {
        ...event, sequence_number: 1, attempt_number: null,
        answer, answered_at, score, is_correct
    }
    if (row.cleared) {
        const changes = Array.from({ length: 50 }, (_, i) => ({
            ...accepted, sequence_number: i + 1, is_correct: false,
            answer: { text: 'Изменение ' + (i + 1) }, answered_at: submitted
        }))
        return [...changes, {
            ...accepted, event_type: 'cleared', sequence_number: 51,
            answered_at: '2026-12-31T12:00:01.000001Z'
        }]
    }
    if (row.max_attempts === 2) {
        return [
            { ...event, sequence_number: 1, attempt_number: 1,
                answer: { value: -0.000001 } },
            event
        ]
    }
    return row.answer ? [accepted] : []
}

export const hiddenResult = { completion_message: 'Готово' }
export const cancelledResult = { completion_message: 'Результат аннулирован' }
export const portalScore = { score: 7.4999, max_score: 10, score_percent: 75, is_passed: false }
export const portalSection = { section_id: section, name: 'Раздел', ...portalScore }
export const portalSummary = {
    test_name: saved.test_name, version: saved.version, finished_at: saved.finished_at,
    credited_attempt_number: 1, valid_until: null, validity: 'current', legacy: false,
    can_review: true, sections: [portalSection], ...portalScore
}
export const portalResult = { ...hiddenResult, summary: portalSummary }
export const portalAttempt = {
    attempt_number: 1, is_credited: true, started_at: start, finished_at: end, ...portalScore
}

export function reviewQuestion(row) {
    const visible = [
        'item_id', 'section_id', 'type', 'content', 'options', 'left', 'right', 'max_choices',
        'answer', 'is_correct', 'correct_answers', 'correct_conditions', 'feedback', 'explanation'
    ]
    const fields = Object.entries(row).filter(([key]) => visible.includes(key))
    return { ...Object.fromEntries(fields), question_number: row.position }
}

export const reviewItems = protocolQuestions.map(reviewQuestion)
