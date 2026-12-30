import assert from 'node:assert/strict'
import { test } from 'node:test'
import { act, createElement } from '../admin/node_modules/react/index.js'
import { createRoot } from '../admin/node_modules/react-dom/client.js'
import { renderToStaticMarkup } from '../admin/node_modules/react-dom/server.js'
import {
    formatTime,
    getAssignmentRequest,
    getAttempt,
    getNavigation,
    getOtherDeadlines,
    getRemaining,
    getTimerOrigin,
    getTransition,
    readPreview,
    submitPreview
} from '../admin/src/Tests/preview.js'
import {
    checkPreviewOutcome,
    checkPreviewResult,
    checkPreviewStart
} from '../admin/src/Tests/testResponse.js'
import {
    changePair,
    getAnswerByType,
    getAttemptMessageByState,
    getDraftByType,
    getEditorByType,
    hasDraftChanges,
    hasInput,
    moveOption,
    toggleOption
} from '../admin/src/Tests/TestCard/Preview/Question/helpers.js'
import {
    getPreviewRules
} from '../admin/src/Tests/TestCard/Preview/Introduction/helpers.js'
import {
    getAnswerTextByType,
    getOutcomeByStatus,
    getResultView,
    getReview,
    getScoreFields
} from '../admin/src/Tests/TestCard/Preview/Result/helpers.js'
import { usePreview } from '../admin/src/Tests/TestCard/Preview/usePreview.js'
import { useTimer } from '../admin/src/Tests/TestCard/Preview/Timing/useTimer.js'
import {
    preview,
    readmeExamples,
    readmeExtendedTest,
    readmeTest,
    savedTest
} from './test-publication-fixtures.mjs'

const options = [{ id: 'a', text: 'А' }, { id: 'b', text: 'Б' }]
const left = [{ id: 'x', text: 'X' }, { id: 'y', text: 'Y' }]
const right = [{ id: 'a', text: 'Да' }, { id: 'b', text: 'Да' }]

test('README согласует выдачу, переходы и разбор с проигрывателем', () => {
    const { publication, preview: examples } = readmeExamples()
    const record = readmeTest(publication)
    const { state: initial, answers, move, finish, result, hidden } = examples
    const { revision, question_revisions } = publication.publish
    assert.deepEqual(examples.start, {
        action: 'start', revision, question_revisions
    })
    checkPreviewStart(initial, record)
    const { state } = initial
    const { question } = state
    const [first, second] = publication.version.sections[0].items
    assert.equal(question.item_id, first.id)
    assert.equal(question.content, first.question_content)
    for (const option of question.options) {
        const { id, text } = option
        assert.deepEqual(option, { id, text })
    }
    const next = getTransition(initial, answers.multiple_choice, 2)
    assert.deepEqual(next.body, move)
    const current = {
        ...state, position: 2, section_answered: [true, false],
        answered_count: 1, question: { item_id: second.id }
    }
    const moved = { ...initial, state_version: 2, state: current }
    const last = getTransition(moved, answers.gap_fill, null)
    assert.deepEqual(last.body, finish)
    const scores = getScoreFields(result.result)
    assert.deepEqual(scores, [
        ['Баллы', '3 из 3'], ['Выполнение', '100,00 %'], ['Оценка', 'Зачёт']
    ])
    const [choice, text] = result.result.sections[0].review
    const choiceReview = getReview(choice)
    const textReview = getReview(text)
    assert.equal(choiceReview.actual, 'Москва')
    assert.equal(textReview.correct, 'метр\nм')
    assert.deepEqual(hidden.result, {
        completion_message: record.data.completion_message
    })
})

test('README согласует повторную попытку, срок ответа и разбор', () => {
    const { publication, preview: examples } = readmeExamples()
    const record = readmeTest(publication)
    const first = examples['retry-state']
    const { attempt, retry, expired } = examples
    checkPreviewStart(first, record)
    assert.deepEqual(first.state.answer, attempt.answer)
    assert.equal(first.state_version, attempt.state_version + 1)
    assert.equal(first.state.attempts_used, 1)
    assert.equal(first.state.attempts_remaining, 2)
    const message = getAttemptMessageByState(first.state)
    assert.equal(message, 'Можно ответить ещё раз.')
    const body = getAttempt(first, { text: ' КИЛОМЕТР ' })
    assert.deepEqual(body, retry)
    const remaining = getRemaining(first, 0)
    assert.equal(remaining.question, 25)
    const boundary = getRemaining(first, 25000)
    assert.equal(boundary.expired, true)

    checkPreviewStart(expired, record)
    assert.equal(expired.server_time, first.question_deadline)
    assert.equal(expired.state.time_expired, true)
    assert.deepEqual(expired.state.answer, first.state.answer)
    assert.equal(expired.state.attempts_used, 1)
    assert.throws(() => getAttempt(expired, retry.answer), /недоступна/)
    const navigation = getNavigation(expired.state, false)
    assert.equal(navigation.canFinish, true)
    const finish = getTransition(expired, retry.answer, null)
    assert.deepEqual(finish.body, examples['mixed-finish'])

    const review = examples['mixed-review']
    const { result } = examples.result
    result.sections[0].review[1] = review
    checkPreviewResult(result)
    assert.deepEqual(review.answer, retry.answer)
    const rendered = getReview(review)
    assert.equal(rendered.outcome, 'Верно')
    assert.deepEqual(rendered.conditions, ['Содержит «метр»', 'Равно «м»'])
})

test('README проводит две попытки и открывает разбор лучшей после finalize', () => {
    const examples = readmeExamples()
    const record = readmeExtendedTest(examples)
    const { sequence } = examples.preview
    assert.deepEqual(sequence.map(step => step.request.action), [
        'start', 'finish', 'advance_wait', 'next_attempt', 'finish', 'finalize'
    ])
    for (const [index, { request, response }] of sequence.entries()) {
        const previous = sequence[index - 1]?.response
        if (previous) {
            const body = request.action === 'finish'
                ? getTransition(previous, request.answer, null).body
                : getAssignmentRequest(previous, request.action)
            assert.deepEqual(body, request)
            assert.equal(response.state_version, previous.state_version + 1)
        }
        if (response.state) {
            checkPreviewStart(response, record)
            assert.equal(response.state.answer, null)
            assert.equal(getRemaining(response, 0).question, 30)
        } else {
            checkPreviewOutcome(response, record)
            if (!response.assignment.is_final) {
                assert.equal(response.credited_result.sections, undefined)
            }
        }
    }
    const [, waiting, ready, second, latest, final] = sequence.map(s => s.response)
    assert.equal(ready.server_time, waiting.assignment.next_attempt_at)
    assert.equal(ready.assignment.attempt_number, 1)
    assert.equal(second.assignment.attempt_number, 2)
    assert.equal(latest.result.is_passed, false)
    assert.equal(final.credited_result.attempt_number, 1)
    assert.equal(final.credited_result.is_passed, true)
    const view = getResultView(final)
    assert.equal(view.scores.length, 2)
    assert.deepEqual(view.sections[0].review[0].answer, sequence[1].request.answer)
})

test('README сохраняет ответы всех шести редакторов при возврате', () => {
    const { preview: examples } = readmeExamples()
    const answers = Object.entries(examples.answers)
    assert.equal(answers.length, 6)
    for (const [type, answer] of answers) {
        const question = { type }
        if (answer.pairs) {
            question.left = answer.pairs.map(pair => ({ id: pair.left_id }))
        }
        const draft = getDraftByType({ question, answer })
        const sent = getAnswerByType(question, draft)
        assert.deepEqual(sent, answer, type)
    }
})

test('Редакторы получают выданные варианты и прежние ответы', () => {
    const single = { type: 'multiple_choice', options }
    const multi = { type: 'multiple_response', options, max_choices: 1 }
    const choice = { option_id: 'a' }
    const initial = getDraftByType({ question: single, answer: null })
    assert.deepEqual(initial, {})
    assert.equal(hasInput(initial), false)
    assert.equal(getAnswerByType(single, initial), null)
    assert.equal(getAnswerByType(single, choice), choice)
    const first = toggleOption([], 'b')
    assert.deepEqual(first, { option_ids: ['b'] })
    assert.equal(getAnswerByType(multi, first), first)
    const restored = getDraftByType({ question: multi, answer: first })
    assert.deepEqual(restored, first)
    const empty = toggleOption(restored.option_ids, 'b')
    assert.equal(getAnswerByType(multi, empty), null)
    assert.equal(getEditorByType(single, {}, {}).rows, options)
    assert.match(getEditorByType(multi, first, {}).hint, /не более 1/)
    delete multi.max_choices
    assert.match(getEditorByType(multi, empty, {}).hint, /подходящие/)
})

