import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import test from 'node:test'
import { createAuth } from '../portal/auth.js'
import { createResultSession } from '../portal/test-results/session.js'
import { listAssignments, play, playerCommand, readAssignment } from '../portal/test-player/api.js'
import {
    checkAssignmentDetail, checkAssignmentPage, checkPlayerReceipt, isUUID, parsePlayerJSON
} from '../portal/test-player/response.js'
import { createPlayerSession } from '../portal/test-player/session.js'
import { changePair, moveOrder, serializeAnswer } from '../portal/test-player/answers.js'
import { questionEditor } from '../portal/test-player/question.js'
import { exitPrompt, navigation, positionLabel, transition } from '../portal/test-player/navigation.js'
import { createPlayer } from '../portal/test-player/player.js'
import { atDeadline, formatTime, playerTiming } from '../portal/test-player/timers.js'
import { assignmentInfo, assignmentPage, localTime } from '../portal/test-player/assignments.js'
import { instructionActions, instructionFacts, introduction } from '../portal/test-player/introduction.js'
import { nodes, stubDocument, visibleText } from './portal-dom-helpers.mjs'
import { readmeExamples } from './test-publication-fixtures.mjs'

const { preview, player } = readmeExamples()
const id = '10000000-0000-4000-8000-000000000001'
const other = '10000000-0000-4000-8000-000000000002'
const employee = '10000000-0000-4000-8000-000000000003'
const first = '20000000-0000-4000-8000-000000000001'
const second = '20000000-0000-4000-8000-000000000002'
const now = '2026-12-30T09:59:59.123456Z'
const later = '2026-12-30T09:59:59.123457Z'
const path = '/api/portal/test-assignments'
const read = { action: 'state' }

function item(overrides = {}) {
    return {
        id, version: 4, test_name: 'Меры длины', assigned_at: now, server_time: now,
        status: 'assigned', availability: 'available', available_from: null, due_at: null,
        effective_due_at: null, next_attempt_at: null, attempts_limit: 3, attempts_started: 0,
        attempts_remaining: 3, can_start: true, can_continue: false, can_start_next_attempt: false,
        can_finalize: false, ...overrides
    }
}

function detail(overrides = {}) {
    return {
        ...item(), revision: 1,
        instruction: {
            description: '', instructions: 'Инструкция', sections_count: 1, questions_count: 1,
            time_limit_seconds: 120, completion_period_days: 1, deadline_policy: 'hard',
            attempts: {
                limit: 3, allow_after_pass: true, result_policy: 'best',
                interval_seconds: 60, reselect_questions: true
            },
            passing_mode: 'percent', passing_percent: 75, passing_points: null, require_all_sections: false
        },
        ...overrides
    }
}

test('Мои тесты различают сроки, состояние назначения и разрешённые сервером действия', () => {
    const between = { can_finalize: true, attempts_started: 1, attempts_remaining: 2 }
    for (const [status, availability, label, flags, actions] of [
        ['assigned', 'available', 'Доступен', { can_start: true }, ['start']],
        ['assigned', 'waiting_start', 'Ещё недоступен', { available_from: later }, []],
        ['assigned', 'window_closed', 'Окно запуска закрыто', {}, []],
        ['in_progress', 'in_progress', 'В процессе',
            { ...between, can_continue: true, can_finalize: false }, ['state']],
        ['in_progress', 'waiting_next_attempt', 'Ожидание следующей попытки',
            { ...between, next_attempt_at: later }, ['finalize', 'state']],
        ['in_progress', 'next_attempt_available', 'Доступна повторная попытка',
            { ...between, can_start_next_attempt: true }, ['next_attempt', 'finalize', 'state']],
        ['completed', 'completed', 'Завершён', { attempts_remaining: 0, attempts_started: 1 }, []],
        ['expired', 'window_closed', 'Срок истёк', { attempts_remaining: 0 }, []],
        ['cancelled', 'cancelled', 'Отменён', { attempts_remaining: 0 }, []]
    ]) {
        const row = detail({ status, availability, can_start: false, ...flags })
        const open = ['assigned', 'in_progress'].includes(status)
        if (!open) delete row.instruction
        checkAssignmentDetail(row, id)
        const info = assignmentInfo(row)
        assert.equal(info.open, open)
        assert.equal(info.status, label)
        assert.equal(info.version, 'Версия 4')
        const facts = Object.fromEntries(info.facts)
        assert.equal(facts['Использовано попыток'], row.attempts_started + ' из 3')
        assert.equal(facts['Осталось попыток'], open ? row.attempts_remaining : undefined)
        assert.equal(Boolean(facts['Следующая попытка с']), Boolean(row.next_attempt_at))
        assert.equal(Boolean(facts['Доступен с']), Boolean(row.available_from))
        assert.deepEqual(instructionActions(row).map(a => a.action), actions)
    }
    const unavailable = assignmentInfo(item({ test_name: '', due_at: later, effective_due_at: now }))
    assert.ok(unavailable.name)
    assert.deepEqual(unavailable.facts.slice(0, 3).map(([key]) => key),
        ['Назначен', 'Срок назначения', 'Фактический срок'])
})

test('Мои тесты показывают пустую выдачу, диапазоны и переходы по страницам', () => {
    const page = (offset, total) => assignmentPage({ items: Array(Math.min(10, total - offset)), total }, offset, 10)
    assert.match(page(0, 0).message, /пока нет/)
    assert.match(page(0, 1).message, /Всего тестов — 1/)
    assert.equal(page(0, 21).previous, null)
    assert.deepEqual(page(10, 21), { message: 'Показаны тесты 11–20 из 21', previous: 0, next: 20 })
    assert.deepEqual(page(20, 21), { message: 'Показан тест 21 из 21', previous: 10, next: null })
})

test('Инструкция учитывает точный порог, требования разделов, индивидуальный лимит и повторную выборку', () => {
    const row = detail()
    const info = row.instruction
    const facts = () => Object.fromEntries(instructionFacts(row))
    assert.equal(facts()['Время на попытку'], '2 мин')
    assert.match(facts()['Условия прохождения'], /75 %/)
    assert.match(facts()['Правило срока'], /автоматически/)
    assert.equal(facts()['Срок с первого запуска'], '1 сут.')
    assert.equal(facts()['Интервал между попытками'], '1 мин')
    assert.match(facts()['Засчитывается'], /Лучшая/)
    assert.match(facts()['При повторе'], /заново/)
    Object.assign(info, {
        passing_mode: 'points', passing_percent: null, passing_points: parsePlayerJSON('99999999999999.9999'),
        require_all_sections: true, time_limit_seconds: 3663, deadline_policy: 'require_full_time'
    })
    Object.assign(info.attempts, {
        result_policy: 'last', reselect_questions: false, interval_seconds: 0, allow_after_pass: false
    })
    assert.match(facts()['Условия прохождения'], /99999999999999,9999.*все разделы/)
    assert.equal(facts()['Время на попытку'], '1 ч 1 мин 3 с')
    assert.match(facts()['Правило срока'], /всю попытку/)
    assert.match(facts()['Засчитывается'], /Последняя.*ухудшить/)
    assert.equal(facts()['Повтор после успеха'], 'Недоступен')
    assert.equal(facts()['Интервал между попытками'], 'Без ожидания')
    assert.match(facts()['При повторе'], /сохраняется/)
    Object.assign(info, { passing_mode: 'none', passing_points: null, deadline_policy: 'soft' })
    assert.match(facts()['Правило срока'], /после срока/)
    assert.match(facts()['Условия прохождения'], /^Нужно пройти все разделы/)
    info.require_all_sections = false
    assert.match(facts()['Условия прохождения'], /Диагностический/)
    assert.equal(facts()['Повтор после успеха'], undefined)
    Object.assign(info, { time_limit_seconds: null, completion_period_days: null })
    info.attempts.limit = 1
    assert.equal(facts()['Время на попытку'], 'Без общего таймера')
    assert.equal(facts()['Правило срока'], undefined)
    assert.equal(facts()['Засчитывается'], undefined)
})

test('Выбор между попытками предупреждает об отказе и риске ухудшения только при last', () => {
    const row = detail({ can_start: false, can_start_next_attempt: true, can_finalize: true })
    const [repeat, finish] = instructionActions(row)
    assert.equal(repeat.warning, null)
    assert.match(finish.warning, /отказаться/)
    row.instruction.attempts.result_policy = 'last'
    assert.match(instructionActions(row)[0].warning, /ухудшиться/)
})

// Поля движка берём из проверяемой Go последовательности предпросмотра.
// В Portal окончание ожидания не увеличивает revision, разбора нет.
function series(step = 0) {
    const { preview_id, state_version, ...data } = structuredClone(preview.sequence[step].response)
    if (data.credited_result) delete data.credited_result.sections
    if (data.state) data.attempt_id = step === 0 ? first : second
    return {
        ...data, assignment_id: id, revision: [2, 3, 3, 4, 5, 6][step],
        status: data.assignment.is_final ? 'completed' : 'in_progress'
    }
}

function accepted(command, data, changes = {}) {
    const result = {
        ...data, request_id: command.request_id, accepted_revision: command.expected_revision + 1,
        replayed: false
    }
    if (command.action !== 'finalize') result.accepted_attempt_id = command.attempt_id ?? data.attempt_id
    return { ...result, ...changes }
}

function mockRequests(t) {
    const replies = [], calls = []
    t.mock.method(globalThis, 'fetch', async (url, options) => {
        const command = options.body && JSON.parse(options.body)
        calls.push({ url, options, command })
        const reply = replies.shift()
        if (reply instanceof Error) throw reply
        if (reply instanceof Promise || reply instanceof Response) return reply
        return Response.json(typeof reply === 'function' ? reply(command) : reply)
    })
    return { replies, calls }
}

function setup(t, render) {
    const { replies, calls } = mockRequests(t)
    const renders = []
    const expired = t.mock.fn()
    const session = createPlayerSession(model => {
        renders.push(model)
        render?.(model)
    }, expired)
    t.after(session.close)
    session.setEmployee(employee)
    return { replies, calls, renders, expired, session }
}

async function started(t) {
    const fixture = setup(t)
    const { replies, session } = fixture
    replies.push(detail(), command => accepted(command, series()))
    await session.open(id)
    await session.command('start')
    assert.equal(session.state.problem, null)
    assert.equal(session.state.confirmed.attempt_id, first)
    return fixture
}

test('README — список, инструкция и две попытки в Portal с зачётом первой', async t => {
    const { list, instruction, sequence } = player
    const { session, calls, replies } = setup(t)
    replies.push(list, instruction)
    await session.list()
    assert.deepEqual(session.state.page, list)
    await session.open(list.items[0].id)
    assert.deepEqual(session.state.detail, instruction)
    const { revision, instruction: rules, ...row } = instruction
    assert.deepEqual(row, { ...list.items[0], server_time: instruction.server_time })
    assert.equal(revision, 1)
    assert.equal(rules.attempts.result_policy, 'best')
    assert.deepEqual(sequence.map(step => step.request.action),
        ['start', 'finish', 'state', 'next_attempt', 'finish', 'finalize'])

    // Фиксируем только новые ключи. Редакции и UUID попыток берёт сама сессия.
    const keys = sequence.flatMap(({ request }) => request.request_id ?? [])
    assert.equal(new Set(keys).size, 5)
    assert.ok(keys.every(isUUID))
    t.mock.method(crypto, 'randomUUID', () => keys.shift())
    for (const { request, response } of sequence) {
        if (request.answer) session.edit(request.answer)
        replies.push(response)
        await session.command(request.action)
        assert.equal(session.state.problem, null)
        assert.deepEqual(calls.at(-1).command, request)
        assert.deepEqual(session.state.confirmed, response)
    }
    assert.equal(keys.length, 0)
    const final = session.state.confirmed
    assert.equal(final.status, 'completed')
    assert.equal(final.result.score, 0)
    assert.equal(final.credited_result.attempt_number, 1)
    assert.equal(final.credited_result.score, rules.passing_points)
})

test('README — повтор finish, конфликт редакции и скрытая сводка Portal', async t => {
    const { instruction, sequence, replay, conflict, hidden } = player
    const { replies } = mockRequests(t)
    const [start, finish] = sequence
    replies.push(replay, Response.json(conflict.response, { status: 409 }), hidden)
    const send = request => play(instruction, start.response, JSON.stringify(request))
    const receipt = await send(finish.request)
    assert.equal(receipt.replayed, true)
    assert.equal(receipt.accepted_revision, finish.response.revision)
    assert.equal(receipt.revision, sequence.at(-1).response.revision)
    assert.notEqual(conflict.request.request_id, finish.request.request_id)
    assert.deepEqual(conflict.request, { ...finish.request, request_id: conflict.request.request_id })
    await assert.rejects(send(conflict.request), {
        status: 409, code: 'test_assignment_revision_conflict', field: 'expected_revision'
    })
    const other = { ...instruction, id: hidden.assignment_id }
    const result = await play(other, null, JSON.stringify(read))
    assert.equal(result.status, 'completed')
    assert.deepEqual(result.result, { completion_message: receipt.result.completion_message })
    assert.equal(result.credited_result, undefined)
})

test('Личная страница и инструкция читаются по same-origin без команды запуска', async t => {
    const { replies, calls, session } = setup(t)
    replies.push({ total: 3, items: [item()] }, detail())
    await session.list(2, 2)
    assert.deepEqual(session.state.page, { total: 3, items: [item()] })
    await session.open(id)
    assert.deepEqual(session.state.detail, detail())
    assert.equal(session.state.confirmed, null)
    assert.deepEqual(calls.map(c => c.url), [path + '?limit=2&offset=2', path + '/' + id])
    for (const { options } of calls) {
        assert.equal(options.credentials, 'same-origin')
        assert.equal(options.mode, 'same-origin')
        assert.equal(options.cache, 'no-store')
        assert.equal(options.body, undefined)
        assert.ok(options.signal instanceof AbortSignal)
    }
    await assert.rejects(readAssignment('../admin'), RangeError)
    await assert.rejects(listAssignments(1, 101), RangeError)
    await assert.rejects(listAssignments(-1, 10), RangeError)
    assert.equal(calls.length, 2)
})

