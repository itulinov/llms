import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { button } from './admin-e2e.mjs'
import { questionExamples } from './test-publication-fixtures.mjs'

// Все запросы проходят через Firefox и Nginx с cookie текущего контекста.
export async function request(page, path, options = {}) {
    return page.evaluate(async ({ path, options }) => {
        const { method = 'GET', body, key, discard } = options
        const headers = { 'Content-Type': 'application/json' }
        if (key) {
            headers['Idempotency-Key'] = key
        }
        const response = await fetch('/api/' + path, {
            method, headers, body: JSON.stringify(body)
        })
        const status = response.status
        if (discard) {
            await response.body.cancel()
            return { status }
        }
        const data = status === 204 ? null : await response.json()
        return { status, data }
    }, { path, options })
}

export async function admin(page, path, options, expected = 200) {
    const { status, data } = await request(page, 'admin/' + path, options)
    assert.equal(status, expected, path + ' HTTP ' + status + ' ' + JSON.stringify(data))
    return data
}

export function create(page, path, body, key, discard = false) {
    return admin(page, path, { method: 'POST', body, key, discard }, 201)
}

// Подписываемся до щелчка, чтобы отличить запись от автоматического
// перечитывания той же карточки. Исходный ключ нужен для проверки повтора.
export async function submit(control, path, status = 201, method = 'POST') {
    const [response] = await Promise.all([
        control.page().waitForResponse(r => r.request().method() === method &&
            new URL(r.url()).pathname === '/api/' + path),
        control.click()
    ])
    assert.equal(response.status(), status, path + ' ' + await response.text())
    const request = response.request()
    const key = request.headers()['idempotency-key']
    assert.match(key, /^[\da-f-]{36}$/)
    return { data: await response.json(), body: request.postDataJSON(), key }
}

export const playPath = id => 'portal/test-assignments/' + id + '/play'

export async function employee(page, lastname, login) {
    const password = randomUUID()
    const { id } = await create(page, 'collaborators', { lastname, login, portal_password: password })
    return { id, lastname, login, password }
}

export function versionFields(version) {
    return {
        test_id: version.test_id, test_version_id: version.id,
        expected_published_version: version.version
    }
}

// Подписываемся до щелчка. На конфликт запись и автоматический state
// могут прийти подряд, а при возврате на вкладку возможна фоновая сверка.
function responseFor(page, id, action) {
    return page.waitForResponse(r => r.url().endsWith('/api/' + playPath(id)) &&
        r.request().method() === 'POST' && r.request().postDataJSON().action === action)
}

export async function play(control, id, action, conflict = false) {
    const page = control.page()
    const [response, restored] = await Promise.all([
        responseFor(page, id, action),
        conflict && responseFor(page, id, 'state'),
        control.click()
    ])
    const command = response.request().postDataJSON()
    assert.equal(response.status(), conflict ? 409 : 200, action + ' ' + await response.text())
    const data = await response.json()
    if (conflict) {
        assert.equal(data.error, 'test_assignment_revision_conflict')
        assert.equal(restored.status(), 200)
        const current = await restored.json()
        assert.equal(current.assignment_id, id)
        assert.ok(current.revision > command.expected_revision)
        return current
    }
    assert.equal(data.assignment_id, id)
    if (action === 'state') {
        assert.deepEqual(command, { action })
    } else {
        assert.equal(data.request_id, command.request_id)
        assert.equal(data.accepted_revision, command.expected_revision + 1)
        assert.equal(data.replayed, false)
    }
    return data
}

export async function prompt(page, label) {
    await button(page.locator('#test-player'), label).click()
    return button(page.locator('#player-confirm'), label)
}

export async function answerPractice(page, id, bank, label) {
    const view = page.locator('#test-player')
    await view.getByLabel('Числовой ответ').fill('0,333333')
    const match = await play(button(view, 'Далее'), id, 'move')
    for (const { left, right } of bank[4].data.answers) {
        await view.getByRole('combobox', { name: left.text }).selectOption(right.id)
    }
    const order = await play(button(view, 'Далее'), id, 'move')
    const up = button(view, 'Переместить вверх «Минута»')
    if (await up.isEnabled()) await up.click()
    await view.getByLabel('Подтверждаю порядок').check()
    const done = await play(await prompt(page, label), id, 'finish')
    return { match, order, done }
}

