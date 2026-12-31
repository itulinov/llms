// Из корня проекта на отдельном стенде PostgreSQL 17 из README.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { button, runAdminE2E } from './admin-e2e.mjs'
import {
    admin, cancelAssignment, changeQuestion, create, deadline, extendAssignment,
    learningHistory, prepareBank, publishTest, request, section, submit
} from './test-e2e-helpers.mjs'

const assignedTitle = 'Проверка знаний'
const openTitle = 'Столицы'
const playPath = id => 'portal/test-assignments/' + id + '/play'

async function employee(page, lastname, login) {
    const password = randomUUID()
    const { id } = await create(page, 'collaborators', { lastname, login, portal_password: password })
    return { id, lastname, login, password }
}

function versionFields(version) {
    return {
        test_id: version.test_id, test_version_id: version.id,
        expected_published_version: version.version
    }
}

async function prepareIndividual(page, person, bank) {
    const org = await create(page, 'orgs', { name: 'Университет' })
    const unit = await create(page, 'subdivisions', { name: 'Кафедра', org_id: org.id })
    const job = await create(page, 'positions', {
        name: 'Лектор', subdivision_id: unit.id, collaborator_id: person.id, status: 'active'
    })
    const first = section(bank.slice(0, 3), 1, { time_limit_seconds: 600 })
    first.items[1].max_answer_attempts = 2
    const card = await create(page, 'tests', {
        name: assignedTitle, status: 'active', access_mode: 'assigned', passing_percent: 100,
        time_limit_seconds: 1200, sections: [first, section(bank.slice(3), 2)],
        data: {
            schema_version: 2, passing_mode: 'percent', instructions: 'Ответьте на шесть вопросов.',
            navigation: { mode: 'free', allow_skip: false }
        }
    })
    const version = await publishTest(page, card)
    const receipt = await create(page, 'test-assignments', {
        ...versionFields(version), collaborator_id: person.id
    }, randomUUID())
    return { id: receipt.assignment_id, version, card, job, unit, org }
}

async function replaceQuestion({ page, sql }, { job, unit, card }, question) {
    const data = structuredClone(question.data)
    data.answers[0].text = 'килограмм'
    data.answers[1].text = 'кг'
    const changed = await changeQuestion(page, question, {
        data, content: 'Назовите основную единицу массы в СИ.', default_points: 10
    })
    const latest = await publishTest(page, await admin(page, 'tests/' + card.id))
    assert.equal(latest.version, 2)
    const item = JSON.parse(sql(`SELECT data #> '{sections,0,items,2}' FROM test_versions
        WHERE id = '${latest.id}'`))
    assert.equal(item.question_revision, changed.revision)
    assert.equal(item.question.content, changed.content)
    assert.equal(item.effective_points, 10)
    await admin(page, 'positions/' + job.id, { method: 'PUT', body: {
        name: 'Доцент', subdivision_id: unit.id, updated_at: job.updated_at
    } })
}

// Подписываемся до щелчка. На конфликт запись и автоматический state
// могут прийти подряд, а при возврате на вкладку возможна фоновая сверка.
function responseFor(page, id, action) {
    return page.waitForResponse(r => r.url().endsWith('/api/' + playPath(id)) &&
        r.request().method() === 'POST' && r.request().postDataJSON().action === action)
}

