// Из корня на отдельном стенде PostgreSQL 17 из README. Запись только через HTTP.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { fileURLToPath } from 'node:url'
import { button, runAdminE2E } from './admin-e2e.mjs'
import {
    admin, answerPractice, changeQuestion, create, employee, learningHistory, play,
    playPath, prepareBank, prompt, publishTest, request, section, submit, versionFields
} from './test-e2e-helpers.mjs'
import { extendedQuestionData, questionExamples } from './test-publication-fixtures.mjs'

const fullReview = { show_correct_answers: true, show_feedback: true }
const message = 'Ответы приняты.'
const invalidated = 'Результат аннулирован'
const resultPath = id => 'portal/test-assignments/' + id + '/result'

async function assign({ page, person }, name, sections, data = {}, settings = {}, schedule = {}) {
    const card = await create(page, 'tests', {
        name, sections, status: 'active', access_mode: 'assigned', passing_points: 1,
        data: {
            schema_version: 2, passing_mode: 'points', results: fullReview,
            completion_message: message, ...data
        },
        ...settings
    })
    const version = await publishTest(page, card)
    const receipt = await create(page, 'test-assignments', {
        ...versionFields(version), collaborator_id: person.id, ...schedule
    }, randomUUID())
    return { id: receipt.assignment_id, version, card }
}

async function start(portal, id) {
    await portal.reload()
    await portal.locator('#open-test-' + id).click()
    return play(button(portal, 'Начать тест'), id, 'start')
}

async function portalResult(portal, id, suffix = '', expected = 200) {
    const path = resultPath(id) + suffix
    const { status, data } = await request(portal, path)
    assert.equal(status, expected, path + ' HTTP ' + status + ' ' + JSON.stringify(data))
    if (expected === 404) {
        assert.deepEqual(data, {
            error: 'test_result_not_found', field: 'id', message: 'Результат не найден или недоступен'
        })
    }
    return data
}

function items(page, count) {
    assert.equal(page.total, count)
    assert.equal(page.items.length, count)
    return page.items
}

function pick(row, keys) {
    return Object.fromEntries(keys.filter(key => Object.hasOwn(row, key)).map(key => [key, row[key]]))
}

function checkFields(actual, expected, keys) {
    assert.deepEqual(pick(actual, keys), pick(expected, keys))
}

function utc(time) {
    return time?.replace(/\+00:00$/, 'Z') ?? null
}

function answerOf(row) {
    if (!row.answer) return null
    const { schema_version, ...answer } = row.answer
    assert.equal(schema_version, 1)
    return answer
}

const scoreFields = ['score', 'max_score', 'score_percent', 'is_passed']
const totals = [...scoreFields, 'grade', 'finish_reason']
const questionFields = ['item_id', 'type', 'content', 'options', 'left', 'right', 'max_choices']

// Сравниваем два независимых источника — порядок в PostgreSQL и состояние,
// полученное при открытии каждой позиции в реальном проигрывателе.
async function protocol(page, path, rows, attempt, issued) {
    const answers = rows.answers.filter(a => a.attempt_id === attempt.id)
        .sort((a, b) => a.position - b.position)
    const questions = items(await admin(page, path + '/questions'), attempt.issued_count)
    assert.equal(answers.length, questions.length)
    assert.equal(issued.length, questions.length)
    for (const [index, q] of questions.entries()) {
        const row = answers[index]
        const receipt = issued[index]
        assert.equal(receipt.attempt_id, attempt.id)
        assert.equal(receipt.state.question_number, q.position)
        assert.equal(receipt.state.position, q.section_position)
        checkFields(q, receipt.state.question, questionFields)
        checkFields(q, row, [
            'attempt_id', 'section_id', 'item_id', 'question_id', 'question_revision', 'position',
            'section_position', 'time_expired', 'attempts_used', 'score', 'max_score', 'is_correct'
        ])
        assert.equal(q.max_attempts, row.max_answer_attempts)
        assert.equal(q.max_attempts, receipt.state.question.max_attempts ?? 1)
        for (const key of ['started_at', 'answered_at', 'question_deadline']) {
            assert.equal(q[key], utc(row[key]))
        }
        for (const [key, ids] of [['options', 'option_ids'], ['left', 'left_ids'], ['right', 'right_ids']]) {
            assert.deepEqual(q[key]?.map(option => option.id), row.data[ids])
        }
        assert.deepEqual(q.answer, answerOf(row))
        const events = (rows.events ?? []).filter(e => e.assignment_answer_id === row.id)
            .sort((a, b) => a.sequence_number - b.sequence_number)
        const log = await admin(page, path + '/questions/' + q.item_id + '/events')
        q.events = items(log, events.length)
        assert.deepEqual(q.events, events.map(e => ({
            ...pick(e, ['sequence_number', 'attempt_number', 'event_type', 'is_correct', 'score']),
            answer: answerOf(e), answered_at: utc(e.answered_at)
        })))
        assert.equal(q.cleared, events.at(-1)?.event_type === 'cleared')
        if (q.answer) checkFields(q, q.events.at(-1), ['answer', 'score', 'is_correct', 'answered_at'])
    }
    return questions
}

