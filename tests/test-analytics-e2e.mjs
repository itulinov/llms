// Из корня на отдельном стенде PostgreSQL 17 из README. Все запросы через Firefox.
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import { setTimeout as sleep } from 'node:timers/promises'
import { button, runAdminE2E } from './admin-e2e.mjs'
import {
    admin, changeQuestion, create, employee, play, playPath, prepareBank, prompt,
    publishTest, request, revisions, section, submit, versionFields
} from './test-e2e-helpers.mjs'
import {
    assign, bestOfTwo, lastAttempt, prepareQuestion, randomVariants
} from './test-results-e2e.mjs'
import { extendedQuestionData, questionExamples, readmeExamples } from './test-publication-fixtures.mjs'

const api = 'test-analytics/'
const all = { attempt_scope: 'all_completed' }
const after = seconds => new Date(Date.now() + seconds * 1000).toISOString()
const period = { basis: 'assigned_at', from: after(-60 * 86400), to: after(86400) }
const post = (body, key) => ({ method: 'POST', body, key })
const byTest = test => ({ test_ids: [test.card.id] })
const query = (report, filters, options) => ({ report, filters, period, timezone: 'UTC', ...options })

function analytics(page, body) {
    const path = body.detail_part ? 'details' : body.report === 'summary' ? 'summary' : 'report'
    return admin(page, api + path, post(body))
}

function metric(row, id) {
    const entry = (row.totals ?? row.metrics).find(m => m.id === id)
    assert.ok(entry, 'Отсутствует показатель ' + id)
    return entry
}

function check(row, expected) {
    for (const [id, value] of Object.entries(expected)) {
        assert.equal(metric(row, id).value, value, (row.report ?? row.label) + ' / ' + id)
    }
}

async function report(page, name, filters, expected, options) {
    const result = await analytics(page, query(name, filters, options))
    check(result, expected)
    return result
}

async function history({ page, sql }) {
    const legacy = { legacy: true }
    await report(page, 'results', legacy, { results: 5, expired_results: 1, current: 4 })
    assert.equal(sql(`SELECT count(*) FROM v_test_results WHERE valid_until <= now()`), '1')
    const questions = await report(page, 'questions', legacy, { issued: 15, ungraded: 1 })
    assert.equal(questions.items.length, 3)
    assert.ok(questions.items.every(q => q.incomplete))
    const events = await report(page, 'events', legacy, { legacy: 4 })
    assert.ok(events.excluded.some(e => e.reason === 'legacy_incomplete_history' && e.count === 15))
    const sections = await report(page, 'sections', legacy, { sections: 0 })
    assert.ok(sections.excluded.some(e => e.reason === 'legacy_missing_sections' && e.count === 5))
    console.log('Сверены выдачи до 013, неполные события и истёкший результат')
}

// Проверяем перенос даты выдачи и даты события на разные календарные дни
// по одной и той же записи из 012, без перевода часов API или браузера.
async function calendar({ page, sql }) {
    const [test, day, end] = sql(`SELECT test_id, (assigned_at AT TIME ZONE 'UTC')::date,
        (finished_at AT TIME ZONE 'UTC')::date FROM test_assignments WHERE assignment_key='outdated'`).split('|')
    assert.notEqual(day, end)
    const filters = { test_ids: [test], validity: 'expired' }
    for (const date of [day, end]) {
        const from = date + 'T00:00:00Z'
        const to = new Date(Date.parse(from) + 86400000).toISOString()
        for (const basis of ['assigned_at', 'event']) {
            const selected = basis === 'assigned_at' ? day : end
            await report(page, 'results', filters, { results: Number(date === selected) },
                { period: { basis, from, to } })
        }
    }
}

const reason = 'Служебная причина аннулирования'
async function invalidate(page, id, revision) {
    const path = 'test-results/' + id + '/invalidate'
    return admin(page, path, post({ revision, reason }, randomUUID()))
}

async function measures({ page, sql }) {
    const expected = readmeExamples().result.card
    const id = sql(`SELECT a.id FROM test_assignments a JOIN test_versions v ON v.id=a.test_version_id
        WHERE v.data #>> '{test,name}'='Меры длины'`)
    const card = await admin(page, 'test-results/' + id)
    for (const key of ['test_name', 'started_at', 'finished_at', 'result_policy', 'attempts_started',
        'credited_attempt_number', 'score_percent', 'is_passed', 'duration_seconds']) {
        assert.equal(card[key], expected[key], key)
    }
    const runs = await admin(page, 'test-results/' + id + '/attempts')
    assert.deepEqual(runs.items.map(r => [r.score_percent, r.is_credited]), [[100, true], [0, false]])
    const timing = JSON.parse(sql(`SELECT json_build_object(
        'average_duration', avg(extract(epoch FROM finished_at-started_at)),
        'total_duration', sum(extract(epoch FROM finished_at-started_at)),
        'average_change', max(score_percent) FILTER (WHERE attempt_number=2) -
            max(score_percent) FILTER (WHERE attempt_number=1))
        FROM test_assignment_attempts WHERE assignment_id='${id}'`))
    assert.deepEqual(timing, { average_duration: 5, total_duration: 10, average_change: -100 })
    const filters = { test_ids: [card.test_id] }
    const example = { period: { basis: 'assigned_at', from: expected.assigned_at, to: expected.finished_at } }
    await report(page, 'results', filters, {
        results: 1, passed: 1, passed_rate: 100, average_duration: 5,
        attempts_duration: 10, calendar_duration: 70
    }, example)
    await report(page, 'attempts', filters, {
        completed_attempts: 2, retries: 1, passed_rate: 50, average_percent: 50, ...timing
    }, example)
    await report(page, 'questions', filters, { issued: 1, correct: 1 }, example)
    await report(page, 'questions', filters, { issued: 2, incorrect: 1 }, { ...example, ...all })
    await invalidate(page, id, card.revision)
    await report(page, 'assignments', filters, { assigned: 1, completed: 1 }, example)
    await report(page, 'results', filters, { results: 0, passed_rate: null, invalidated: 1 }, example)
    await report(page, 'attempts', filters, { launches: 2, passed_rate: null, total_duration: null }, example)
    await report(page, 'questions', filters, { issued: 0 }, { ...example, ...all })
    console.log('«Меры длины» — проверены зачёт, длительности, попытки и аннулирование')
}