test('Проверка страницы сверяет количество, доступность, сроки и владельца карточки по UUID пути', () => {
    const page = (items, total = items.length) => checkAssignmentPage({ items, total }, 0, 10)
    page([])
    page([item(), item({ id: other, availability: 'waiting_start', available_from: later, can_start: false })])
    const unavailable = item({
        id: other, test_name: '', availability: 'window_closed', can_start: false,
        attempts_limit: 1, attempts_remaining: 0
    })
    page([item(), unavailable])
    page([item(), { ...unavailable, status: 'in_progress', attempts_started: 2, attempts_limit: 2 }])
    assert.throws(() => page([item(), { ...unavailable, attempts_limit: 0 }]))
    for (const status of ['cancelled', 'expired', 'completed']) {
        const closed = item({
            status, availability: status === 'expired' ? 'window_closed' : status,
            attempts_started: status === 'completed' ? 2 : 0, attempts_remaining: 0, can_start: false
        })
        checkAssignmentDetail({ ...closed, revision: 5 }, id)
        assert.throws(() => checkAssignmentDetail(detail(closed), id))
    }
    const waiting = item({
        status: 'in_progress', availability: 'waiting_next_attempt', can_start: false,
        attempts_started: 1, attempts_remaining: 2, can_finalize: true, next_attempt_at: later
    })
    page([waiting])
    assert.throws(() => page([item()], 2))
    assert.throws(() => page([item(), item()]))
    assert.throws(() => page([{ ...waiting, next_attempt_at: now }]))
    for (const change of [
        { version: 0 }, { id: null }, { attempts_remaining: -1 }, { attempts_started: 1 },
        { can_finalize: true }, { can_continue: true }, { availability: 'completed' },
        { can_start: 1 }, { assigned_at: '2026-02-29T00:00:00Z' }, { server_time: '2026-01-01' },
        { available_from: later }, { due_at: now }, { effective_due_at: false }, { result: {} }
    ]) assert.throws(() => page([item(change)]))
    assert.throws(() => checkAssignmentDetail(detail(), other))
    for (const change of [
        { revision: 2 ** 53 }, { revision: 0 }, { instruction: undefined }, { revision: '1' }
    ]) assert.throws(() => checkAssignmentDetail(detail(change), id))
    for (const change of [
        { instructions: 5 }, { passing_percent: 101 }, { passing_mode: 'points' },
        { questions_count: 0 }, { completion_period_days: -1 }, { deadline_policy: 'unknown' },
        { attempts: { ...detail().instruction.attempts, limit: 2 } }, { sections: [] }
    ]) {
        const row = detail()
        Object.assign(row.instruction, change)
        assert.throws(() => checkAssignmentDetail(row, id))
    }
})

test('Инструкция и ошибки доступа не сбрасывают страницу списка, смена сотрудника сбрасывает', async t => {
    const { session, replies } = setup(t)
    replies.push({ items: [item()], total: 11 }, detail(), new Response('', { status: 404 }))
    await session.list(10)
    await session.open(id)
    assert.equal(session.state.offset, 10)
    assert.equal(session.state.detail.id, id)
    await session.open(other)
    assert.equal(session.state.problem.status, 404)
    assert.equal(session.state.offset, 10)
    assert.equal(session.state.detail, null)
    session.setEmployee(other)
    assert.equal(session.state.offset, 0)
})

test('Неполный GET не передаёт в интерфейс запись или инструкцию', async t => {
    const { session, replies, renders } = setup(t)
    replies.push({ items: [item()] }, new Response('{"id":'), detail({ id: other }))
    await session.list()
    assert.ok(session.state.problem)
    await session.open(id)
    assert.ok(session.state.problem)
    await session.open(id)
    assert.ok(session.state.problem)
    assert.ok(renders.every(s => !s.page && !s.detail))
})

test('Запуск, завершение, ожидание без смены редакции, повторный запуск и finalize', async t => {
    const { session, calls, replies } = await started(t)
    const responses = [1, 2, 3, 4, 5]
    for (const step of responses) {
        const { request } = preview.sequence[step]
        const action = step === 2 ? 'state' : request.action
        if (request.answer) session.edit(request.answer)
        replies.push(command => action === 'state' ? series(step) : accepted(command, series(step)))
        await session.command(action)
        assert.equal(session.state.problem, null)
        assert.equal(session.state.pending, null)
        assert.equal(session.state.dirty, false)
        assert.deepEqual(session.state.confirmed.assignment, series(step).assignment)
        if (step === 1) {
            await session.command('next_attempt')
            assert.ok(session.state.problem)
            assert.equal(calls.length, 3)
        }
    }
    const ids = new Set()
    for (const [index, { url, command, options }] of calls.slice(1).entries()) {
        assert.equal(url, path + '/' + id + '/play')
        assert.equal(options.method, 'POST')
        assert.equal(options.headers['Content-Type'], 'application/json')
        assert.equal(options.credentials, 'same-origin')
        assert.equal(options.cache, 'no-store')
        if (index === 2) {
            assert.deepEqual(command, read)
            continue
        }
        const request = preview.sequence[index].request
        assert.ok(isUUID(command.request_id))
        ids.add(command.request_id)
        const expected = {
            action: request.action, request_id: command.request_id,
            expected_revision: series(index).revision - 1
        }
        if (request.action === 'finish') Object.assign(expected, {
            attempt_id: index === 1 ? first : second, item_id: request.item_id, answer: request.answer
        })
        assert.deepEqual(command, expected)
    }
    assert.equal(ids.size, 5)
    assert.equal(session.state.confirmed.status, 'completed')
    assert.equal(session.state.confirmed.result.score, 0)
    assert.equal(session.state.confirmed.credited_result.attempt_number, 1)
})

test('move передаёт ввод, attempt сохраняет отдельный ответ, последующий переход отправляет null', async t => {
    const { session, replies, calls } = setup(t)
    const row = detail({ test_name: preview.state.state.name })
    row.instruction.questions_count = 2
    const initial = { ...series(), state: preview.state.state }
    delete initial.question_deadline
    const answered = {
        ...initial, revision: 4, state: preview['retry-state'].state,
        question_deadline: '2026-12-30T10:00:40Z'
    }
    const moved = structuredClone(answered)
    moved.revision = 3
    Object.assign(moved.state, {
        answer: null, attempts_used: 0, attempts_remaining: 3,
        section_answered: [true, false], answered_count: 1
    })
    const answer = { option_id: initial.state.question.options[1].id }
    const back = structuredClone(initial)
    back.revision = 5
    Object.assign(back.state, { answer, section_answered: [true, true], answered_count: 2 })
    replies.push(row, ...[initial, moved, answered, back].map(data => command => accepted(command, data)))
    await session.open(id)
    await session.command('start')
    session.edit(answer)
    await session.command('move', { position: 2 })
    assert.equal(session.state.problem, null)
    assert.deepEqual(calls[2].command, {
        action: 'move', expected_revision: 2, request_id: calls[2].command.request_id,
        attempt_id: first, item_id: initial.state.question.item_id, answer, position: 2
    })
    session.edit({ text: 'см' })
    await session.command('attempt')
    assert.equal(session.state.problem, null)
    assert.deepEqual(calls[3].command, {
        action: 'attempt', expected_revision: 3, request_id: calls[3].command.request_id,
        attempt_id: first, item_id: moved.state.question.item_id, answer: { text: 'см' }
    })
    assert.equal(session.state.confirmed.state.attempts_remaining, 2)
    await session.command('attempt')
    assert.equal(calls.length, 4, 'Повторное нажатие без изменения ответа не расходует попытку')
    session.state.input.text = 'локально'
    assert.equal(session.state.confirmed.state.answer.text, 'см')
    await session.command('move', { position: 1 })
    assert.equal(session.state.problem, null)
    assert.equal(calls[4].command.answer, null)
    assert.deepEqual(session.state.input, answer)
})

test('Команды используют только допустимые цели, идентификаторы и действия Portal', () => {
    const data = series()
    data.state.sections_count = 2
    const command = (action, params) => JSON.parse(playerCommand(detail(), data, action, params))
    const move = command('move', { next_section: true, answer: null, attempt_id: other, expected_revision: 5 })
    assert.deepEqual(move, {
        action: 'move', request_id: move.request_id, next_section: true,
        answer: null, expected_revision: 2, attempt_id: first, item_id: data.state.question.item_id
    })
    for (const action of ['finish', 'attempt', 'advance_wait', 'close', 'start', 'next_attempt', 'finalize']) {
        assert.throws(() => command(action, { answer: { text: 'ответ' } }))
    }
    for (const target of [{}, { position: 1 }, { position: 0 }, { next_section: true, position: 2 }]) {
        assert.throws(() => command('move', { answer: null, ...target }))
    }
    assert.deepEqual(command('state', { answer: null }), read)
})

test('Обрыв и повреждённые подтверждения сохраняют точное тело вплоть до повтора с более новым состоянием', async t => {
    const { session, calls, replies } = await started(t)
    const original = { text: '  см\nсМ ' }
    session.edit(original)
    const failures = [
        new TypeError('Обрыв'), new DOMException('Истекло время', 'TimeoutError'),
        new Response('{"request_id":'), new Response('ошибка', { status: 503 }),
        Response.json({ error: 'test_attempt_invalid_data', message: 'секрет' }, { status: 500 }),
        series(1),
        ...[
            { request_id: other }, { accepted_revision: 2 }, { accepted_revision: 4 },
            { accepted_attempt_id: second }, { replayed: undefined }, { revision: 4 },
            { result: undefined }, { assignment_id: other }
        ].map(change => command => accepted(command, series(1), change))
    ]
    replies.push(...failures, command => accepted(command, series(3), { replayed: true }))
    const before = session.state.confirmed
    for (const [index] of failures.entries()) {
        if (index === 0) await session.command('finish')
        else await session.retry()
        assert.ok(session.state.problem)
        assert.doesNotMatch(session.state.problem.message, /секрет/)
        assert.equal(session.state.confirmed, before)
        assert.deepEqual(session.state.input, original)
        assert.equal(session.state.pending.body, calls[2].options.body)
        session.edit({ text: 'подмена' })
        await session.command('finish', { answer: null })
        await session.command('state')
        await session.list()
        assert.equal(calls.length, index + 3)
    }
    await session.retry()
    assert.equal(session.state.problem, null)
    assert.equal(session.state.pending, null)
    assert.ok(calls.slice(2).every(c => c.options.body === calls[2].options.body))
    assert.deepEqual(calls[2].command.answer, original)
    assert.equal(session.state.confirmed.accepted_revision, 3)
    assert.equal(session.state.confirmed.accepted_attempt_id, first)
    assert.equal(session.state.confirmed.revision, 4)
    assert.equal(session.state.confirmed.attempt_id, second)
    assert.equal(session.state.input, null)
    await session.retry()
    assert.equal(calls.length, failures.length + 3)
})

test('Один активный запрос, включая повтор не подтверждённого запуска', async t => {
    const { session, replies, calls } = setup(t)
    const firstResponse = Promise.withResolvers()
    const replay = Promise.withResolvers()
    replies.push(detail(), firstResponse.promise, replay.promise)
    await session.open(id)
    const start = session.command('start')
    for (const action of ['start', 'state']) await session.command(action)
    await session.retry()
    assert.equal(calls.length, 2)
    firstResponse.reject(new Error('обрыв'))
    await start
    const next = session.retry()
    await session.retry()
    await session.command('start')
    assert.equal(calls.length, 3)
    assert.equal(calls[1].options.body, calls[2].options.body)
    replay.resolve(Response.json(accepted(calls[1].command, series(), { replayed: true })))
    await next
    assert.equal(session.state.confirmed.attempt_id, first)
    assert.equal(session.state.busy, null)
})

for (const code of ['test_assignment_revision_conflict', 'test_assignment_request_conflict', 'test_attempt_closed']) {
    test('После 409 ' + code + ' запрашивается только state', async t => {
        const { session, replies, calls } = await started(t)
        session.edit({ text: 'черновик' })
        replies.push(Response.json({ error: code }, { status: 409 }), series(3))
        await session.command('finish')
        assert.equal(session.state.problem.code, code)
        assert.equal(session.state.pending, null)
        assert.equal(session.state.input, null)
        assert.equal(session.state.confirmed.attempt_id, second)
        await session.retry()
        assert.deepEqual(calls.slice(2).map(c => c.command.action), ['finish', 'state'])
        assert.deepEqual(calls[3].command, read)
    })
}

test('При обрыве сверки 409 запрещает запись до успешного state, смена сроков обновляет инструкцию', async t => {
    const { session, replies, calls } = setup(t)
    const updated = detail({ revision: 2, available_from: later, availability: 'waiting_start', can_start: false })
    replies.push(detail(), new Response('', { status: 409 }), new Error('обрыв'),
        { status: 'assigned', assignment_id: id, revision: 2, server_time: now }, updated)
    await session.open(id)
    await session.command('start')
    assert.equal(session.state.pending, null)
    assert.ok(session.state.needsState)
    await session.command('start')
    await session.retry()
    assert.deepEqual(session.state.detail, updated)
    assert.equal(session.state.needsState, false)
    await session.command('start')
    assert.ok(session.state.problem)
    assert.deepEqual(calls.map(c => c.command?.action), [undefined, 'start', 'state', 'state', undefined])
})

test('Ранняя сверка сохраняет локальный ввод, истечение времени блокирует его и возвращает принятый ответ', async t => {
    const { session, replies, calls } = await started(t)
    const saved = series()
    saved.revision++
    Object.assign(saved.state, { answer: { text: 'сохранено' }, answered_count: 1, section_answered: [true] })
    const expired = structuredClone(saved)
    expired.revision++
    expired.server_time = expired.question_deadline
    Object.assign(expired.state, { answer_locked: true, time_expired: true, section_expired: [true] })
    replies.push(saved, saved, expired)
    await session.command('state')
    session.edit({ text: '  черновик\n' })
    await session.command('state')
    assert.equal(session.state.input.text, '  черновик\n')
    assert.deepEqual(session.state.confirmed.state.answer, saved.state.answer)
    assert.equal(session.state.dirty, true)
    await session.command('state')
    session.edit({ text: 'поздно' })
    assert.equal(session.state.problem, null)
    assert.equal(session.state.dirty, false)
    assert.deepEqual(session.state.input, saved.state.answer)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read, read, read])
    assert.equal(JSON.parse(playerCommand(detail(), expired, 'finish', { answer: session.state.input })).answer, null)
})