test('Текст сохраняет пробелы, числовой ввод отличает ноль от пропуска', () => {
    const gap = { type: 'gap_fill' }
    const numeric = { type: 'numerical_fill_in_blank' }
    const text = { text: '  Пример  ' }
    assert.equal(getAnswerByType(gap, text), text)
    assert.equal(getAnswerByType(gap, { text: '  ' }), null)
    assert.match(getEditorByType(gap, text, {}).hint, /ответ/)
    assert.match(getEditorByType(numeric, {}, {}).hint, /число/)
    const draft = getDraftByType({ question: numeric })
    assert.equal(draft.value, '')
    assert.equal(getAnswerByType(numeric, draft), null)
    for (const value of ['0', '0,0', '0.000000']) {
        assert.ok(hasInput({ value }))
        assert.deepEqual(getAnswerByType(numeric, { value }), { value: 0 })
    }
    const zero = getDraftByType({ question: numeric, answer: { value: 0 } })
    assert.equal(zero.value, '0')
    const answer = getAnswerByType(numeric, { value: '-999999999,999999' })
    assert.deepEqual(answer, { value: -999999999.999999 })
    assert.throws(() => getAnswerByType(numeric, { value: '1.0000001' }))
    assert.throws(() => getAnswerByType(numeric, { value: '-' }))
})

test('Ввод и разбор используют тот же набор пробельных символов, что Go', () => {
    const type = 'gap_fill'
    const question = { item_id: 'text', content: 'Текст', type }
    for (const [text, empty] of [['\u0085', true], ['\ufeff', false]]) {
        const draft = { text }
        assert.equal(hasInput(draft), !empty)
        assert.equal(getAnswerByType(question, draft), empty ? null : draft)
        const solution = reviewResult({
            ...question, answer: null, is_correct: null,
            correct_conditions: [{ operator: 'eq', text }]
        })
        const submitted = reviewResult({
            ...question, answer: draft, is_correct: false,
            correct_conditions: [{ operator: 'eq', text: 'пример' }]
        })
        if (empty) {
            assert.throws(() => checkPreviewResult(solution), /результат/)
            assert.throws(() => checkPreviewResult(submitted), /результат/)
        } else {
            checkPreviewResult(solution)
            checkPreviewResult(submitted)
        }
    }
})

test('Повторяющийся текст соответствий не заменяет идентификаторы', () => {
    const match = { type: 'match_item', left, right }
    assert.equal(getEditorByType(match, {}, {}).rows, left)
    assert.equal(getAnswerByType(match, {}), null)
    const first = changePair([], 'x', 'a')
    assert.throws(() => getAnswerByType(match, first), /все пары/)
    const both = changePair(first.pairs, 'y', 'b')
    assert.equal(getAnswerByType(match, both), both)
    const editor = getEditorByType(match, both, {})
    assert.equal(editor.match.selected.get('x'), right[0])
    assert.equal(editor.match.selected.get('y'), right[1])
    assert.deepEqual(editor.match.used, new Set(['a', 'b']))
    assert.deepEqual(changePair(both.pairs, 'y', ''), first)
    assert.equal(getAnswerTextByType(match, both), 'X → Да\nY → Да')
})

test('Ранжирование сохраняет выданный порядок и перестановки', () => {
    const question = { type: 'order', options }
    const draft = getDraftByType({ question })
    const answer = moveOption(draft.ordered_ids, 0, 1)
    assert.deepEqual(draft.ordered_ids, ['a', 'b'])
    assert.deepEqual(answer.ordered_ids, ['b', 'a'])
    const restored = getDraftByType({ question, answer })
    assert.deepEqual(getAnswerByType(question, restored), answer)
    assert.deepEqual(moveOption(answer.ordered_ids, 1, -1), draft)
    const editor = getEditorByType(question, restored, {})
    assert.deepEqual(editor.rows, [options[1], options[0]])
    assert.equal(getAnswerTextByType(question, answer), 'Б → А')
})

function withAttempts(data, used = 0, locked = used === 3) {
    const { state } = data
    return {
        ...data,
        state_version: data.state_version + used,
        state: {
            ...state,
            question: { ...state.question, max_attempts: 3 },
            attempts_used: used, attempts_remaining: 3 - used,
            answer_locked: locked, answer: used ? { option_id: 'one' } : null,
            section_answered: [used > 0], answered_count: used ? 1 : 0
        }
    }
}

test('Счётчики попыток, блокировка и принятый ответ согласованы', () => {
    const record = savedTest()
    const data = preview(record)
    const single = { option_id: 'one' }
    assert.throws(() => getAttempt(data, single), /недоступна/)
    const start = withAttempts(data)
    const retry = withAttempts(data, 1)
    const locked = withAttempts(data, 2, true)
    const exhausted = withAttempts(data, 3)
    for (const response of [start, retry, locked, exhausted]) {
        checkPreviewStart(response, record)
    }
    assert.equal(getAttemptMessageByState(start.state), '')
    assert.match(getAttemptMessageByState(retry.state), /ещё раз/)
    assert.match(getAttemptMessageByState(locked.state), /изменить нельзя/)
    assert.match(getAttemptMessageByState(exhausted.state), /исчерпаны/)
    assert.throws(() => getAttempt(start, null), /укажите ответ/)
    assert.throws(() => getAttempt(locked, single), /недоступна/)
    assert.throws(() => getAttempt(exhausted, single), /недоступна/)
    const { state } = retry
    for (const patch of [
        { attempts_used: undefined }, { attempts_remaining: null },
        { attempts_remaining: 3 }, { attempts_used: -1, attempts_remaining: 4 },
        { attempts_used: 1.5, attempts_remaining: 1.5 },
        { attempts_used: 4, attempts_remaining: -1, answer_locked: true },
        { answer_locked: 1 }, { answer_locked: undefined }, { answer: null },
        { section_answered: [false] }, { section_expired: [] },
        { section_expired: ['нет'] }, { time_expired: 'нет' },
        { time_expired: true, section_expired: [true] },
        { question: data.state.question },
        { question: { ...state.question, max_attempts: 2147483648 } },
        { ...start.state, answer_locked: true },
        { ...exhausted.state, answer_locked: false }
    ]) {
        const invalid = { ...retry, state: { ...state, ...patch } }
        assert.throws(() => checkPreviewStart(invalid, record), /предпросмотра/)
    }
})

test('После попытки принимается только ответ для выданного редактора', () => {
    const record = savedTest()
    const item = record.sections[0].items[0]
    const data = withAttempts(preview(record), 1)
    const pairs = [
        { left_id: 'x', right_id: 'a' }, { left_id: 'y', right_id: 'b' }
    ]
    for (const [type, fields, answer, invalid] of [
        ['multiple_choice', { options }, { option_id: 'b' }, { option_id: 'c' }],
        ['multiple_response', { options }, { option_ids: ['b'] },
            { option_ids: ['b', 'b'] }],
        ['gap_fill', {}, { text: 'текст' }, { text: 1 }],
        ['numerical_fill_in_blank', {}, { value: 0 }, { value: '0' }],
        ['match_item', { left, right }, { pairs }, { pairs: [pairs[0]] }],
        ['order', { options }, { ordered_ids: ['b', 'a'] },
            { ordered_ids: ['b'] }]
    ]) {
        item.question_type = type
        const question = {
            item_id: item.id, content: 'Вопрос', type, max_attempts: 3, ...fields
        }
        data.state = { ...data.state, question, answer }
        checkPreviewStart(data, record)
        const draft = getDraftByType(data.state)
        assert.deepEqual(getAnswerByType(question, draft), answer, type)
        for (const bad of [invalid, { ...answer, score: 1 }, 'ответ']) {
            const state = { ...data.state, answer: bad }
            assert.throws(() => checkPreviewStart({ ...data, state }, record),
                /предпросмотра/, type)
        }
    }
})

test('Правки сравниваются с выданным порядком и последним ответом', () => {
    const { preview: examples } = readmeExamples()
    for (const [type, answer] of Object.entries(examples.answers)) {
        const state = { question: { type, options }, answer }
        const draft = getDraftByType(state)
        assert.equal(hasDraftChanges(state, draft), false, type)
        const empty = { ...state, answer: null }
        const initial = getDraftByType(empty)
        assert.equal(hasDraftChanges(empty, initial), false, type)
        assert.equal(hasDraftChanges(empty, draft), true, type)
    }
    const multi = { question: {}, answer: { option_ids: ['a', 'b'] } }
    assert.equal(hasDraftChanges(multi, { option_ids: ['b', 'a'] }), false)
    assert.equal(hasDraftChanges(multi, { option_ids: ['b', 'c'] }), true)
    const pairs = [
        { left_id: 'x', right_id: 'a' }, { left_id: 'y', right_id: 'b' }
    ]
    const match = { question: {}, answer: { pairs } }
    assert.equal(hasDraftChanges(match, { pairs: pairs.toReversed() }), false)
    assert.ok(hasDraftChanges(match, changePair(pairs, 'x', '')))
    const numeric = { question: { type: 'numerical_fill_in_blank' } }
    assert.ok(hasDraftChanges(numeric, { value: '-' }))
    const order = { question: { type: 'order', options } }
    assert.ok(hasDraftChanges(order, { ordered_ids: ['b', 'a'] }))
})