// Независимый подсчёт по фактически сохранённым выдачам. Не соединяем
// отправки с вопросами при вычислении числа вопросов.
async function variants({ page, sql }, test, issued) {
    const filters = byTest(test)
    const rows = JSON.parse(sql(`SELECT json_agg(row_to_json(q)) FROM (
        SELECT b.question_id, count(*) issued, count(b.answer) answered,
            count(*) FILTER (WHERE b.is_correct) correct
        FROM test_assignment_answers b WHERE b.assignment_id='${test.id}' GROUP BY b.question_id
    ) q`))
    const data = await report(page, 'questions', filters, { issued: issued.flat().length }, all)
    assert.equal(data.total, rows.length)
    for (const { question_id, ...counts } of rows) {
        check(data.items.find(q => q.selection.question_id === question_id), counts)
    }
    const credited = await report(page, 'questions', filters, { issued: issued[0].length })
    const selection = issued[0].map(item => item.state.question.item_id)
    const ids = test.card.sections.flatMap(s => s.items)
        .filter(item => selection.includes(item.id)).map(item => item.question_id)
    assert.deepEqual(credited.items.map(q => q.selection.question_id).sort(), ids.sort())
}

async function attempts(ctx) {
    const { page, sql, bank } = ctx
    const { test, issued, original } = await bestOfTwo(ctx)
    await variants(ctx, test, issued)
    const filters = byTest(test)
    const questions = await report(page, 'questions', filters,
        { issued: 12, answered: 11, skipped: 1, cleared: 1 }, all)
    assert.deepEqual(questions.items.map(q => q.question_type).sort(), bank.map(q => q.type).sort())
    const counts = JSON.parse(sql(`SELECT json_object_agg(event_type,n) FROM (
        SELECT e.event_type,count(*) n FROM test_assignment_answers b
        JOIN test_answer_attempts e ON e.assignment_answer_id=b.id
        WHERE b.assignment_id='${test.id}' GROUP BY e.event_type
    ) history`))
    assert.deepEqual(counts, { submitted: 14, cleared: 1 })
    await report(page, 'events', filters, { ...counts, with_repeats: 2, corrected: 2 }, all)
    await report(page, 'sections', filters, { sections: 4, issued: 12, answered: 11 }, all)
    await report(page, 'results', filters, { passed: 1, average_score: original.result.score })
    const last = await lastAttempt(ctx)
    await report(page, 'results', byTest(last), { failed: 1, passed_rate: 0, average_percent: 0 })
    await report(page, 'attempts', byTest(last), { average_change: -100, worsened: 1 })
    const random = await randomVariants(ctx)
    await variants(ctx, random.test, random.issued)
    return test
}

// Для серий однотипных действий используем те же HTTP-команды Portal,
// что и форма проигрывателя. Редакцию всегда берём из предыдущей квитанции.
async function command(portal, current, action, answer, position) {
    const { assignment_id, attempt_id, revision, state } = current
    const body = { action }
    if (action !== 'state') Object.assign(body, { request_id: randomUUID(), expected_revision: revision })
    if (answer !== undefined) {
        Object.assign(body, { attempt_id, item_id: state.question.item_id, answer, position })
    }
    const { status, data } = await request(portal, playPath(assignment_id), post(body))
    assert.equal(status, 200, action + ' ' + JSON.stringify(data))
    if (action !== 'state') assert.equal(data.accepted_revision, revision + 1)
    return data
}

function launch(portal, id) {
    return command(portal, { assignment_id: id, revision: 1 }, 'start')
}

function right(question) {
    return { option_id: question.data.answers[0].id }
}

async function update(page, path, body) {
    const { updated_at } = await admin(page, path)
    return admin(page, path, { method: 'PUT', body: { updated_at, ...body } })
}