function checkSections(detail, attempt, card, questions) {
    assert.equal(detail.require_all_sections, card.data.require_all_sections)
    assert.equal(detail.sections.length, card.sections.length)
    for (const [i, part] of detail.sections.entries()) {
        const source = card.sections[i]
        const saved = attempt.data.results.find(s => s.section_id === source.id)
        const times = attempt.data.sections[i]
        assert.equal(part.section_number, i + 1)
        assert.equal(part.section_id, source.id)
        assert.equal(part.name, source.name)
        assert.equal(part.passing_points, source.passing_points ?? null)
        assert.equal(part.passing_percent, source.passing_percent ?? null)
        checkFields(part, saved, scoreFields)
        checkFields(part, times, ['section_id', 'started_at', 'finished_at', 'finish_reason'])
        const issued = questions.filter(q => q.section_id === source.id)
        assert.equal(part.issued_count, issued.length)
        assert.equal(part.answered_count, issued.filter(q => q.answer).length)
    }
}

async function adminResult({ page, sql }, { id, version, card }, issued) {
    const rows = JSON.parse(learningHistory(sql))
    const saved = rows.assignmentView.find(a => a.id === id)
    const attempts = rows.attempts.filter(p => p.assignment_id === id)
        .sort((a, b) => a.attempt_number - b.attempt_number)
    assert.equal(saved.status, 'completed')
    assert.equal(saved.test_version_id, version.id)
    assert.equal(saved.attempts_started, issued.length)
    assert.equal(attempts.length, issued.length)
    const path = 'test-results/' + id
    const { server_time, ...result } = await admin(page, path)
    assert.ok(Date.parse(server_time) >= Date.parse(result.finished_at))
    const list = await admin(page, 'test-results?test_id=' + card.id)
    const [entry] = items(list, 1)
    checkFields(result, entry, Object.keys(entry).filter(key => key !== 'server_time'))
    checkFields(result, saved, [
        'id', 'collaborator_id', 'collaborator_fullname', 'position_id', 'position_name', 'org_id',
        'org_name', 'subdivision_id', 'subdivision_name', 'test_id', 'test_version_id', 'version',
        'test_name', 'attempts_started', 'credited_attempt_id', 'credited_attempt_number', 'revision', ...totals
    ])
    assert.equal(result.finished_at, utc(saved.finished_at))
    assert.equal(result.valid_until, utc(saved.valid_until))
    assert.equal(result.validity, saved.is_invalidated ? 'invalidated' : 'current')
    assert.equal(result.result_policy, card.data.attempts.result_policy)
    const history = items(await admin(page, path + '/attempts'), attempts.length)
    const details = []
    for (const [i, attempt] of attempts.entries()) {
        const route = path + '/attempts/' + attempt.id
        const detail = await admin(page, route)
        checkFields(detail, history[i], Object.keys(history[i]))
        checkFields(detail, attempt, ['id', 'assignment_id', 'attempt_number', 'issued_count', ...totals])
        assert.equal(detail.is_credited, attempt.id === saved.credited_attempt_id)
        assert.equal(detail.started_at, utc(attempt.started_at))
        assert.equal(detail.finished_at, utc(attempt.finished_at))
        if (detail.is_credited) checkFields(result, detail, [...totals, 'duration_seconds'])
        const questions = await protocol(page, route, rows, attempt, issued[i])
        checkSections(detail, attempt, card, questions)
        details.push({ ...detail, questions })
    }
    return { result, details }
}