test('Отдельная отправка сохраняет ответ при переходе и завершении', () => {
    const data = preview(savedTest())
    const initial = withAttempts(data)
    const draft = { option_id: 'two' }
    const { preview_id, state_version } = initial
    const item_id = initial.state.question.item_id
    const current = { preview_id, state_version, item_id }
    assert.deepEqual(getAttempt(initial, draft), {
        ...current, action: 'attempt', answer: draft
    })
    const jump = getTransition(initial, draft, 2, true)
    assert.match(jump.prompt.message, /потеряны/)
    assert.deepEqual(jump.body, {
        ...current, action: 'move', position: 2, answer: null
    })
    const skip = getTransition(initial, null, null, true)
    assert.match(skip.prompt.message, /потеряны.*без ответа — 1/)
    assert.deepEqual(skip.body, {
        ...current, action: 'move', next_section: true, answer: null
    })
    const accepted = withAttempts(data, 1)
    assert.equal(getTransition(accepted, null, null).prompt, undefined)
    Object.assign(accepted.state, { section_number: 2, answered_count: 2 })
    const last = getTransition(accepted, draft, null, true)
    assert.match(last.prompt.message, /потеряны/)
    assert.doesNotMatch(last.prompt.message, /без ответа/)
    assert.deepEqual(last.body, {
        preview_id, state_version: 2, item_id, action: 'finish', answer: null
    })
    assert.equal(getTransition(accepted, null, null).prompt, undefined)
})

test('Запрет пропуска учитывает принятые попытки и истёкшие позиции', () => {
    const data = withAttempts(preview(savedTest()))
    const { state } = data
    state.navigation = { mode: 'free', allow_skip: false, allow_back: true }
    state.section_answered = [false, false, false]
    state.section_expired = [true, false, false]
    state.position = 2
    const draft = getNavigation(state, true)
    assert.ok(draft.blocked && draft.positions.every(row => row.disabled))
    assert.ok(!draft.canSkip && !draft.canAdvance && !draft.canFinish)
    state.section_answered[1] = true
    const retry = getNavigation(state, false)
    assert.equal(retry.canAdvance, true)
    const disabled = retry.positions.map(row => row.disabled)
    assert.deepEqual(disabled, [false, true, false])
    state.section_answered = [false, false, true]
    state.section_expired[1] = true
    state.time_expired = true
    state.answer_locked = true
    const after = getNavigation(state, false)
    assert.ok(after.canFinish && after.canAdvance && !after.blocked)
    assert.ok(after.positions[0].timedOut && !after.positions[0].answered)
    assert.equal(getTransition(data, { option_id: 'two' }, 3).body.answer, null)
})

test('Свободное перемещение не обходит запрет пропуска и возврата', () => {
    const flags = [true, false, false, false]
    const navigation = { mode: 'free', allow_back: false, allow_skip: false }
    const state = {
        section_number: 1, sections_count: 2, position: 2,
        section_answered: flags, navigation
    }
    const locked = getNavigation(state, false)
    assert.ok(locked.blocked)
    assert.ok(locked.positions.every(row => row.disabled))
    assert.equal(locked.canFinish, false)
    assert.equal(locked.back, null)
    assert.equal(locked.next, 3)
    const available = getNavigation(state, true)
    assert.deepEqual(available.positions.map(row => row.disabled),
        [true, true, false, true])
    navigation.allow_back = true
    navigation.allow_skip = true
    const free = getNavigation(state, false)
    assert.deepEqual(free.positions.map(row => row.disabled),
        [false, true, false, false])
    assert.equal(free.canFinish, true)
    assert.equal(free.back, 1)
    assert.equal(free.label, 'Завершить раздел')
    navigation.mode = 'sequential'
    state.position = 4
    state.section_number++
    const last = getNavigation(state, true)
    assert.deepEqual(last.positions, [])
    assert.equal(last.label, 'Завершить тест')
    assert.equal(last.next, null)
    assert.equal(last.back, 3)
})

test('Видимость карты и режим перехода независимы', () => {
    const { state } = preview(savedTest())
    const navigation = { mode: 'free', allow_back: false, allow_skip: false }
    state.navigation = navigation
    state.position = 2
    state.section_answered = [true, false, false, false, false]
    state.section_expired = [false, false, true, false, false]
    const auto = getNavigation(state, true)
    assert.ok(auto.showMap)
    assert.deepEqual(auto.positions.map(row => row.disabled),
        [true, true, false, false, true])
    assert.ok(auto.positions[0].answered)
    assert.ok(auto.positions[1].current)
    assert.ok(auto.positions[2].timedOut)
    navigation.show_question_map = false
    const compact = getNavigation(state, true)
    assert.ok(!compact.showMap)
    assert.deepEqual(compact.positions, auto.positions)
    const blocked = getNavigation(state, false)
    assert.ok(blocked.positions.every(row => row.disabled))
    navigation.mode = 'sequential'
    assert.deepEqual(getNavigation(state, true).positions, [])
    navigation.show_question_map = true
    const indicator = getNavigation(state, true)
    assert.ok(indicator.showMap && indicator.positions.length === 5)
    assert.ok(indicator.positions.every(row => row.disabled))
    assert.ok(indicator.canAdvance && !indicator.canFinish)
    assert.equal(indicator.next, 3)
})

test('Подтверждение учитывает замену ответа и пропуски прошлых разделов', () => {
    const data = preview(savedTest())
    const { state, preview_id, state_version } = data
    const item_id = state.question.item_id
    const answer = { option_id: 'one' }
    const current = { preview_id, state_version, item_id }
    const skip = getTransition(data, null, null)
    assert.match(skip.prompt.message, /— 1\./)
    assert.deepEqual(skip.body, {
        ...current, answer: null, action: 'move', next_section: true
    })
    const complete = getTransition(data, answer, null)
    assert.equal(complete.prompt, undefined)
    Object.assign(state, {
        section_number: 2, section_answered: [true, false],
        questions_count: 3, answered_count: 1
    })
    assert.deepEqual(getTransition(data, answer, 2), {
        body: { ...current, answer, action: 'move', position: 2 }
    })
    const finish = getTransition(data, answer, null)
    assert.deepEqual(finish.body, { ...current, action: 'finish', answer })
    assert.match(finish.prompt.message, /— 2\./)
    assert.match(getTransition(data, null, null).prompt.message, /— 3\./)
})

test('Таймеры отсчитывают серверный интервал, включая доли секунды', () => {
    const data = preview(savedTest())
    const unlimited = getRemaining(data, 5000)
    assert.deepEqual(unlimited, {
        test: null, section: null, question: null, expired: false
    })
    data.test_deadline = '2026-12-29T13:02:00+03:00'
    data.section_deadline = '2026-12-29T10:00:01.345Z'
    const before = getRemaining(data, 1344)
    assert.deepEqual(before, {
        test: 119, section: 1, question: null, expired: false
    })
    assert.ok(getRemaining(data, 1345).expired)
    delete data.section_deadline
    assert.ok(getRemaining(data, 120000).expired)
    assert.equal(formatTime(null), '')
    assert.equal(formatTime(0), '00:00')
    assert.equal(formatTime(80), '01:20')
    assert.equal(formatTime(3723), '1:02:03')
})

test('Истёкший вопрос не перезапускает запрос и не отменяет другие сроки', () => {
    const data = preview(savedTest())
    const end = '2026-12-29T10:00:02.201Z'
    data.question_deadline = end
    data.test_deadline = '2026-12-29T10:00:07Z'
    data.section_deadline = '2026-12-29T10:00:05Z'
    assert.deepEqual(getRemaining(data, 2200), {
        test: 5, section: 3, question: 1, expired: false
    })
    assert.deepEqual(getRemaining(data, 2201), {
        test: 5, section: 3, question: 0, expired: true
    })
    data.state.time_expired = true
    data.server_time = end
    assert.deepEqual(getRemaining(data, 1000), {
        test: 4, section: 2, question: 0, expired: false
    })
    assert.ok(getRemaining(data, 2799).expired)
    data.section_deadline = end
    data.test_deadline = end
    assert.deepEqual(getRemaining(data, 0), {
        test: 0, section: 0, question: 0, expired: true
    })
})

test('Сроки других позиций действуют только в текущем разделе', () => {
    const first = preview(savedTest())
    first.question_deadline = '2026-12-29T10:00:06Z'
    const second = {
        ...first, state: { ...first.state, position: 2 },
        question_deadline: '2026-12-29T10:00:03.125Z'
    }
    second.otherDeadlines = getOtherDeadlines(first, second)
    const third = preview(savedTest())
    third.state.position = 3
    third.state.section_expired = [false, false, false]
    third.otherDeadlines = getOtherDeadlines(second, third)
    assert.equal(getRemaining(third, 3124).expired, false)
    assert.deepEqual(getRemaining(third, 3125), {
        test: null, section: null, question: null, expired: true
    })
    const back = getOtherDeadlines(third, second)
    assert.deepEqual(back, second.otherDeadlines)
    const refreshed = {
        ...third, state_version: 4, server_time: second.question_deadline,
        state: { ...third.state, section_expired: [false, true, false] }
    }
    refreshed.otherDeadlines = getOtherDeadlines(third, refreshed)
    assert.equal(getRemaining(refreshed, 2874).expired, false)
    assert.equal(getRemaining(refreshed, 2875).expired, true)
    const next = { ...third, state: { ...third.state, section_number: 2 } }
    assert.deepEqual(getOtherDeadlines(refreshed, next), [])
    const restarted = { ...first, preview_id: 'new' }
    assert.deepEqual(getOtherDeadlines(third, restarted), [])
    assert.deepEqual(getOtherDeadlines(third, { result: {} }), [])
})