test('Ошибка ввода допускает исправление с новой командой, без потери исходного текста', async t => {
    const { session, replies, calls } = await started(t)
    session.edit({ text: '  Черновик\n' })
    const invalid = { error: 'test_validation_failed', field: 'answer.text', message: 'Сократите ответ' }
    replies.push(Response.json(invalid, { status: 400 }), new Response('', { status: 413 }),
        new Response('', { status: 415 }), command => accepted(command, series(1)))
    for (const status of [400, 413, 415]) {
        await session.command('finish')
        assert.equal(session.state.problem.status, status)
        if (status === 400) {
            assert.equal(session.state.problem.field, invalid.field)
            assert.equal(session.state.problem.message, invalid.message)
        }
        assert.equal(session.state.input.text, '  Черновик\n')
        assert.equal(session.state.dirty, true)
        assert.equal(session.state.pending, null)
        await session.retry()
    }
    session.edit({ text: 'м' })
    await session.command('finish')
    assert.equal(session.state.problem, null)
    assert.equal(new Set(calls.slice(2).map(c => c.command.request_id)).size, 4)
    assert.equal(calls.at(-1).command.answer.text, 'м')
})

test('Выбор другого назначения отменяет устаревшие GET и state даже во время чтения JSON', async t => {
    const { session, replies, calls, expired } = await started(t)
    const lateBody = Promise.withResolvers()
    const reading = Promise.withResolvers()
    const lateList = Promise.withResolvers()
    const lateDetail = Promise.withResolvers()
    replies.push(Promise.resolve({
        status: 200,
        text() {
            reading.resolve()
            return lateBody.promise
        }
    }), lateList.promise, lateDetail.promise, detail({ id: other }))
    const stale = session.command('state')
    await reading.promise
    const list = session.list()
    const open = session.open(id)
    await session.open(other)
    assert.ok(calls.slice(2, 5).every(c => c.options.signal.aborted))
    lateBody.resolve(JSON.stringify(series()))
    lateList.resolve(new Response('', { status: 401 }))
    lateDetail.resolve(Response.json(detail()))
    await Promise.all([stale, list, open])
    assert.equal(expired.mock.callCount(), 0)
    assert.equal(session.state.detail.id, other)
    assert.equal(session.state.confirmed, null)
    assert.equal(session.state.problem, null)
})

test('Смена сотрудника и выход сбрасывают запрос, локальный ввод и прежнее подтверждение', async t => {
    const { session, calls, replies, expired } = await started(t)
    const late = Promise.withResolvers()
    replies.push(late.promise, detail({ id: other }))
    session.edit({ text: 'личное' })
    const task = session.command('finish')
    session.setEmployee(employee)
    assert.ok(session.state.pending)
    session.setEmployee(other)
    assert.equal(session.state.input, null)
    assert.equal(session.state.confirmed, null)
    assert.equal(session.state.pending, null)
    assert.equal(session.state.detail, null)
    assert.ok(calls[2].options.signal.aborted)
    await session.open(other)
    late.resolve(Response.json(accepted(calls[2].command, series(1))))
    await task
    assert.equal(session.state.detail.id, other)
    assert.equal(session.state.confirmed, null)
    session.setEmployee(null)
    await session.list()
    await session.open(id)
    await session.command('state')
    await session.retry()
    assert.equal(calls.length, 4)
    assert.equal(expired.mock.callCount(), 0)
})

for (const status of [401, 403, 404]) {
    test('HTTP ' + status + ' очищает данные прохождения, авторизации передаётся только 401', async t => {
        const { session, replies, calls, expired } = await started(t)
        session.edit({ text: 'черновик' })
        replies.push(new Response('не JSON', { status }))
        await session.command('finish')
        assert.equal(session.state.busy, null)
        for (const field of ['detail', 'id', 'page', 'confirmed', 'input', 'pending']) {
            assert.equal(session.state[field], null)
        }
        assert.equal(expired.mock.callCount(), Number(status === 401))
        if (status === 401) await session.open(id)
        else assert.equal(session.state.problem.status, status)
        await session.retry()
        assert.equal(calls.length, 3)
    })
}

test('Повторный вход восстанавливает позицию через state без автоматического старта или отправки черновика', async t => {
    const { session, replies, calls } = await started(t)
    session.edit({ text: 'не отправлено' })
    session.close()
    session.setEmployee(null)
    session.setEmployee(employee)
    replies.push(detail({
        revision: 2, attempts_started: 1, attempts_remaining: 2,
        status: 'in_progress', availability: 'in_progress', can_start: false, can_continue: true
    }), series())
    await session.open(id)
    await session.command('state')
    assert.equal(session.state.problem, null)
    assert.equal(session.state.confirmed.attempt_id, first)
    assert.equal(session.state.input, null)
    assert.deepEqual(calls.slice(2).map(c => c.command), [undefined, read])
})

test('Чужое, устаревшее или противоречивое состояние не заменяет подтверждённый вопрос', async t => {
    const { session, replies, renders } = await started(t)
    session.edit({ text: 'черновик' })
    const before = session.state.confirmed
    for (const change of [
        { assignment_id: other }, { attempt_id: 'нет' }, { attempt_id: second },
        { status: 'assigned' }, { status: 'completed' }, { status: 'cancelled' },
        { revision: 1 }, { revision: null }, { revision: 3.5 }, { request_id: id },
        { result: {} }, { credited_result: {} }, { section_deadline: now },
        { server_time: '2026-01-01T24:00:00Z' }, { test_deadline: 'не дата' },
        { question_deadline: now }, { state: null }, { assignment: null }
    ]) {
        replies.push({ ...series(), ...change })
        await session.command('state')
        assert.ok(session.state.problem)
        assert.equal(session.state.confirmed, before)
        assert.equal(session.state.input.text, 'черновик')
    }
    assert.ok(renders.every(s => !s.confirmed || s.confirmed === before))
    replies.push({ status: 'cancelled', revision: 3, assignment_id: id, server_time: later })
    await session.command('state')
    assert.equal(session.state.problem, null)
    assert.equal(session.state.confirmed.status, 'cancelled')
    assert.equal(session.state.input, null)
})

test('Счётчики, позиция и сроки должны соответствовать активной попытке', () => {
    const active = series()
    const valid = result => checkPlayerReceipt(result, detail(), null, read)
    valid(active)
    for (const change of [
        { attempt_number: 0 }, { attempt_limit: 1 }, { attempts_remaining: 0 },
        { is_final: true }, { can_start_next: true }, { next_attempt_at: later }
    ]) assert.throws(() => valid({ ...active, assignment: { ...active.assignment, ...change } }))
    const s = active.state
    for (const change of [
        { name: '' }, { answer: undefined }, { section_number: 0 }, { question_number: 2 },
        { answered_count: 1 }, { section_answered: [true] }, { section_expired: [true] },
        { section_expired: [] }, { position: 2 }, { time_expired: true }, { answer_locked: true },
        { attempts_used: 0 }, { question: { ...s.question, max_attempts: 3 } },
        { question: { ...s.question, item_id: 'не UUID' } }, { question: { ...s.question, type: 'unknown' } },
        { question: { ...s.question, correct_conditions: [] } }, { navigation: { ...s.navigation, mode: 'all' } },
        { display: { ...s.display, show_timer: 1 } }, { section_name: null }
    ]) assert.throws(() => valid({ ...active, state: { ...s, ...change } }))
    const waiting = series(1)
    valid(waiting)
    for (const change of [
        { attempts_remaining: 0 }, { next_attempt_at: now }, { next_attempt_at: undefined },
        { can_start_next: true }, { start_before: now }
    ]) assert.throws(() => valid({ ...waiting, assignment: { ...waiting.assignment, ...change } }))
    const done = series(5)
    valid(done)
    for (const change of [
        { score: -1 }, { max_score: undefined }, { score_percent: 101 }, { sections: [] },
        { is_passed: 0 }, { review: [] }, { grade: 4 }, { completion_message: null }
    ]) assert.throws(() => valid({ ...done, result: { ...done.result, ...change } }))
    assert.throws(() => valid({ ...done, credited_result: { ...done.credited_result, attempt_number: 3 } }))
    assert.throws(() => valid({ ...done, question_deadline: now }))
    valid({ ...done, credited_result: undefined, result: { completion_message: 'Готово' } })
})

test('Точные баллы и пороги numeric(18,4) не округляются при чтении и проверке', () => {
    const row = detail()
    Object.assign(row.instruction, { passing_mode: 'points', passing_percent: null, passing_points: 1 })
    const source = JSON.stringify(row).replace('"passing_points":1', '"passing_points":99999999999999.9999')
    const parsed = parsePlayerJSON(source)
    checkAssignmentDetail(parsed, id)
    assert.equal(JSON.stringify(parsed.instruction.passing_points), '99999999999999.9999')
    const done = series(5)
    done.result = parsePlayerJSON('{"completion_message":"","score":99999999999999.9998,"max_score":99999999999999.9999}')
    checkPlayerReceipt(done, parsed, null, read)
    assert.equal(JSON.stringify(done.result.score), '99999999999999.9998')
    done.result.max_score = parsePlayerJSON('99999999999999.9997')
    assert.throws(() => checkPlayerReceipt(done, parsed, null, read))
})

test('У всех шести форматов ответ принадлежит только текущему вопросу', () => {
    const options = [{ id, text: 'А' }, { id: other, text: 'Б' }]
    const right = [{ id: first, text: 'А' }, { id: second, text: 'А' }]
    const pairs = [{ left_id: id, right_id: first }, { left_id: other, right_id: second }]
    for (const [question, answer, bad] of [
        [{ type: 'multiple_choice', options }, { option_id: id }, { option_id: employee }],
        [{ type: 'multiple_response', options, max_choices: 1 }, { option_ids: [id] }, { option_ids: [id, other] }],
        [{ type: 'gap_fill' }, { text: '  А\n' }, { text: 3 }],
        [{ type: 'numerical_fill_in_blank' }, { value: 0 }, { value: '0' }],
        [{ type: 'order', options }, { ordered_ids: [other, id] }, { ordered_ids: [id, id] }],
        [{ type: 'match_item', left: options, right }, { pairs },
            { pairs: [pairs[0], { left_id: other, right_id: first }] }]
    ]) {
        const data = series()
        Object.assign(data.state.question, question)
        Object.assign(data.state, { answer, answered_count: 1, section_answered: [true] })
        checkPlayerReceipt(data, detail(), null, read)
        data.state.answer = bad
        assert.throws(() => checkPlayerReceipt(data, detail(), null, read), question.type)
    }
})

const options = [{ id, text: 'А' }, { id: other, text: 'Б' }, { id: employee, text: 'В' }]
const right = [{ id: first, text: 'Да' }, { id: second, text: 'Да' }]
const matchQuestion = { type: 'match_item', left: options.slice(0, 2), right }
const pairs = [{ left_id: id, right_id: second }, { left_id: other, right_id: first }]
const orderQuestion = { type: 'order', options }
const multiple = { type: 'multiple_response', options, max_choices: 2 }
const numeric = { type: 'numerical_fill_in_blank' }

test('При восстановлении legacy редакторы сопоставляют разный регистр UUID ответа и варианта', t => {
    stubDocument(t)
    const [a, b, c, d] = ['a', 'b', 'c', 'd'].map(letter => letter + id.slice(1))
    const options = [{ id: a, text: 'А' }, { id: b, text: 'Б' }]
    const right = [{ id: c, text: 'В' }, { id: d, text: 'Г' }]
    for (const [question, expected] of [
        [{ type: 'multiple_choice', options }, { option_id: b }],
        [{ type: 'multiple_response', options, max_choices: 1 }, { option_ids: [b] }],
        [{ type: 'match_item', left: options, right }, { pairs: [{ left_id: a, right_id: d }, { left_id: b, right_id: c }] }],
        [{ type: 'order', options }, { ordered_ids: [b, a] }]
    ]) {
        const data = series()
        const answer = JSON.parse(JSON.stringify(expected), (_, v) => isUUID(v) ? v.toUpperCase() : v)
        Object.assign(data.state.question, question)
        Object.assign(data.state, { answer, answered_count: 1, section_answered: [true] })
        checkPlayerReceipt(data, detail(), null, read)
        assert.deepEqual(data.state.answer, expected)
        const panel = questionEditor(data.state, () => {})
        const find = tag => nodes(panel).filter(el => el.tag === tag)
        if (question.type === 'match_item') assert.deepEqual(find('select').map(el => el.value), [d, c])
        else if (question.type === 'order') assert.deepEqual(find('li').map(el => el.querySelector('span').textContent), ['Б', 'А'])
        else assert.deepEqual(find('input').filter(el => el.checked && !el.disabled).map(el => el.value), [b])
    }
})

test('Для шести типов команда передаёт только ответ, принятый ответ восстанавливается без потерь', () => {
    for (const [question, input, expected = input] of [
        [{ type: 'multiple_choice', options }, { option_id: other }],
        [multiple, { option_ids: [other, id] }],
        [{ type: 'gap_fill' }, { text: '  СМ\n\tСм <b>см</b>\n  ' }],
        [numeric, { value: ' -000,123400 ' }, { value: -0.1234 }],
        [matchQuestion, { pairs }],
        [orderQuestion, { ordered_ids: [employee, other, id] }]
    ]) {
        const data = series()
        Object.assign(data.state.question, question)
        const draft = structuredClone(input)
        assert.equal(serializeAnswer(question, null), null)
        const answer = serializeAnswer(question, draft)
        const body = playerCommand(detail(), data, 'finish', { answer })
        const saved = JSON.parse(body).answer
        assert.deepEqual(saved, expected)
        assert.deepEqual(draft, input)
        Object.assign(data.state, { answer: saved, answered_count: 1, section_answered: [true] })
        checkPlayerReceipt(data, detail(), null, read)
        assert.deepEqual(serializeAnswer(question, data.state.answer), expected)
        assert.throws(() => serializeAnswer(question, { ...input, is_correct: true }))
    }
})

test('Числовой ответ проверяется до округления, ноль и миллионные доли поступают в JSON числами', () => {
    for (const [value, expected] of [
        ['', 'null'], ['  ', 'null'], ['0', '0'], ['-0,000000', '0'], ['000,2500', '0.25'],
        ['+,25', '0.25'], ['-.5', '-0.5'], ['0.000001', '0.000001'], ['-0,000001', '-0.000001'],
        ['999999999,999999', '999999999.999999'], ['-999999999.999999', '-999999999.999999'],
        ['999999999.000001', '999999999.000001'], [' 123456789,123456 ', '123456789.123456']
    ]) {
        const result = serializeAnswer(numeric, { value })
        assert.equal(JSON.stringify(result), expected === 'null' ? expected : '{"value":' + expected + '}')
    }
    for (const value of ['-', '.', ',', '1,', '1.2,3', '0x10', 'NaN', 'Infinity', '1 2', '1e-7',
        '0.0000001', '1.0000000', '999999999.99999901', '-999999999,9999991', '1000000000', '-1000000000']) {
        assert.throws(() => serializeAnswer(numeric, { value }), RangeError, value)
    }
    for (const value of [NaN, Infinity, false, null, 1e-7, 1e9]) {
        assert.throws(() => serializeAnswer(numeric, { value }))
    }
})