async function staff(ctx, original) {
    const { page, person, bank, portal, sql } = ctx
    const second = await employee(page, 'Ветрова', 'vetrova')
    const org = await create(page, 'orgs', { name: 'Лицей' })
    const unit = await create(page, 'subdivisions', { name: 'Кафедра', org_id: org.id })
    await create(page, 'positions', { name: 'Лектор', subdivision_id: unit.id,
        collaborator_id: second.id, status: 'active' })
    const first = await admin(page, 'test-results/' + original.id)
    const card = await create(page, 'tests', {
        name: 'Общая диагностика', status: 'active', access_mode: 'assigned',
        sections: [section([bank[0]])], data: { schema_version: 2, passing_mode: 'none' }
    })
    const version = await publishTest(page, card)
    const body = { ...versionFields(version), subdivision_ids: [first.subdivision_id, unit.id] }
    const preview = await admin(page, 'test-assignments/bulk-preview', post(body))
    assert.equal(preview.counts.recipients, 2)
    const bulk = await create(page, 'test-assignments/bulk', {
        ...body, preview_revision: preview.preview_revision, expected_count: 2
    }, randomUUID())
    const filters = { creation_operation_ids: [bulk.operation_id] }
    const id = sql(`SELECT id FROM test_assignments WHERE creation_operation_id='${bulk.operation_id}'
        AND collaborator_id='${person.id}'`)
    await report(page, 'assignments', filters,
        { bulk_assigned: 2, bulk_operations: 1, recipients: 2, not_started: 2 })
    const started = await launch(portal, id)
    const groups = await report(page, 'subdivisions', filters, { assigned: 2, active: 1 })
    assert.deepEqual(groups.items.map(g => g.label), ['Кафедра', 'Кафедра'])
    assert.deepEqual(groups.items.map(g => g.selection.id).sort(), body.subdivision_ids.sort())

    const path = 'subdivisions/' + first.subdivision_id
    const renamed = await update(page, path, { name: 'Сектор', org_id: first.org_id })
    const move = { org_id: org.id, updated_at: renamed.updated_at }
    const { revision } = await admin(page, path + '/transfer-preview', post(move))
    const moved = await admin(page, path + '/transfer', post({ ...move, revision }))
    assert.equal(moved.org_id, org.id)
    const job = 'positions/' + first.position_id
    const { updated_at } = await admin(page, job)
    await admin(page, job + '/unassign', post({ updated_at }))
    await create(page, 'positions', { name: 'Методист', subdivision_id: unit.id,
        collaborator_id: person.id, status: 'active' })
    const done = await command(portal, started, 'finish', right(bank[0]))
    assert.equal(done.status, 'completed')
    await update(page, 'collaborators/' + second.id,
        { lastname: second.lastname, is_dismiss: true })
    assert.ok((await admin(page, 'collaborators/' + second.id)).is_dismiss)
    const snapshot = { ...filters, org_ids: [first.org_id], subdivision_ids: [first.subdivision_id],
        collaborator_ids: [person.id], staff_sources: ['snapshot'] }
    const saved = await report(page, 'subdivisions', snapshot,
        { results: 1, diagnostic: 1, passed_rate: null })
    assert.equal(saved.items[0].label, 'Кафедра')
    assert.equal(saved.items[0].staff_source, 'snapshot')
    assert.equal(sql(`SELECT a.subdivision_name,s.name,c.position_id<>a.position_id
        FROM test_assignments a JOIN subdivisions s ON s.id=a.subdivision_id
        JOIN v_collaborators c ON c.id=a.collaborator_id WHERE a.id='${id}'`), 'Кафедра|Сектор|t')
    await report(page, 'employees', { ...filters, collaborator_ids: [second.id] },
        { assigned: 1, not_started: 1 })
    const empty = await report(page, 'results', { ...snapshot, org_ids: [org.id] },
        { results: 0, passed_rate: null })
    assert.equal(empty.total, 0)
    assert.equal(metric(empty, 'passed_rate').denominator, 0)
    console.log('Массовая выдача, одноимённые подразделения, перевод, увольнение и диагностика сверены с SQL')
}

async function selfAssignment({ page, portal, bank, sql }) {
    const card = await create(page, 'tests', {
        name: 'Самостоятельная проверка', status: 'active', access_mode: 'open', passing_points: 1,
        sections: [section([bank[0]])], data: {
            schema_version: 2, passing_mode: 'points',
            attempts: { limit: 2, interval_seconds: 60, allow_after_pass: true, result_policy: 'best' }
        }
    })
    await publishTest(page, card)
    await portal.reload()
    await button(portal, 'Назначить себе тест').click()
    await portal.getByRole('button').filter({ hasText: card.name }).click()
    const { data } = await submit(button(portal, 'Подтвердить назначение'),
        'portal/tests/' + card.id + '/self-assign')
    const id = data.assignment_id
    await button(portal, 'Открыть инструкцию').click()
    await play(button(portal, 'Начать тест'), id, 'start')
    const filters = { test_ids: [card.id] }
    await report(page, 'assignments', filters, { self_assigned: 1, active: 1 })
    await portal.getByRole('radio', { name: 'Москва' }).check()
    const passed = await play(await prompt(portal, 'Завершить попытку'), id, 'finish')
    assert.ok(passed.result.is_passed)
    assert.equal(sql(`SELECT credited_attempt_id IS NOT NULL, status FROM test_assignments
        WHERE id='${id}'`), 't|in_progress')
    await report(page, 'assignments', filters, { waiting_next_attempt: 1, between_attempts: 1 })
    await report(page, 'results', filters, { results: 0, passed_rate: null })
    await report(page, 'questions', filters, { issued: 0 }, all)
    await play(await prompt(portal, 'Завершить назначение'), id, 'finalize')
    await report(page, 'results', filters, { results: 1, passed_rate: 100 })
    console.log('Предварительный зачёт исключён из аналитики до окончательного завершения')
}

