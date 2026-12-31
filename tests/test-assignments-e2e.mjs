// Из корня проекта на отдельном стенде PostgreSQL 17 из README.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { button, runAdminE2E } from './admin-e2e.mjs'
import { admin, changeQuestion, create, learningHistory, request, submit } from './test-e2e-helpers.mjs'
import { questionExamples } from './test-publication-fixtures.mjs'

const title = 'Проверка знаний по географии'
const base = 'admin/test-assignments'
const reason = 'Перевод в другое подразделение'

function dialog(page, name) {
    return page.getByRole('dialog', { name, exact: true })
}

function row(scope, name) {
    return scope.getByRole('row', { name, exact: true })
}

async function close(card) {
    await button(card, 'Закрыть карточку').click()
    await card.waitFor({ state: 'hidden' })
}

async function personnel(page) {
    async function employee(lastname, login, extra) {
        const { id } = await create(page, 'collaborators', { lastname, login, ...extra })
        return { id, lastname, login }
    }
    const individual = await employee('Андреев', 'andreev')
    const secondary = await employee('Белова', 'belova')
    const direct = await employee('Волков', 'volkov')
    const dismissed = await employee('Голубев', 'golubev', { is_dismiss: true })
    const password = randomUUID()
    const self = await employee('Денисова', 'denisova', { portal_password: password })

    const org = await create(page, 'orgs', { name: 'Университет' })
    const root = await create(page, 'subdivisions', { name: 'Факультет', org_id: org.id })
    const branch = await create(page, 'subdivisions', {
        name: 'Кафедра', org_id: org.id, parent_id: root.id
    })
    const other = await create(page, 'orgs', { name: 'Издательство' })
    const office = await create(page, 'subdivisions', { name: 'Редакция', org_id: other.id })
    const common = await create(page, 'position_commons', { name: 'Преподаватель' })
    function job(person, name, subdivision, type) {
        return create(page, 'positions', {
            name, collaborator_id: person.id, subdivision_id: subdivision.id,
            position_common_id: type?.id, status: 'active'
        })
    }
    // Основная должность Беловой вне выборки. Включить её можно только
    // по дополнительному закреплению на дочерней кафедре.
    const primary = await job(secondary, 'Редактор', office)
    const extra = await job(secondary, 'Лектор', branch)
    const position = await job(direct, 'Доцент', branch, common)
    await job(individual, 'Декан', root)
    await job(dismissed, 'Методист', root)
    return { individual, secondary, direct, dismissed, self, password,
        org, root, common, position, primary, extra }
}

function checkOperation(sql, { key, data }, action, employee) {
    const op = JSON.parse(sql(`SELECT to_jsonb(o) FROM test_assignment_operations o
        WHERE idempotency_key = '${key}'`))
    assert.equal(op.id, data.operation_id)
    assert.equal(op.action, action)
    assert.equal(op.actor_account_id, employee ? null : sql('SELECT id FROM accounts'))
    assert.equal(op.actor_collaborator_id, employee?.id ?? null)
    assert.equal(op.actor_login, employee?.login ?? 'bootstrap')
    assert.equal(op.assignment_id, data.assignment_id ?? null)
    assert.equal(op.accepted_revision, data.revision ?? null)
    const created = ['create', 'self_assign', 'reassign'].includes(action)
    assert.equal(op.created_count, data.created_count ?? (created ? 1 : 0))
    return op.data
}

async function publish(card, sql, test, number) {
    const page = card.page()
    await button(card, 'Опубликовать').click()
    const confirm = dialog(page, 'Опубликовать версию ' + number + '?')
    const { data } = await submit(button(confirm, 'Опубликовать'), 'admin/tests/' + test.id + '/publish')
    await card.getByText('Опубликована версия ' + number).waitFor()
    const version = JSON.parse(sql(`SELECT to_jsonb(v) FROM test_versions v WHERE version = ${number}`))
    assert.equal(version.id, data.id)
    assert.equal(version.test_id, test.id)
    assert.equal(version.source_revision, test.revision)
    assert.equal(version.published_by, sql('SELECT id FROM accounts'))
    assert.equal(version.published_by_login, 'bootstrap')
    assert.equal(version.data.test.name, test.name)
    assert.equal(version.data.test.access_mode, 'open')
    return data
}