// В Portal отсутствуют служебные поля, а также пустая оценка и признак
// успешности при диагностике. Сравнение целых объектов ловит лишние поля.
function portalTotals(row) {
    const values = pick(row, scoreFields)
    if (row.is_passed === null) delete values.is_passed
    if (row.grade) values.grade = row.grade
    return values
}

function reviewRow(q, settings) {
    const fields = ['section_id', ...questionFields]
    if (settings.show_feedback) fields.push('feedback')
    if (settings.show_correct_answers) {
        fields.push('answer', 'is_correct', 'correct_answers', 'correct_conditions')
        if (settings.show_feedback) fields.push('explanation')
    }
    return { question_number: q.position, ...pick(q, fields) }
}

async function messageOnly(portal, id, text) {
    assert.deepEqual(await portalResult(portal, id), { completion_message: text })
    await portalResult(portal, id, '/attempts', 404)
    await portalResult(portal, id, '/review', 404)
}

async function verify(ctx, test, issued) {
    const { portal } = ctx
    const { id, card } = test
    const { result, details } = await adminResult(ctx, test, issued)
    const settings = card.data.results
    if (!settings.show_result) {
        await messageOnly(portal, id, message)
        return { result, details }
    }
    const credited = details.find(p => p.is_credited)
    const canReview = settings.show_correct_answers || settings.show_feedback
    const overview = await portalResult(portal, id)
    assert.deepEqual(overview, {
        completion_message: message,
        summary: {
            ...pick(result, ['test_name', 'version', 'finished_at', 'credited_attempt_number', 'valid_until', 'validity']),
            ...portalTotals(result), legacy: false, can_review: canReview,
            sections: credited.sections.map(part => ({
                section_id: part.section_id, name: part.name, ...portalTotals(part)
            }))
        }
    })
    const history = items(await portalResult(portal, id, '/attempts'), details.length)
    assert.deepEqual(history, details.map(p => ({
        ...pick(p, ['attempt_number', 'is_credited', 'started_at', 'finished_at']), ...portalTotals(p)
    })))
    if (!canReview) {
        await portalResult(portal, id, '/review', 404)
        return { result, details, overview, history }
    }
    const review = items(await portalResult(portal, id, '/review'), credited.questions.length)
    assert.deepEqual(review, credited.questions.map(q => reviewRow(q, settings)))
    return { result, details, overview, history, review }
}

async function sixQuestions({ portal, bank }, id, first, clear) {
    const view = portal.locator('#test-player')
    await view.getByRole('radio', { name: 'Москва' }).check()
    const multiple = await play(button(view, 'Далее'), id, 'move')
    if (clear) {
        const back = await play(button(view, 'Назад'), id, 'move')
        assert.equal(back.state.answer.option_id, bank[0].data.answers[0].id)
        await button(view, 'Очистить ответ').click()
        const skipped = await play(await prompt(portal, 'Пропустить'), id, 'move')
        assert.equal(skipped.state.answered_count, 0)
    }
    await view.getByRole('checkbox', { name: '2' }).check()
    const partial = await play(button(view, 'Ответить'), id, 'attempt')
    assert.equal(partial.state.attempts_used, 1)
    await view.getByRole('checkbox', { name: '4' }).check()
    const accepted = await play(button(view, 'Ответить'), id, 'attempt')
    assert.equal(accepted.state.answer_locked, true)
    const gap = await play(button(view, 'Далее'), id, 'move')
    await view.getByLabel('Текстовый ответ').fill('метр')
    const number = await play(await prompt(portal, 'Завершить раздел'), id, 'move')
    const { match, order, done } = await answerPractice(portal, id, bank, 'Завершить попытку')
    assert.equal(done.result.is_passed, !clear)
    assert.equal(done.result.score, clear ? 7.5 : 8.5001)
    assert.equal(done.credited_result.attempt_number, 1)
    assert.equal(done.assignment.is_final, clear)
    return [first, multiple, gap, number, match, order]
}

async function jobFor({ page, person }, company, department, name) {
    const org = await create(page, 'orgs', { name: company })
    const unit = await create(page, 'subdivisions', { name: department, org_id: org.id })
    return create(page, 'positions', {
        name, subdivision_id: unit.id, collaborator_id: person.id, status: 'active'
    })
}