async function deadlines(ctx) {
    const { page, portal, bank, sql } = ctx
    const simple = () => [section([bank[0]])]
    const full = await assign(ctx, 'Окно запуска', simple(), { deadline_policy: 'require_full_time' },
        { time_limit_seconds: 120 }, { due_at: after(124) })
    await report(page, 'assignments', byTest(full), { can_start: 1, window_closed: 0 })
    const expired = await assign(ctx, 'Без запуска', simple(), {}, {}, { due_at: after(3) })
    const soft = await assign(ctx, 'Мягкий срок', simple(), { deadline_policy: 'soft' },
        { time_limit_seconds: 120 }, { due_at: after(5) })
    const started = await launch(portal, soft.id)
    await report(page, 'assignments', byTest(soft), { active: 1, after_due: 0 })

    const [input] = questionExamples()
    const timed = await create(page, 'questions', { ...input, title: 'Таймер', code: null,
        data: extendedQuestionData(input, 1) })
    const timer = await assign(ctx, 'Истечение таймера', [section([timed, bank[1]])],
        {}, { time_limit_seconds: 5 })
    const active = await launch(portal, timer.id)
    await sleep(Math.max(0, Date.parse(active.test_deadline) - Date.now() + 100))
    const done = await command(portal, active, 'state')
    assert.equal(done.status, 'completed')
    await report(page, 'questions', byTest(timer), { issued: 2, time_expired: 1, not_opened: 1, skipped: 2 })
    await report(page, 'attempts', byTest(timer), { timeout: 1, average_duration: 5 })
    const late = await command(portal, { assignment_id: expired.id }, 'state')
    assert.equal(late.status, 'expired')
    await report(page, 'assignments', byTest(expired), { expired: 1, overdue_unstarted: 1, started: 0 })
    await report(page, 'assignments', byTest(soft), { soft_continuations: 1, after_due: 1, can_continue: 1 })
    const finish = await command(portal, started, 'finish', right(bank[0]))
    assert.equal(finish.status, 'completed')
    assert.equal(sql(`SELECT finished_at>effective_due_at FROM test_assignments WHERE id='${soft.id}'`), 't')
    await report(page, 'assignments', byTest(soft), { completed_after_due: 1, active: 0 })

    const path = 'test-assignments/' + full.id
    const closed = await admin(page, path)
    assert.equal(closed.availability, 'window_closed')
    await report(page, 'assignments', byTest(full), { window_closed: 1, overdue_unstarted: 0 })
    const due_at = after(600)
    const updated = await admin(page, path, { ...post({
        revision: closed.revision, due_at: after(240), available_from: null, time_limit_seconds: 120
    }, randomUUID()), method: 'PUT' })
    await report(page, 'assignments', byTest(full), { window_closed: 0, can_start: 1 })
    const current = await command(portal, updated, 'start')
    await report(page, 'assignments', byTest(full), { active: 1, can_continue: 1 })
    const later = { ...byTest(full), due_at: { from: after(300) } }
    await report(page, 'attempts', later, { active_attempts: 0 })
    const extended = await admin(page, path + '/extend',
        post({ revision: current.revision, due_at }, randomUUID()))
    await report(page, 'attempts', later, { active_attempts: 1 })
    await admin(page, path + '/cancel',
        post({ revision: extended.revision, reason: 'Перенос' }, randomUUID()))
    await report(page, 'assignments', byTest(full), { cancelled: 1, active: 0, completed_rate: null })
    await report(page, 'attempts', byTest(full), { launches: 1, cancelled_attempts: 1, active_attempts: 0 })
    assert.equal(sql(`SELECT status, effective_due_at='${due_at}' FROM test_assignment_attempts
        WHERE assignment_id='${full.id}'`), 'cancelled|t')
    console.log('Проверены таймеры, пропуски, soft, require_full_time, продление и отмена')
}

async function checkPreview({ page, sql, bank }, test) {
    const path = 'tests/' + test.card.id + '/preview'
    const before = await analytics(page, query('results', byTest(test)))
    const counts = () => sql(`SELECT count(DISTINCT a.id), count(DISTINCT p.id), count(b.id)
        FROM test_assignments a LEFT JOIN test_assignment_attempts p ON p.assignment_id=a.id
        LEFT JOIN test_assignment_answers b ON b.attempt_id=p.id`)
    const saved = counts()
    const preview = await admin(page, path, post({ action: 'start', ...revisions(test.card) }))
    const result = await admin(page, path, post({ action: 'finish', preview_id: preview.preview_id,
        state_version: preview.state_version, item_id: preview.state.question.item_id,
        answer: { option_id: bank[0].data.answers[1].id } }))
    assert.equal(result.result.is_passed, false)
    const after = await analytics(page, query('results', byTest(test)))
    assert.deepEqual(after.totals, before.totals)
    assert.equal(counts(), saved)
}

async function reassign({ page, portal }, previous, version, answer) {
    const path = 'test-assignments/' + previous.assignment_id + '/reassign'
    const created = await create(page, path, {
        revision: previous.revision, test_version_id: version.id,
        expected_published_version: version.version
    }, randomUUID())
    const current = await command(portal, created, 'start')
    return command(portal, current, 'finish', answer)
}