test('Задержка запуска короче лимита учитывается до первой сверки', () => {
    const deadline = '2026-12-29T10:00:05Z'
    const keys = ['question_deadline', 'section_deadline', 'test_deadline']
    for (const key of keys) {
        const first = { ...preview(savedTest()), [key]: deadline }
        for (const previous of [null, { result: {} }]) {
            const origin = getTimerOrigin(previous, first, 1000, 5900)
            assert.equal(getRemaining(first, 5999 - origin).expired, false)
            assert.equal(getRemaining(first, 6000 - origin).expired, true)
            const prepared = { ...first, preparationMs: 3000 }
            assert.equal(getTimerOrigin(previous, prepared, 1000, 5900), 4000)
            assert.equal(getTimerOrigin(previous, prepared, 1000, 3999), 3999)
        }
    }
})

test('После долгой подготовки снимка state уточняет момент запуска', () => {
    const first = preview(savedTest())
    first.question_deadline = '2026-12-29T10:00:02Z'
    for (const previous of [null, { result: {} }]) {
        first.timerOrigin = getTimerOrigin(previous, first, 1000, 4000)
        assert.ok(getRemaining(first, 4000 - first.timerOrigin).expired)
        // Если запуск задержала подготовка снимка, сервер ещё разрешает ввод.
        const actual = { ...first, server_time: '2026-12-29T10:00:00.500Z' }
        const origin = getTimerOrigin(first, actual, 4000, 4100)
        assert.equal(getRemaining(actual, 5499 - origin).expired, false)
        assert.equal(getRemaining(actual, 5500 - origin).expired, true)
    }
})

test('Запоздавший ответ не продлевает индивидуальный срок', () => {
    const first = preview(savedTest())
    first.question_deadline = '2026-12-29T10:00:03Z'
    first.timerOrigin = getTimerOrigin(null, first, 1000, 1200)
    const accepted = {
        ...first, state_version: 2, server_time: '2026-12-29T10:00:01Z'
    }
    const origin = getTimerOrigin(first, accepted, 2000, 4200)
    assert.equal(origin, 2000)
    assert.ok(getRemaining(accepted, 4200 - origin).expired)
    assert.equal(getTimerOrigin(first, accepted, 1800, 1900), 1900)
    const unchanged = { ...accepted, state_version: first.state_version }
    assert.equal(getTimerOrigin(first, unchanged, 2000, 4200), 2000)
    // Поздняя сверка исключает время подготовки снимка из отсчёта.
    assert.equal(getTimerOrigin(first, unchanged, 4200, 4300), 4200)
    assert.equal(getTimerOrigin(first, { result: {} }, 4200, 4500), 4500)
})

test('Выдача проверяет подсказку и согласованность срока с блокировкой', () => {
    const record = savedTest()
    const data = preview(record)
    const { state } = data
    const deadline = '2026-12-29T10:00:01Z'
    state.question.hint = '  Первая строка\nВторая  '
    checkPreviewStart(data, record)
    for (const hint of [12, {}, false, null]) {
        const question = { ...state.question, hint }
        const invalid = { ...data, state: { ...state, question } }
        assert.throws(() => checkPreviewStart(invalid, record))
    }

    data.question_deadline = deadline
    assert.throws(() => checkPreviewStart(data, record))
    Object.assign(state, {
        time_expired: false, answer_locked: false, section_expired: [false]
    })
    checkPreviewStart(data, record)
    for (const end of [null, '', 'вчера', 1000, '2026-12-29T09:00:00Z']) {
        const invalid = { ...data, question_deadline: end }
        assert.throws(() => checkPreviewStart(invalid, record))
    }
    Object.assign(state, {
        time_expired: true, answer_locked: true, section_expired: [true]
    })
    assert.throws(() => checkPreviewStart(data, record))
    data.server_time = deadline
    checkPreviewStart(data, record)
    assert.equal(getTransition(data, { option_id: 'one' }, 2).body.answer, null)
    for (const patch of [
        { answer_locked: false }, { section_expired: [false] },
        { section_expired: undefined }, { time_expired: 'нет' }
    ]) {
        const invalid = { ...data, state: { ...state, ...patch } }
        assert.throws(() => checkPreviewStart(invalid, record))
    }
})

test('Разбор различает скрытые данные, нулевые баллы и пропуск', () => {
    assert.deepEqual(getScoreFields({}), [])
    assert.deepEqual(getScoreFields({ score: 0, max_score: 1.0001,
        score_percent: 0, grade: 'Базовый' }), [
        ['Баллы', '0 из 1,0001'], ['Выполнение', '0,00 %'], ['Оценка', 'Базовый']
    ])
    assert.equal(getOutcomeByStatus(null, false), '')
    assert.equal(getOutcomeByStatus(true, true), 'Раздел пройден')
    assert.equal(getOutcomeByStatus(false, false), 'Тест не пройден')
    assert.deepEqual(getReview({ feedback: 'Подсказка' }), {})
    const row = {
        options, answer: { option_id: 'b' },
        correct_answers: [{ option_id: 'a' }], is_correct: false
    }
    assert.deepEqual(getReview(row), {
        outcome: 'Неверно', correct: 'А', actual: 'Б'
    })
    assert.deepEqual(getReview({
        is_correct: null, answer: null,
        correct_answers: [{ value: 0 }, { value: 0.000001 }]
    }), { outcome: '', actual: 'Пропущено', correct: '0\n0,000001' })
    assert.equal(getReview({ ...row, is_correct: true }).outcome, 'Верно')
    const multi = { option_ids: ['a', 'b'] }
    assert.equal(getAnswerTextByType(row, multi), 'А, Б')
    assert.equal(getAnswerTextByType(row, { text: '  Я ' }), '  Я ')
})

function reviewResult(...review) {
    return { completion_message: 'Готово', sections: [{ review }] }
}

test('Разбор сохраняет смысл условий, пробелы и нулевой допуск', () => {
    const text = {
        item_id: 'text', content: 'Название', type: 'gap_fill',
        answer: { text: 'Книга' }, is_correct: true,
        correct_conditions: [
            { operator: 'eq', text: ' Книга\n ' },
            { operator: 'contains', text: 'книг' }
        ],
        feedback: 'Хорошо', explanation: 'Разбор\nпо строкам'
    }
    const number = {
        item_id: 'number', content: 'Число', type: 'numerical_fill_in_blank',
        answer: null, is_correct: null,
        correct_conditions: [
            { operator: 'eq', value: -999999999.999999 },
            { operator: 'gt', value: 10 },
            { operator: 'lt', value: 0.000001 },
            { operator: 'gte', value: 0 },
            { operator: 'lte', value: 999999999.999999 },
            { operator: 'range', value: -1.5, upper_bound: 0 },
            { operator: 'tolerance', value: 0, tolerance: 0.1 },
            { operator: 'tolerance', value: 3, tolerance: 0 }
        ]
    }
    checkPreviewResult(reviewResult(text, number))
    assert.deepEqual(getReview(text), {
        actual: 'Книга', outcome: 'Верно',
        conditions: ['Равно « Книга\n »', 'Содержит «книг»']
    })
    assert.deepEqual(getReview(number), {
        actual: 'Пропущено', outcome: '',
        conditions: [
            'Равно -999999999,999999', 'Больше 10', 'Меньше 0,000001',
            'Больше или равно 0', 'Меньше или равно 999999999,999999',
            'От -1,5 до 0 включительно', '0 ± 0,1', '3 ± 0'
        ]
    })
})