test('Пустота текста совпадает с Go, регистр, пробелы и переводы строк сохраняются', () => {
    const question = { type: 'gap_fill' }
    for (const text of ['', ' \t\n\u0085\u00a0']) {
        assert.equal(serializeAnswer(question, { text }), null)
        assert.throws(() => playerCommand(detail(), series(), 'finish', { answer: { text } }))
    }
    for (const text of ['\ufeff', '  Аа\nБб \t ', '\u0085\r\n  Строка 1\nСтрока 2\n\n']) {
        assert.deepEqual(serializeAnswer(question, { text }), { text })
    }
})

test('Выбор ограничен выданными UUID и max_choices, снятие всех флажков очищает ответ', () => {
    assert.equal(serializeAnswer(multiple, { option_ids: [] }), null)
    const all = { option_ids: [other, id, employee] }
    assert.deepEqual(serializeAnswer({ type: multiple.type, options }, all), all)
    assert.throws(() => serializeAnswer(multiple, all), /количество вариантов/)
    for (const option_ids of [[other, other], [first], Array(2), '']) {
        assert.throws(() => serializeAnswer(multiple, { option_ids }))
    }
    assert.throws(() => serializeAnswer({ type: 'multiple_choice', options }, { option_id: first }))
    assert.throws(() => serializeAnswer({ type: 'unknown' }, { text: 'а' }))
})

test('У пар независимые UUID, одинаковый текст справа допустим, пропуск и повтор UUID исключены', () => {
    const send = input => serializeAnswer(matchQuestion, input)
    const one = changePair([], id, second)
    assert.throws(() => send(one), /все пары/)
    assert.throws(() => changePair(one.pairs, other, second), /уже выбран/)
    const both = changePair(one.pairs, other, first)
    assert.deepEqual(send(both), { pairs })
    assert.deepEqual(changePair(both.pairs, other, ''), one)
    assert.deepEqual(changePair(one.pairs, id, first), { pairs: [{ left_id: id, right_id: first }] })
    assert.equal(changePair(one.pairs, id, ''), null)
    assert.equal(send({ pairs: [] }), null)
    assert.throws(() => send({ pairs: '' }))
    for (const changed of [{ left_id: id }, { right_id: second }, { left_id: first }, { right_id: other }]) {
        assert.throws(() => send({ pairs: [pairs[0], { ...pairs[1], ...changed }] }))
    }
    assert.deepEqual(both, { pairs })
})

test('Перестановки сохраняют все UUID, сам перенос не подтверждает порядок', () => {
    const ids = [id, other, employee]
    const moved = moveOrder(ids, 1, -1)
    assert.deepEqual(moved.unconfirmedOrder, [other, id, employee])
    assert.throws(() => serializeAnswer(orderQuestion, moved), /Подтвердите/)
    assert.deepEqual(moveOrder(moved.unconfirmedOrder, 0, 1).unconfirmedOrder, ids)
    assert.deepEqual(ids, [id, other, employee])
    for (const [index, step] of [[0, -1], [2, 1], [0, 0], [0, 2]]) {
        assert.throws(() => moveOrder(ids, index, step), RangeError)
    }
    for (const ordered_ids of [[id, other], [id, other, first], [id, id, employee], Array(3)]) {
        assert.throws(() => serializeAnswer(orderQuestion, { ordered_ids }))
    }
})

test('После самостоятельного назначения Portal обновляет список и открывает инструкцию без запуска', async t => {
    stubDocument(t)
    globalThis.window = new EventTarget()
    t.after(() => { delete globalThis.window })
    t.mock.timers.enable({ apis: ['setInterval'] })
    // Узлы оболочки берём из разметки Portal, карточки создаёт само приложение.
    const html = await readFile(new URL('../portal/index.html', import.meta.url), 'utf8')
    const elements = new Map()
    for (const [, tag, key] of html.matchAll(/<(\w+)\b[^>]*\sid="([^"]+)"/g)) {
        elements.set(key, document.createElement(tag))
    }
    const content = elements.get('tests-content')
    const el = key => elements.get(key) ?? nodes(content).find(node => node.id === key)
    document.getElementById = el
    document.addEventListener = t.mock.fn()
    el('login').addEventListener = t.mock.fn()
    el('login').append(document.createElement('button'))
    el('self-status').classList = { toggle: t.mock.fn() }
    const flush = () => new Promise(resolve => setImmediate(resolve))
    const { replies, calls } = mockRequests(t)
    replies.push({ id: employee, login: 'reader' }, { total: 0, items: [] })
    await import('../portal/app.js')
    await flush()
    assert.match(el('tests-status').textContent, /пока нет/)

    const option = { test_id: first, name: item().test_name, published_version: 4, published_at: now }
    const page = { total: 1, items: [item()] }
    replies.push({ total: 1, items: [option] },
        Response.json({ operation_id: other, assignment_id: id, revision: 1 }, { status: 201 }), page)
    await el('assign').onclick()
    el('self-options').children[0].onclick()
    await el('self-confirm').onclick()
    await flush()
    assert.equal(document.activeElement, el('self-open'))
    assert.ok(el('open-test-' + id))

    const row = detail()
    row.instruction.instructions = '<b>Условия</b>\nВторая строка'
    replies.push(row, page, row)
    el('self-open').onclick()
    await flush()
    assert.ok(visibleText(content).includes(row.instruction.instructions))
    assert.match(visibleText(content), /Время начнёт отсчитываться после запуска/)
    await el('tests-back').onclick()
    const open = el('open-test-' + id)
    assert.equal(document.activeElement, open)
    assert.equal(open['aria-describedby'], 'test-' + id)
    open.onclick()
    await flush()
    assert.match(visibleText(content), /Начать тест/)
    assert.deepEqual(calls.filter(c => c.options.method === 'POST').map(c => c.url),
        ['/api/portal/tests/' + first + '/self-assign'])
    assert.deepEqual(calls.slice(-3).map(c => c.url), [path + '/' + id, path + '?limit=10&offset=0', path + '/' + id])
})

test('В инструкции повтор при last и отказ от попыток требуют согласия, просмотр итогов доступен сразу', t => {
    stubDocument(t)
    let agree = false
    globalThis.window = { confirm: t.mock.fn(() => agree) }
    t.after(() => { delete globalThis.window })
    const row = betweenAttempts()
    row.instruction.attempts.result_policy = 'last'
    const actions = []
    const card = introduction(row, action => actions.push(action))
    const click = text => nodes(card).find(node => node.textContent === text).onclick()
    for (const label of ['Повторить попытку', 'Завершить назначение']) click(label)
    assert.deepEqual(actions, [])
    assert.match(window.confirm.mock.calls[0].arguments[0], /ухудшиться/)
    assert.match(window.confirm.mock.calls[1].arguments[0], /отказаться/)
    click('Открыть итоги попытки')
    assert.equal(window.confirm.mock.callCount(), 2)
    agree = true
    click('Повторить попытку')
    click('Завершить назначение')
    assert.deepEqual(actions, ['state', 'next_attempt', 'finalize'])
})

function editors(t) {
    stubDocument(t)
    return (question, answer = null, flags = {}, input = answer) => {
        const state = { question: { item_id: first, content: 'Вопрос', ...question }, answer, ...flags }
        const edits = []
        const editor = questionEditor(state, value => edits.push(value), input)
        const find = tag => nodes(editor).filter(node => node.tag === tag)
        return { find, edits, clear: () => find('button').find(n => n.textContent === 'Очистить ответ').onclick() }
    }
}

test('Радиокнопки и флажки восстанавливают ввод, лимит освобождается при снятии флажка', t => {
    const render = editors(t)
    const single = render({ type: 'multiple_choice', options }, { option_id: other })
    const radios = single.find('input')
    assert.ok(radios.every(n => n.type === 'radio' && n.name === first))
    assert.deepEqual(radios.map(n => n.checked), [false, true, false])
    radios[2].onchange()
    assert.deepEqual(single.edits, [{ option_id: employee }])
    single.clear()
    assert.equal(single.edits.at(-1), null)
    assert.ok(single.find('input').every(n => !n.checked))
    assert.equal(document.activeElement, single.find('input')[0])

    const multi = render(multiple, { option_ids: [id, other] })
    const boxes = multi.find('input')
    assert.match(multi.find('p')[0].textContent, /2/)
    assert.ok(boxes.every(n => n.type === 'checkbox'))
    assert.deepEqual(boxes.map(n => n.disabled), [false, false, true])
    function toggle(index) {
        const box = boxes[index]
        assert.equal(box.disabled, false)
        box.checked = !box.checked
        box.onchange()
    }
    toggle(0)
    toggle(2)
    assert.equal(boxes[0].disabled, true)
    toggle(1)
    toggle(2)
    assert.deepEqual(multi.edits, [{ option_ids: [other] }, { option_ids: [other, employee] },
        { option_ids: [employee] }, null])
})

test('Ввод сохраняет незавершённое число и многострочный текст, очистка не меняет принятый ответ', t => {
    const render = editors(t)
    const saved = { value: 0 }
    const number = render(numeric, saved)
    const [control] = number.find('input')
    assert.equal(control.inputMode, 'decimal')
    assert.equal(control.value, '0')
    for (const value of ['-', '-0,', '-0,0500']) {
        control.value = value
        control.oninput()
        const draft = number.edits.at(-1)
        assert.deepEqual(draft, { value })
        assert.equal(render(numeric, saved, {}, draft).find('input')[0].value, value)
    }
    number.clear()
    assert.equal(number.find('input')[0].value, '')
    assert.deepEqual(saved, { value: 0 })

    const original = { text: '  Принято\n' }
    const text = render({ type: 'gap_fill', hint: ' \u0085' }, original)
    const [area] = text.find('textarea')
    assert.equal(text.find('details').length, 0)
    assert.equal(area.value, original.text)
    area.value = '  <b>Текст</b>\nВторая\n'
    area.oninput()
    assert.deepEqual(text.edits[0], { text: area.value })
    area.value = ''
    area.oninput()
    assert.equal(text.edits[1], null)
    assert.equal(original.text, '  Принято\n')
})

test('При блокировке виден принятый ответ и доступна подсказка без интерпретации HTML', t => {
    const render = editors(t)
    const content = '<i>Вопрос</i>\nСтрока'
    const hint = '  <b>Подсказка</b>\n  '
    for (const flags of [{ answer_locked: true }, { time_expired: true }]) {
        const editor = render({ type: 'gap_fill', hint, content }, { text: 'Принято' }, flags, { text: 'Поздно' })
        assert.equal(editor.find('h3')[0].textContent, content)
        assert.equal(editor.find('fieldset')[0].disabled, true)
        assert.equal(editor.find('textarea')[0].value, 'Принято')
        assert.equal(editor.find('summary')[0].textContent, 'Подсказка')
        assert.equal(editor.find('details')[0].children[1].textContent, hint)
        assert.match(editor.find('p')[0].textContent, flags.time_expired ? /истекло/ : /изменить нельзя/)
        editor.find('textarea')[0].oninput()
        editor.clear()
        assert.equal(editor.find('textarea')[0].value, 'Принято')
        assert.deepEqual(editor.edits, [])
    }
})

test('Списки соответствий различают одинаковые подписи и освобождают выбранный UUID', t => {
    const render = editors(t)
    const editor = render(matchQuestion, { pairs: [...pairs].reverse() })
    const [a, b] = editor.find('select')
    assert.equal(a.value, second)
    assert.equal(b.value, first)
    assert.deepEqual(a.options.slice(1).map(n => n.textContent), ['1. Да', '2. Да'])
    assert.deepEqual(a.options.slice(1).map(n => n.disabled), [true, false])
    assert.equal(b.options[2].disabled, true)
    a.value = ''
    a.onchange()
    assert.equal(b.options[2].disabled, false)
    b.value = second
    b.onchange()
    assert.equal(a.options[2].disabled, true)
    a.value = first
    a.onchange()
    assert.deepEqual(editor.edits.at(-1), { pairs: [
        { left_id: other, right_id: second }, { left_id: id, right_id: first }
    ] })
    editor.clear()
    assert.ok(editor.find('select').every(n => !n.value && n.options.every(item => !item.disabled)))
})

test('У длинных соответствий разворачивается только активная строка с учётом занятых вариантов', t => {
    const render = editors(t)
    const rows = () => Array.from({ length: 40 }, (_, i) => ({ id: crypto.randomUUID(), text: String(i) }))
    const left = rows()
    const right = rows()
    const editor = render({ type: 'match_item', left, right })
    const [a, b] = editor.find('select')
    assert.equal(editor.find('option').length, left.length)
    a.onfocus()
    assert.equal(a.options.length, 41)
    a.value = right[10].id
    a.onchange()
    a.onblur()
    assert.equal(a.options.length, 2)
    assert.equal(a.value, right[10].id)
    b.onfocus()
    assert.equal(b.options[11].disabled, true)
})

test('Ранжирование требует подтверждения исходного и изменённого порядка, фокус следует за элементом', t => {
    const render = editors(t)
    const editor = render(orderQuestion)
    const [confirm] = editor.find('input')
    assert.equal(confirm.checked, false)
    assert.deepEqual(editor.edits, [])
    assert.equal(editor.find('button')[0].disabled, true)
    confirm.checked = true
    confirm.onchange()
    assert.deepEqual(editor.edits[0], { ordered_ids: [id, other, employee] })
    editor.find('button')[1].onclick()
    assert.equal(document.activeElement['aria-label'], 'Переместить вниз «А»')
    document.activeElement.onclick()
    assert.equal(document.activeElement['aria-label'], 'Переместить вверх «А»')
    assert.equal(confirm.checked, false)
    const pending = editor.edits.at(-1)
    assert.throws(() => serializeAnswer(orderQuestion, pending), /Подтвердите/)
    const restored = render(orderQuestion, null, {}, pending)
    assert.equal(restored.find('input')[0].checked, false)
    assert.deepEqual(restored.find('span').slice(0, 3).map(n => n.textContent), ['Б', 'В', 'А'])
    confirm.checked = true
    confirm.onchange()
    const accepted = serializeAnswer(orderQuestion, editor.edits.at(-1))
    assert.deepEqual(accepted, { ordered_ids: [other, employee, id] })
    const saved = render(orderQuestion, accepted)
    assert.ok(saved.find('input')[0].checked)
    saved.clear()
    assert.equal(saved.edits.at(-1), null)
    assert.equal(saved.find('input')[0].checked, false)
    assert.deepEqual(saved.find('span').slice(0, 3).map(n => n.textContent), ['А', 'Б', 'В'])
})