async function bestOfTwo(ctx) {
    const { portal, bank } = ctx
    const job = await jobFor(ctx, 'Университет', 'Кафедра', 'Лектор')
    const main = section(bank.slice(0, 3), 1, {
        passing_points: 4.5001, data: { schema_version: 2, passing_mode: 'points' }
    })
    main.items[0].points = 1.0001
    main.items[1].max_answer_attempts = 2
    const practice = section(bank.slice(3), 2, { passing_percent: 100 })
    const test = await assign(ctx, 'Итоговая проверка', [main, practice], {
        require_all_sections: true, navigation: { mode: 'free' },
        attempts: { limit: 2, allow_after_pass: true, result_policy: 'best' }
    }, { passing_points: 7.5 })
    const { id } = test
    const first = await sixQuestions(ctx, id, await start(portal, id), false)
    await portalResult(portal, id, '', 404)
    await portalResult(portal, id, '/attempts', 404)
    await portalResult(portal, id, '/review', 404)
    const next = await play(button(portal, 'Повторить попытку'), id, 'next_attempt')
    const finish = portal.waitForRequest(r => r.url().endsWith('/api/' + playPath(id)) &&
        r.postDataJSON().action === 'finish')
    const second = await sixQuestions(ctx, id, next, true)
    const issued = [first, second]
    const original = await verify(ctx, test, issued)
    const { result, details, review } = original
    assert.equal(result.position_id, job.id)
    assert.equal(result.subdivision_name, 'Кафедра')
    assert.equal(result.credited_attempt_id, first[0].attempt_id)
    assert.equal(result.is_passed, true)
    assert.equal(result.score, 8.5001)
    // Второй запуск достиг общего порога, но не прошёл обязательный первый раздел.
    assert.equal(details[1].score, test.card.passing_points)
    assert.equal(details[1].is_passed, false)
    assert.deepEqual(details[1].sections.map(p => p.is_passed), [false, true])
    const cleared = details[1].questions[0]
    assert.equal(cleared.cleared, true)
    assert.deepEqual(cleared.events.map(e => e.event_type), ['submitted', 'cleared'])
    assert.equal(cleared.events[0].is_correct, true)
    assert.equal(cleared.answer, null)
    assert.equal(cleared.score, 0)
    for (const attempt of details) {
        const q = attempt.questions[1]
        assert.deepEqual(q.events.map(e => [e.attempt_number, e.is_correct, e.score]),
            [[1, false, 0], [2, true, 2.5]])
        assert.equal(q.score, 2.5)
    }
    assert.deepEqual(review.map(q => q.type), bank.map(q => q.type))
    assert.ok(review.every(q => q.is_correct && q.answer && (q.correct_answers || q.correct_conditions)))
    assert.equal(review[2].explanation, bank[2].data.feedback.explanation)
    assert.equal(review[2].feedback, bank[2].data.feedback.correct)
    console.log('Проверены две попытки, шесть типов, повтор и очистка ответа, пороги и полный разбор')
    return { test, issued, original, command: (await finish).postDataJSON() }
}

async function changeSources(ctx, { test, original, issued }) {
    const { page, bank, sql, restartAPI, person } = ctx
    const before = learningHistory(sql)
    const snapshot = () => sql(`SELECT to_jsonb(v) FROM test_versions v WHERE id = '${test.version.id}'`)
    const published = snapshot()
    const gap = bank[2]
    const data = structuredClone(gap.data)
    data.answers[0].text = 'килограмм'
    data.answers[1].text = 'кг'
    data.feedback.explanation = 'Новое объяснение'
    const changed = await changeQuestion(page, gap, {
        data, content: 'Назовите основную единицу массы в СИ.', default_points: 10
    })
    const latest = await publishTest(page, await admin(page, 'tests/' + test.card.id))
    assert.equal(latest.version, 2)
    assert.equal(sql(`SELECT data #>> '{sections,0,items,2,question,content}'
        FROM test_versions WHERE id = '${latest.id}'`), changed.content)

    const path = 'positions/' + original.result.position_id
    const { updated_at } = await admin(page, path)
    await admin(page, path + '/unassign', { method: 'POST', body: { updated_at } })
    const job = await jobFor(ctx, 'Издательство', 'Редакция', 'Редактор')
    assert.equal(sql(`SELECT position_id FROM v_collaborators WHERE id = '${person.id}'`), job.id)
    await restartAPI()
    assert.deepEqual(await verify(ctx, test, issued), original)
    assert.equal(snapshot(), published)
    assert.equal(learningHistory(sql), before)
    console.log('После правки банка, новой публикации, перевода и перезапуска API история совпала с исходной')
    return latest
}