test('Разбор отклоняет несовместимые решения и повреждённые условия', () => {
    const row = {
        item_id: 'number', content: 'Число', type: 'numerical_fill_in_blank',
        answer: { value: 1 }, is_correct: false,
        correct_conditions: [{ operator: 'gt', value: 10 }]
    }
    function rejects(patch) {
        const result = reviewResult({ ...row, ...patch })
        assert.throws(() => checkPreviewResult(result), /результат/)
    }
    for (const patch of [
        { correct_answers: [{ value: 1 }] }, { correct_conditions: [] },
        { correct_conditions: {} }, { correct_conditions: null },
        { answer: { text: '1' } }, { answer: null }, { is_correct: null },
        { feedback: {} }, { explanation: 1 },
        { type: 'gap_fill', answer: { text: '1' } },
        { type: 'multiple_choice', options, answer: { option_id: 'a' } },
        { answer: undefined, is_correct: undefined,
            correct_conditions: undefined, explanation: 'Скрыто' }
    ]) {
        rejects(patch)
    }
    for (const invalid of [
        null, { operator: 'gte' }, { operator: 'lt', value: null },
        { operator: 'eq', value: 1.0000001 },
        { operator: 'eq', value: 1000000000 },
        { operator: 'gt', value: 0, tolerance: 0 },
        { operator: 'other', value: 1 }, { operator: 'constructor', value: 2 },
        { operator: 'contains', text: '1' }, { operator: 'range', value: 1 },
        { operator: 'range', value: 2, upper_bound: 1 },
        { operator: 'tolerance', value: 1, tolerance: -1 }
    ]) {
        rejects({ correct_conditions: [invalid] })
    }
    for (const invalid of [
        { operator: 'eq', text: ' ' }, { operator: 'contains', text: 10 },
        { operator: 'lte', text: '1' }, { operator: 'eq', text: 'a', id: 'id' }
    ]) {
        rejects({
            type: 'gap_fill', answer: { text: '1' }, correct_conditions: [invalid]
        })
    }
})

test('Разбор читает UUID каждого варианта один раз для ответа и эталона', () => {
    let reads = 0
    const ids = Array.from({ length: 64 }, () => crypto.randomUUID())
    const makeRows = values => values.map((id, i) => ({
        get id() {
            reads++
            return id
        },
        text: String(i)
    }))
    const rows = makeRows(ids)
    const reversed = ids.toReversed()
    for (const field of ['ordered_ids', 'option_ids']) {
        reads = 0
        const review = getReview({
            options: rows, answer: { [field]: reversed },
            correct_answers: [{ [field]: ids }]
        })
        const separator = field === 'ordered_ids' ? ' → ' : ', '
        const values = rows.map(row => row.text)
        assert.equal(review.actual, values.toReversed().join(separator))
        assert.equal(review.correct, values.join(separator))
        assert.equal(reads, ids.length)
    }

    reads = 0
    const other = ids.map(() => crypto.randomUUID())
    const pairs = reversed.map((left_id, i) => ({ left_id, right_id: other[i] }))
    const right = makeRows(other)
    const review = getReview({
        left: rows, right, answer: { pairs },
        correct_answers: [{ pairs: pairs.toReversed() }]
    })
    assert.ok(review.actual.startsWith('63 → 0\n'))
    assert.ok(review.correct.startsWith('0 → 63\n'))
    assert.equal(reads, 2 * ids.length)
})

function setup(t, record = savedTest()) {
    const previous = preview(record)
    const { preview_id, state_version } = previous
    const replies = []
    const calls = []
    const controller = new AbortController()
    const path = 'tests/' + record.id + '/preview'
    const session = { path, record, signal: controller.signal }
    t.mock.method(globalThis, 'fetch', async (url, options) => {
        assert.equal(url, '/api/admin/' + path)
        assert.equal(options.method, 'POST')
        calls.push(JSON.parse(options.body))
        const next = replies.shift()
        if (next instanceof Error) {
            throw next
        }
        return next
    })
    const result = {
        preview_id, state_version: state_version + 1,
        server_time: previous.server_time,
        result: { completion_message: 'Готово' }
    }
    t.after(() => controller.abort())
    return { previous, session, calls, replies, result, controller }
}

function assignmentSetup(t) {
    const record = savedTest()
    const { data } = record
    data.schema_version = 2
    data.passing_mode = 'percent'
    data.attempts = {
        limit: 3, allow_after_pass: true, interval_seconds: 60,
        result_policy: 'best', reselect_questions: true
    }
    data.display.show_timer = false
    const context = setup(t, record)
    const { previous, result } = context
    const next_attempt_at = '2026-12-29T10:01:00Z'
    const score = {
        score: 1, max_score: 2, score_percent: 50, is_passed: false,
        grade: 'Неудовлетворительно'
    }
    const sections = [
        { score: 0, max_score: 1, score_percent: 0, is_passed: false },
        { score: 1, max_score: 1, score_percent: 100 }
    ]
    const waiting = {
        ...result, assignment: { ...previous.assignment, next_attempt_at },
        result: { ...result.result, ...score },
        credited_result: { attempt_number: 1, ...score }
    }
    const ready = {
        ...waiting, state_version: 3, server_time: next_attempt_at,
        assignment: {
            ...previous.assignment, can_start_next: true,
            start_before: '2027-01-05T10:00:00Z'
        }
    }
    const second = {
        ...previous, state_version: 4, server_time: next_attempt_at,
        assignment: {
            ...previous.assignment, attempt_number: 2, attempts_remaining: 1
        }
    }
    const final = {
        ...ready, state_version: 5,
        result: { ...ready.result, score: 0, score_percent: 0 },
        assignment: {
            ...second.assignment, attempts_remaining: 0, is_final: true
        },
        credited_result: { ...ready.credited_result, sections }
    }
    return { ...context, waiting, ready, second, final }
}

test('Правила до запуска учитывают пороги, политику и выборку', t => {
    const legacy = getPreviewRules(savedTest())
    assert.equal(legacy.limit, 1)
    assert.match(legacy.passing, /75 %/)
    assert.match(legacy.passing, /раздел/)
    assert.equal(legacy.repeat, '')
    const { session } = assignmentSetup(t)
    const { record } = session
    const { data } = record
    const best = getPreviewRules(record)
    assert.equal(best.limit, 3)
    assert.match(best.credit, /лучшая попытка/)
    assert.match(best.repeat, /после успеха/)
    assert.match(best.repeat, /01:00/)
    assert.match(best.repeat, /заново/)
    assert.match(best.deadline, /после этого срока/)
    data.deadline_policy = 'hard'
    assert.match(getPreviewRules(record).deadline, /автоматически/)
    data.deadline_policy = 'require_full_time'
    assert.match(getPreviewRules(record).deadline, /всю попытку/)
    data.attempts.result_policy = 'last'
    data.attempts.interval_seconds = 0
    data.attempts.reselect_questions = false
    data.passing_mode = 'points'
    record.passing_percent = null
    record.passing_points = 0
    const last = getPreviewRules(record)
    assert.match(last.passing, /0 баллов/)
    assert.match(last.credit, /последняя попытка/)
    assert.match(last.credit, /ухудшить/)
    assert.match(last.repeat, /состав вопросов/i)
    data.attempts.allow_after_pass = false
    record.passing_points = null
    data.passing_mode = 'none'
    const required = getPreviewRules(record)
    assert.match(required.passing, /раздел/)
    assert.match(required.repeat, /После успеха/)
    data.require_all_sections = false
    const diagnostic = getPreviewRules(record)
    assert.match(diagnostic.passing, /Диагностический/)
    assert.doesNotMatch(diagnostic.repeat, /успеха/)
    data.require_all_sections = true
    record.sections[0].passing_percent = null
    assert.match(getPreviewRules(record).passing, /Диагностический/)
    record.sections[0].passing_points = 0
    assert.doesNotMatch(getPreviewRules(record).passing, /Диагностический/)
})

test('Завершение попытки отличается от завершения назначения', t => {
    const { previous } = assignmentSetup(t)
    const { state, assignment } = previous
    state.section_number = state.sections_count
    const nav = getNavigation(state, false, assignment)
    const transition = getTransition(previous, null, null)
    assert.equal(nav.label, 'Завершить попытку')
    assert.equal(transition.prompt.confirm, nav.label)
    assert.equal(transition.body.action, 'finish')
    assert.equal(getNavigation(state, false).label, 'Завершить тест')
})

test('Разбор относится к засчитанной попытке и доступен только в итоге', t => {
    const { waiting, final, result } = assignmentSetup(t)
    const interim = getResultView(waiting)
    assert.equal(interim.title, 'Промежуточный результат')
    assert.equal(interim.scores.length, 1)
    assert.match(interim.scores[0].label, /последняя попытка — 1/)
    assert.deepEqual(interim.sections, [])
    const finished = getResultView(final)
    assert.equal(finished.title, 'Итог назначения')
    assert.equal(finished.scores.length, 2)
    assert.equal(finished.scores[0].result, final.credited_result)
    assert.equal(finished.scores[1].result, final.result)
    assert.equal(finished.sections, final.credited_result.sections)
    assert.equal(finished.diagnostic, '')
    delete final.credited_result.is_passed
    delete final.result.is_passed
    assert.match(getResultView(final).diagnostic, /Диагностический тест/)
    const hidden = getResultView({ ...result, assignment: final.assignment })
    assert.deepEqual(hidden.scores, [])
    assert.equal(hidden.diagnostic, '')
    assert.deepEqual(hidden.sections, [])
    result.result.sections = [{ name: 'Первый' }]
    const legacy = getResultView(result)
    assert.equal(legacy.sections, result.result.sections)
    assert.equal(legacy.scores[0].result, result.result)
})