async function createTest(page, sql, question) {
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    await button(page, 'Новая запись').click()
    const card = page.locator('dialog[open]').first()
    await card.getByRole('textbox', { name: 'Название', exact: true }).fill(title)
    await card.getByRole('combobox', { name: 'Статус' }).selectOption('active')
    await card.getByLabel('Открытый тест (самостоятельное назначение)').check()
    await button(card, 'Структура теста').click()
    await button(card, '+ Добавить вопросы').click()
    const picker = dialog(page, 'Выбор вопросов')
    await picker.getByRole('checkbox', { name: question.title }).check()
    await button(picker, 'Добавить').click()
    await button(card, 'Шкалы').click()
    await card.getByRole('textbox', { name: 'Проходной балл (%)', exact: true }).fill('75')
    const { data } = await submit(button(card, 'Сохранить'), 'admin/tests')
    await card.getByText('Тест сохранён', { exact: true }).waitFor()
    assert.equal(data.name, title)
    assert.equal(data.sections[0].items[0].question_id, question.id)
    const version = await publish(card, sql, data, 1)
    return { card, version }
}

async function openAssignment(record, confirmation, employee) {
    const page = record.page()
    assert.equal(await record.getAttribute('data-record-id'), confirmation.assignment_id)
    // Из сотрудника можно повторно открыть уже открытую под ним карточку.
    const cards = dialog(page, title + ' — Назначение теста')
    const card = cards.nth(await cards.count())
    const [response] = await Promise.all([
        page.waitForResponse(r => r.request().method() === 'GET' &&
            r.url().endsWith('/' + base + '/' + confirmation.assignment_id)),
        record.dblclick()
    ])
    assert.equal(response.status(), 200)
    const data = await response.json()
    assert.equal(data.id, confirmation.assignment_id)
    assert.equal(data.creation_operation_id, confirmation.operation_id)
    assert.equal(data.collaborator_id, employee.id)
    await button(card, employee.lastname).waitFor()
    await card.getByText('Версия 1', { exact: true }).waitFor()
    return card
}

async function assignIndividual(card, sql, version, employee) {
    const page = card.page()
    await button(card, 'Назначения').click()
    await card.getByText('Назначений не найдено.').waitFor()
    await button(card, 'Назначить').click()
    await button(dialog(page, 'Назначить тест'), 'Продолжить').click()
    const form = dialog(page, 'Новое назначение теста')
    await form.getByText(/Версия 1 · .*bootstrap/).waitFor()
    await button(form, 'Выбрать сотрудника').click()
    await dialog(page, 'Выбор объекта').getByText(employee.lastname, { exact: true }).dblclick()
    const result = await submit(button(form, 'Сохранить и закрыть'), base)
    await form.waitFor({ state: 'hidden' })
    checkOperation(sql, result, 'create')
    assert.equal(result.body.test_version_id, version.id)
    assert.equal(result.body.collaborator_id, employee.id)
    const first = await openAssignment(row(card, employee.lastname), result.data, employee)
    await button(first, employee.lastname).press('Enter')
    const person = dialog(page, employee.lastname + ' — Сотрудник')
    await button(person, 'Назначенные тесты').click()
    const second = await openAssignment(row(person, title), result.data, employee)
    await button(second, 'История изменений').click()
    await second.getByRole('article').getByText('Назначение', { exact: true }).waitFor()
    await close(second)
    await close(person)
    await close(first)
    await close(card)
    return result.data
}