async function openReviews({ page, portal, signInPortal, person, bank }, { id, card }) {
    const other = await employee(page, 'Морозов', 'morozov')
    const stranger = await signInPortal(other.login, other.password)
    for (const path of ['', '/attempts', '/review']) await portalResult(stranger, id, path, 404)
    await stranger.context().close()

    await button(portal.locator('#test-player'), 'Посмотреть результат').click()
    const panel = portal.locator('#test-result')
    await panel.getByText('Версия 1 · Засчитана попытка 1').waitFor()
    await button(panel, 'История попыток').click()
    await panel.getByText('Попытка 1 · Засчитана').waitFor()
    await panel.getByText('Попытка 2', { exact: true }).waitFor()
    await button(panel, 'Разбор вопросов').click()
    await panel.getByText(bank[2].data.feedback.explanation).waitFor()
    assert.deepEqual(await panel.locator('article h4').allTextContents(), bank.map(q => q.content))

    await button(page, 'Тестирование').click()
    await button(page, 'Результаты').click()
    const row = page.getByRole('row', { name: person.lastname, exact: true })
    assert.equal(await row.getAttribute('data-record-id'), id)
    await row.dblclick()
    const dialog = page.getByRole('dialog', { name: card.name + ' — ' + person.lastname })
    await dialog.getByText('Кафедра', { exact: true }).waitFor()
    await button(dialog, 'Протокол ответов').click()
    await dialog.getByText('Попытка №1 · Засчитана', { exact: true }).waitFor()
    const multiple = dialog.getByRole('article', { name: 'Вопрос №2' })
    await multiple.getByRole('button').click()
    await multiple.getByText('Событие №2').waitFor()
    assert.equal(await dialog.getByRole('article', { name: /^Вопрос №/ }).count(), 6)
    return dialog
}

async function invalidate({ page, sql }, dialog, { id, revision }) {
    const reason = 'Нарушен порядок проведения теста'
    const label = 'Аннулировать результат'
    await button(dialog, label).click()
    const prompt = page.getByRole('dialog', { name: 'Аннулирование результата' })
    await prompt.getByLabel('Причина аннулирования').fill(reason)
    const path = 'test-results/' + id + '/invalidate'
    const { body, key, data } = await submit(button(prompt, label), 'admin/' + path, 200)
    assert.deepEqual(body, { revision, reason })
    assert.equal(data.revision, revision + 1)
    assert.equal(data.assignment_id, id)
    await dialog.getByText(/Засчитана попытка №1 из 2 · Аннулирован/).waitFor()
    assert.equal(await button(dialog, label).count(), 0)
    const before = learningHistory(sql)
    const retry = await admin(page, path, { method: 'POST', body, key })
    assert.deepEqual(retry, data)
    assert.equal(learningHistory(sql), before)
    const journal = items(await admin(page, 'test-assignments/' + id + '/history'), 2)
    assert.deepEqual(journal.map(e => e.action), ['invalidate', 'create'])
    assert.equal(journal[0].operation_id, data.operation_id)
    assert.equal(journal[0].accepted_revision, data.revision)
    assert.equal(journal[0].reason, reason)
    assert.equal(journal[0].actor_login, 'bootstrap')
    assert.equal(sql(`SELECT o.idempotency_key FROM test_assignment_operations o
        JOIN test_assignments a ON a.id=o.assignment_id AND a.invalidated_by=o.actor_account_id
        WHERE a.id='${id}' AND o.action='invalidate' AND a.invalidated_at=o.created_at
          AND a.invalidation_reason=o.data->>'reason' AND a.revision=o.accepted_revision`), key)
    await button(dialog, 'История изменений').click()
    await dialog.getByText(reason, { exact: true }).waitFor()
}