test('Действия назначения доступны только между попытками и не отправляют ответ',
    t => {
        const context = assignmentSetup(t)
        const { previous, waiting, ready, second, final, result } = context
        const actions = ['next_attempt', 'advance_wait', 'finalize', 'start']
        for (const [data, allowed] of [
            [previous, []], [waiting, ['advance_wait', 'finalize']],
            [ready, ['next_attempt', 'finalize']], [second, []],
            [final, []], [result, []]
        ]) {
            const { preview_id, state_version } = data
            for (const action of actions) {
                const request = () => getAssignmentRequest(data, action)
                if (allowed.includes(action)) {
                    const body = request()
                    assert.deepEqual(body, { action, preview_id, state_version })
                } else {
                    assert.throws(request)
                }
            }
        }
    })

test('Счётчики назначения и попыток ответа независимы, разбор только в итоге',
    async t => {
        const context = assignmentSetup(t)
        const { session, replies, previous, waiting, ready, final } = context
        const first = withAttempts(previous, 1)
        checkPreviewStart(first, session.record)
        assert.equal(first.state.attempts_used, 1)
        assert.equal(first.assignment.attempt_number, 1)
        for (const patch of [
            { assignment: undefined }, { assignment: null },
            { assignment: waiting.assignment }, { assignment: ready.assignment },
            { assignment: final.assignment }, { credited_result: {} }
        ]) {
            const wrong = { ...first, ...patch }
            assert.throws(() => checkPreviewStart(wrong, session.record))
        }
        const { assignment, credited_result } = waiting
        const invalid = [
            { attempt_number: 0 }, { attempt_number: 1.5 }, { attempt_limit: 4 },
            { attempts_remaining: 0 }, { can_start_next: true },
            { is_final: 'нет' }, { credited_result }, { next_attempt_at: null },
            { next_attempt_at: undefined }, { next_attempt_at: 'вчера' },
            { next_attempt_at: '2026-12-29T09:59:59Z' },
            { next_attempt_at: '2026-12-29T10:01:01Z' }
        ]
        for (const patch of invalid) {
            const wrong = { ...assignment, ...patch }
            replies.push(Response.json({ ...waiting, assignment: wrong }))
            await assert.rejects(readPreview(session, previous))
        }
        for (const patch of [
            { assignment: undefined }, { credited_result: undefined },
            { result: { ...waiting.result, sections: [] } },
            { result: { ...waiting.result, correct_answers: [] } },
            { credited_result: { ...credited_result, attempt_number: 2 } },
            { credited_result: { ...credited_result, score_percent: 101 } },
            { credited_result: { ...credited_result, sections: [] } },
            { credited_result: { ...credited_result, review: [] } },
            { question_deadline: waiting.server_time }
        ]) {
            replies.push(Response.json({ ...waiting, ...patch }))
            await assert.rejects(readPreview(session, previous))
        }
    })

test('Граница запуска нужна только при доступном повторе в пределах срока',
    async t => {
        const { session, replies, previous, ready, waiting } = assignmentSetup(t)
        const { start_before, ...assignment } = ready.assignment
        for (const invalid of [undefined, null, 'завтра', previous.server_time]) {
            const wrong = { ...assignment, start_before: invalid }
            replies.push(Response.json({ ...ready, assignment: wrong }))
            await assert.rejects(readPreview(session, waiting))
        }
        const early = { ...waiting.assignment, start_before }
        replies.push(Response.json({ ...waiting, assignment: early }))
        await assert.rejects(readPreview(session, previous))
        session.record.completion_period_days = null
        replies.push(Response.json(ready))
        await assert.rejects(readPreview(session, waiting))
        const unlimited = { ...ready, assignment }
        replies.push(Response.json(unlimited))
        assert.deepEqual(await readPreview(session, waiting), unlimited)
    })

test('Одна попытка имеет полные и одинаковые показатели в обеих сводках',
    async t => {
        const { session, replies, previous, waiting, final } = assignmentSetup(t)
        const changed = {
            is_passed: true, score: 2, max_score: 3, score_percent: 49,
            grade: 'Хорошо'
        }
        for (const [field, value] of Object.entries(changed)) {
            for (const key of ['result', 'credited_result']) {
                const missing = structuredClone(waiting)
                delete missing[key][field]
                replies.push(Response.json(missing))
                await assert.rejects(readPreview(session, previous))
            }
            const wrong = structuredClone(waiting)
            wrong.credited_result[field] = value
            replies.push(Response.json(wrong))
            await assert.rejects(readPreview(session, previous))
        }
        const incomplete = structuredClone(final)
        delete incomplete.credited_result.sections[0].is_passed
        replies.push(Response.json(incomplete))
        await assert.rejects(readPreview(session, previous))
        const precise = '12345678901234.0001'
        for (const row of [waiting.result, waiting.credited_result]) {
            row.score = JSON.rawJSON(precise)
            row.max_score = JSON.rawJSON('24691357802468.0002')
        }
        replies.push(Response.json(waiting))
        const read = await readPreview(session, previous)
        assert.equal(read.credited_result.score.rawJSON, precise)
        waiting.result.score = JSON.rawJSON('12345678901234.0002')
        replies.push(Response.json(waiting))
        await assert.rejects(readPreview(session, previous))
    })

test('Статус успешности учитывает нулевой порог раздела и диагностику', async t => {
    const { session, replies, previous, waiting } = assignmentSetup(t)
    const { record } = session
    record.passing_percent = null
    record.data.passing_mode = 'none'
    record.sections[0].passing_percent = 0
    for (const row of [waiting.result, waiting.credited_result]) {
        delete row.is_passed
    }
    replies.push(Response.json(waiting))
    await assert.rejects(readPreview(session, previous))
    record.data.require_all_sections = false
    replies.push(Response.json(waiting))
    assert.deepEqual(await readPreview(session, previous), waiting)
    waiting.result.is_passed = waiting.credited_result.is_passed = false
    replies.push(Response.json(waiting))
    await assert.rejects(readPreview(session, previous))
})

test('Засчитанная попытка учитывает политику и настройки показа', async t => {
    const { session, replies, second, final } = assignmentSetup(t)
    const sections = structuredClone(final.credited_result.sections)
    sections[0].review = [null]
    const invalidReview = { ...final.credited_result, sections }
    replies.push(Response.json({ ...final, credited_result: invalidReview }))
    await assert.rejects(readPreview(session, second))
    replies.push(Response.json(final))
    assert.deepEqual(await readPreview(session, second), final)
    const { results } = session.record.data
    const question = second.state.question
    const feedback = { ...question, feedback: 'Ответ принят.' }
    final.credited_result.sections[0].review = [feedback]
    replies.push(Response.json(final))
    assert.deepEqual(await readPreview(session, second), final)
    results.show_feedback = false
    replies.push(Response.json(final))
    await assert.rejects(readPreview(session, second))
    delete final.credited_result.sections[0].review
    session.record.data.attempts.result_policy = 'last'
    replies.push(Response.json(final))
    await assert.rejects(readPreview(session, second))
    session.record.data.results.show_result = false
    const hidden = { ...final, result: { completion_message: 'Готово' } }
    replies.push(Response.json(hidden))
    replies.push(Response.json({ ...final, credited_result: undefined }))
    await assert.rejects(readPreview(session, second))
    await assert.rejects(readPreview(session, second))
    delete hidden.credited_result
    replies.push(Response.json(hidden))
    assert.deepEqual(await readPreview(session, second), hidden)
})

test('После обрыва и 409 сверяется только state, включая уже начатую попытку',
    async t => {
        const context = assignmentSetup(t)
        const { session, calls, replies, waiting, ready, second, final } = context
        const state = { action: 'state', preview_id: waiting.preview_id }
        const done = {
            ...ready, state_version: 5,
            assignment: {
                ...second.assignment, can_start_next: true,
                start_before: ready.assignment.start_before
            }
        }
        for (const [before, action, after] of [
            [waiting, 'advance_wait', ready], [ready, 'next_attempt', second],
            [done, 'finalize', { ...final, state_version: 6 }]
        ]) {
            const body = getAssignmentRequest(before, action)
            const state_version = before.state_version + 1
            const unchanged = { ...before, state_version }
            for (const problem of [
                new TypeError(), Response.json({}, { status: 409 }),
                Response.json(unchanged)
            ]) {
                replies.push(problem, Response.json(after))
                const actual = await submitPreview(session, before, body)
                assert.deepEqual(actual, after)
                assert.deepEqual(calls.splice(0), [body, state])
            }
            for (const status of [401, 403, 410, 429]) {
                replies.push(Response.json({}, { status }))
                const pending = submitPreview(session, before, body)
                await assert.rejects(pending, { status })
                assert.deepEqual(calls.splice(0), [body])
            }
        }
        // Поздняя выдача старой попытки не заменяет новый вариант или итог.
        for (const [before, late] of [
            [second, ready], [second, { ...ready, state_version: 7 }],
            [final, { ...second, state_version: 6 }],
            [ready, { ...waiting, state_version: 3 }]
        ]) {
            replies.push(Response.json(late))
            await assert.rejects(readPreview(session, before))
        }
    })