async function publications(ctx) {
    const { page, portal, sql, bank } = ctx
    const choice = bank[0]
    const test = await assign(ctx, 'Сравнение публикаций', [section([choice])])
    const first = await command(portal, await launch(portal, test.id), 'finish', right(choice))
    assert.equal(first.result.is_passed, true)
    await checkPreview(ctx, test)
    const filters = byTest(test)
    const summary = query('summary', filters, { interval: 'month' })
    const before = await analytics(page, summary)
    check(before, { assigned: 1, completed: 1, results: 1 })
    const revoked = await invalidate(page, test.id, first.revision)
    const detail = await analytics(page, { ...summary, metric: 'results', detail_part: 'records' })
    assert.equal(detail.metric.value, 0)
    assert.equal(detail.total, 0)
    assert.deepEqual(detail.items, [])
    const changed = await changeQuestion(page, choice, { title: 'Другой заголовок вопроса' })
    const path = 'tests/' + test.card.id
    const latest = await publishTest(page, await admin(page, path))
    assert.equal(latest.version, 2)
    const second = await reassign(ctx, revoked, latest, { option_id: choice.data.answers[1].id })
    const restore = await create(page, path + '/versions/1/restore',
        { expected_published_version: 2 }, randomUUID())
    assert.equal(restore.restored_from_version_id, test.version.id)
    const third = await reassign(ctx, second, restore, right(choice))
    const versions = await report(page, 'publications', filters,
        { assigned: 3, reassigned: 2, results: 2, invalidated: 1 })
    assert.deepEqual(versions.items.map(v => v.version).sort(), [1, 2, 3])
    const rows = await report(page, 'questions', filters, { issued: 2, correct: 1, incorrect: 1 })
    assert.deepEqual(rows.items.map(q => [q.selection.question_revision, q.label]).sort(),
        [[choice.revision, choice.title], [changed.revision, changed.title]].sort())

    const ids = JSON.parse(sql(`SELECT json_agg(a.id ORDER BY v.version) FROM test_assignments a
        JOIN test_versions v ON v.id=a.test_version_id
        WHERE a.test_id='${test.card.id}' AND a.invalidated_at IS NULL AND a.status='completed'
            AND a.previous_assignment_id IS NOT NULL AND a.is_passed IS NOT NULL`))
    assert.deepEqual(ids, [second.assignment_id, third.assignment_id])
    const results = await report(page, 'results', filters, { passed_rate: 50, passed: 1, failed: 1 })
    const fraction = metric(results, 'passed_rate')
    for (const detail_part of ['numerator', 'denominator']) {
        const part = await analytics(page, query('results', filters, { metric: fraction.id, detail_part }))
        assert.equal(part.total, fraction[detail_part])
        assert.deepEqual(part.metric, fraction)
        const expected = detail_part === 'numerator' ? [third.assignment_id] : ids
        assert.deepEqual(part.items.map(item => item.result_id).sort(), expected.sort())
    }
    console.log('Предпросмотр, изменение выборки, редакции, восстановление и обе части успешности проверены')
}

const contacts = { email: 'staff@example.org', birth_date: '1991-04-23' }
const secretText = 'СвободныйОтветДляПроверки'
async function longProtocol(ctx) {
    const { page, portal, sql } = ctx
    const input = questionExamples()[2]
    const bank = []
    for (let i = 1; i <= 51; i++) {
        const title = 'Задание ' + String(i).padStart(2, '0')
        bank.push(await create(page, 'questions', { ...input, title }))
    }
    const part = section(bank)
    part.items[50].max_answer_attempts = 51
    const test = await assign(ctx, 'Длинный протокол', [part], { navigation: { mode: 'free' } })
    const first = await launch(portal, test.id)
    let current = await command(portal, first, 'move', { text: 'метр' }, 51)
    assert.equal(current.state.question_number, 51)
    for (let i = 1; i <= 51; i++) {
        current = await command(portal, current, 'attempt', { text: i === 51 ? 'метр' : secretText + i })
        assert.equal(current.state.attempts_used, i)
    }
    const done = await command(portal, current, 'finish', null)
    assert.equal(done.status, 'completed')
    const item = part.items[50]
    assert.equal(sql(`SELECT count(*), max(sequence_number), count(*) FILTER (WHERE e.is_correct)
        FROM test_answer_attempts e JOIN test_assignment_answers b ON b.id=e.assignment_answer_id
        WHERE b.assignment_id='${test.id}' AND b.item_id='${item.id}' AND b.position=51`), '51|51|1')
    return { ...test, item, attempt: first.attempt_id }
}

async function observe(page, path, action) {
    const [response] = await Promise.all([
        page.waitForResponse(r => r.url().endsWith('/api/admin/' + api + path)), action()
    ])
    assert.equal(response.status(), 200, path + ' HTTP ' + response.status())
    return { body: response.request().postDataJSON(), data: await response.json() }
}

async function filterIssuedQuestion(page, filters, test) {
    const pick = name => button(filters, 'Выбрать · ' + name).click()
    const dialog = page.getByRole('dialog')
    const confirm = () => button(dialog, 'Выбрать').click()
    const boxes = dialog.getByRole('checkbox')
    await pick('Разделы')
    await boxes.check()
    await confirm()
    await pick('Вопрос и редакция')
    await button(dialog, 'Далее').click()
    await dialog.getByText(/Задание 51.*Редакция/).waitFor()
    await boxes.check()
    await confirm()
    const placement = filters.getByLabel('UUID размещений через пробел')
    await placement.fill(test.item.id)
    const apply = () => button(filters, 'Применить').click()
    const { body, data } = await observe(page, 'report', apply)
    assert.equal(data.total, 1)
    assert.equal(body.filters.section_ids.length, 1)
    assert.deepEqual(body.filters.item_ids, [test.item.id])
    assert.deepEqual(body.filters.question_ids, [test.item.question_id])
    assert.equal(data.items[0].selection.question_revision,
        body.filters.question_revision)
    check(data, { issued: 1, answered: 1 })
    for (const name of ['Разделы', 'Вопрос и редакция']) {
        await pick(name)
        await button(dialog, 'Очистить').click()
        await confirm()
    }
    assert.equal(await placement.inputValue(), '')
}