test('Матрица навигации учитывает соседство, запреты возврата, пропуска и видимость карты', () => {
    const confirmed = series()
    const state = confirmed.state
    Object.assign(state, {
        position: 3, section_answered: [true, true, false, false, false],
        section_expired: [false, false, false, false, false]
    })
    const positions = nav => [0, 1, 2, 3, 4, 5, 6].filter(nav.canMove)
    for (const mode of ['sequential', 'free']) {
        for (const allow_back of [false, true]) {
            for (const allow_skip of [false, true]) {
                for (const show_question_map of [undefined, false, true]) {
                    state.navigation = { mode, allow_back, allow_skip, show_question_map }
                    const free = mode === 'free'
                    const back = !allow_back ? [] : free ? [1, 2] : [2]
                    const forward = free && allow_skip ? [4, 5] : [4]
                    const nav = navigation(confirmed, { text: 'Ответ' })
                    assert.equal(nav.showMap, show_question_map ?? free)
                    assert.equal(nav.canFinish, allow_skip)
                    assert.equal(nav.canSkip, allow_skip)
                    assert.deepEqual(positions(nav), [...back, ...forward])
                    for (const empty of [null, { text: ' \t\n' }]) {
                        const blank = navigation(confirmed, empty)
                        assert.equal(blank.canAdvance, false)
                        assert.deepEqual(positions(blank), allow_skip ? [...back, ...forward] : [])
                    }
                }
            }
        }
    }
    state.navigation = { mode: 'free', allow_back: true, allow_skip: false }
    state.section_expired[3] = true
    const input = { text: 'А' }
    assert.deepEqual(positions(navigation(confirmed, input)), [1, 2, 4, 5])
    state.section_answered[0] = false
    assert.deepEqual(positions(navigation(confirmed, input)), [1])
    const model = { confirmed, input }
    for (const target of [0, 2, 3, 4, 1.5, '1', null]) assert.throws(() => transition(model, target))
    assert.throws(() => transition(model, 1, true))
})

test('Статусы позиций и число пропусков учитывают отдельно ответы, истечение и текущий ввод', () => {
    const confirmed = series()
    const state = confirmed.state
    Object.assign(state, {
        position: 4, section_number: 2, sections_count: 3,
        section_answered: [true, false, false, true], section_expired: [true, true, false, false],
        questions_count: 8, answered_count: 3, answer: { text: 'м' }
    })
    state.navigation.allow_skip = true
    const model = { confirmed, input: null, dirty: true }
    assert.match(positionLabel(state, 0), /есть ответ, время истекло/)
    assert.match(positionLabel(state, 1), /без ответа, время истекло/)
    assert.match(positionLabel(state, 2), /пропущен/)
    assert.match(positionLabel(state, 3), /текущая, есть ответ/)
    const clear = transition(model)
    assert.equal(clear.action, 'move')
    assert.deepEqual(clear.params, { next_section: true, answer: null })
    assert.equal(clear.prompt.label, 'Завершить раздел')
    assert.match(clear.prompt.message, /удалён.*без ответа — 3.*к этому разделу будет нельзя/)
    model.input = { text: ' см ' }
    assert.match(transition(model).prompt.message, /без ответа — 2/)
    assert.deepEqual(transition(model, 1), {
        action: 'move', params: { position: 1, answer: model.input }, prompt: null
    })
    state.sections_count = 2
    assert.equal(transition(model).action, 'finish')
    assert.equal(transition(model).prompt.label, 'Завершить попытку')
    assert.match(transition(model).prompt.message, /без ответа — 5/)
    confirmed.assignment.attempt_limit = 1
    state.answer = null
    state.section_answered[3] = false
    const finish = transition(model)
    assert.equal(finish.prompt.label, 'Завершить тест')
    assert.match(finish.prompt.message, /без ответа — 4/)
    assert.deepEqual(finish.params, { answer: model.input })
})

test('Пропуск, переход без возврата и выход предупреждают о потере ввода и недоступных вопросах', () => {
    const confirmed = series()
    const state = confirmed.state
    state.navigation = { mode: 'free', allow_skip: true, allow_back: false }
    state.section_answered = [false, false, true, false]
    const model = { confirmed, input: { text: 'Один' }, dirty: true }
    assert.match(transition(model, 4).prompt.message, /без ответа — 1/)
    const skip = transition(model, 4, true)
    assert.deepEqual(skip.params, { position: 4, answer: null })
    assert.match(skip.prompt.message, /потеряны.*без ответа — 2/)
    assert.equal(transition(model, 2).prompt, null)
    assert.match(exitPrompt(model).message, /Таймеры.*потеряны/)
    assert.match(exitPrompt({ pending: {} }).message, /Подтверждение не получено/)
    assert.doesNotMatch(exitPrompt({ dirty: false }).message, /потеряны/)
})

test('Отдельная отправка и истечение разрешают переход только с серверным результатом', () => {
    const confirmed = series()
    const state = confirmed.state
    Object.assign(state, { attempts_used: 0, attempts_remaining: 3 })
    state.question.max_attempts = 3
    const model = { confirmed, input: { text: 'м' }, dirty: true }
    const nav = () => navigation(confirmed, model.input)
    assert.ok(nav().canSubmit && !nav().canFinish)
    assert.throws(() => transition(model))
    Object.assign(state, {
        attempts_used: 1, attempts_remaining: 2, answer: { text: 'см' }, answered_count: 1, section_answered: [true]
    })
    assert.ok(nav().canSubmit && nav().canFinish)
    assert.equal(navigation(confirmed, { text: 'см' }).canSubmit, false)
    assert.deepEqual(transition(model).params, { answer: null })
    assert.match(transition(model).prompt.message, /потеряны/)
    assert.doesNotMatch(transition(model).prompt.message, /без ответа/)
    model.dirty = false
    for (const answer_locked of [false, true]) {
        state.answer_locked = answer_locked
        assert.equal(nav().canSubmit, !answer_locked)
        assert.ok(nav().canFinish)
        assert.doesNotMatch(transition(model).prompt.message, /потеряны/)
    }
    Object.assign(state, {
        time_expired: true, section_expired: [true], answer: null, answered_count: 0, section_answered: [false]
    })
    for (const max_attempts of [3, 1, undefined]) {
        state.question.max_attempts = max_attempts
        assert.ok(nav().canFinish && !nav().canSubmit && !nav().save)
        assert.match(transition(model).prompt.message, /без ответа — 1/)
        assert.equal(transition(model).params.answer, null)
    }
})

// Кнопки запускают настоящий обработчик сессии и запросы через API Portal.
// Заглушка DOM позволяет проверить фокус и блокировку в процессе отправки.
async function openPlayer(t, initial = series(), row = detail()) {
    stubDocument(t)
    const dialog = document.createElement('dialog')
    const prompt = document.createElement('dialog')
    let render
    const fixture = setup(t, model => render?.(model))
    const { session, replies } = fixture
    render = createPlayer(dialog, prompt, session, session.close)
    if (initial.state) {
        row.test_name = initial.state.name
        row.instruction.questions_count = initial.state.questions_count
        row.instruction.sections_count = initial.state.sections_count
    }
    replies.push(row, command => command.action === 'state' ? initial : accepted(command, initial))
    await session.open(id)
    await session.command(row.can_start ? 'start' : 'state')
    assert.equal(session.state.problem, null)
    assert.ok(dialog.open)
    const find = tag => nodes(dialog).filter(node => node.tag === tag)
    const button = (label, root = dialog) => nodes(root).find(n => n.tag === 'button' && n.textContent === label)
    function click(label, root = dialog, detail = 1) {
        const node = button(label, root)
        assert.ok(node && !node.disabled && !node.hidden, label)
        node.focus()
        return node.onclick({ detail })
    }
    function enter(value) {
        const node = find('textarea')[0] ?? find('input')[0]
        node.value = value
        node.oninput()
    }
    return { ...fixture, dialog, prompt, find, button, click, enter, render }
}

test('Проверка сессии скрывает диалоги и сохраняет фокус и ввод до подтверждения владельца', async t => {
    const { session, dialog, prompt, enter, find, render } = await openPlayer(t)
    enter('локальный ввод')
    const field = find('textarea')[0]
    field.focus()
    render(session.state, false)
    assert.ok(!dialog.open && !dialog.children.length)
    render(session.state, true)
    assert.ok(dialog.open)
    assert.equal(document.activeElement, field)
    assert.equal(find('textarea')[0].value, 'локальный ввод')
    dialog.oncancel({ preventDefault() {} })
    assert.ok(prompt.open)
    render(session.state, false)
    assert.ok(!prompt.open && !prompt.children.length)
    session.setEmployee(other)
    render(session.state, true)
    assert.ok(!dialog.open && !dialog.children.length)
    assert.equal(session.state.input, null)
})

test('Изменение ответа в другой вкладке требует выбора даже после повторной сверки', async t => {
    const { session, calls, replies, enter, find, button, click, prompt } = await openPlayer(t)
    const saved = series()
    saved.revision += 2
    Object.assign(saved.state, { answer: { text: 'из другой вкладки' }, answered_count: 1, section_answered: [true] })
    enter('черновик')
    replies.push(saved, saved)
    await session.synchronize()
    assert.ok(session.state.answerConflict && find('fieldset')[0].disabled)
    assert.equal(find('textarea')[0].value, 'черновик')
    assert.equal(document.activeElement, button('Оставить черновик'))
    await session.synchronize()
    await session.command('finish')
    click('Завершить попытку')
    assert.ok(!prompt.open && find('nav')[0].inert)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read, read])
    click('Загрузить сохранённый ответ')
    assert.equal(find('textarea')[0].value, saved.state.answer.text)
    assert.ok(!session.state.dirty && !find('fieldset')[0].disabled)

    enter('ещё один черновик')
    const cleared = { ...series(), revision: saved.revision + 2 }
    replies.push(new Response('', { status: 409 }), cleared)
    await session.command('finish')
    assert.ok(session.state.answerConflict)
    click('Оставить черновик')
    assert.ok(session.state.dirty && !find('nav')[0].inert)
    assert.equal(find('textarea')[0].value, 'ещё один черновик')
    const done = { ...series(1), revision: cleared.revision + 1 }
    replies.push(command => accepted(command, done))
    click('Завершить попытку')
    await click('Завершить попытку', prompt)
    assert.equal(calls.at(-1).command.expected_revision, cleared.revision)
    assert.equal(calls.at(-1).command.answer.text, 'ещё один черновик')
    assert.equal(session.state.problem, null)
})

test('Проигрыватель оставляет поле и подсказку на месте, отменяет выход по Esc и очищает страницу', async t => {
    const { dialog, prompt, find, button, click, enter, calls, session } = await openPlayer(t)
    assert.equal(find('h1')[0].textContent, series().state.name)
    assert.equal(find('h2')[0].textContent, 'Основной')
    assert.equal(find('strong')[0].textContent, 'Попытка 1 из 3')
    assert.equal(find('progress')[0].value, 0)
    assert.equal(find('progress')[0].max, 1)
    assert.ok(find('p').some(n => n.textContent === 'Вопрос 1'))
    assert.equal(document.activeElement, find('h3')[0])
    assert.ok(button('Завершить попытку').disabled)
    const field = find('textarea')[0]
    find('details')[0].open = true
    enter('  текст\n')
    assert.ok(!button('Завершить попытку').disabled)
    assert.equal(field, find('textarea')[0])
    assert.ok(find('details')[0].open)
    field.focus()
    const esc = { preventDefault: t.mock.fn() }
    dialog.oncancel(esc)
    assert.ok(prompt.open)
    assert.match(prompt.querySelector('p').textContent, /Таймеры.*потеряны/)
    assert.equal(document.activeElement, button('Отмена', prompt))
    prompt.oncancel(esc)
    assert.equal(esc.preventDefault.mock.callCount(), 2)
    assert.equal(document.activeElement, field)
    assert.equal(field.value, '  текст\n')
    enter('')
    assert.equal(session.state.dirty, false)
    click('Выйти из теста')
    assert.doesNotMatch(prompt.querySelector('p').textContent, /потеряны/)
    click('Выйти из теста', prompt)
    assert.ok(!dialog.open && !prompt.open)
    assert.equal(session.state.confirmed, null)
    assert.equal(calls.length, 2)
})

test('Скрытая карта даёт доступные позиции, повтор move сохраняет число и восстанавливает ответ', async t => {
    const initial = series()
    const state = initial.state
    Object.assign(state, {
        questions_count: 3, section_answered: [false, false, false], section_expired: [false, false, false],
        section_instructions: '<b>Инструкция</b>\nСтрока'
    })
    state.navigation.show_question_map = false
    Object.assign(state.question, numeric)
    Object.assign(state.display, { show_progress: false, show_section_name: false, show_question_number: false })
    delete state.section_name
    const { find, click, enter, replies, calls, session } = await openPlayer(t, initial)
    assert.deepEqual(find('h2'), [])
    assert.deepEqual(find('progress'), [])
    assert.ok(!find('p').some(n => n.textContent === 'Вопрос 1'))
    assert.ok(find('p').some(n => n.textContent === state.section_instructions))
    assert.ok(find('select')[0].disabled)
    enter('1,')
    await click('Далее')
    const problem = find('p').find(n => n.role === 'alert')
    assert.match(problem.textContent, /Введите число/)
    assert.equal(document.activeElement, problem)
    assert.equal(calls.length, 2)
    enter('-0,025')
    assert.equal(problem.textContent, '')
    const picker = find('select')[0]
    assert.equal(picker['aria-label'], 'Перейти к вопросу')
    assert.deepEqual(picker.options.map(n => n.value), ['', '2'])
    const moved = structuredClone(initial)
    moved.revision = 3
    Object.assign(moved.state, {
        question: { ...state.question, item_id: other }, question_number: 2, position: 2,
        section_answered: [true, false, false], answered_count: 1
    })
    replies.push(new Error('обрыв'), command => accepted(command, moved, { replayed: true }))
    picker.value = '2'
    picker.onchange()
    assert.ok(find('fieldset')[0].disabled && find('nav')[0].inert)
    await new Promise(resolve => setImmediate(resolve))
    assert.equal(find('input')[0].value, '-0,025')
    assert.equal(calls[2].command.answer.value, -0.025)
    assert.equal(calls[2].command.position, 2)
    await click('Повторить запрос')
    assert.equal(calls[2].options.body, calls[3].options.body)
    assert.equal(session.state.confirmed.state.position, 2)
    assert.equal(find('input')[0].value, '')
    assert.ok(find('p').some(n => n.textContent === 'Ответ сохранён.'))
    const returned = structuredClone(initial)
    returned.revision = 4
    Object.assign(returned.state, {
        answer: { value: -0.025 }, answered_count: 2, section_answered: [true, true, false]
    })
    replies.push(command => accepted(command, returned))
    enter('0')
    await click('Назад')
    assert.equal(calls.at(-1).command.position, 1)
    assert.equal(calls.at(-1).command.answer.value, 0)
    assert.equal(find('input')[0].value, '-0.025')
    assert.equal(session.state.dirty, false)
    enter('-0.025')
    assert.equal(session.state.dirty, false)
})