test('Ожидание учитывает доставку, а новый таймер исключает подготовку варианта',
    async t => {
        const context = assignmentSetup(t)
        const { session, replies, previous, waiting, ready, second } = context
        previous.timerOrigin = 100
        waiting.timerOrigin = getTimerOrigin(previous, waiting, 1000, 2500)
        assert.equal(getRemaining(waiting, 2500 - waiting.timerOrigin).wait, 59)
        assert.equal(getRemaining(waiting, 59999).expired, false)
        assert.equal(getRemaining(waiting, 60000).expired, true)
        const natural = { ...ready, state_version: waiting.state_version }
        replies.push(Response.json(natural))
        assert.deepEqual(await readPreview(session, waiting), natural)
        const body = getAssignmentRequest(natural, 'next_attempt')
        const headers = { 'Server-Timing': 'proxy;dur=100, preview;dur=3500' }
        second.test_deadline = '2026-12-29T10:01:02Z'
        replies.push(Response.json(second, { headers }))
        const next = await submitPreview(session, natural, body)
        const origin = getTimerOrigin(natural, next, 1000, 5300)
        assert.equal(origin, 4500)
        assert.equal(getRemaining(next, 6499 - origin).expired, false)
        assert.equal(getRemaining(next, 6500 - origin).expired, true)
        previous.otherDeadlines = [{ position: 2, deadline: waiting.server_time }]
        assert.deepEqual(getOtherDeadlines(previous, second), [])
    })

test('Итог сохраняет точные баллы и серверное решение до округления', async t => {
    const { previous, session, replies, result } = setup(t)
    const score = '12345678901234.0001'
    const max = '16461124683241.0069'
    const raw = JSON.stringify({
        ...result,
        result: {
            completion_message: '', score: JSON.rawJSON(score),
            max_score: JSON.rawJSON(max), score_percent: 75, is_passed: false
        }
    })
    replies.push(new Response(raw))
    const data = await readPreview(session, previous)
    assert.deepEqual(getScoreFields(data.result), [
        ['Баллы', '12345678901234,0001 из 16461124683241,0069'],
        ['Выполнение', '75,00 %']
    ])
    assert.equal(getOutcomeByStatus(data.result.is_passed), 'Тест не пройден')
})

test('Обрыв, конфликт и неверный ответ приводят к state без повтора', async t => {
    const { previous, session, calls, replies, result } = setup(t)
    const { body } = getTransition(previous, null, null)
    for (const response of [
        new TypeError(), Response.json({}, { status: 409 }),
        Response.json({}, { status: 502 }), Response.json(previous),
        Response.json({ ...result, preview_id: 'другой' }), new Response('{')
    ]) {
        replies.push(response, Response.json(result))
        assert.deepEqual(await submitPreview(session, previous, body), result)
        assert.deepEqual(calls.splice(0), [
            body, { action: 'state', preview_id: previous.preview_id }
        ])
    }
    replies.push(Response.json(result))
    assert.deepEqual(await submitPreview(session, previous, body), result)
    assert.deepEqual(calls, [body])
})

test('Сбой attempt вызывает чтение состояния без повтора попытки', async t => {
    const { previous, session, calls, replies } = setup(t)
    const initial = withAttempts(previous)
    const accepted = withAttempts(previous, 1)
    const body = getAttempt(initial, accepted.state.answer)
    const state = { action: 'state', preview_id: previous.preview_id }
    const stale = { ...initial, state_version: 2 }
    const broken = { ...accepted.state, attempts_remaining: 3 }
    for (const response of [
        new TypeError(), Response.json({}, { status: 409 }),
        Response.json(stale), Response.json({ ...accepted, state: broken })
    ]) {
        replies.push(response, Response.json(accepted))
        assert.deepEqual(await submitPreview(session, initial, body), accepted)
        assert.deepEqual(calls.splice(0), [body, state])
    }
    replies.push(Response.json(accepted))
    assert.deepEqual(await submitPreview(session, initial, body), accepted)
    assert.deepEqual(calls, [body])
})

test('Истечение сессии, отказ и ошибки ввода не повторяют запрос', async t => {
    const { previous, session, calls, replies, controller } = setup(t)
    const { body } = getTransition(previous, null, null)
    const initial = withAttempts(previous)
    const attempt = getAttempt(initial, { option_id: 'two' })
    for (const status of [400, 401, 403, 410, 413]) {
        for (const [before, action] of [[previous, body], [initial, attempt]]) {
            replies.push(Response.json({}, { status }))
            const sent = submitPreview(session, before, action)
            await assert.rejects(sent, { status })
            assert.deepEqual(calls.splice(0), [action])
        }
    }
    replies.push(Response.json(previous))
    assert.deepEqual(await readPreview(session, previous), previous)
    controller.abort()
    replies.push(Response.json(previous))
    await assert.rejects(readPreview(session, previous), { name: 'AbortError' })
})

test('Повреждённые состояния не заменяют текущую позицию', async t => {
    const { previous, session, result, replies } = setup(t)
    const question = { ...previous.state.question, options: [] }
    const state = { ...previous.state, question }
    for (const patch of [
        { state }, { state_version: 0 }, { preview_id: 'другая сессия' },
        { server_time: '' }, { result: {} }
    ]) {
        replies.push(Response.json({ ...result, ...patch }))
        await assert.rejects(readPreview(session, previous))
    }
    const record = session.record
    const item = record.sections[0].items[0]
    for (const type of ['match_item', 'gap_fill', 'numerical_fill_in_blank']) {
        item.question_type = type
        Object.assign(previous.state.question, { type, left, right })
        checkPreviewStart(previous, record)
    }
})

test('Повреждённый разбор отклоняется до рендера, переход сверяется через state',
    async t => {
        const { previous, session, result, replies, calls } = setup(t)
        const { body } = getTransition(previous, null, null)
        const row = {
            ...previous.state.question, answer: null, is_correct: null,
            correct_answers: [{ option_id: 'one' }]
        }
        const invalid = [
            { score_percent: '75' }, { grade: {} }, { sections: {} },
            { sections: [null] }, { sections: [{ review: {} }] },
            { sections: [{ review: [null] }] },
            { sections: [{ review: [{ ...row, correct_answers: {} }] }] },
            { sections: [{ review: [{ ...row, correct_answers: [null] }] }] }
        ]
        const responses = invalid.map(patch => ({
            ...result, result: { ...result.result, ...patch }
        }))
        responses.push({ ...result, state: previous.state })
        for (const response of responses) {
            replies.push(Response.json(response), Response.json(response),
                Response.json(result))
            await assert.rejects(readPreview(session, previous))
            assert.deepEqual(await submitPreview(session, previous, body), result)
            assert.deepEqual(calls.at(-1), {
                action: 'state', preview_id: previous.preview_id
            })
        }
    })

test('Вводный экран не запускает таймер, двойной запуск блокируется', async t => {
    const { previous, session, controller } = setup(t)
    const starts = []
    const errors = []
    let closed = 0
    session.done = () => closed++
    session.fail = problem => errors.push(problem)
    session.start = async () => {
        starts.push(true)
        return previous
    }
    let player
    function Screen() {
        player = usePreview(session)
        const times = useTimer(previous, player.refresh, false)
        assert.equal(times.expired, false)
        return null
    }
    renderToStaticMarkup(createElement(Screen))
    assert.equal(player.state, undefined)
    assert.equal(starts.length, 0)
    const event = { preventDefault() {}, stopPropagation() {} }
    const first = player.begin()
    await player.begin()
    player.dismiss(event)
    await first
    assert.equal(starts.length, 1)
    assert.equal(closed, 0)
    session.start = () => Promise.reject(new Error('Ошибка запуска'))
    renderToStaticMarkup(createElement(Screen))
    await player.begin()
    assert.equal(errors[0].message, 'Ошибка запуска')
    player.dismiss(event)
    await Promise.resolve()
    assert.equal(closed, 1)
    controller.abort()
    await player.begin()
    assert.equal(starts.length, 1)
})

// React DOM запускает настоящие эффекты хука. Представление в этих тестах
// пустое, от окна нужны только события видимости и методы диалога.
async function openPlayer(t, context) {
    const { session, previous } = context
    const doc = new EventTarget()
    globalThis.document = doc
    globalThis.window = { document: doc, HTMLIFrameElement: class {} }
    globalThis.IS_REACT_ACT_ENVIRONMENT = true
    const root = createRoot({
        nodeType: 1, nodeName: 'DIV', tagName: 'DIV', ownerDocument: doc,
        addEventListener() {}
    })
    t.after(async () => {
        await act(() => root.unmount())
        delete globalThis.IS_REACT_ACT_ENVIRONMENT
        delete globalThis.window
        delete globalThis.document
    })
    const starts = [previous]
    const errors = []
    session.start = async () => starts.shift()
    session.fail = problem => errors.push(problem)
    const dialog = { showModal() {}, close() {}, querySelector() {} }
    let current
    function Screen() {
        current = usePreview(session)
        current.dialog.current = dialog
        return null
    }
    await act(() => root.render(createElement(Screen)))
    await act(() => current.begin())
    return { player: () => current, starts, errors }
}