async function openReport({ page, person }, test) {
    await button(page, 'Тестирование').click()
    const root = page.getByRole('region', { name: 'Аналитика тестирования' })
    const filters = root.getByRole('form', { name: 'Фильтры аналитики' })
    const table = root.getByRole('table', { name: 'Показатели отчёта' })
    const pages = root.getByRole('group', { name: 'Строк в отчёте' })
    const summary = await observe(page, 'summary', () => button(page, 'Аналитика').click())
    assert.equal(summary.data.report, 'summary')
    const select = root.getByLabel('Отчёт', { exact: true })
    await observe(page, 'report', () => select.selectOption('questions'))
    await button(filters, 'Выбрать · Тесты').click()
    const picker = page.getByRole('dialog', { name: 'Тесты' })
    await picker.getByRole('checkbox', { name: /Длинный протокол/ }).check()
    await button(picker, 'Выбрать').click()
    await button(filters, 'Дополнительные фильтры').click()
    await button(filters, 'Выбрать · Сотрудники').click()
    const staff = page.getByRole('dialog', { name: 'Сотрудники' })
    await staff.getByRole('checkbox', { name: /Соколова/ }).check()
    await button(staff, 'Выбрать').click()
    await filterIssuedQuestion(page, filters, test)
    await observe(page, 'report', () => button(filters, 'Применить').click())
    const first = await observe(page, 'report', () => button(table, 'Редакция вопроса').click())
    assert.deepEqual(first.body.filters, { ...byTest(test), collaborator_ids: [person.id] })
    assert.deepEqual(first.body.sort, { field: 'name', direction: 'asc' })
    assert.equal(first.data.items.length, 50)
    assert.equal(first.data.total, 51)
    const last = await observe(page, 'report', () => button(pages, 'Далее').click())
    assert.equal(last.body.offset, 50)
    assert.equal(last.data.items.length, 1)
    assert.deepEqual(first.data.totals, last.data.totals)
    const target = table.locator('tbody tr').filter({ hasText: 'Задание 51' })
    await target.waitFor()
    assert.match(await table.locator('tfoot').textContent(), /51 шт.*2 шт/)
    return { body: last.body, totals: last.data.totals, rows: [...first.data.items, ...last.data.items],
        root, target, table, filters }
}

async function protocolLinks({ page }, view, test) {
    const details = page.getByRole('table', { name: 'Детализация показателя' })
    const card = page.getByRole('dialog', { name: /Длинный протокол — Соколова/ })
    const question = card.getByRole('article', { name: 'Вопрос №51' })
    const escape = () => page.keyboard.press('Escape')
    const path = '/api/admin/test-results/' + test.id + '/attempts/' + test.attempt + '/questions'
    function read(suffix) {
        return page.waitForResponse(r => new URL(r.url()).pathname === path + suffix)
    }
    const go = async (link, event) => {
        const [questions, log] = await Promise.all([
            read(''), read('/' + test.item.id + '/events'), button(details, link).click()
        ])
        for (const [response, offset] of [[questions, 50], [log, event ? 50 : 0]]) {
            assert.equal(response.status(), 200)
            assert.equal(new URL(response.url()).searchParams.get('offset'), String(offset))
        }
        await question.getByText(event ? 'Событие №51' : 'Событие №1', { exact: true }).waitFor()
        if (event) await question.locator('article[aria-current="true"]').waitFor()
        await escape()
        await details.waitFor()
        await escape()
    }
    await view.target.press('Enter')
    const opened = await observe(page, 'details', () => button(page, 'Выдано · 1 шт.').click())
    assert.equal(opened.data.items[0].question_offset, 50)
    await go('Вопрос №51', false)
    await observe(page, 'report', () => button(page, 'Отправки по редакции').click())
    await view.table.locator('tbody tr').press('Enter')
    const events = await observe(page, 'details', () => button(page, 'Отправки · 51 шт.').click())
    assert.equal(events.data.total, 51)
    const pages = page.getByRole('group', { name: 'Записей в выборке' })
    const end = await observe(page, 'details', () => button(pages, 'Далее').click())
    const [row] = end.data.items
    assert.equal(row.item_id, test.item.id)
    assert.equal(row.sequence_number, 51)
    assert.equal(row.event_offset, 50)
    await go('Событие №51', true)
    await escape()
    console.log('Firefox открыл вопрос №51 и событие №51 на вторых страницах протокола')
}

const counts = { issued: 'Выдано', answered: 'Отвечено', skipped: 'Пропущено',
    not_opened: 'Не открыто', correct: 'Верно' }

function expectedDocument({ sql }, view, test) {
    const rows = JSON.parse(sql(`SELECT json_agg(row_to_json(q) ORDER BY label) FROM (
        SELECT b.question_id, k.title label, 1 issued, (b.answer IS NOT NULL)::int answered,
            (b.answer IS NULL)::int skipped, (b.started_at IS NULL)::int not_opened,
            (b.is_correct IS TRUE)::int correct
        FROM test_assignment_answers b JOIN questions k ON k.id=b.question_id
        WHERE b.assignment_id='${test.id}'
    ) q`))
    assert.equal(rows.length, 51)
    const totals = {}
    for (const key of Object.keys(counts)) totals[key] = rows.reduce((sum, row) => sum + row[key], 0)
    check(view, totals)
    for (const [i, { question_id, label, ...values }] of rows.entries()) {
        assert.equal(view.rows[i].selection.question_id, question_id)
        assert.equal(view.rows[i].label, label)
        check(view.rows[i], values)
    }
    return { rows, totals }
}