async function checkRevocation({ portal }, { test: { id }, command, original }) {
    const panel = portal.locator('#test-result')
    // Страница с решениями оставалась открытой во время записи в Admin.
    await button(panel, 'История попыток').click()
    await panel.getByText(invalidated, { exact: true }).waitFor()
    assert.equal(await panel.getByRole('article').count(), 0)
    assert.doesNotMatch(await panel.textContent(), /Баллы|Засчитана|Разбор вопросов|История попыток|метр/)
    await messageOnly(portal, id, invalidated)
    for (const body of [{ action: 'state' }, command]) {
        const { status, data } = await request(portal, playPath(id), { method: 'POST', body })
        assert.equal(status, 200)
        assert.deepEqual(data.result, { completion_message: invalidated })
        assert.equal(data.credited_result, undefined)
        assert.equal(data.state, undefined)
        if (body === command) {
            assert.equal(data.replayed, true)
            assert.equal(data.accepted_revision, original.result.revision)
            assert.equal(data.request_id, command.request_id)
        }
    }
}

async function reassign({ page, portal, sql, person }, dialog, { card, id }, latest) {
    const before = learningHistory(sql, { startedOnly: true })
    await button(dialog, 'Открыть назначение').click()
    const assignment = page.getByRole('dialog', { name: card.name + ' — Назначение теста' })
    const label = 'Назначить повторно'
    await button(assignment, label).click()
    const prompt = page.getByRole('dialog', { name: 'Повторное назначение' })
    await prompt.getByText(/Версия 2 · .*bootstrap/).waitFor()
    const { data } = await submit(button(prompt, label), 'admin/test-assignments/' + id + '/reassign')
    assert.notEqual(data.assignment_id, id)
    assert.equal(sql(`SELECT previous_assignment_id FROM test_assignments
        WHERE id='${data.assignment_id}' AND test_version_id='${latest.id}'
          AND collaborator_id='${person.id}' AND creation_operation_id='${data.operation_id}'
          AND status='assigned' AND attempts_started=0 AND credited_attempt_id IS NULL`), id)
    await portal.reload()
    await portal.locator('#open-test-' + data.assignment_id).waitFor()
    await portal.locator('#open-result-' + id).click()
    await portal.locator('#test-result').getByText(invalidated, { exact: true }).waitFor()
    assert.equal(learningHistory(sql, { startedOnly: true }), before)
}

async function revokeAndReassign(ctx, best, latest) {
    const { sql } = ctx
    const { test, issued, original } = best
    const dialog = await openReviews(ctx, test)
    const rows = JSON.parse(learningHistory(sql))
    assert.equal(rows.statistics.length, 6)
    assert.equal(rows.results.length, 1)
    await invalidate(ctx, dialog, original.result)
    await checkRevocation(ctx, best)
    const after = await adminResult(ctx, test, issued)
    assert.equal(after.result.validity, 'invalidated')
    assert.deepEqual(after.details, original.details)
    checkFields(after.result, original.result, ['credited_attempt_id', 'finished_at', ...totals])
    const saved = JSON.parse(learningHistory(sql))
    assert.equal(saved.results, null)
    assert.equal(saved.statistics, null)
    checkFields(saved, rows, ['attempts', 'answers', 'events', 'commands'])
    await reassign(ctx, dialog, test, latest)
    console.log('Проверены чужая сессия, аннулирование при открытом разборе, повтор запросов и новая выдача')
}


async function answerCity(portal, id, city, label) {
    await portal.locator('#test-player').getByRole('radio', { name: city }).check()
    return play(await prompt(portal, label), id, 'finish')
}

async function lastAttempt(ctx) {
    const { portal, bank } = ctx
    const test = await assign(ctx, 'Зачёт последней попытки', [section([bank[0]])], {
        attempts: { limit: 2, allow_after_pass: true, result_policy: 'last' }
    })
    const { id } = test
    const first = await start(portal, id)
    const label = 'Завершить попытку'
    const passed = await answerCity(portal, id, 'Москва', label)
    assert.equal(passed.result.is_passed, true)
    const confirm = await prompt(portal, 'Повторить попытку')
    await portal.locator('#player-confirm').getByText(/Результат может ухудшиться/).waitFor()
    const second = await play(confirm, id, 'next_attempt')
    const done = await answerCity(portal, id, 'Казань', label)
    assert.equal(done.credited_result.attempt_number, 2)
    const { result, review, details } = await verify(ctx, test, [[first], [second]])
    assert.equal(result.credited_attempt_id, second.attempt_id)
    assert.equal(result.is_passed, false)
    assert.deepEqual(details.map(p => p.score_percent), [100, 0])
    assert.equal(review[0].is_correct, false)
    assert.equal(review[0].answer.option_id, bank[0].data.answers[1].id)
    console.log('При правиле last засчитана вторая попытка с ухудшением результата')
    return test
}