test('Хук сверяет скрытый таймер при возврате и блокирует двойной запуск',
    async t => {
        let now = 0
        t.mock.method(performance, 'now', () => now)
        const context = assignmentSetup(t)
        const { calls, replies, waiting, ready, second } = context
        const { player } = await openPlayer(t, context)
        const { preview_id } = waiting
        replies.push(Response.json(waiting))
        await act(player().refresh)
        assert.equal(player().remaining.wait, 60)
        assert.equal(player().assignment.can_start_next, false)
        now = 61000
        const natural = { ...ready, state_version: waiting.state_version }
        replies.push(Response.json(natural))
        await act(async () => {
            document.dispatchEvent(new Event('visibilitychange'))
        })
        assert.equal(player().assignment.can_start_next, true)
        const deferred = Promise.withResolvers()
        replies.push(deferred.promise, Response.json(second))
        const next = player().nextAttempt
        await act(async () => {
            const sent = next()
            await next()
            deferred.resolve(Response.json({}, { status: 409 }))
            await sent
        })
        await act(next)
        assert.deepEqual(player().assignment, second.assignment)
        assert.equal(player().creditedResult, undefined)
        assert.equal(player().error, '')
        const state = { action: 'state', preview_id }
        assert.deepEqual(calls, [
            state, state,
            { action: 'next_attempt', preview_id, state_version: 2 }, state
        ])
    })

test('Повторное чтение сохраняет ввод только для той же попытки и позиции',
    async t => {
        const context = assignmentSetup(t)
        const { previous, replies, second, calls } = context
        const { player } = await openPlayer(t, context)
        const firstKey = player().attemptKey
        const draft = { option_id: 'two' }
        await act(() => player().change(draft))
        replies.push(Response.json(previous))
        await act(player().refresh)
        assert.deepEqual(player().draft, draft)
        assert.equal(player().attemptKey, firstKey)
        replies.push(new TypeError(), new TypeError())
        await act(async () => player().move(2))
        assert.ok(player().retry)
        assert.deepEqual(player().draft, draft)
        assert.deepEqual(player().assignment, previous.assignment)
        replies.push(Response.json(second))
        await act(player().refresh)
        assert.notEqual(player().attemptKey, firstKey)
        assert.deepEqual(player().draft, {})
        assert.deepEqual(player().response.otherDeadlines, [])
        assert.equal(player().error, '')
        assert.equal(player().retry, false)
        const actions = calls.map(row => row.action)
        assert.deepEqual(actions, ['state', 'move', 'state', 'state'])
    })

test('Пропуск ожидания, отказ от попыток и запуск заново разделены', async t => {
    const context = assignmentSetup(t)
    const { previous, calls, replies, waiting, ready } = context
    const { player, starts } = await openPlayer(t, context)
    replies.push(Response.json(waiting), Response.json(ready))
    await act(player().refresh)
    await act(player().advanceWait)
    assert.equal(player().assignment.attempt_number, 1)
    assert.ok(player().assignment.can_start_next)
    await act(player().begin)
    assert.match(player().prompt.title, /заново/)
    await act(() => player().prompt.answer(false))
    await act(player().finalize)
    assert.match(player().prompt.title, /Завершить назначение/)
    assert.equal(calls.length, 2)
    const assignment = {
        ...previous.assignment, can_start_next: false,
        is_final: true, attempts_remaining: 0
    }
    const { credited_result } = context.final
    const final = { ...ready, state_version: 4, assignment, credited_result }
    replies.push(Response.json(final))
    await act(async () => player().prompt.answer(true))
    assert.deepEqual(player().creditedResult, credited_result)
    assert.equal(player().assignment.is_final, true)
    starts.push({ ...previous, preview_id: 'new' })
    replies.push(new Response(null, { status: 204 }))
    await act(player().begin)
    assert.equal(player().response.preview_id, 'new')
    assert.deepEqual(player().assignment, previous.assignment)
    assert.equal(player().result, undefined)
    assert.deepEqual(calls.map(row => row.action), [
        'state', 'advance_wait', 'finalize', 'close'
    ])
})

test('Обрыв при запуске не расходует попытку повторно, 410 освобождает состояние',
    async t => {
        const context = assignmentSetup(t)
        const { ready, calls, replies, second, previous } = context
        const { player, starts, errors } = await openPlayer(t, context)
        replies.push(Response.json(ready), new TypeError(), new TypeError())
        await act(player().refresh)
        await act(player().nextAttempt)
        assert.ok(player().disabled)
        assert.deepEqual(player().creditedResult, ready.credited_result)
        await act(player().nextAttempt)
        replies.push(Response.json(second))
        await act(player().refresh)
        assert.deepEqual(player().assignment, second.assignment)
        replies.push(Response.json({}, { status: 410 }))
        await act(player().refresh)
        assert.match(player().error, /истёк/)
        assert.equal(player().response, null)
        assert.equal(player().draft, null)
        assert.equal(player().retry, false)
        starts.push({ ...previous, preview_id: 'новый' })
        await act(player().begin)
        replies.push(Response.json({}, { status: 401 }))
        await act(player().refresh)
        assert.deepEqual(errors.map(error => error.status), [401])
        assert.deepEqual(calls.map(row => row.action), [
            'state', 'next_attempt', 'state', 'state', 'state', 'state'
        ])
    })

test('Запоздалый ответ после отмены сессии не вызывает повторного чтения',
    async t => {
        const context = assignmentSetup(t)
        const { calls, replies, ready, controller } = context
        const { player, errors } = await openPlayer(t, context)
        replies.push(Response.json(ready))
        await act(player().refresh)
        const deferred = Promise.withResolvers()
        replies.push(deferred.promise)
        await act(async () => {
            const pending = player().nextAttempt()
            controller.abort()
            deferred.resolve(Response.json({}, { status: 409 }))
            await pending
        })
        assert.deepEqual(player().assignment, ready.assignment)
        assert.deepEqual(errors, [])
        assert.deepEqual(calls.map(row => row.action), ['state', 'next_attempt'])
    })

test('После потери next_attempt отсчёт уточняется по времени запроса state',
    async t => {
        let now = 1000
        t.mock.method(performance, 'now', () => now)
        const context = assignmentSetup(t)
        const { ready, second, calls, replies } = context
        const { player } = await openPlayer(t, context)
        replies.push(Response.json(ready))
        await act(player().refresh)
        const delayed = Promise.withResolvers()
        second.server_time = '2026-12-29T10:01:07Z'
        second.question_deadline = '2026-12-29T10:01:09Z'
        Object.assign(second.state, {
            time_expired: false, section_expired: [false], answer_locked: false
        })
        replies.push(delayed.promise, Response.json(second))
        await act(async () => {
            const request = player().nextAttempt()
            now = 8000
            delayed.reject(new TypeError())
            await request
        })
        assert.equal(player().remaining.question, 2)
        assert.equal(player().disabled, false)
        assert.deepEqual(calls.map(row => row.action), [
            'state', 'next_attempt', 'state'
        ])
    })

test('При возврате к ожиданию сервер уточняет срок даже после остановки часов',
    async t => {
        t.mock.method(performance, 'now', () => 100)
        const context = assignmentSetup(t)
        const { waiting, calls, replies } = context
        const { player } = await openPlayer(t, context)
        replies.push(Response.json(waiting))
        await act(player().refresh)
        document.hidden = true
        await act(async () => {
            document.dispatchEvent(new Event('visibilitychange'))
        })
        assert.equal(calls.length, 1)
        const current = { ...waiting, server_time: '2026-12-29T10:00:47Z' }
        replies.push(Response.json(current))
        document.hidden = false
        await act(async () => {
            document.dispatchEvent(new Event('visibilitychange'))
        })
        assert.equal(player().remaining.wait, 13)
        assert.deepEqual(calls.map(row => row.action), ['state', 'state'])
    })

test('При возврате на вкладку после срока запуска Admin запрашивает итог',
    async t => {
        t.mock.method(performance, 'now', () => 100)
        const context = assignmentSetup(t)
        const { ready, final, calls, replies } = context
        const { player } = await openPlayer(t, context)
        replies.push(Response.json(ready))
        await act(player().refresh)
        assert.equal(player().assignment.can_start_next, true)
        final.server_time = ready.assignment.start_before
        final.assignment.attempt_number = 1
        final.result = ready.result
        replies.push(Response.json(final))
        await act(async () => {
            document.dispatchEvent(new Event('visibilitychange'))
        })
        assert.equal(player().assignment.is_final, true)
        assert.deepEqual(player().creditedResult, final.credited_result)
        assert.deepEqual(calls.map(row => row.action), ['state', 'state'])
    })