async function play(control, id, action, conflict = false) {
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

async function prompt(page, label) {
    await button(page.locator('#test-player'), label).click()
    return button(page.locator('#player-confirm'), label)
}

async function openInstruction(page, id, name, resume = false) {
    await page.getByText('Всего тестов — 1', { exact: true }).waitFor()
    const card = page.getByRole('article', { name, exact: true })
    await card.getByText(resume ? 'В процессе' : 'Доступен', { exact: true }).waitFor()
    assert.equal(await button(card, 'Открыть инструкцию').getAttribute('id'), 'open-test-' + id)
    await button(card, 'Открыть инструкцию').click()
    await button(page, resume ? 'Продолжить тест' : 'Начать тест').waitFor()
    await card.getByText('Версия 1', { exact: true }).waitFor()
}

function history(sql, id, actions) {
    const rows = JSON.parse(learningHistory(sql))
    const assignment = rows.assignments.find(a => a.id === id)
    const attempts = rows.attempts.filter(p => p.assignment_id === id)
        .sort((a, b) => a.attempt_number - b.attempt_number)
    const answers = rows.answers.filter(q => q.assignment_id === id).sort((a, b) => a.position - b.position)
    const events = rows.events.filter(e => answers.some(q => q.id === e.assignment_answer_id))
        .sort((a, b) => a.sequence_number - b.sequence_number)
    const commands = rows.commands.filter(c => c.assignment_id === id)
        .sort((a, b) => a.accepted_revision - b.accepted_revision)
    assert.deepEqual(commands.map(c => c.action), actions)
    assert.equal(new Set(commands.map(c => c.accepted_revision)).size, actions.length)
    assert.equal(attempts.length, assignment.attempts_started)
    assert.ok(events.every(e => e.event_type === 'submitted'))
    assert.equal(answers.length, attempts.reduce((n, p) => n + p.issued_count, 0))
    let index = -1
    for (const c of commands) {
        if (c.action === 'start' || c.action === 'next_attempt') index++
        assert.equal(c.attempt_id, c.action === 'finalize' ? null : attempts[index].id)
    }
    assert.equal(index + 1, attempts.length)
    return { assignment, attempts, answers, events, commands, result: rows.results?.find(r => r.id === id) }
}

async function interrupt({ sql, signInPortal }, person, id) {
    const page = await signInPortal(person.login, person.password)
    const view = page.locator('#test-player')
    await openInstruction(page, id, assignedTitle)
    await page.getByText('Ответьте на шесть вопросов.').waitFor()
    assert.equal(sql('SELECT count(*) FROM test_assignment_attempts'), '0')
    const start = await play(button(page, 'Начать тест'), id, 'start')
    await view.getByRole('radio', { name: 'Москва' }).check()
    await play(button(view, 'Далее'), id, 'move')
    const tab = await page.context().newPage()
    await tab.goto(page.url())
    await openInstruction(tab, id, assignedTitle, true)
    await play(button(tab, 'Продолжить тест'), id, 'state')
    const draft = tab.locator('#test-player')
    await draft.getByRole('checkbox', { name: '4' }).check()
    await view.getByRole('checkbox', { name: '2' }).check()
    const saved = await play(button(view, 'Ответить'), id, 'attempt')
    assert.equal(saved.attempt_id, start.attempt_id)
    assert.equal(saved.state.position, 2)
    assert.equal(saved.state.attempts_used, 1)
    await view.getByText(/Отправлено ответов — 1 из 2/).waitFor()
    assert.ok(await button(view, 'Ответить').isDisabled())

    // Вторая вкладка осталась на том же вопросе с другим локальным вводом.
    // Даже после получения новой revision выбор ответа не расходует отправку.
    const before = learningHistory(sql)
    await tab.evaluate(() => window.dispatchEvent(new Event('online')))
    const load = button(draft, 'Загрузить сохранённый ответ')
    await load.waitFor()
    assert.ok(await draft.getByRole('checkbox', { name: '4' }).isChecked())
    assert.ok(await draft.locator('nav').evaluate(node => node.inert))
    await load.click()
    await draft.getByText(/Отправлено ответов — 1 из 2/).waitFor()
    assert.ok(await draft.getByRole('checkbox', { name: '2' }).isChecked())
    assert.ok(!await draft.getByRole('checkbox', { name: '4' }).isChecked())
    assert.ok(await button(draft, 'Ответить').isDisabled())
    assert.equal(learningHistory(sql), before)
    await tab.close()

    await view.getByRole('checkbox', { name: '3' }).check()
    const exit = await prompt(page, 'Выйти из теста')
    await page.getByText(/Неотправленные изменения ответа будут потеряны/).waitFor()
    await exit.click()
    await page.getByText('В процессе', { exact: true }).waitFor()
    await page.reload()
    await page.getByText('В процессе', { exact: true }).waitFor()
    await button(page, 'Выйти').click()
    await button(page, 'Войти').waitFor()
    await page.context().close()
    return saved
}

async function resume({ sql, signInPortal }, person, id, saved, progress) {
    const page = await signInPortal(person.login, person.password)
    const view = page.locator('#test-player')
    await openInstruction(page, id, assignedTitle, true)
    const restored = await play(button(page, 'Продолжить тест'), id, 'state')
    assert.equal(restored.attempt_id, saved.attempt_id)
    assert.equal(restored.revision, saved.revision)
    assert.deepEqual(restored.state, saved.state)
    assert.equal(restored.test_deadline, saved.test_deadline)
    assert.equal(restored.section_deadline, saved.section_deadline)
    assert.equal(sql(`SELECT current_position FROM test_assignment_attempts
        WHERE id = '${restored.attempt_id}'`), '2')
    assert.equal(learningHistory(sql), progress)
    await button(view, 'Позиция 1, есть ответ').waitFor()
    const checked = await view.locator('input:checked').evaluateAll(nodes => nodes.map(n => n.value))
    assert.deepEqual(checked, saved.state.answer.option_ids)
    assert.ok(await button(view, 'Ответить').isDisabled())
    await view.getByRole('checkbox', { name: '4' }).check()
    assert.ok(await button(view, 'Ответить').isEnabled())
    const accepted = await play(button(view, 'Ответить'), id, 'attempt')
    assert.equal(accepted.state.answer_locked, true)
    await view.getByText('Ответ изменить нельзя.').waitFor()
    await play(button(view, 'Далее'), id, 'move')
    return page
}

async function finishQuestions(page, id, bank) {
    const view = page.locator('#test-player')
    await view.getByRole('heading', { name: bank[2].content }).waitFor()
    await view.getByLabel('Текстовый ответ').fill('метр')
    await play(await prompt(page, 'Завершить раздел'), id, 'move')
    await view.getByLabel('Числовой ответ').fill('0,333333')
    await play(button(view, 'Далее'), id, 'move')
    for (const { left, right } of bank[4].data.answers) {
        await view.getByRole('combobox', { name: left.text }).selectOption(right.id)
    }
    await play(button(view, 'Далее'), id, 'move')
    const up = button(view, 'Переместить вверх «Минута»')
    if (await up.isEnabled()) await up.click()
    await view.getByLabel('Подтверждаю порядок').check()
    const done = await play(await prompt(page, 'Завершить тест'), id, 'finish')
    assert.equal(done.status, 'completed')
    assert.equal(done.result.score_percent, 100)
    assert.equal(done.result.is_passed, true)
    await view.getByText('Назначение завершено').waitFor()
    await view.getByText('100,00 %').waitFor()
    await button(view, 'Вернуться к списку').click()
    await page.getByText('Завершён', { exact: true }).waitFor()
}

function checkIndividual(sql, person, { id, version, job, org, unit }, bank, saved) {
    const { assignment: a, attempts, answers, events, result } = history(sql, id,
        ['start', 'move', 'attempt', 'attempt', 'move', 'move', 'move', 'move', 'finish'])
    assert.equal(a.test_version_id, version.id)
    assert.equal(a.collaborator_id, person.id)
    assert.equal(a.collaborator_fullname, person.lastname)
    assert.deepEqual([a.org_id, a.org_name, a.subdivision_id, a.subdivision_name, a.position_id, a.position_name],
        [org.id, org.name, unit.id, unit.name, job.id, 'Лектор'])
    assert.equal(sql(`SELECT name FROM positions WHERE id = '${job.id}'`), 'Доцент')
    assert.equal(attempts.length, 1)
    assert.equal(attempts[0].id, saved.attempt_id)
    assert.equal(attempts[0].status, 'completed')
    assert.equal(attempts[0].data.results.length, 2)
    assert.equal(result.credited_attempt_id, saved.attempt_id)
    assert.equal(result.score, bank.reduce((sum, q) => sum + q.default_points, 0))
    assert.equal(result.score_percent, 100)
    const [choice, multiple, , , match, order] = bank.map(q => q.data.answers)
    const expected = [
        { option_id: choice.find(o => o.is_correct).id },
        { option_ids: multiple.filter(o => o.is_correct).map(o => o.id) },
        { text: 'метр' }, { value: 0.333333 },
        { pairs: match.map(o => ({ left_id: o.left.id, right_id: o.right.id })) },
        { ordered_ids: order.toSorted((a, b) => a.correct_order - b.correct_order).map(o => o.id) }
    ]
    assert.equal(answers.length, 6)
    assert.equal(events.length, 7)
    assert.deepEqual(answers[1].data.option_ids, saved.state.question.options.map(o => o.id))
    for (const [i, row] of answers.entries()) {
        assert.equal(row.question_id, bank[i].id)
        assert.equal(row.question_revision, bank[i].revision)
        assert.deepEqual(row.answer, { schema_version: 1, ...expected[i] })
        assert.equal(row.score, bank[i].default_points)
        assert.equal(row.is_correct, true)
        const log = events.filter(e => e.assignment_answer_id === row.id)
        assert.equal(log.length, i === 1 ? 2 : 1)
        assert.deepEqual(log.at(-1).answer, row.answer)
        assert.equal(log.at(-1).score, row.score)
        if (i === 1) {
            assert.deepEqual(log.map(e => e.attempt_number), [1, 2])
            assert.deepEqual(log[0].answer, { schema_version: 1, ...saved.state.answer })
            assert.equal(log[0].is_correct, false)
        }
    }
}

async function individual(ctx, person, bank) {
    const { page, sql, restartAPI } = ctx
    const test = await prepareIndividual(page, person, bank)
    const snapshot = () => sql(`SELECT to_jsonb(v) FROM test_versions v WHERE id = '${test.version.id}'`)
    const original = snapshot()
    const saved = await interrupt(ctx, person, test.id)
    const progress = learningHistory(sql)
    await replaceQuestion(ctx, test, bank[2])
    await restartAPI()
    const portal = await resume(ctx, person, test.id, saved, progress)
    await finishQuestions(portal, test.id, bank)
    assert.equal(snapshot(), original)
    checkIndividual(sql, person, test, bank, saved)
    console.log('Проверены шесть редакторов, повторный вход, перезапуск API, публикация и кадровый снимок')
    return portal
}

async function prepareBulk(page, sql, question, people) {
    const part = section([question])
    part.items[0].max_answer_attempts = 2
    const card = await create(page, 'tests', {
        name: openTitle, status: 'active', access_mode: 'open', passing_points: 1, sections: [part],
        data: {
            schema_version: 2, passing_mode: 'points', navigation: { allow_skip: false },
            attempts: { limit: 3, allow_after_pass: true, interval_seconds: 1, result_policy: 'best' }
        }
    })
    const version = await publishTest(page, card)
    const due = await deadline(page, 2)
    const body = {
        ...versionFields(version), due_at: due.utc,
        collaborator_ids: people.map(p => p.id)
    }
    const preview = await admin(page, 'test-assignments/bulk-preview', { method: 'POST', body })
    assert.equal(preview.counts.recipients, people.length)
    const bulk = await create(page, 'test-assignments/bulk', {
        ...body, preview_revision: preview.preview_revision, expected_count: people.length
    }, randomUUID())
    assert.equal(bulk.created_count, people.length)
    const rows = JSON.parse(sql(`SELECT jsonb_agg(a) FROM test_assignments a
        WHERE creation_operation_id = '${bulk.operation_id}'`))
    assert.equal(rows.length, people.length)
    const ids = people.map(person => {
        const row = rows.find(a => a.collaborator_id === person.id)
        assert.equal(row.test_version_id, version.id)
        assert.equal(row.status, 'assigned')
        return row.id
    })
    return { version, due, ids }
}

async function answer(page, id, city) {
    const view = page.locator('#test-player')
    await view.getByRole('radio', { name: city }).check()
    const data = await play(button(view, 'Ответить'), id, 'attempt')
    await view.getByText(/Отправлено ответов — 1 из 2/).waitFor()
    return data
}

async function finish(page, id, conflict = false) {
    return play(await prompt(page, 'Завершить попытку'), id, 'finish', conflict)
}

async function finalize(page, id) {
    const done = await play(await prompt(page, 'Завершить назначение'), id, 'finalize')
    assert.equal(done.status, 'completed')
    assert.equal(done.assignment.is_final, true)
    await page.getByText('Назначение завершено', { exact: true }).waitFor()
    await page.getByText('Засчитана попытка 1', { exact: true }).waitFor()
    return done
}

async function selfAssignment(page, sql, version) {
    await button(page, 'Назначить себе тест').click()
    await page.getByRole('button').filter({ hasText: openTitle }).click()
    const { data } = await submit(button(page, 'Подтвердить назначение'),
        'portal/tests/' + version.test_id + '/self-assign')
    const id = data.assignment_id
    await button(page, 'Открыть инструкцию').click()
    const start = button(page, 'Начать тест')
    await start.waitFor()
    assert.equal(sql(`SELECT count(*) FROM test_assignments a
        WHERE id = '${id}' AND test_version_id = '${version.id}' AND source_type = 'self'
          AND status = 'assigned' AND attempts_started = 0 AND started_at IS NULL
          AND NOT EXISTS (SELECT FROM test_assignment_attempts WHERE assignment_id = a.id)`), '1')
    const first = await play(start, id, 'start')
    await answer(page, id, 'Москва')
    const passed = await finish(page, id)
    assert.equal(passed.result.is_passed, true)
    assert.equal(passed.assignment.can_start_next, false)
    assert.equal(Date.parse(passed.assignment.next_attempt_at) - Date.parse(passed.server_time), 1000)

    // Кнопку открывает сверка с сервером по истечении настоящего интервала.
    const view = page.locator('#test-player')
    const second = await play(button(view, 'Повторить попытку'), id, 'next_attempt')
    assert.notEqual(second.attempt_id, first.attempt_id)
    assert.equal(second.assignment.attempt_number, 2)
    assert.equal(second.state.answer, null)
    await view.getByText('Попытка 2 из 3').waitFor()
    assert.equal(await view.getByRole('radio', { checked: true }).count(), 0)
    await answer(page, id, 'Казань')
    const last = await finish(page, id)
    assert.equal(last.result.is_passed, false)
    assert.equal(last.assignment.attempts_remaining, 1)
    assert.deepEqual(last.credited_result, passed.credited_result)
    await view.getByText('Последняя попытка 2').waitFor()
    await button(view, 'Повторить попытку').waitFor()
    const done = await finalize(page, id)
    assert.deepEqual(done.credited_result, passed.credited_result)
    const { attempts, answers, events, result } = history(sql, id,
        ['start', 'attempt', 'finish', 'next_attempt', 'attempt', 'finish', 'finalize'])
    assert.deepEqual(attempts.map(p => p.id), [first.attempt_id, second.attempt_id])
    assert.deepEqual(attempts.map(p => p.score_percent), [100, 0])
    assert.equal(answers.length, 2)
    assert.equal(events.length, 2)
    assert.equal(result.credited_attempt_id, first.attempt_id)
    assert.equal(result.score_percent, 100)
    await button(view, 'Вернуться к списку').click()
    await page.getByRole('article', { name: openTitle }).getByText('Завершён').waitFor()
    console.log('Проверены самостоятельное назначение, интервал, зачёт лучшей попытки и отказ от третьей')
}

async function startBulk({ signInPortal }, person, id) {
    const page = await signInPortal(person.login, person.password)
    await openInstruction(page, id, openTitle)
    const start = await play(button(page, 'Начать тест'), id, 'start')
    return { page, start }
}

async function twoTabs(ctx, person, id) {
    const { sql } = ctx
    const { page, start } = await startBulk(ctx, person, id)
    const tab = await page.context().newPage()
    await tab.goto(page.url())
    await openInstruction(tab, id, openTitle, true)
    const second = await play(button(tab, 'Продолжить тест'), id, 'state')
    assert.equal(second.attempt_id, start.attempt_id)
    assert.equal(second.revision, start.revision)
    assert.deepEqual(second.state, start.state)

    const view = tab.locator('#test-player')
    await view.getByRole('radio', { name: 'Казань' }).check()
    const accepted = await answer(page, id, 'Москва')
    const beforeConflict = learningHistory(sql)
    const current = await play(button(view, 'Ответить'), id, 'attempt', true)
    assert.equal(current.revision, accepted.revision)
    assert.deepEqual(current.state, accepted.state)
    await view.getByRole('alert').getByText('Состояние назначения изменилось.').waitFor()
    const choice = view.getByRole('radio', { name: 'Москва' })
    assert.ok(await choice.isChecked())
    assert.ok(await choice.isDisabled())
    assert.equal(learningHistory(sql), beforeConflict)

    // Отбрасываем тело ответа реального POST. До повтора UUID команды и
    // результат сверяем по БД, затем получаем подтверждение в другой вкладке.
    const body = {
        action: 'finish', request_id: randomUUID(), expected_revision: current.revision,
        attempt_id: current.attempt_id, item_id: current.state.question.item_id, answer: null
    }
    const command = { method: 'POST', body }
    const path = playPath(id)
    assert.deepEqual(await request(tab, path, { ...command, discard: true }), { status: 200 })
    const beforeRetry = learningHistory(sql)
    const { commands, answers, events, attempts } = history(sql, id, ['start', 'attempt', 'finish'])
    assert.equal(commands[2].request_id, body.request_id)
    assert.equal(commands[2].accepted_revision, current.revision + 1)
    assert.equal(attempts[0].status, 'completed')
    assert.equal(answers.length, 1)
    assert.equal(events.length, 1)
    assert.deepEqual(events[0].answer, { schema_version: 1, ...accepted.state.answer })
    const retry = await request(page, path, command)
    assert.equal(retry.status, 200)
    assert.equal(retry.data.request_id, body.request_id)
    assert.equal(retry.data.replayed, true)
    assert.equal(retry.data.accepted_revision, commands[2].accepted_revision)
    assert.equal(retry.data.accepted_attempt_id, start.attempt_id)
    assert.equal(retry.data.result.score_percent, 100)
    assert.equal(learningHistory(sql), beforeRetry)

    await tab.reload()
    await button(tab, 'Открыть инструкцию').click()
    const restored = await play(button(tab, 'Открыть итоги попытки'), id, 'state')
    assert.deepEqual(restored.result, retry.data.result)
    await button(view, 'Повторить попытку').waitFor()
    await finalize(tab, id)
    const { result } = history(sql, id, ['start', 'attempt', 'finish', 'finalize'])
    assert.equal(result.credited_attempt_id, start.attempt_id)
    await page.context().close()
    console.log('Проверены массовая выдача, конфликт вкладок, потеря подтверждения и повтор без дубликатов')
}

async function checkTimer(view, receipt) {
    const text = await view.getByRole('timer').innerText()
    assert.match(text, /^Тест \d+:\d\d:\d\d$/)
    const [hours, minutes, seconds] = text.slice(5).split(':').map(Number)
    const remaining = (Date.parse(receipt.test_deadline) - Date.parse(receipt.server_time)) / 1000
    // Учитываем задержку запроса и округление секунд в интерфейсе.
    assert.ok(Math.abs(hours * 3600 + minutes * 60 + seconds - remaining) < 10, text)
}

async function manage(ctx, person, id, due) {
    const { page: adminPage, sql } = ctx
    const { page, start } = await startBulk(ctx, person, id)
    assert.equal(Date.parse(start.test_deadline), Date.parse(due.utc))
    const saved = await answer(page, id, 'Москва')
    const view = page.locator('#test-player')
    await checkTimer(view, saved)

    await button(adminPage, 'Тестирование').click()
    await button(adminPage, 'Назначения').click()
    const record = adminPage.getByRole('row', { name: person.lastname, exact: true })
    assert.equal(await record.getAttribute('data-record-id'), id)
    await record.dblclick()
    const card = adminPage.getByRole('dialog', { name: openTitle + ' — Назначение теста' })
    const later = await deadline(adminPage, 4)
    const extended = await extendAssignment(card, id, later)
    assert.equal(extended.body.revision, saved.revision)
    // Обе команды finish исходят из открытого проигрывателя со старой
    // редакцией. После 409 новая дата и отмена должны прийти через state.
    const updated = await finish(page, id, true)
    assert.equal(updated.revision, extended.data.revision)
    assert.equal(updated.attempt_id, start.attempt_id)
    assert.deepEqual(updated.state.answer, saved.state.answer)
    assert.equal(Date.parse(updated.test_deadline), Date.parse(later.utc))
    await view.getByRole('alert').getByText('Состояние назначения изменилось.').waitFor()
    await checkTimer(view, updated)

    const cancelled = await cancelAssignment(card, id, 'Отмена во время прохождения')
    assert.equal(cancelled.body.revision, updated.revision)
    const closed = await finish(page, id, true)
    assert.equal(closed.revision, cancelled.data.revision)
    assert.equal(closed.status, 'cancelled')
    assert.equal(closed.state, undefined)
    await view.waitFor({ state: 'hidden' })
    await page.getByText('Отменён', { exact: true }).waitFor()
    await button(page, 'Вернуться к списку').click()
    const row = page.getByRole('article', { name: openTitle })
    await row.getByText('Отменён', { exact: true }).waitFor()
    assert.equal(await button(row, 'Открыть инструкцию').count(), 0)
    const { assignment, attempts, answers, events, result } = history(sql, id, ['start', 'attempt'])
    assert.equal(assignment.status, 'cancelled')
    assert.equal(assignment.credited_attempt_id, null)
    assert.equal(result, undefined)
    assert.equal(attempts[0].id, start.attempt_id)
    assert.equal(attempts[0].status, 'cancelled')
    assert.equal(attempts[0].score, null)
    assert.equal(Date.parse(attempts[0].effective_due_at), Date.parse(later.utc))
    assert.deepEqual(answers[0].answer, { schema_version: 1, ...saved.state.answer })
    assert.equal(events.length, 1)
    assert.deepEqual(events[0].answer, answers[0].answer)
    console.log('Проверены продление и отмена из Admin при открытом проигрывателе Portal')
}

await runAdminE2E(async ctx => {
    const bank = await prepareBank(ctx.page, question => {
        if (question.type === 'multiple_response') question.data.settings.shuffle_answers = true
        if (question.type === 'match_item') {
            question.data.answers[1].left.text = 'Париж'
            question.data.answers[1].right.text = 'Франция'
        }
    })
    const person = await employee(ctx.page, 'Андреев', 'andreev')
    const portal = await individual(ctx, person, bank)
    const second = await employee(ctx.page, 'Белова', 'belova')
    const third = await employee(ctx.page, 'Волков', 'volkov')
    const bulk = await prepareBulk(ctx.page, ctx.sql, bank[0], [second, third])
    await selfAssignment(portal, ctx.sql, bulk.version)
    await twoTabs(ctx, second, bulk.ids[0])
    await manage(ctx, third, bulk.ids[1], bulk.due)
    console.log('PASS Firefox E2E: прохождение через Portal, восстановление и сверка с PostgreSQL')
}, { withPortal: true })