async function access(ctx) {
    const { portal, bank } = ctx
    const [choice] = bank
    const feedback = choice.data.feedback
    for (const [name, results, city, passed] of [
        ['Сводка без разбора', {}, 'Москва', true],
        ['Только обратная связь', { show_feedback: true }, 'Казань', false],
        ['Только решения', { show_correct_answers: true }, 'Москва', true],
        ['Диагностика', fullReview, 'Москва', null],
        ['Скрытый результат', { ...fullReview, show_result: false }, 'Москва', true]
    ]) {
        const diagnostic = passed === null
        const test = await assign(ctx, name, [section([choice])], {
            results, passing_mode: diagnostic ? 'none' : 'points'
        }, { passing_points: diagnostic ? null : 1 })
        const settings = test.card.data.results
        assert.equal(settings.show_result, results.show_result ?? true)
        assert.equal(settings.show_correct_answers, results.show_correct_answers ?? false)
        assert.equal(settings.show_feedback, results.show_feedback ?? false)
        const first = await start(portal, test.id)
        const done = await answerCity(portal, test.id, city, 'Завершить тест')
        assert.equal(done.status, 'completed')
        const { result, review } = await verify(ctx, test, [[first]])
        assert.equal(result.is_passed, passed)
        assert.equal(result.score, passed === false ? 0 : 1)
        await button(portal.locator('#test-player'), 'Посмотреть результат').click()
        const panel = portal.locator('#test-result')
        await panel.getByText(message, { exact: true }).waitFor()
        if (results.show_result === false) {
            assert.deepEqual(done.result, { completion_message: message })
            assert.equal(done.credited_result, undefined)
            assert.doesNotMatch(await panel.textContent(), /Баллы|Засчитана|Разбор вопросов|История попыток/)
            continue
        }
        if (diagnostic) {
            await panel.getByText(/Диагностический тест/).waitFor()
            assert.equal(Object.hasOwn(done.result, 'is_passed'), false)
            assert.doesNotMatch(await panel.textContent(), /Тест (не )?пройден/)
        }
        if (!results.show_correct_answers && !results.show_feedback) {
            await button(panel, 'История попыток').waitFor()
            assert.doesNotMatch(await panel.textContent(), /Разбор вопросов|Разобрать вопросы раздела/)
            continue
        }
        await button(panel, 'Разбор вопросов').click()
        const article = panel.getByRole('article')
        await article.getByText(choice.content).waitFor()
        const [q] = review
        if (!results.show_correct_answers) {
            assert.equal(q.feedback, feedback.incorrect)
            assert.deepEqual(await article.locator('dt').allTextContents(), ['Обратная связь'])
            await article.getByText(feedback.incorrect).waitFor()
        } else {
            assert.deepEqual(q.correct_answers, [{ option_id: choice.data.answers[0].id }])
            await article.getByText('Правильный ответ', { exact: true }).waitFor()
            if (!results.show_feedback) {
                assert.doesNotMatch(await article.textContent(), /Объяснение|Обратная связь|Разбор решения/)
            } else {
                await article.getByText(feedback.explanation).waitFor()
            }
        }
    }
    console.log('Проверены успех и неудача, диагностика, скрытая сводка, раздельный показ решений и отзывов')
}


async function randomVariants(ctx) {
    const { portal, bank } = ctx
    const part = section(bank, 1, {
        selection_mode: 'random', selection_count: 3, order_mode: 'random'
    })
    // Повтор той же тройки допустим. Не требуем различия именно первых двух
    // выборок и не подменяем генератор. Сравниваем состав независимо от порядка.
    const limit = 12
    const test = await assign(ctx, 'Случайная выборка', [part], {
        attempts: { limit, reselect_questions: true, result_policy: 'best' }
    })
    const { id } = test
    const view = portal.locator('#test-player')
    const issued = []
    const sets = new Set()
    while (issued.length < limit) {
        const first = issued.length ? await play(button(view, 'Повторить попытку'), id, 'next_attempt')
            : await start(portal, id)
        const run = [first]
        assert.equal(first.state.questions_count, 3)
        for (let n = 1; n < 3; n++) run.push(await play(button(view, 'Пропустить'), id, 'move'))
        const ids = run.map(r => r.state.question.item_id)
        assert.equal(new Set(ids).size, 3)
        assert.ok(ids.every(id => part.items.some(item => item.id === id)))
        sets.add(ids.sort().join(','))
        issued.push(run)
        const done = await play(await prompt(portal, 'Завершить попытку'), id, 'finish')
        if (sets.size > 1) {
            if (!done.assignment.is_final) {
                await play(await prompt(portal, 'Завершить назначение'), id, 'finalize')
            }
            break
        }
    }
    assert.ok(sets.size > 1, 'Все случайные выборки совпали')
    const { result, review } = await verify(ctx, test, issued)
    assert.equal(result.credited_attempt_number, 1)
    assert.deepEqual(review.map(q => q.item_id), issued[0].map(r => r.state.question.item_id))
    console.log('Проверены разные случайные выборки, порядок выдачи и разбор только засчитанного варианта')
    return { test, issued }
}