test('Карта и счётчик меняются после attempt, повтора и подтверждения перехода с черновиком', async t => {
    const initial = series()
    Object.assign(initial.state, {
        questions_count: 2, section_answered: [false, false], section_expired: [false, false],
        attempts_used: 0, attempts_remaining: 3
    })
    Object.assign(initial.state.question, numeric, { max_attempts: 3 })
    const { dialog, prompt, enter, click, find, button, calls, replies, session } = await openPlayer(t, initial)
    const map = () => find('button').filter(n => n['aria-label']?.startsWith('Позиция'))
    assert.equal(map()[0]['aria-current'], 'step')
    assert.ok(map().every(n => n.disabled))
    assert.ok(button('Ответить').disabled)
    assert.ok(button('Далее').disabled)
    assert.equal(button('Пропустить'), undefined)
    enter('1,')
    await click('Ответить')
    assert.match(session.state.problem.message, /Введите число/)
    assert.equal(calls.length, 2)
    enter('1,5')
    assert.ok(!button('Ответить').disabled && button('Далее').disabled)
    const saved = structuredClone(initial)
    saved.revision++
    Object.assign(saved.state, {
        attempts_used: 1, attempts_remaining: 2, answer: { value: 1.5 },
        section_answered: [true, false], answered_count: 1
    })
    replies.push(new Error('обрыв'), command => accepted(command, saved, { replayed: true }))
    find('details')[0].open = true
    // После исправления числа Chrome может продолжить серию кликов.
    await click('Ответить', dialog, 2)
    assert.equal(calls[2].command.action, 'attempt')
    assert.deepEqual(calls[2].command.answer, { value: 1.5 })
    assert.match(find('nav')[0].querySelector('span').textContent, /0 из 3.*Осталось — 3/)
    assert.equal(button('Повторить запрос'), document.activeElement)
    await click('Повторить запрос')
    assert.equal(calls[3].options.body, calls[2].options.body)
    assert.match(find('nav')[0].querySelector('span').textContent, /1 из 3.*Осталось — 2/)
    assert.ok(button('Ответить').disabled)
    enter('1,500')
    assert.ok(button('Ответить').disabled)
    enter('1,51')
    assert.ok(!button('Ответить').disabled)
    enter('1.5')
    assert.ok(button('Ответить').disabled)
    assert.ok(find('details')[0].open)
    assert.equal(find('progress')[0].value, 1)
    assert.equal(map()[0]['data-answered'], 'true')
    assert.equal(map()[1].disabled, false)
    enter('-')
    const target = map()[1]
    click(target.textContent)
    assert.match(prompt.querySelector('p').textContent, /потеряны/)
    click('Отмена', prompt)
    assert.equal(document.activeElement, target)
    assert.equal(find('input')[0].value, '-')
    assert.equal(calls.length, 4)
    const moved = structuredClone(initial)
    moved.revision = 4
    moved.state.question.item_id = other
    Object.assign(moved.state, { question_number: 2, position: 2, answered_count: 1, section_answered: [true, false] })
    replies.push(command => accepted(command, moved))
    click('Далее')
    await click('Перейти', prompt)
    assert.equal(calls[4].command.answer, null)
    assert.equal(calls[4].command.position, 2)
    assert.equal(find('input')[0].value, '')
    assert.ok(!find('details')[0].open)
    assert.equal(map()[1]['aria-current'], 'step')
    assert.equal(session.state.dirty, false)
})

test('Последовательная карта служит указателем, завершение раздела и попытки сохраняет только разрешённый ответ', async t => {
    const initial = series()
    const state = initial.state
    Object.assign(state, {
        questions_count: 3, sections_count: 2,
        section_answered: [false, false], section_expired: [false, false]
    })
    Object.assign(state.navigation, { mode: 'sequential', allow_skip: true })
    const { dialog, prompt, enter, click, find, button, replies, calls, session } = await openPlayer(t, initial)
    assert.deepEqual(find('select'), [])
    assert.ok(find('button').filter(n => n.title).every(n => n.disabled))
    enter('Ввод')
    click('Пропустить')
    assert.match(prompt.querySelector('p').textContent, /потеряны/)
    click('Отмена', prompt)
    click('Завершить раздел')
    assert.match(prompt.querySelector('p').textContent, /без ответа — 1.*к этому разделу/)
    const next = series()
    next.revision++
    Object.assign(next.state, {
        questions_count: 3, question_number: 3, sections_count: 2, section_number: 2, answered_count: 1,
        attempts_used: 0, attempts_remaining: 3
    })
    Object.assign(next.state.question, { item_id: other, max_attempts: 3 })
    const locked = structuredClone(next)
    locked.revision++
    Object.assign(locked.state, {
        answer: { text: 'Второй' }, answer_locked: true, attempts_used: 1,
        attempts_remaining: 2, answered_count: 2, section_answered: [true]
    })
    replies.push(...[next, locked, { ...series(1), revision: 5 }].map(data => command => accepted(command, data)))
    await click('Завершить раздел', prompt)
    assert.equal(calls[2].command.action, 'move')
    assert.equal(calls[2].command.next_section, true)
    assert.deepEqual(calls[2].command.answer, { text: 'Ввод' })
    assert.equal(button('Назад'), undefined)
    enter('Второй')
    await click('Ответить')
    assert.ok(find('fieldset')[0].disabled && button('Ответить').disabled)
    assert.doesNotMatch(find('span')[0].textContent, /правиль|верно/i)
    click('Завершить попытку')
    assert.match(prompt.querySelector('p').textContent, /без ответа — 1/)
    await click('Завершить попытку', prompt)
    assert.equal(calls[4].command.action, 'finish')
    assert.equal(calls[4].command.answer, null)
    assert.equal(session.state.problem, null)
    assert.ok(session.state.confirmed.result)
    assert.ok(dialog.open && !prompt.open)
    assert.equal(find('fieldset').length, 0)
    assert.equal(find('h2')[0].textContent, 'Попытка завершена')
    assert.equal(document.activeElement, find('h2')[0])
})

test('При конфликте восстанавливается серверная позиция с истёкшим сроком, смена сотрудника снимает подтверждение', async t => {
    const initial = series()
    Object.assign(initial.state, { questions_count: 2, section_answered: [false, false], section_expired: [false, false] })
    const { click, enter, replies, calls, dialog, prompt, session, find } = await openPlayer(t, initial)
    const resumed = structuredClone(initial)
    resumed.revision = 4
    resumed.server_time = resumed.question_deadline
    resumed.state.question.item_id = other
    Object.assign(resumed.state, {
        position: 2, question_number: 2, answer_locked: true, time_expired: true, section_expired: [false, true],
        answer: { text: 'Принято' }, section_answered: [true, true], answered_count: 2
    })
    replies.push(new Response('', { status: 409 }), resumed)
    enter('черновик')
    await click('Далее')
    assert.deepEqual(calls.slice(2).map(c => c.command.action), ['move', 'state'])
    assert.equal(find('textarea')[0].value, 'Принято')
    assert.ok(find('fieldset')[0].disabled)
    assert.ok(find('button').some(n => n['data-expired'] && n['data-answered'] && n['aria-current']))
    click('Завершить попытку')
    assert.ok(prompt.open)
    session.setEmployee(other)
    assert.ok(!dialog.open && !prompt.open)
    assert.equal(dialog.children.length + prompt.children.length, 0)
    assert.equal(prompt.oncancel, null)
})

test('Возврат к принятому набору флажков, парам и порядку снимает предупреждение о черновике', async t => {
    const { session, replies } = setup(t)
    const row = detail({
        revision: 2, attempts_started: 1, attempts_remaining: 2,
        status: 'in_progress', availability: 'in_progress', can_start: false, can_continue: true
    })
    const ordered_ids = options.map(option => option.id)
    for (const [question, answer, edit, restored] of [
        [multiple, { option_ids: [id, other] }, { option_ids: [employee, id] }, { option_ids: [other, id] }],
        [matchQuestion, { pairs }, { pairs: pairs.slice(1) }, { pairs: pairs.toReversed() }],
        [orderQuestion, { ordered_ids }, { unconfirmedOrder: ordered_ids }, { ordered_ids }],
        [orderQuestion, { ordered_ids }, { ordered_ids: ordered_ids.toReversed() }, { ordered_ids }]
    ]) {
        const data = series()
        Object.assign(data.state.question, question)
        Object.assign(data.state, { answer, answered_count: 1, section_answered: [true] })
        replies.push(row, data)
        await session.open(id)
        await session.command('state')
        assert.equal(session.state.problem, null)
        session.edit(edit)
        assert.equal(session.state.dirty, true)
        session.edit(restored)
        assert.equal(session.state.dirty, false)
    }
})

const at = ms => new Date(Date.parse('2026-12-30T10:00:00Z') + ms).toISOString()

// Двигаем монотонные часы и очередь браузера независимо. Так можно
// задержать обработчик или вернуть вкладку после сна с остановкой часов.
function playerClock(t) {
    let time = 0
    t.mock.method(performance, 'now', () => time)
    t.mock.timers.enable({ apis: ['setTimeout'] })
    return {
        advance(ms) { time += ms },
        async tick(ms = 0) {
            time += ms
            t.mock.timers.tick(ms)
            await new Promise(resolve => setImmediate(resolve))
        }
    }
}

function expiredQuestion(data) {
    const expired = structuredClone(data)
    expired.revision++
    expired.server_time = expired.question_deadline
    expired.state.answer_locked = expired.state.time_expired = true
    expired.state.section_expired[expired.state.position - 1] = true
    return expired
}

test('Таймеры учитывают доставку, подготовку попытки и доли миллисекунды на границах Go', () => {
    const start = series()
    start.server_time = '2026-12-30T13:00:00.999999+03:00'
    start.question_deadline = '2026-12-30T10:00:01.000001Z'
    const first = playerTiming(null, start, 0, 100)
    assert.equal(first.next, 0.002)
    assert.equal(first.test, 119000.001)
    const active = series()
    const delayed = playerTiming(null, active, 1000, 32000)
    assert.equal(delayed.next, 31000)
    const early = playerTiming(delayed, { ...active, server_time: at(500) }, 32000, 32100)
    assert.equal(early.question, 61500)
    const late = playerTiming(early, { ...active, server_time: at(3000) }, 34000, 63000)
    assert.equal(late.question, 61500)
    const resumed = playerTiming(early, { ...active, server_time: at(20000) }, 34000, 34100)
    assert.equal(resumed.question, 44100)
    assert.equal(formatTime(0), '00:00')
    assert.equal(formatTime(81), '01:21')
    assert.equal(formatTime(3661), '1:01:01')
})

test('Три таймера обновляются независимо от редактора, подсказки и подтверждения', async t => {
    const clock = playerClock(t)
    const start = series()
    start.section_deadline = at(15500)
    start.question_deadline = at(3250)
    const { session, calls, replies, find, enter, click, prompt } = await openPlayer(t, start)
    const group = () => find('div').find(n => n.role === 'timer')
    const labels = () => group().children.map(n => n.textContent)
    assert.equal(group()['aria-label'], 'Осталось времени')
    assert.equal(group()['aria-live'], undefined)
    assert.deepEqual(labels(), ['Тест 02:00', 'Раздел 00:16', 'Вопрос 00:04'])
    const field = find('textarea')[0]
    field.focus()
    enter(' локальный\nввод')
    find('details')[0].open = true
    await clock.tick(250)
    assert.deepEqual(labels(), ['Тест 02:00', 'Раздел 00:16', 'Вопрос 00:03'])
    replies.push({ ...start, server_time: at(250) })
    await session.synchronize()
    assert.equal(find('textarea')[0], field)
    assert.equal(document.activeElement, field)
    assert.equal(field.value, ' локальный\nввод')
    assert.ok(find('details')[0].open)
    click('Завершить попытку')
    await clock.tick(2750)
    assert.ok(prompt.open)
    assert.deepEqual(labels(), ['Тест 01:57', 'Раздел 00:13', 'Вопрос 00:01'])
    const response = Promise.withResolvers()
    replies.push(response.promise)
    await clock.tick(250)
    assert.ok(!prompt.open && find('fieldset')[0].disabled)
    assert.equal(session.state.busy, 'state')
    assert.deepEqual(labels(), ['Тест 01:57', 'Раздел 00:13', 'Вопрос 00:00'])
    await session.synchronize()
    await session.command('finish')
    await clock.tick(1000)
    assert.deepEqual(labels(), ['Тест 01:56', 'Раздел 00:12', 'Вопрос 00:00'])
    const expired = expiredQuestion(start)
    Object.assign(expired.state, { answer: { text: 'принято' }, answered_count: 1, section_answered: [true] })
    replies.push({ ...expired, server_time: at(4250) })
    response.resolve(Response.json(expired))
    await clock.tick()
    assert.equal(session.state.problem, null)
    assert.ok(find('fieldset')[0].disabled)
    assert.equal(find('textarea')[0].value, 'принято')
    assert.equal(session.state.dirty, false)
    assert.equal(session.state.timing.next, 15500)
    await clock.tick(500)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read, read, read])
})

test('Скрытые таймеры с общей границей запрашивают один state без отправки черновика', async t => {
    const clock = playerClock(t)
    const start = series()
    start.state.display.show_timer = false
    start.test_deadline = start.section_deadline = start.question_deadline = at(1500)
    const { calls, replies, find, enter, dialog, session } = await openPlayer(t, start)
    assert.ok(!find('div').some(node => node.role === 'timer'))
    enter('не отправлять')
    const done = series(1)
    done.status = 'completed'
    done.server_time = at(1500)
    done.assignment = { ...series(5).assignment, attempt_number: 1 }
    replies.push(done)
    await clock.tick(1499)
    assert.equal(calls.length, 2)
    await clock.tick(1)
    assert.ok(dialog.open)
    assert.equal(find('h2')[0].textContent, 'Назначение завершено')
    assert.equal(find('textarea').length, 0)
    assert.equal(find('button').filter(node => !node.hidden).length, 1)
    assert.equal(session.state.timing, null)
    assert.equal(session.state.input, null)
    assert.deepEqual(session.state.confirmed, done)
    await clock.tick(60000)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read])
})