// CSV этой выборки не содержит переносов в значениях. UUID фильтров
// записаны как JSON, поэтому учитываем кавычки и их удвоение.
function readCSV(text) {
    assert.equal(text[0], '\uFEFF')
    const [header, ...lines] = text.slice(1).trimEnd().split(/\r?\n/)
    const columns = header.split(';')
    const records = lines.map(line => {
        const fields = [...(line + ';').matchAll(/(?:"((?:[^"]|"")*)"|([^;"]*));/g)]
        assert.equal(fields.length, columns.length)
        return Object.fromEntries(fields.map(([, quoted, plain], i) =>
            [columns[i], plain ?? quoted.replaceAll('""', '"')]))
    })
    const ofType = type => records.filter(r => r.row_type === type)
    return [ofType('parameter'), ofType('total'), ofType('data')]
}

// Потоковый XLSX содержит строки inlineStr и пропускает пустые ячейки.
// Соотносим значения с заголовками по адресу столбца, включая AA и далее.
async function readExcel(page, path) {
    const sheets = [1, 2, 3].map(n => execFileSync('unzip',
        ['-p', path, 'xl/worksheets/sheet' + n + '.xml'], { encoding: 'utf8' }))
    return page.evaluate(sheets => sheets.map(sheet => {
        const doc = new DOMParser().parseFromString(sheet, 'application/xml')
        const [header, ...rows] = Array.from(doc.querySelectorAll('row'), row =>
            Object.fromEntries(Array.from(row.querySelectorAll('c'), cell =>
                [cell.getAttribute('r').replace(/\d+$/, ''), cell.textContent])))
        return rows.map(row => Object.fromEntries(Object.entries(row).map(([col, value]) =>
            [header[col], value])))
    }), sheets)
}

function tables([parameters, summary, data], expected, test) {
    const params = Object.fromEntries(parameters.map(r => [r.key, r.text]))
    assert.equal(params.report, 'questions')
    assert.deepEqual(JSON.parse(params['filters.test_ids']), [test.card.id])
    assert.equal(params.total, '51')
    assert.equal(params['filters.collaborator_count'], '1')
    assert.equal(params['filters.collaborator_ids'], undefined)
    for (const [key, value] of Object.entries(expected.totals)) {
        assert.equal(summary.find(r => r.row_type === 'total' && r.key === key)?.value, String(value), key)
    }
    assert.equal(data.length, expected.rows.length)
    for (const [i, row] of data.entries()) {
        for (const [key, value] of Object.entries(expected.rows[i])) {
            assert.equal(row[key], String(value), row.label + ' / ' + key)
        }
    }
}

function pdfTable(text, expected) {
    assert.match(text, /Итоговые показатели/)
    assert.match(text, /Выбрано сотрудников\s+1\b/)
    assert.match(text, /Данные отчёта/)
    for (const [key, label] of Object.entries(counts)) {
        const match = new RegExp('^\\s*' + label + '\\s+(\\d+)\\s+шт\\.', 'm').exec(text)
        assert.equal(match?.[1], String(expected.totals[key]), key)
    }
    const data = text.slice(text.indexOf('Данные отчёта'))
    for (const [i, row] of expected.rows.entries()) {
        const key = [i + 1, row.label, row.question_id, 'gap_fill'].join('\\s+')
        assert.ok(new RegExp('^\\s*' + key + '.*\\s' + row.issued + '\\s*$', 'm').test(data), row.label)
    }
}

function exportDialog(page) {
    return page.getByRole('dialog', { name: 'Экспорт отчёта' })
}

function save(dialog) {
    return dialog.getByRole('button', { name: /Скачать|Сформировать заново/ })
}

async function downloads(ctx, view, test) {
    const { page, person, sql } = ctx
    const expected = expectedDocument(ctx, view, test)
    const cookies = [...await page.context().cookies(), ...await ctx.portal.context().cookies()]
    const forbidden = [person.id, person.lastname, person.login, person.password, secretText,
        ...Object.values(contacts), ...cookies.map(cookie => cookie.value),
        reason, questionExamples()[2].data.comment, 'password_hash', 'is_correct', 'schema_version',
        sql(`SELECT o.idempotency_key FROM test_assignment_operations o
            JOIN test_assignments a ON a.creation_operation_id=o.id WHERE a.id='${test.id}'`)]
    const { limit, offset, ...body } = view.body
    await button(view.filters, 'Экспорт').click()
    const dialog = exportDialog(page)
    for (const format of ['csv', 'xlsx', 'pdf']) {
        await dialog.getByLabel('Формат', { exact: true }).selectOption(format)
        const [response, file] = await Promise.all([
            page.waitForResponse('**/api/admin/test-analytics/export'),
            page.waitForEvent('download'), save(dialog).click()
        ])
        assert.equal(response.status(), 200)
        assert.deepEqual(response.request().postDataJSON(), { ...body, format, include_personal_data: false })
        assert.ok(file.suggestedFilename().startsWith('questions_'))
        assert.ok(file.suggestedFilename().endsWith('.' + format))
        assert.equal(await file.failure(), null)
        const path = await file.path()
        let text
        if (format === 'pdf') {
            text = execFileSync('pdftotext', ['-layout', path, '-'], { encoding: 'utf8' })
            pdfTable(text, expected)
        } else if (format === 'csv') {
            text = await readFile(path, 'utf8')
            tables(readCSV(text), expected, test)
        } else {
            tables(await readExcel(page, path), expected, test)
            text = execFileSync('unzip', ['-p', path, '*.xml'], { encoding: 'utf8' })
        }
        for (const value of forbidden) {
            assert.ok(value && !text.includes(value), 'Лишние сведения в ' + format)
        }
        await file.delete()
        console.log('С SQL и обеими страницами отчёта совпал ' + format.toUpperCase())
    }
    await button(dialog, 'Закрыть').click()
}