async function assignBulk(page, sql, team, version) {
    const { individual, secondary, direct, dismissed, org, root, position, common, extra } = team
    await button(page, 'Назначения').click()
    const main = page.getByRole('main')
    await button(main, 'Массовое назначение').click()
    const card = dialog(page, 'Массовое назначение')
    await button(card, 'Выбрать тест').click()
    await dialog(page, 'Выбор объекта').getByText(title, { exact: true }).dblclick()
    await button(card, 'Выбрать получателей').click()
    const criteria = [
        ['Сотрудники', direct.lastname], ['Организации', org.name],
        ['Подразделения', root.name], ['Должности', position.name],
        ['Типовые должности', common.name]
    ]
    for (const [group, name] of criteria) {
        await button(card, 'Выбрать — ' + group).click()
        const picker = dialog(page, group)
        await picker.getByRole('checkbox', { name }).check()
        if (group === 'Сотрудники') {
            assert.equal(await picker.getByRole('checkbox', { name: dismissed.lastname }).count(), 0)
        }
        await button(picker, 'Применить').click()
    }
    const calculate = button(card, 'Рассчитать получателей')
    await calculate.click()
    const table = card.getByRole('table', { name: 'Состав получателей' })
    const candidate = person => table.getByRole('row').filter({ hasText: person.lastname })
    await candidate(dismissed).getByText('Сотрудник уволен').waitFor()
    await candidate(individual).getByText('Есть незавершённое назначение').waitFor()
    const grounds = await candidate(direct).locator('[data-label="Основания"]').innerText()
    assert.deepEqual(grounds.split(', ').sort(),
        ['Должность', 'Организация', 'Подразделение', 'Сотрудник', 'Типовая должность'])
    await candidate(secondary).getByText(extra.name).waitFor()
    await candidate(secondary).getByText('Организация, Подразделение').waitFor()
    await candidate(secondary).getByText('Вход в Portal недоступен').waitFor()
    assert.deepEqual(await card.locator('dl[aria-label="Итоги расчёта"] dd').allTextContents(),
        ['11', '4', '7', '1', '1', '0', '2', '0', '2'])

    async function confirm(status) {
        const label = 'Назначить 2 сотрудникам'
        await button(card, label).click()
        const prompt = dialog(page, 'Подтвердите назначение')
        return submit(button(prompt, label), base + '/bulk', status)
    }
    // Состав и число получателей те же, но показанное в расчёте
    // дополнительное закрепление изменилось. Нужен новый просмотр.
    const renamed = 'Старший лектор'
    await admin(page, 'positions/' + extra.id, { method: 'PUT', body: {
        name: renamed, subdivision_id: extra.subdivision_id, updated_at: extra.updated_at
    } })
    const stale = await confirm(409)
    assert.equal(stale.data.error, 'test_assignment_preview_changed')
    assert.equal(sql('SELECT count(*) FROM test_assignments'), '1')
    assert.equal(sql('SELECT count(*) FROM test_assignment_operations'), '1')
    await calculate.click()
    await candidate(secondary).getByText(renamed).waitFor()
    const result = await confirm(201)
    assert.notEqual(result.body.preview_revision, stale.body.preview_revision)
    assert.equal(result.body.test_version_id, version.id)
    const audit = checkOperation(sql, result, 'bulk_create')
    assert.equal(audit.excluded_count, 2)
    assert.equal(result.data.created_count, 2)
    assert.equal(result.data.excluded_count, 2)
    await card.getByText('Создано — 2').waitFor()
    await card.getByText('Исключено — 2').waitFor()
    await button(card, 'Открыть назначения').click()
    const operation = result.data.operation_id
    const ids = sql(`SELECT collaborator_id FROM test_assignments
        WHERE creation_operation_id = '${operation}' ORDER BY collaborator_id`)
    assert.equal(ids, [secondary.id, direct.id].sort().join('\n'))
    for (const person of [secondary, direct]) await row(main, person.lastname).waitFor()
    assert.equal(await main.getByLabel('UUID операции').inputValue(), operation)
    assert.equal(await main.locator('tbody tr').count(), 2)
    assert.deepEqual(await create(page, 'test-assignments/bulk', result.body, result.key), result.data)
    return result.data
}

async function assignSelf(portal, sql, employee, version) {
    await button(portal, 'Назначить себе тест').click()
    const search = portal.getByLabel('Поиск открытых тестов')
    await search.fill('географии')
    await button(portal, 'Найти').click()
    await portal.getByRole('button').filter({ hasText: title }).click()
    await portal.getByText('Назначить себе этот тест?').waitFor()
    await portal.getByText(/Версия 1 от/).waitFor()
    const path = 'portal/tests/' + version.test_id + '/self-assign'
    const result = await submit(button(portal, 'Подтвердить назначение'), path)
    await portal.getByText('Тест назначен.').waitFor()
    assert.deepEqual(result.body, { expected_published_version: 1 })
    checkOperation(sql, result, 'self_assign', employee)
    await button(portal, 'Готово').click()
    const repeated = await request(portal, path, { method: 'POST', body: result.body, key: result.key })
    assert.deepEqual(repeated, { status: 201, data: result.data })
    return result.data
}