test('Повторная сверка скрывает итог до ответа и при ошибке, затем учитывает аннулирование', async t => {
    const done = series(5)
    const { calls, replies, dialog, session, click } = await openPlayer(t, done, betweenAttempts())
    const pending = Promise.withResolvers()
    const invalidated = {
        ...done, revision: done.revision + 1, credited_result: undefined,
        result: { completion_message: 'Результат аннулирован' }
    }
    assert.match(visibleText(dialog), /Баллы/)
    replies.push(done, pending.promise, invalidated)
    await session.synchronize()
    assert.match(visibleText(dialog), /Баллы/)
    const checking = session.synchronize()
    assert.doesNotMatch(visibleText(dialog), /Баллы|Спасибо|Засчитана/)
    pending.reject(new Error('нет сети'))
    await checking
    assert.doesNotMatch(visibleText(dialog), /Баллы|Спасибо|Засчитана/)
    await click('Повторить запрос')
    assert.match(visibleText(dialog), /Результат аннулирован/)
    assert.doesNotMatch(visibleText(dialog), /Баллы|Спасибо|Засчитана/)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read, read, read])
})

test('Возврат до подтверждения завершения не раскрывает устаревшую сводку', async t => {
    const { session, calls, replies, renders, dialog } = await openPlayer(t, series(4), betweenAttempts())
    const delayed = Promise.withResolvers()
    const done = series(5)
    replies.push(delayed.promise, {
        ...done, revision: done.revision + 1, credited_result: undefined,
        result: { completion_message: 'Результат аннулирован' }
    })
    const sent = session.command('finalize')
    await session.synchronize()
    assert.doesNotMatch(visibleText(dialog), /Баллы|Спасибо|Засчитывается/)
    delayed.resolve(Response.json(accepted(calls[2].command, done)))
    await sent
    assert.deepEqual(calls.slice(2).map(c => c.command.action), ['finalize', 'state'])
    const final = renders.filter(m => m.confirmed?.assignment?.is_final && !m.needsState)
    assert.deepEqual(final.map(m => m.confirmed.result), [{ completion_message: 'Результат аннулирован' }])
})

test('Задержанный move не продлевает срок предыдущего вопроса и не запускает параллельный state', async t => {
    const clock = playerClock(t)
    const start = series()
    start.question_deadline = at(2000)
    Object.assign(start.state, { questions_count: 2, section_answered: [false, false], section_expired: [false, false] })
    const { calls, replies, session, enter, click, find } = await openPlayer(t, start)
    const move = Promise.withResolvers()
    replies.push(move.promise)
    enter('текст')
    await clock.tick(500)
    const sent = click('Далее')
    await clock.tick(2000)
    assert.equal(calls.length, 3)
    const next = structuredClone(start)
    next.revision++
    next.server_time = at(600)
    next.question_deadline = at(10600)
    Object.assign(next.state, { position: 2, question_number: 2, section_answered: [true, false], answered_count: 1 })
    next.state.question.item_id = other
    move.resolve(Response.json(accepted(calls[2].command, next)))
    await sent
    assert.equal(session.state.problem, null)
    assert.equal(session.state.timing.next, 2000)
    const updated = structuredClone(next)
    updated.revision++
    updated.server_time = at(2500)
    updated.state.section_expired[0] = true
    replies.push(updated)
    await clock.tick()
    assert.equal(session.state.timing.next, 10600)
    assert.ok(find('button').some(node => node['data-expired'] && node['data-answered']))
    assert.ok(!find('fieldset')[0].disabled)
    assert.deepEqual(calls.slice(2).map(c => c.command.action), ['move', 'state'])
})

test('Сроки нескольких позиций переживают возврат только внутри своего раздела и попытки', () => {
    const start = series()
    const timing = playerTiming(null, start, 0, 50)
    const moved = series()
    moved.question_deadline = at(5000)
    moved.state.position = 2
    const second = playerTiming(timing, moved, 0, 100)
    const third = series()
    third.state.position = 3
    delete third.question_deadline
    const unlimited = playerTiming(second, third, 0, 150)
    assert.equal(unlimited.question, Infinity)
    assert.equal(unlimited.next, 5000)
    const back = playerTiming(unlimited, start, 0, 200)
    assert.equal(back.questions.size, 2)
    assert.equal(back.next, 5000)
    const expired = playerTiming(back, expiredQuestion(moved), 5000, 5100)
    assert.equal(expired.next, 30000)
    third.state.section_number++
    assert.equal(playerTiming(back, third, 0, 200).next, 120000)
    const restarted = playerTiming(back, series(3), 250, 350)
    assert.equal(restarted.next, 30250)
    assert.equal(restarted.questions.size, 1)
})

test('Ранняя сверка и продление сохраняют незаконченный ввод до отмены назначения', async t => {
    const clock = playerClock(t)
    const start = series()
    start.test_deadline = at(3000)
    Object.assign(start.state.question, numeric)
    const { session, calls, replies, enter, find, dialog } = await openPlayer(t, start)
    enter('-0,')
    replies.push({ ...start, server_time: at(2800) },
        { ...start, revision: 3, server_time: at(3000), test_deadline: at(6000) },
        { assignment_id: id, revision: 4, server_time: at(6000), status: 'cancelled' })
    await clock.tick(3000)
    assert.equal(session.state.timing.next, 3200)
    assert.equal(find('input')[0].value, '-0,')
    await clock.tick(200)
    assert.equal(session.state.timing.next, 6200)
    assert.equal(find('input')[0].value, '-0,')
    assert.ok(session.state.dirty && !find('fieldset')[0].disabled)
    await clock.tick(3000)
    assert.equal(session.state.confirmed.status, 'cancelled')
    assert.equal(session.state.input, null)
    assert.ok(!dialog.open)
    await clock.tick(30000)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read, read, read])
})

test('После долгого отсутствия один state открывает выданный сервером раздел и забывает прежние сроки', async t => {
    const clock = playerClock(t)
    const start = series()
    start.section_deadline = at(5000)
    Object.assign(start.state, { sections_count: 3, questions_count: 3 })
    const { session, calls, replies, enter, find } = await openPlayer(t, start)
    enter('первый раздел')
    const last = structuredClone(start)
    Object.assign(last, { server_time: at(80000), revision: 6, section_deadline: at(100000), question_deadline: at(90000) })
    Object.assign(last.state, { section_number: 3, question_number: 3, section_name: 'Последний раздел' })
    last.state.question.item_id = other
    replies.push(last)
    // Часы устройства стояли. События focus и visibilitychange пришли вместе.
    await Promise.all([session.synchronize(), session.synchronize()])
    assert.equal(find('h2')[0].textContent, 'Последний раздел')
    assert.equal(session.state.input, null)
    assert.equal(session.state.timing.next, 10000)
    await clock.tick(9999)
    assert.equal(calls.length, 3)
    replies.push(expiredQuestion(last))
    await clock.tick(1)
    assert.equal(session.state.timing.next, 20000)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read, read])
    session.setEmployee(other)
    await clock.tick(30000)
    assert.equal(calls.length, 4)
})

test('Возврат во время продолжения сверяет отмену после задержанного state ровно один раз', async t => {
    const { session, calls, replies } = setup(t)
    const delayed = Promise.withResolvers()
    replies.push(detail({ status: 'in_progress', availability: 'in_progress', attempts_started: 1,
        attempts_remaining: 2, can_start: false, can_continue: true, revision: 2 }),
        delayed.promise, { assignment_id: id, revision: 3, server_time: at(5000), status: 'cancelled' })
    await session.open(id)
    const sent = session.command('state')
    await Promise.all([session.synchronize(), session.synchronize()])
    assert.equal(calls.length, 2)
    delayed.resolve(Response.json(series()))
    await sent
    assert.equal(session.state.problem, null)
    assert.equal(session.state.confirmed.status, 'cancelled')
    assert.equal(session.state.timing, null)
    assert.deepEqual(calls.slice(1).map(c => c.command), [read, read])
})

test('Возврат во время запуска откладывает одну сверку до получения подтверждения', async t => {
    const clock = playerClock(t)
    const { session, calls, replies } = setup(t)
    const delayed = Promise.withResolvers()
    const start = series()
    replies.push(detail(), delayed.promise, expiredQuestion(start))
    await session.open(id)
    const sent = session.command('start')
    await session.synchronize()
    await session.synchronize()
    assert.equal(calls.length, 2)
    delayed.resolve(Response.json(accepted(calls[1].command, start)))
    await sent
    assert.equal(session.state.problem, null)
    assert.ok(session.state.confirmed.state.time_expired)
    assert.equal(session.state.timing.next, 90000)
    await clock.tick(30000)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read])
})

test('Восстановление связи повторяет state после обрыва, но не отправляет неподтверждённую запись', async t => {
    const clock = playerClock(t)
    const { session, calls, replies, enter, find, button } = await openPlayer(t)
    const field = find('textarea')[0]
    field.focus()
    enter('черновик')
    const delayed = Promise.withResolvers()
    replies.push(new Error('нет сети'), series(), delayed.promise)
    await clock.tick(30000)
    assert.ok(session.state.needsState && find('fieldset')[0].disabled)
    assert.equal(document.activeElement, button('Повторить запрос'))
    await clock.tick(5000)
    assert.equal(calls.length, 3)
    await session.synchronize()
    assert.equal(session.state.input.text, 'черновик')
    assert.equal(document.activeElement, field)
    assert.ok(!session.state.needsState && !find('fieldset')[0].disabled)
    const sent = session.command('finish')
    await session.synchronize()
    delayed.reject(new Error('нет подтверждения'))
    await sent
    const body = session.state.pending.body
    await session.synchronize()
    await clock.tick(60000)
    assert.equal(session.state.pending.body, body)
    assert.deepEqual(calls.slice(2).map(c => c.command.action), ['state', 'state', 'finish'])
})

test('При задержке обработчика таймера команда после срока сначала сверяет состояние', async t => {
    const clock = playerClock(t)
    const { session, replies, calls } = await started(t)
    session.edit({ text: 'исходный' })
    clock.advance(30001)
    replies.push(expiredQuestion(series()))
    await session.command('finish')
    assert.equal(session.state.input, null)
    assert.ok(session.state.confirmed.state.time_expired)
    assert.deepEqual(calls.slice(2).map(c => c.command), [read])
})

test('Дальняя граница не переполняет setTimeout, отсутствие срока не планирует сверок', async t => {
    const clock = playerClock(t)
    const refresh = t.mock.fn()
    const limit = 2147483647
    const active = series()
    delete active.test_deadline
    delete active.question_deadline
    const timing = playerTiming(null, active, 0, 0)
    assert.equal(atDeadline(timing, refresh), undefined)
    const ready = series(2)
    ready.server_time = at(0)
    ready.assignment.start_before = at(limit + 20)
    const before = playerTiming(null, ready, 0, 10)
    atDeadline(before, refresh)
    await clock.tick(limit)
    assert.equal(refresh.mock.callCount(), 0)
    await clock.tick(20)
    assert.equal(refresh.mock.callCount(), 1)
})

function betweenAttempts(waiting = false) {
    return detail({
        status: 'in_progress', revision: 3, attempts_started: 1, attempts_remaining: 2,
        can_start: false, can_start_next_attempt: !waiting, can_finalize: true,
        availability: waiting ? 'waiting_next_attempt' : 'next_attempt_available',
        next_attempt_at: waiting ? at(65000) : null, server_time: at(waiting ? 5000 : 65000)
    })
}

test('Интервал и допуск сверяются без смены редакции, повтор по best запускается только по кнопке', async t => {
    const clock = playerClock(t)
    const { dialog, prompt, find, enter, button, click, replies, calls, session } = await openPlayer(t)
    const timer = () => find('div').find(node => node.role === 'timer')
    const firstField = find('textarea')[0]
    find('details')[0].open = true
    enter('м')
    const ready = series(2)
    ready.assignment.start_before = at(95000)
    replies.push(command => accepted(command, series(1)), { ...series(1), server_time: at(64750) }, ready)
    click('Завершить попытку')
    await click('Завершить попытку', prompt)
    assert.equal(session.state.problem, null)
    assert.equal(session.state.input, null)
    assert.equal(session.state.timing.questions.size, 0)
    assert.equal(find('details').length, 0)
    assert.equal(button('Повторить попытку'), undefined)
    assert.ok(button('Завершить назначение'))
    const waiting = visibleText(dialog)
    assert.match(waiting, /Спасибо!/)
    assert.match(waiting, /Осталось попыток\n2\nИнтервал между попытками\n1 мин/)
    assert.ok(waiting.includes(localTime(at(65000))))
    assert.equal(waiting.match(/Баллы/g).length, 1)
    assert.doesNotMatch(waiting, /Ответ сохранён|Вспомните|Назовите/)
    assert.equal(timer()['aria-live'], undefined)
    assert.equal(visibleText(timer()), 'До следующей попытки 01:00')
    await clock.tick(59999)
    assert.equal(visibleText(timer()), 'До следующей попытки 00:01')
    assert.equal(calls.length, 3)
    await clock.tick(1)
    assert.equal(session.state.timing.next, 60250)
    assert.equal(button('Повторить попытку'), undefined)
    await clock.tick(250)
    assert.deepEqual(calls.slice(3).map(c => c.command), [read, read])
    assert.equal(session.state.confirmed.revision, 3)
    assert.match(visibleText(dialog), /Доступна повторная попытка/)
    assert.ok(visibleText(dialog).includes('Начать до\n' + localTime(at(95000))))
    assert.equal(visibleText(timer()), 'На запуск осталось 00:30')
    const next = series(3)
    replies.push(command => accepted(command, next))
    await click('Повторить попытку')
    assert.ok(!prompt.open)
    assert.equal(calls[5].command.action, 'next_attempt')
    assert.equal(calls[5].command.expected_revision, 3)
    assert.equal(session.state.confirmed.attempt_id, second)
    assert.equal(session.state.timing.startBefore, Infinity)
    assert.equal(session.state.timing.next, 90250)
    assert.notEqual(find('textarea')[0], firstField)
    assert.equal(find('textarea')[0].value, '')
    assert.ok(!find('details')[0].open)
    assert.equal(find('progress')[0].value, 0)
    assert.equal(find('strong')[0].textContent, 'Попытка 2 из 3')
    assert.doesNotMatch(visibleText(dialog), /Спасибо!|Засчитывается|Баллы|На запуск осталось/)
})