async function checkRestart({ page, sql, restartAPI }, view, test) {
    const snapshot = () => sql(`SELECT jsonb_build_array(
        (SELECT to_jsonb(a) FROM test_assignments a WHERE a.id='${test.id}'),
        (SELECT jsonb_agg(p ORDER BY p.id) FROM test_assignment_attempts p WHERE p.assignment_id='${test.id}'),
        (SELECT jsonb_agg(b ORDER BY b.id) FROM test_assignment_answers b WHERE b.assignment_id='${test.id}'),
        (SELECT jsonb_agg(e ORDER BY e.id) FROM test_answer_attempts e
            JOIN test_assignment_answers b ON b.id=e.assignment_answer_id WHERE b.assignment_id='${test.id}'))`)
    const saved = snapshot()
    await restartAPI()
    const refreshed = await observe(page, 'report', () => button(view.filters, 'Обновить').click())
    assert.deepEqual(refreshed.body, view.body)
    assert.deepEqual(refreshed.data.totals, view.totals)
    assert.deepEqual(refreshed.data.items, view.rows.slice(50))
    assert.equal(snapshot(), saved)
    console.log('После перезапуска API прежняя сессия прочитала ту же страницу и итоги')
}

async function waitForReader(sql, blocked) {
    const deadline = Date.now() + 5000
    while (Date.now() < deadline) {
        const waiting = sql(`SELECT EXISTS (SELECT FROM pg_locks l JOIN pg_stat_activity a USING(pid)
            WHERE l.relation='test_assignment_answers'::regclass AND l.database=a.datid
                AND a.datname=current_database() AND a.application_name=current_database()
                AND l.mode='AccessShareLock' AND NOT l.granted)`)
        if ((waiting === 't') === blocked) return
        await sleep(50)
    }
    assert.fail(blocked ? 'Выгрузка не дошла до чтения ответов' : 'Запрос не отменён в PostgreSQL')
}

async function access({ page, portal, sql, withLockedAnswers }, view, test) {
    assert.equal((await request(portal, 'portal/auth/me')).status, 200)
    const filters = byTest(test)
    const requests = {
        summary: query('summary', filters),
        report: view.body,
        options: { report: 'tests' },
        details: query('questions', filters, { metric: 'issued', detail_part: 'records' }),
        export: query('questions', filters, { format: 'csv' })
    }
    for (const [path, body] of Object.entries(requests)) {
        const options = { ...post(body), discard: true }
        assert.equal((await request(portal, 'admin/' + api + path, options)).status, 401)
        assert.equal((await request(portal, 'portal/' + api + path, options)).status, 404)
    }

    // Держим отдельную транзакцию до подтверждения отмены в PostgreSQL.
    // Во втором запросе отпускаем блокировку только после настоящего logout.
    const files = []
    page.on('download', file => files.push(file.suggestedFilename()))
    await button(view.filters, 'Экспорт').click()
    const dialog = exportDialog(page)
    const url = '**/api/admin/test-analytics/export'
    async function begin() {
        const [pending] = await Promise.all([page.waitForRequest(url), save(dialog).click()])
        await waitForReader(sql, true)
        return pending
    }
    await withLockedAnswers(async () => {
        const pending = await begin()
        await Promise.all([
            page.waitForEvent('requestfailed', r => r === pending),
            button(dialog, 'Отменить выгрузку').click()
        ])
        await dialog.getByText('Выгрузка отменена.').waitFor()
        await waitForReader(sql, false)
    })
    let rejected
    await withLockedAnswers(async () => {
        const pending = await begin()
        rejected = page.waitForResponse(r => r.request() === pending)
        assert.equal((await request(page, 'auth/logout', post({}))).status, 204)
        assert.equal(sql(`SELECT count(*) FROM auth_sessions s JOIN accounts a ON a.id=s.account_id
            WHERE a.login='bootstrap'`), '0')
    })
    assert.equal((await rejected).status(), 401)
    await button(page, 'Войти').waitFor()
    assert.equal(await view.root.count(), 0)
    assert.deepEqual(files, [])
    for (const [path, body] of Object.entries(requests)) {
        await admin(page, api + path, post(body), 401)
    }
    console.log('Пять маршрутов закрыты для Portal, при отмене и отзыве сессии файлы не переданы')
}

async function scenario(ctx) {
    await history(ctx)
    await calendar(ctx)
    await measures(ctx)
    const bank = await prepareBank(ctx.page, prepareQuestion)
    const person = await employee(ctx.page, 'Соколова', 'sokolova')
    const { login, lastname } = person
    await update(ctx.page, 'collaborators/' + person.id, { login, lastname, ...contacts })
    const portal = await ctx.signInPortal(person.login, person.password)
    const team = { ...ctx, person, portal, bank }
    const test = await attempts(team)
    await staff(team, test)
    await selfAssignment(team)
    await deadlines(team)
    await publications(team)
    const long = await longProtocol(team)
    const view = await openReport(team, long)
    await checkRestart(team, view, long)
    await downloads(team, view, long)
    await protocolLinks(team, view, long)
    await access(team, view, long)
    console.log('PASS Firefox E2E: аналитика Admin, Portal, SQL, протоколы и три формата экспорта')
}

await runAdminE2E(scenario, { withPortal: true, withHistory: true })