export async function deadline(page, days) {
    const date = new Date(Date.now() + days * 86400000)
    const local = date.toISOString().slice(0, 10) + 'T12:00'
    const utc = await page.evaluate(stamp => new Date(stamp).toISOString(), local)
    return { local, utc }
}

export async function extendAssignment(card, id, due) {
    await button(card, 'Продлить').click()
    const prompt = card.page().getByRole('dialog', { name: 'Продление назначения', exact: true })
    await prompt.getByLabel('Новый срок окончания').fill(due.local)
    const path = 'admin/test-assignments/' + id + '/extend'
    const result = await submit(button(prompt, 'Продлить'), path, 200)
    assert.equal(result.body.due_at, due.utc)
    return result
}

export async function cancelAssignment(card, id, reason) {
    await button(card, 'Отменить назначение').click()
    const prompt = card.page().getByRole('dialog', { name: 'Отмена назначения', exact: true })
    await prompt.getByLabel('Причина отмены').fill(reason)
    return submit(button(prompt, 'Отменить назначение'), 'admin/test-assignments/' + id + '/cancel', 200)
}

export async function prepareBank(page, customize = () => {}) {
    const bank = []
    for (const input of questionExamples()) {
        customize(input)
        const question = await create(page, 'questions', input)
        assert.equal(question.status, 'active')
        bank.push(question)
    }
    assert.equal(new Set(bank.map(q => q.type)).size, 6)
    return bank
}

export async function secondAdmin(page, signIn) {
    const password = randomUUID()
    await create(page, 'accounts', { login: 'editor', password })
    return signIn('editor', password)
}

export function changeQuestion(page, question, changes) {
    const { code, title, type, status, content, default_points, data, revision } = question
    const body = { code, title, type, status, content, default_points, data,
        revision, ...changes }
    return admin(page, 'questions/' + question.id, { method: 'PUT', body })
}

export function section(questions, order = 1, settings = {}) {
    return {
        id: randomUUID(), name: 'Раздел ' + order, sort_order: order,
        selection_mode: 'all', order_mode: 'sequential', data: { schema_version: 1 },
        items: questions.map((question, index) => ({
            id: randomUUID(), question_id: question.id, sort_order: index + 1,
            data: { schema_version: 1 }
        })),
        ...settings
    }
}

export function revisions(card) {
    const items = card.sections.flatMap(s => s.items)
    return {
        revision: card.revision,
        question_revisions: items.map(item => ({
            question_id: item.question_id, revision: item.question_revision
        }))
    }
}

export function publishTest(page, card) {
    return create(page, 'tests/' + card.id + '/publish', {
        ...revisions(card), expected_published_version: card.published_version
    }, randomUUID())
}

// Сверяем все размещения до выборки. Равенство JSONB проверяем в PostgreSQL,
// чтобы преобразование чисел в JavaScript не скрыло потерю точности.
export function checkMixedSnapshot(sql, card, version, format = 2) {
    const snapshot = JSON.parse(sql(`SELECT data FROM test_versions
        WHERE test_id = '${card.id}' AND version = ${version}`))
    assert.equal(snapshot.schema_version, format)
    assert.equal(snapshot.grading_engine_version, format)
    assert.equal(snapshot.test.revision, card.revision)
    if (format === 3) {
        assert.equal(snapshot.sections.length, card.sections.length)
        const sources = [card, ...card.sections]
        for (const [index, row] of [snapshot.test, ...snapshot.sections].entries()) {
            const source = sources[index]
            assert.equal(row.id, source.id)
            assert.equal(row.passing_percent, source.passing_percent)
            assert.equal(row.passing_points, source.passing_points ?? null)
            const data = structuredClone(source.data)
            if (data.schema_version === 2) data.navigation.show_question_map ??= null
            assert.deepEqual(row.data, data)
        }
    }
    const items = snapshot.sections.flatMap(s => s.items)
    const expected = card.sections.flatMap(s => s.items)
    assert.deepEqual(items.map(i => i.id), expected.map(i => i.id))
    assert.deepEqual(new Set(items.map(i => i.question.data.schema_version)), new Set([1, 2]))
    for (const [index, item] of items.entries()) {
        const source = expected[index]
        assert.equal(item.question_id, source.question_id)
        assert.equal(item.question_revision, source.question_revision)
        assert.equal(item.question.id, source.question_id)
        assert.equal(item.question.revision, source.question_revision)
        assert.equal(item.effective_points, source.effective_points)
        if (format === 3) {
            assert.equal(item.max_answer_attempts, source.max_answer_attempts ?? null)
            assert.equal(item.effective_max_answer_attempts,
                source.max_answer_attempts ?? source.default_max_answer_attempts)
        }
    }
    assert.equal(sql(`SELECT count(*) FROM test_versions v
        CROSS JOIN LATERAL jsonb_array_elements(v.data->'sections') s
        CROSS JOIN LATERAL jsonb_array_elements(s->'items') i
        JOIN questions q ON q.id = (i->>'question_id')::uuid
        WHERE v.test_id = '${card.id}' AND v.version = ${version}
          AND q.revision = (i->>'question_revision')::bigint
          AND q.data = i #> '{question,data}'`), String(expected.length))
}