test('При повторе в другой вкладке тот же вопрос получает новые счётчики, таймер и пустой редактор', async t => {
    const clock = playerClock(t)
    const initial = series()
    const next = series(3)
    for (const { state } of [initial, next]) {
        state.question.max_attempts = 3
        Object.assign(state, { attempts_used: 0, attempts_remaining: 3 })
    }
    const { session, find, enter, click, replies, calls } = await openPlayer(t, initial)
    const saved = structuredClone(initial)
    saved.revision++
    Object.assign(saved.state, {
        attempts_used: 1, attempts_remaining: 2, answer: { text: 'принято' },
        section_answered: [true], answered_count: 1
    })
    next.revision = 5
    replies.push(command => accepted(command, saved), next)
    enter('принято')
    await click('Ответить')
    enter('черновик')
    find('details')[0].open = true
    assert.match(visibleText(find('nav')[0]), /1 из 3.*Осталось — 2/)
    assert.ok(session.state.dirty)
    clock.advance(65000)
    await session.synchronize()
    assert.deepEqual(calls.slice(3).map(c => c.command), [read])
    assert.equal(session.state.confirmed.attempt_id, second)
    assert.equal(session.state.input, null)
    assert.equal(session.state.dirty, false)
    assert.equal(session.state.timing.next, 95000)
    assert.equal(find('textarea')[0].value, '')
    assert.ok(!find('details')[0].open)
    assert.match(visibleText(find('nav')[0]), /0 из 3.*Осталось — 3/)
})

test('Последняя и засчитанная попытки различаются, отказ во время ожидания требует подтверждения', async t => {
    const clock = playerClock(t)
    const { session, dialog, prompt, click, button, find, calls, replies } = await openPlayer(t, series(4), betweenAttempts())
    assert.deepEqual(calls[1].command, read)
    assert.match(visibleText(dialog), /Засчитывается попытка 1\nРезультат\nТест пройден\nБаллы\n1,25 из 1,25\nВыполнение\n100,00 %/)
    assert.match(visibleText(dialog), /Последняя попытка 2\nРезультат\nТест не пройден\nБаллы\n0 из 1,25\nВыполнение\n0,00 %/)
    const label = 'Завершить назначение'
    click(label)
    assert.match(visibleText(prompt), /отказаться от всех оставшихся попыток/)
    click('Отмена', prompt)
    assert.equal(document.activeElement, button(label))
    assert.equal(calls.length, 2)
    click(label)
    replies.push(new TypeError('Обрыв'), command => accepted(command, series(5), { replayed: true }))
    await click(label, prompt)
    assert.equal(calls[2].command.action, 'finalize')
    assert.equal(calls[2].command.expected_revision, 5)
    assert.ok(find('nav')[0].inert)
    assert.equal(document.activeElement, button('Повторить запрос'))
    click('Вернуться к списку')
    assert.match(visibleText(prompt), /Подтверждение не получено/)
    click('Отмена', prompt)
    await clock.tick(61000)
    await session.synchronize()
    assert.doesNotMatch(visibleText(dialog), /Баллы|Спасибо|Засчитывается/)
    assert.equal(calls.length, 3)
    await click('Повторить запрос')
    assert.equal(calls[2].options.body, calls[3].options.body)
    assert.equal(session.state.problem, null)
    assert.equal(session.state.timing, null)
    assert.equal(find('h2')[0].textContent, 'Назначение завершено')
    assert.deepEqual(find('h3').map(n => n.textContent), ['Засчитана попытка 1', 'Последняя попытка 2'])
    assert.doesNotMatch(visibleText(dialog), /Осталось попыток|Повторить попытку|Завершить назначение|Ожидание/)
    click('Вернуться к списку')
    assert.ok(!dialog.open && !prompt.open)
    assert.equal(dialog.children.length, 0)
    assert.equal(calls.length, 4)
})

test('last предупреждает до повтора, отмена и двойное нажатие не создают лишний запуск', async t => {
    const row = betweenAttempts()
    row.instruction.attempts.result_policy = 'last'
    row.instruction.attempts.interval_seconds = 0
    const ready = series(2)
    delete ready.assignment.start_before
    const { session, dialog, prompt, button, click, calls, replies } = await openPlayer(t, ready, row)
    assert.match(visibleText(dialog), /Без ожидания/)
    assert.doesNotMatch(visibleText(dialog), /Начать до/)
    const label = 'Повторить попытку'
    click(label)
    assert.match(visibleText(prompt), /последняя попытка.*ухудшиться/)
    prompt.oncancel({ preventDefault() {} })
    assert.equal(document.activeElement, button(label))
    assert.equal(calls.length, 2)
    click(label)
    const response = Promise.withResolvers()
    replies.push(response.promise)
    const launch = click(label, prompt)
    click(label, dialog, 2)
    assert.ok(!prompt.open)
    assert.equal(calls.length, 3)
    response.resolve(Response.json(accepted(calls[2].command, series(3))))
    await launch
    assert.equal(session.state.confirmed.attempt_id, second)
    assert.deepEqual(Object.keys(calls[2].command).sort(), ['action', 'expected_revision', 'request_id'])
})

test('Закрытие окна снимает предупреждение last и получает окончательный итог одним state', async t => {
    const clock = playerClock(t)
    const row = betweenAttempts()
    row.instruction.attempts.result_policy = 'last'
    const ready = series(2)
    ready.assignment.start_before = at(67000)
    const { session, dialog, prompt, click, button, replies, calls } = await openPlayer(t, ready, row)
    const closed = series(2)
    closed.revision++
    closed.server_time = at(67000)
    closed.status = 'completed'
    closed.assignment = { ...series(5).assignment, attempt_number: 1 }
    replies.push(closed)
    click('Повторить попытку')
    const stale = button('Повторить попытку', prompt)
    await clock.tick(1999)
    assert.ok(prompt.open)
    await clock.tick(1)
    assert.ok(!prompt.open)
    assert.equal(session.state.timing, null)
    assert.match(visibleText(dialog), /Назначение завершено\nСпасибо!\nЗасчитана попытка 1/)
    assert.equal(button('Повторить попытку'), undefined)
    assert.equal(button('Завершить назначение'), undefined)
    await stale.onclick({ detail: 1 })
    await clock.tick(120000)
    assert.deepEqual(calls.slice(1).map(c => c.command), [read, read])
    dialog.oncancel({ preventDefault() {} })
    assert.ok(!dialog.open)
})

test('Скрытая сводка оставляет сообщение как текст и действия, смена сотрудника очищает экран', async t => {
    const clock = playerClock(t)
    const row = betweenAttempts(true)
    const action = instructionActions(row).find(a => a.label === 'Открыть итоги попытки')
    assert.equal(action.action, 'state')
    const waiting = series(1)
    const message = 'Готово!\n<b>Сохранено</b>'
    waiting.result = { completion_message: message }
    delete waiting.credited_result
    const { dialog, session, button, find, calls, replies } = await openPlayer(t, waiting, row)
    assert.ok(visibleText(dialog).includes(message))
    assert.equal(find('b').length, 0)
    assert.ok(button('Завершить назначение'))
    assert.doesNotMatch(visibleText(dialog), /Баллы|Выполнение|Оценка|пройден|Засчит|Последняя попытка/)
    replies.push({ ...waiting, status: 'completed', revision: 4, assignment: { ...series(5).assignment, attempt_number: 1 } })
    await clock.tick(60000)
    assert.equal(session.state.problem, null)
    assert.equal(find('dl').length, 0)
    assert.equal(find('h3').length, 0)
    assert.ok(visibleText(dialog).endsWith(message))
    assert.deepEqual(calls.slice(1).map(c => c.command), [read, read])
    session.setEmployee(other)
    assert.ok(!dialog.open && !dialog.children.length)
})

test('Диагностика показывает разрешённые точные показатели, без статуса неуспеха и разбора', async t => {
    const row = betweenAttempts()
    Object.assign(row.instruction, { passing_mode: 'none', passing_percent: null })
    const done = series(5)
    done.result = parsePlayerJSON('{"completion_message":"","score":99999999999999.9998,"max_score":99999999999999.9999,"score_percent":99.99}')
    done.credited_result = parsePlayerJSON('{"attempt_number":1,"score":900719925474.0993,"max_score":900719925474.0994,"score_percent":100,"grade":"<i>А</i>"}')
    const { dialog, find } = await openPlayer(t, done, row)
    const text = visibleText(dialog)
    assert.match(text, /Диагностический тест/)
    assert.match(text, /99999999999999,9998 из 99999999999999,9999\nВыполнение\n99,99 %/)
    assert.match(text, /900719925474,0993 из 900719925474,0994\nВыполнение\n100,00 %\nОценка\n<i>А<\/i>/)
    assert.equal(find('i').length, 0)
    assert.doesNotMatch(text, /пройден|Верно|Метр обозначают|Вопрос|Основной/)
    for (const key of ['result', 'credited_result']) {
        for (const field of ['sections', 'review', 'correct_answers', 'correct_conditions', 'feedback', 'explanation']) {
            const extra = { ...done, [key]: { ...done[key], [field]: 'служебные данные' } }
            assert.throws(() => checkPlayerReceipt(extra, row, null, read))
        }
    }
})

test('Единственное прохождение без credited_result отображает только полученные поля', async t => {
    const start = series()
    Object.assign(start.assignment, { attempt_limit: 1, attempts_remaining: 0 })
    const row = detail({ attempts_limit: 1, attempts_remaining: 1 })
    row.instruction.attempts.limit = 1
    const { dialog, click, prompt, replies, enter, session } = await openPlayer(t, start, row)
    const done = series(5)
    done.revision = 3
    done.assignment = { ...start.assignment, is_final: true }
    done.result = { completion_message: 'Готово', grade: 'Зачёт', is_passed: true }
    delete done.credited_result
    replies.push(command => accepted(command, done))
    enter('м')
    click('Завершить тест')
    await click('Завершить тест', prompt)
    assert.equal(session.state.problem, null)
    assert.match(visibleText(dialog), /Последняя попытка 1\nРезультат\nТест пройден\nОценка\nЗачёт/)
    assert.doesNotMatch(visibleText(dialog), /Баллы|Выполнение|Засчит|Повторить попытку/)
})

const completed = {
    completion_message: 'Готово',
    summary: {
        test_name: 'Меры длины', version: 4, finished_at: later, validity: 'current',
        valid_until: null, credited_attempt_number: 1, legacy: false, can_review: true,
        sections: [{ section_id: first, name: 'Основной' }]
    }
}
const reviewed = {
    items: [{
        item_id: second, section_id: first, type: 'gap_fill', content: 'Единица длины',
        answer: { text: 'м' }, is_correct: true, correct_answers: [{ text: 'м' }]
    }],
    total: 51
}

async function authenticatedResult(t) {
    globalThis.window = new EventTarget()
    globalThis.document = Object.assign(new EventTarget(), { visibilityState: 'visible' })
    const { replies, calls } = mockRequests(t)
    const results = createResultSession(() => {}, () => auth.check())
    const auth = createAuth(results.onAuthChange, 'portal/auth/')
    t.after(() => {
        auth.dispose()
        results.close()
        delete globalThis.window
        delete globalThis.document
    })
    replies.push({ id: employee }, completed, reviewed)
    await auth.check()
    await results.open(id)
    await results.review(first, 50)
    assert.deepEqual(results.state.page, reviewed)
    return { replies, calls, results, auth }
}

test('Возврат на вкладку через createAuth очищает разбор и перечитывает его только после нового me', async t => {
    const { replies, calls, results } = await authenticatedResult(t)
    const old = Promise.withResolvers()
    const current = Promise.withResolvers()
    replies.push(old.promise, current.promise, completed, reviewed)
    document.dispatchEvent(new Event('visibilitychange'))
    assert.equal(results.state.result, null)
    assert.equal(results.state.page, null)
    window.dispatchEvent(new Event('focus'))
    assert.ok(calls[3].options.signal.aborted)
    await results.open(other)
    await results.review(first)
    assert.equal(calls.length, 5)
    current.resolve(Response.json({ id: employee }))
    await new Promise(setImmediate)
    assert.deepEqual(results.state.page, reviewed)
    old.resolve(Response.json({ id: other }))
    await new Promise(setImmediate)
    const base = path + '/' + id + '/result'
    assert.deepEqual(calls.slice(3).map(c => c.url), [
        '/api/portal/auth/me', '/api/portal/auth/me', base,
        base + '/review?limit=50&offset=50&section_id=' + first
    ])
    assert.equal(results.state.id, id)
    assert.equal(results.state.offset, 50)
    assert.deepEqual(results.state.page, reviewed)
    assert.ok(calls.every(c => !c.command))
})

test('Обрыв me не возвращает данные, после аннулирования остаётся только сообщение', async t => {
    const { replies, calls, results, auth } = await authenticatedResult(t)
    const message = { completion_message: 'Результат аннулирован' }
    replies.push(new TypeError('сеть'), { id: employee }, message)
    await auth.check()
    assert.equal(results.state.result, null)
    assert.equal(results.state.page, null)
    await results.refresh()
    assert.equal(calls.length, 4)
    await auth.check()
    await new Promise(setImmediate)
    assert.deepEqual(results.state.result, message)
    assert.equal(results.state.page, null)
    assert.equal(results.state.sectionId, null)
    assert.equal(calls.length, 6)
    assert.equal(calls.at(-1).url, path + '/' + id + '/result')
})

test('Смена сотрудника и выход отменяют GET результатов, даже если сервер ещё отвечает', async t => {
    const { replies, calls, results, auth } = await authenticatedResult(t)
    const stale = Promise.withResolvers()
    replies.push(stale.promise, { id: other }, completed)
    const loading = results.attempts()
    await auth.check()
    assert.ok(calls[3].options.signal.aborted)
    assert.equal(results.state.id, null)
    assert.equal(results.state.result, null)
    assert.equal(results.state.page, null)
    await results.open(other)
    stale.resolve(new Response('', { status: 401 }))
    await loading
    assert.equal(results.state.id, other)
    assert.deepEqual(results.state.result, completed)
    const pending = Promise.withResolvers()
    replies.push(pending.promise, new TypeError('сеть'))
    const review = results.review(first, 50)
    const logout = auth.logout()
    assert.ok(calls.at(-2).options.signal.aborted)
    assert.equal(results.state.id, null)
    assert.equal(results.state.result, null)
    pending.resolve(Response.json(reviewed))
    await Promise.all([review, logout])
    window.dispatchEvent(new Event('focus'))
    await results.open(id)
    assert.equal(results.state.page, null)
    assert.equal(calls.at(-1).url, '/api/portal/auth/logout')
})