async function directory(page) {
    await page.reload()
    await button(page, 'Тестирование').click()
    await button(page, 'Назначения').click()
    return page.getByRole('main')
}

async function deadline(page, days) {
    const date = new Date(Date.now() + days * 86400000)
    const local = date.toISOString().slice(0, 10) + 'T12:00'
    const utc = await page.evaluate(stamp => new Date(stamp).toISOString(), local)
    return { local, utc }
}

function checkActive(sql, id, due) {
    const current = JSON.parse(sql(`SELECT to_jsonb(p) FROM test_assignment_attempts p
        JOIN test_assignments a ON a.id = p.assignment_id
        WHERE a.id = '${id}' AND a.status = 'in_progress' AND p.status = 'in_progress'
          AND a.started_at = p.started_at AND a.attempts_started = 1
          AND a.due_at = a.effective_due_at AND a.effective_due_at = p.effective_due_at
          AND a.expires_at = p.expires_at AND a.next_timeout_at = p.expires_at`))
    assert.equal(Date.parse(current.effective_due_at), Date.parse(due))
    assert.equal(Date.parse(current.expires_at), Date.parse(due))
    return current
}

async function manageSelf(page, sql, employee, self, startAttempt) {
    const id = self.assignment_id
    const path = base + '/' + id
    const main = await directory(page)
    const record = row(main, employee.lastname)
    await record.getByText('Самостоятельно').waitFor()
    const assigned = await openAssignment(record, self, employee)
    await button(assigned, employee.login).press('Enter')
    const author = dialog(page, employee.lastname + ' — Сотрудник')
    await author.waitFor()
    await close(author)
    const due = await deadline(page, 2)
    await assigned.getByLabel('Срок окончания', { exact: true }).fill(due.local)
    const update = await submit(button(assigned, 'Сохранить и закрыть'), path, 200, 'PUT')
    assert.equal(update.body.revision, self.revision)
    assert.equal(update.body.due_at, due.utc)
    const changed = checkOperation(sql, update, 'update')
    assert.equal(changed.before.due_at, null)
    assert.equal(Date.parse(changed.after.due_at), Date.parse(due.utc))
    await assigned.waitFor({ state: 'hidden' })

    startAttempt(employee.id, update.data)
    const before = checkActive(sql, id, due.utc)
    const issued = () => sql(`SELECT to_jsonb(q) FROM test_assignment_answers q
        WHERE attempt_id = '${before.id}'`)
    const question = issued()
    assert.ok(JSON.parse(question).started_at)
    const card = await openAssignment(record, self, employee)
    await button(card, 'Прохождение').click()
    await card.getByText('Выполняется', { exact: true }).waitFor()
    await button(card, 'Общие сведения').click()
    await button(card, 'Продлить').click()
    const prompt = dialog(page, 'Продление назначения')
    const later = await deadline(page, 4)
    await prompt.getByLabel('Новый срок окончания').fill(later.local)
    const extension = await submit(button(prompt, 'Продлить'), path + '/extend', 200)
    const extended = checkOperation(sql, extension, 'extend')
    assert.equal(Date.parse(extended.before.due_at), Date.parse(due.utc))
    assert.equal(Date.parse(extended.after.due_at), Date.parse(later.utc))
    const after = checkActive(sql, id, later.utc)
    assert.equal(after.id, before.id)
    assert.equal(after.started_at, before.started_at)
    assert.equal(issued(), question)

    await button(card, 'Отменить назначение').click()
    const cancel = dialog(page, 'Отмена назначения')
    await cancel.getByLabel('Причина отмены').fill(reason)
    const cancelled = await submit(button(cancel, 'Отменить назначение'), path + '/cancel', 200)
    assert.equal(cancelled.body.revision, extension.data.revision)
    assert.equal(checkOperation(sql, cancelled, 'cancel').reason, reason)
    await card.getByText('Отменён', { exact: true }).waitFor()
    await button(card, 'История изменений').click()
    const history = card.getByRole('article')
    await history.filter({ hasText: 'Самостоятельное назначение' }).getByText(employee.login).waitFor()
    await history.filter({ hasText: 'Изменение доступности' }).getByText('bootstrap').waitFor()
    await history.filter({ hasText: 'Продление' }).getByText('bootstrap').waitFor()
    await history.filter({ hasText: reason }).getByText('bootstrap').waitFor()
    assert.equal(await history.count(), 4)
    await close(card)
    assert.equal(issued(), question)
    assert.equal(sql(`SELECT count(*) FROM test_assignment_attempts p
        JOIN test_assignments a ON a.id = p.assignment_id
        WHERE p.id = '${before.id}' AND a.status = 'cancelled' AND p.status = 'cancelled'
          AND p.effective_due_at = '${later.utc}' AND p.expires_at = p.effective_due_at
          AND p.finished_at = a.finished_at AND p.score IS NULL AND a.credited_attempt_id IS NULL
          AND a.next_timeout_at IS NULL AND a.expires_at IS NULL`), '1')
    return cancelled.data
}