export function seedAssignments(sql) {
    sql(readFileSync(new URL('./test-assignments.sql', import.meta.url)))
}

// Сравнение полного текста JSONB сохраняет и точность чисел, и временные метки.
export function learningHistory(sql, { versions = false, startedOnly = false } = {}) {
    // Повторное назначение добавляет незапущенную запись. Её проверяем
    // отдельно, а попытки, ответы, команды и результаты сравниваем целиком.
    const filter = startedOnly ? 'WHERE started_at IS NOT NULL' : ''
    return sql(`SELECT jsonb_build_object(
        ${versions ? "'versions', (SELECT jsonb_agg(v ORDER BY id) FROM test_versions v)," : ''}
        'assignments', (SELECT jsonb_agg(a ORDER BY id) FROM test_assignments a ${filter}),
        'attempts', (SELECT jsonb_agg(p ORDER BY id) FROM test_assignment_attempts p),
        'answers', (SELECT jsonb_agg(r ORDER BY id) FROM test_assignment_answers r),
        'events', (SELECT jsonb_agg(e ORDER BY id) FROM test_answer_attempts e),
        'commands', (SELECT jsonb_agg(c ORDER BY assignment_id, request_id) FROM test_assignment_commands c),
        'assignmentView', (SELECT jsonb_agg(a ORDER BY id) FROM v_test_assignments a ${filter}),
        'attemptView', (SELECT jsonb_agg(p ORDER BY id) FROM v_test_assignment_attempts p),
        'results', (SELECT jsonb_agg(s ORDER BY id) FROM v_test_results s),
        'statistics', (SELECT jsonb_agg(q ORDER BY question_id, question_revision)
            FROM v_test_question_statistics q))`)
}

// Пустая история тоже осталась бы неизменной. Проверяем связи до сравнения снимков.
export function checkLearningHistory(history, count) {
    const rows = JSON.parse(history)
    const { assignments, attempts, answers, events, commands, assignmentView, attemptView, results, statistics } = rows
    assert.equal(assignments.length, 2)
    assert.equal(assignmentView.length, assignments.length)
    assert.equal(attempts.length, 1)
    assert.equal(attemptView.length, 1)
    assert.equal(results.length, 1)
    assert.equal(commands.length, 1)
    assert.equal(answers.length, count)
    assert.equal(events.length, count)
    assert.equal(statistics.length, count)
    const [attempt] = attempts
    const [command] = commands
    const [result] = results
    assert.equal(attemptView[0].id, attempt.id)
    assert.equal(attemptView[0].is_credited, true)
    assert.equal(assignmentView.find(a => a.id === result.id).credited_attempt_id, attempt.id)
    assert.equal(result.credited_attempt_id, attempt.id)
    assert.equal(result.id, attempt.assignment_id)
    assert.equal(command.attempt_id, attempt.id)
    assert.equal(command.assignment_id, result.id)
    assert.equal(command.accepted_revision, result.revision)
    assert.ok(answers.every(answer => answer.attempt_id === attempt.id &&
        events.some(e => e.assignment_answer_id === answer.id && e.score === answer.score)))
    return rows
}
