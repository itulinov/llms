import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'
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
export function checkMixedSnapshot(sql, card, version) {
    const snapshot = JSON.parse(sql(`SELECT data FROM test_versions
        WHERE test_id = '${card.id}' AND version = ${version}`))
    assert.equal(snapshot.schema_version, 2)
    assert.equal(snapshot.grading_engine_version, 2)
    assert.equal(snapshot.test.revision, card.revision)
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
export function learningHistory(sql) {
    return sql(`SELECT jsonb_build_array(
        (SELECT jsonb_agg(a ORDER BY id) FROM test_assignments a),
        (SELECT jsonb_agg(r ORDER BY id) FROM test_assignment_answers r),
        (SELECT jsonb_agg(s ORDER BY id) FROM v_test_results s),
        (SELECT jsonb_agg(q ORDER BY question_id, question_revision)
            FROM v_test_question_statistics q))`)
}