async function reassignCompleted(page, sql, employee, first, version) {
    await button(page, 'Назначения').click()
    const record = row(page.getByRole('main'), employee.lastname)
    await record.getByText('Завершён').waitFor()
    const card = await openAssignment(record, first, employee)
    await button(card, 'Назначить повторно').click()
    const prompt = dialog(page, 'Повторное назначение')
    await prompt.getByText(/Версия предыдущего назначения — 1/).waitFor()
    await prompt.getByText(/Версия 2 · .*bootstrap/).waitFor()
    const result = await submit(button(prompt, 'Назначить повторно'),
        base + '/' + first.assignment_id + '/reassign')
    checkOperation(sql, result, 'reassign')
    assert.equal(result.body.test_version_id, version.id)
    assert.equal(result.body.expected_published_version, 2)
    await card.getByText('Версия 2', { exact: true }).waitFor()
    await button(card, first.assignment_id).waitFor()
    await close(card)
    return result.data
}

async function reassignAfterLoss(page, sql, cancelled, version) {
    const key = randomUUID()
    const path = 'test-assignments/' + cancelled.assignment_id + '/reassign'
    const body = {
        revision: cancelled.revision, test_version_id: version.id,
        expected_published_version: version.version
    }
    // Отбрасываем тело реального ответа. До повтора подтверждение известно
    // только из журнала и уже зафиксированного назначения.
    await create(page, path, body, key, true)
    const stored = () => sql(`SELECT jsonb_build_object('operation_id', o.id,
        'assignment_id', a.id, 'revision', a.revision)
        FROM test_assignment_operations o JOIN test_assignments a ON a.creation_operation_id = o.id
        WHERE o.idempotency_key = '${key}' AND a.previous_assignment_id = '${cancelled.assignment_id}'`)
    const before = stored()
    assert.ok(before)
    const data = await create(page, path, body, key)
    assert.deepEqual(data, JSON.parse(before))
    assert.equal(stored(), before)
    checkOperation(sql, { key, data }, 'reassign')
    return data
}

