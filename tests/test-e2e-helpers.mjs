import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { readFileSync } from 'node:fs'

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
    const readme = readFileSync(new URL('../README.md', import.meta.url), 'utf8')
    const examples = readme.matchAll(/^```json question\r?\n(.+?)^```\r?$/gms)
    const bank = []
    for (const [, json] of examples) {
        const input = JSON.parse(json)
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