async function timers(ctx) {
    const { page, portal, bank } = ctx
    const [input] = questionExamples()
    const timed = await create(page, 'questions', {
        ...input, code: null, title: 'На время', data: extendedQuestionData(input, 1)
    })
    const test = await assign(ctx, 'Истечение времени', [
        section([timed], 1, { time_limit_seconds: 4 }), section([bank[1]], 2)
    ], {}, { time_limit_seconds: 8 })
    const view = portal.locator('#test-player')
    // Ждём автоматических сверок настоящего Portal по часам Go API.
    // На границе может прийти и ранний state без смены раздела.
    const first = await start(portal, test.id)
    const nextSection = portal.waitForResponse(async response => {
        if (!response.url().endsWith('/api/' + playPath(test.id)) ||
            response.request().postDataJSON().action !== 'state') return false
        assert.equal(response.status(), 200)
        return (await response.json()).state?.section_number === 2
    })
    await view.getByText('Время ответа истекло.', { exact: true }).waitFor()
    const second = await (await nextSection).json()
    assert.equal(second.test_deadline, first.test_deadline)
    await view.getByText(bank[1].content).waitFor()
    await view.getByText('Назначение завершено', { exact: true }).waitFor()
    const { result, details: [attempt] } = await verify(ctx, test, [[first, second]])
    assert.equal(result.finish_reason, 'timeout')
    assert.equal(result.finished_at, first.test_deadline)
    assert.equal(result.score, 0)
    assert.equal(result.is_passed, false)
    assert.equal(attempt.duration_seconds, 8)
    const [a, b] = attempt.sections
    assert.equal(a.finish_reason, 'timeout')
    assert.equal(a.finished_at, first.section_deadline)
    assert.equal(a.duration_seconds, 4)
    assert.equal(b.started_at, a.finished_at)
    assert.equal(b.finished_at, first.test_deadline)
    assert.equal(b.finish_reason, 'timeout')
    const [question, other] = attempt.questions
    assert.equal(question.question_deadline, first.question_deadline)
    assert.equal(question.time_expired, true)
    assert.equal(other.time_expired, false)
    assert.ok(attempt.questions.every(q => q.answer === null && !q.events.length))
    console.log('Проверены сроки вопроса, раздела и теста по времени сервера')
}


function prepareQuestion(question) {
    if (question.type === 'multiple_response') question.data.settings.shuffle_answers = true
    if (question.type === 'gap_fill' || question.type === 'multiple_choice') {
        question.data = extendedQuestionData(question, null)
        question.data.settings.max_attempts = 1
    }
    if (question.type === 'match_item') {
        question.data.answers[1].left.text = 'Париж'
        question.data.answers[1].right.text = 'Франция'
    }
}

export { assign, prepareQuestion, bestOfTwo, lastAttempt, randomVariants }

async function results(ctx) {
    const bank = await prepareBank(ctx.page, prepareQuestion)
    const person = await employee(ctx.page, 'Соколова', 'sokolova')
    const portal = await ctx.signInPortal(person.login, person.password)
    const scenario = { ...ctx, bank, person, portal }
    const best = await bestOfTwo(scenario)
    const latest = await changeSources(scenario, best)
    await revokeAndReassign(scenario, best, latest)
    await lastAttempt(scenario)
    await access(scenario)
    await randomVariants(scenario)
    await timers(scenario)
    console.log('PASS Firefox E2E: результаты Admin и Portal, протоколы и сохранность истории в PostgreSQL')
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
    await runAdminE2E(results, { withPortal: true })
}