function checkAssignments(sql, team, original, latest, receipts) {
    const { first, bulk, self, repeat, restored } = receipts
    const account = sql('SELECT id FROM accounts')
    const assignments = JSON.parse(sql('SELECT jsonb_agg(a) FROM test_assignments a'))
    assert.equal(assignments.length, 6)
    assert.equal(new Set(assignments.map(a => a.assignment_key)).size, 6)
    assert.equal(sql('SELECT count(*) FROM test_assignment_operations'), '8')
    assert.equal(sql('SELECT count(*) FROM test_versions'), '2')
    assert.equal(sql(`SELECT main_position_id FROM collaborators WHERE id = '${team.secondary.id}'`),
        team.primary.id)
    const expected = [
        [team.individual, first, 'completed'], [team.self, self, 'cancelled'],
        [team.secondary, bulk, 'assigned'], [team.direct, bulk, 'assigned'],
        [team.individual, repeat, 'assigned', first], [team.self, restored, 'assigned', self]
    ]
    for (const [person, receipt, status, previous] of expected) {
        const found = assignments.filter(a => a.collaborator_id === person.id &&
            a.creation_operation_id === receipt.operation_id)
        assert.equal(found.length, 1, person.lastname)
        const [a] = found
        if (receipt.assignment_id) assert.equal(a.id, receipt.assignment_id)
        assert.equal(a.status, status)
        assert.equal(a.test_id, original.test_id)
        assert.equal(a.test_version_id, previous ? latest.id : original.id)
        assert.equal(a.previous_assignment_id, previous?.assignment_id ?? null)
        const fromPortal = a.id === self.assignment_id
        assert.equal(a.source_type, fromPortal ? 'self' : 'manual')
        assert.equal(a.creation_method, a.source_type)
        assert.equal(a.assigned_by, fromPortal ? null : account)
        assert.equal(a.attempts_started, status === 'assigned' ? 0 : 1)
    }
}

await runAdminE2E(async ({ page, sql, signInPortal, startAttempt }) => {
    const team = await personnel(page)
    const input = questionExamples().find(q => q.type === 'multiple_choice')
    const question = await create(page, 'questions', input)
    const { card, version } = await createTest(page, sql, question)
    const original = () => sql('SELECT to_jsonb(v) FROM test_versions v WHERE version = 1')
    const snapshot = original()
    const first = await assignIndividual(card, sql, version, team.individual)
    console.log('Проверены публикация и одно назначение в карточках теста и сотрудника')
    const bulk = await assignBulk(page, sql, team, version)
    console.log('Проверены пять критериев, пересчёт после кадровой правки и массовая выдача')
    const portal = await signInPortal(team.self.login, team.password)
    const self = await assignSelf(portal, sql, team.self, version)
    console.log('Проверена самостоятельная выдача через Portal')
    const correct = input.data.answers.find(answer => answer.is_correct)
    startAttempt(team.individual.id, first, { option_id: correct.id })
    const cancelled = await manageSelf(page, sql, team.self, self, startAttempt)
    await button(portal, 'Назначить себе тест').click()
    await portal.getByText('Сейчас нет открытых тестов для самостоятельного назначения.').waitFor()
    console.log('Проверены запуск, продление и отмена самостоятельного назначения')

    const history = () => learningHistory(sql, { startedOnly: true })
    const before = history()
    const { results, attempts, answers, events, commands } = JSON.parse(before)
    assert.equal(attempts.length, 2)
    assert.equal(results.length, 1)
    const [passed] = results
    assert.equal(passed.id, first.assignment_id)
    assert.equal(passed.test_version_id, version.id)
    assert.equal(passed.score_percent, 100)
    assert.equal(passed.is_passed, true)
    assert.equal(passed.score, question.default_points)
    assert.equal(answers.length, 2)
    const answer = answers.find(a => a.attempt_id === passed.credited_attempt_id)
    assert.equal(answer.question_id, question.id)
    assert.equal(answer.is_correct, true)
    assert.equal(events.length, 1)
    assert.equal(events[0].assignment_answer_id, answer.id)
    assert.deepEqual(commands.map(c => c.action).sort(), ['finish', 'start', 'start'])

    await changeQuestion(page, question, { default_points: question.default_points + 1 })
    await button(page, 'Тесты').click()
    await row(page, title).dblclick()
    const current = dialog(page, title + ' — Тест')
    const test = await admin(page, 'tests/' + version.test_id)
    const latest = await publish(current, sql, test, 2)
    assert.equal(Number(sql(`SELECT data #>> '{sections,0,items,0,effective_points}'
        FROM test_versions WHERE version = 2`)), question.default_points + 1)
    await close(current)
    const repeat = await reassignCompleted(page, sql, team.individual, first, latest)
    const restored = await reassignAfterLoss(page, sql, cancelled, latest)
    checkAssignments(sql, team, version, latest, { first, bulk, self, repeat, restored })
    assert.equal(original(), snapshot)
    assert.equal(history(), before)
    console.log('PASS Firefox E2E: назначения, повтор после потери ответа и сохранность результата')
}, { withPortal: true })
