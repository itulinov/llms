// Из корня проекта на отдельном стенде PostgreSQL 17 из README.
import assert from 'node:assert/strict'
import { randomUUID } from 'node:crypto'
import { button, runAdminE2E } from './admin-e2e.mjs'
import {
    admin, changeQuestion, checkMixedSnapshot, create, learningHistory, prepareBank, request,
    publishTest, revisions, secondAdmin, section, seedAssignments
} from './test-e2e-helpers.mjs'
import { extendedQuestionData, repeatSettings } from './test-publication-fixtures.mjs'

function publicationBody(card) {
    return { ...revisions(card), expected_published_version: card.published_version }
}

function publish(card) {
    return { method: 'POST', body: publicationBody(card), key: randomUUID() }
}

function version(sql, number) {
    return sql('SELECT to_jsonb(v) FROM test_versions v WHERE version = ' + number)
}

function builder(sql) {
    return sql(`SELECT jsonb_build_array(
        (SELECT jsonb_agg(t ORDER BY id) FROM tests t),
        (SELECT jsonb_agg(s ORDER BY id) FROM test_sections s),
        (SELECT jsonb_agg(i ORDER BY id) FROM test_questions i),
        (SELECT jsonb_agg(q ORDER BY id) FROM questions q))`)
}

async function firstPublication(page, sql, record, bank) {
    const before = builder(sql)
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    const row = page.getByRole('row', { name: record.name, exact: true })
    await row.dblclick()
    const card = page.locator('dialog[open]').first()
    await button(card, 'Опубликовать').click()
    const confirm = page.getByRole('dialog', { name: 'Опубликовать версию 1?' })
    const response = page.waitForResponse(r => r.url().endsWith('/publish'))
    await button(confirm, 'Опубликовать').click()
    const result = await response
    assert.equal(result.status(), 201, await result.text())
    assert.deepEqual(result.request().postDataJSON(), publicationBody(record))
    const { published_at, ...published } = await result.json()
    const stored = JSON.parse(version(sql, 1))
    assert.deepEqual(published, {
        id: stored.id, test_id: record.id, version: 1, source_revision: record.revision,
        published_by: sql("SELECT id FROM accounts WHERE login = 'bootstrap'"),
        published_by_login: 'bootstrap', restored_from_version_id: null
    })
    assert.equal(Date.parse(published_at), Date.parse(stored.published_at))
    assert.equal(stored.data.schema_version, 1)
    assert.equal(stored.data.grading_engine_version, 1)
    const items = stored.data.sections.flatMap(s => s.items)
    assert.deepEqual(items.map(i => i.question.type), bank.map(q => q.type))
    assert.deepEqual(items.map(i => i.question.data), bank.map(q => q.data))
    assert.deepEqual(items.map(i => i.effective_points), bank.map(q => q.default_points))
    assert.equal(builder(sql), before)

    await card.getByText('Опубликована версия 1').waitFor()
    await card.getByText(/Версия 1 от /).waitFor()
    await card.getByText(/соответствует последней публикации/).waitFor()
    await button(card, 'Закрыть карточку').click()
    await row.getByText(/Версия 1 от /).waitFor()
    const current = await admin(page, 'tests/' + record.id)
    assert.equal(current.published_at, published_at)
    assert.equal(current.published_version, 1)
    assert.equal(current.has_unpublished_changes, false)
    assert.equal(current.has_changed_questions, false)
    return current
}

async function changeSource(page, editor, card, fields, bank) {
    const [question, , gap, number] = bank
    const path = 'tests/' + card.id
    const data = structuredClone(question.data)
    for (const option of data.answers) {
        option.is_correct = !option.is_correct
    }
    const changed = await changeQuestion(editor, question, {
        content: 'Какой город является столицей Татарстана?',
        default_points: 3.125, data
    })
    const conflict = await admin(page, path + '/publish', publish(card), 409)
    assert.equal(conflict.error, 'test_question_revision_conflict')
    assert.deepEqual(conflict.changed_questions, [{
        question_id: question.id, title: question.title, revision: changed.revision
    }])
    const refreshed = await admin(page, path)
    assert.equal(refreshed.revision, card.revision)
    assert.equal(refreshed.has_unpublished_changes, false)
    assert.equal(refreshed.changed_questions_count, 1)
    assert.equal(refreshed.has_changed_questions, true)
    assert.equal(refreshed.sections[0].items[0].effective_points, changed.default_points)

    const text = await changeQuestion(editor, gap, { data: extendedQuestionData(gap) })
    await changeQuestion(editor, number, { data: extendedQuestionData(number) })
    const body = { ...fields, name: 'Обновлённый тест', revision: card.revision }
    const current = await admin(editor, path, { method: 'PUT', body })
    assert.ok(current.revision > card.revision)
    assert.equal(current.has_unpublished_changes, true)
    assert.equal(current.has_changed_questions, true)
    assert.equal(current.changed_questions_count, 3)
    const stale = await admin(page, path + '/publish', publish(refreshed), 409)
    assert.equal(stale.error, 'test_revision_conflict')
    return { current, changed, text }
}

async function retryAndRace(page, editor, sql, card, changed, text) {
    const path = 'tests/' + card.id + '/publish'
    const operation = publish(card)
    await admin(page, path, { ...operation, discard: true }, 201)
    const before = version(sql, 2)
    const second = JSON.parse(before)
    checkMixedSnapshot(sql, card, 2)
    assert.equal(second.source_revision, card.revision)
    const item = second.data.sections[0].items[0]
    assert.equal(item.points_source, 'question')
    assert.equal(item.effective_points, changed.default_points)
    assert.equal(item.question.content, changed.content)
    assert.deepEqual(item.question.data.answers, changed.data.answers)
    const repeated = await admin(page, path, operation, 201)
    assert.equal(repeated.id, second.id)
    assert.equal(version(sql, 2), before)
    assert.equal(sql('SELECT count(*) FROM test_versions'), '2')

    const published = await admin(page, 'tests/' + card.id)
    assert.equal(published.changed_questions_count, 0)
    const data = structuredClone(text.data)
    data.answers[0].operator = 'eq'
    data.settings.max_attempts = 5
    data.feedback.explanation = 'Обновлённый разбор'
    await changeQuestion(editor, text, { data })
    const latest = await admin(page, 'tests/' + card.id)
    assert.equal(latest.revision, published.revision)
    assert.equal(latest.changed_questions_count, 1)
    assert.equal(latest.has_unpublished_changes, false)
    const results = await Promise.all([page, editor].map(actor =>
        request(actor, 'admin/' + path, publish(latest))))
    const winner = results.findIndex(r => r.status === 201)
    assert.deepEqual(results.map(r => r.status).sort(), [201, 409])
    assert.equal(results[1 - winner].data.error, 'test_published_version_conflict')
    assert.equal(results[winner].data.version, 3)
    assert.equal(results[winner].data.published_by_login, ['bootstrap', 'editor'][winner])
    assert.equal(sql('SELECT count(*) FROM test_versions'), '3')
    checkMixedSnapshot(sql, latest, 3)
    assert.equal(version(sql, 2), before)
    assert.equal((await admin(page, 'tests/' + card.id)).changed_questions_count, 0)
    assert.deepEqual(await admin(page, path, operation, 201), repeated)
}

function versionRow(table, number) {
    return table.getByRole('row').filter({
        has: table.page().locator('strong', { hasText: new RegExp('^' + number + '$') })
    })
}

async function restoreFromHistory(card, id, number, latest) {
    const page = card.page()
    const table = card.getByRole('table', { name: 'История публикаций' })
    await button(versionRow(table, number), 'Восстановить').click()
    const prompt = page.getByRole('dialog', { name: 'Восстановить версию ' + number + '?' })
    const path = 'tests/' + id + '/versions/' + number + '/restore'
    const pending = page.waitForResponse(r => r.url().endsWith(path))
    await button(prompt, 'Восстановить').click()
    const response = await pending
    assert.equal(response.status(), 201)
    const key = response.request().headers()['idempotency-key']
    assert.ok(key)
    const body = { expected_published_version: latest }
    assert.deepEqual(response.request().postDataJSON(), body)
    const repeated = await create(page, path, body, key)
    assert.deepEqual(repeated, await response.json())
    await card.getByText('Создана версия ' + (latest + 1) + ' на основе версии ' + number).waitFor()
    const row = versionRow(table, latest + 1)
    await row.waitFor()
    assert.equal(await row.getAttribute('aria-current'), 'true')
    return repeated
}

async function restoreWithDraft(page, sql, current, first) {
    const before = builder(sql)
    const row = page.getByRole('row', { name: current.name, exact: true })
    await page.reload()
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    await row.dblclick()
    const card = page.locator('dialog[open]').first()
    const name = card.getByRole('textbox', { name: 'Название', exact: true })
    const draft = 'Название только в черновике'
    await name.fill(draft)
    await button(card, 'Публикации').click()
    const table = card.getByRole('table', { name: 'История публикаций' })
    await button(versionRow(table, 1), 'Просмотр').click()
    const details = page.getByRole('dialog', { name: 'Версия 1', exact: true })
    await details.getByText(first.data.test.name, { exact: true }).waitFor()
    await details.getByText(first.data.sections[0].items[0].question.content).waitFor()
    await button(details, 'Закрыть версию').click()
    const repeated = await restoreFromHistory(card, current.id, 1, 3)
    await button(card, 'Общие сведения').click()
    assert.equal(await name.inputValue(), draft)
    assert.equal(builder(sql), before)
    const restored = JSON.parse(version(sql, 4))
    assert.equal(restored.id, repeated.id)
    assert.equal(restored.restored_from_version_id, first.id)
    assert.equal(restored.source_revision, first.source_revision)
    assert.equal(restored.published_by_login, 'bootstrap')
    assert.equal(sql(`SELECT a.data = b.data FROM test_versions a, test_versions b
        WHERE a.version = 1 AND b.version = 4`), 't')
    const history = await admin(page, 'tests/' + current.id + '/versions')
    assert.deepEqual(history.items.map(v => v.version), [4, 3, 2, 1])
    assert.equal(history.items[0].restored_from_version, 1)
    assert.equal(history.has_unpublished_changes, true)
    assert.equal(history.has_archived_questions, true)
}

async function restoreMixed(page, sql, card) {
    const before = builder(sql)
    const path = 'tests/' + card.id + '/versions'
    const restored = await create(page, path + '/2/restore', {
        expected_published_version: 4
    }, randomUUID())
    assert.equal(restored.version, 5)
    assert.equal(restored.restored_from_version_id, JSON.parse(version(sql, 2)).id)
    assert.equal(sql(`SELECT a.data::text = b.data::text AND a.source_revision = b.source_revision
        FROM test_versions a, test_versions b WHERE a.version = 2 AND b.version = 5`), 't')
    const history = await admin(page, path)
    assert.equal(history.items[0].restored_from_version, 2)
    assert.equal(history.has_unpublished_changes, false)
    assert.equal(history.changed_questions_count, 2)
    for (const number of [2, 5]) {
        const details = await admin(page, path + '/' + number)
        assert.equal(details.version, number)
        assert.equal(details.settings.schema_version, 1)
        assert.equal(details.settings.attempts, undefined)
        assert.equal(details.sections[0].items[2].effective_max_answer_attempts, 3)
        assert.doesNotMatch(JSON.stringify(details),
            /"(answers|grading|operator|hint|feedback|explanation|comment|max_attempts)":/)
    }
    assert.equal(builder(sql), before)
}

async function checkUnreachable(page, sql, card, fields) {
    assert.equal(card.can_publish, false)
    assert.deepEqual(card.warnings.map(w => w.field), fields)
    assert.equal(sql(`SELECT can_publish FROM v_tests WHERE id = '${card.id}'`), 'f')
    const path = 'tests/' + card.id
    const start = { method: 'POST', body: { action: 'start', ...revisions(card) } }
    for (const [action, options] of [['publish', publish(card)], ['preview', start]]) {
        const error = await admin(page, path + '/' + action, options, 400)
        assert.equal(error.error, 'test_validation_failed')
        assert.equal(error.field, fields[0])
        assert.match(error.message, /превышает минимальную сумму/)
    }
    assert.equal(sql('SELECT count(*) FROM test_versions'), '6')
}

async function viewExtended(table, number) {
    const page = table.page()
    await button(versionRow(table, number), 'Просмотр').click()
    const details = page.getByRole('dialog', { name: 'Версия ' + number, exact: true })
    await details.locator('summary').click()
    for (const value of ['8,125 балла', '4,125 балла', 'Последняя попытка', '90 с',
        'Тест (в банке — 5)']) {
        await details.getByText(value, { exact: true }).waitFor()
    }
    await button(details, 'Закрыть версию').click()
}

async function restoreExtended(page, editor, sql, card, fields, question) {
    const path = 'tests/' + card.id
    await changeQuestion(editor, question, { status: 'active' })
    const sections = structuredClone(fields.sections)
    // Обязательный вопрос за 3,125 плюс один из двух за 1 или 2,5.
    // Ещё 4 балла даёт второй раздел. Оба порога равны минимуму.
    const main = sections[0]
    main.selection_mode = 'random'
    main.selection_count = 2
    main.items[0].is_required = true
    main.items[2].max_answer_attempts = 2
    main.passing_points = 4.125
    main.data = {
        schema_version: 2, passing_mode: 'points', navigation: { show_question_map: false }
    }
    const body = {
        ...fields, sections, revision: card.revision, passing_percent: null, passing_points: 8.125,
        data: {
            schema_version: 2, passing_mode: 'points', attempts: repeatSettings(),
            require_all_sections: true, navigation: { mode: 'free', show_question_map: true }
        }
    }
    const extended = await admin(page, path, { method: 'PUT', body })
    assert.equal(extended.can_publish, true)
    const source = await publishTest(page, extended)
    assert.equal(source.version, 6)
    checkMixedSnapshot(sql, extended, 6, 3)
    const original = version(sql, 6)

    // Стоимость самого дешёвого необязательного вопроса уменьшается
    // на одну десятитысячную. Более дорогой вариант по-прежнему проходит.
    const gap = await admin(editor, 'questions/' + main.items[2].question_id)
    const data = structuredClone(gap.data)
    data.settings.max_attempts = 7
    await changeQuestion(editor, gap, { data, default_points: 0.9999 })
    const stale = await admin(page, path)
    assert.equal(stale.revision, extended.revision)
    assert.equal(stale.changed_questions_count, 1)
    const sectionField = 'sections[0].passing_points'
    await checkUnreachable(page, sql, stale, ['passing_points', sectionField])

    body.revision = stale.revision
    body.passing_points = 8
    body.data.attempts.result_policy = 'best'
    body.data.require_all_sections = false
    main.items[2].max_answer_attempts = null
    const changed = await admin(editor, path, { method: 'PUT', body })
    assert.equal(changed.sections[0].items[2].default_max_answer_attempts, 7)
    await checkUnreachable(page, sql, changed, [sectionField])

    // После исправления порога выпускаем новую редакцию. Из истории
    // возвращаем прежнюю вместе с её лимитами, баллами и правилами зачёта.
    main.passing_points = 4
    body.revision = changed.revision
    const fixed = await admin(editor, path, { method: 'PUT', body })
    assert.equal(fixed.can_publish, true)
    const latest = await publishTest(editor, fixed)
    assert.equal(latest.version, 7)
    checkMixedSnapshot(sql, fixed, 7, 3)
    const seventh = version(sql, 7)
    const before = builder(sql)
    await button(editor, 'Тестирование').click()
    await button(editor, 'Тесты').click()
    await editor.getByRole('row', { name: fixed.name, exact: true }).dblclick()
    const dialog = editor.locator('dialog[open]').first()
    await button(dialog, 'Публикации').click()
    const table = dialog.getByRole('table', { name: 'История публикаций' })
    await viewExtended(table, 6)
    const restored = await restoreFromHistory(dialog, card.id, 6, 7)
    assert.equal(restored.version, 8)
    assert.equal(restored.restored_from_version_id, source.id)
    assert.equal(restored.source_revision, extended.revision)
    await viewExtended(table, 8)
    assert.equal(version(sql, 6), original)
    assert.equal(version(sql, 7), seventh)
    assert.equal(sql(`SELECT a.data::text = b.data::text FROM test_versions a, test_versions b
        WHERE a.version = 6 AND b.version = 8`), 't')
    for (const number of [6, 8]) {
        const details = await admin(page, path + '/versions/' + number)
        assert.deepEqual(details.settings, extended.data)
        assert.equal(details.passing_points, 8.125)
        assert.equal(details.sections[0].passing_points, 4.125)
        assert.deepEqual(details.sections[0].settings, extended.sections[0].data)
        const item = details.sections[0].items[2]
        assert.equal(item.question_revision, gap.revision)
        assert.equal(item.effective_points, 1)
        assert.equal(item.default_max_answer_attempts, 5)
        assert.equal(item.max_answer_attempts, 2)
        assert.equal(item.effective_max_answer_attempts, 2)
        assert.doesNotMatch(JSON.stringify(details),
            /"(answers|grading|operator|hint|feedback|explanation|comment|max_attempts)":/)
    }
    assert.equal(builder(sql), before)
}

async function checkAccess(page, card) {
    const visitor = await page.context().browser().newPage()
    await visitor.goto(page.url())
    const root = 'tests/' + card.id
    async function denied() {
        const restore = { method: 'POST', key: randomUUID(),
            body: { expected_published_version: card.published_version } }
        const start = { method: 'POST', body: { action: 'start', ...revisions(card) } }
        await admin(visitor, root + '/publish', publish(card), 401)
        await admin(visitor, root + '/versions', {}, 401)
        await admin(visitor, root + '/versions/1', {}, 401)
        await admin(visitor, root + '/versions/1/restore', restore, 401)
        await admin(visitor, root + '/preview', start, 401)
    }
    await denied()
    const login = 'learner'
    const password = randomUUID()
    await create(page, 'collaborators', { login, lastname: 'Ученик', portal_password: password })
    const session = await request(visitor, 'portal/auth/login', {
        method: 'POST', body: { login, password }
    })
    assert.equal(session.status, 200)
    assert.equal((await request(visitor, 'portal/auth/me')).status, 200)
    await denied()
    await visitor.close()
}

await runAdminE2E(async ({ page, signIn, sql }) => {
    const bank = await prepareBank(page)
    const editor = await secondAdmin(page, signIn)
    const fields = {
        name: 'Проверка публикации', status: 'active', access_mode: 'assigned',
        passing_percent: 75, data: { schema_version: 1 },
        sections: [section(bank.slice(0, 3)), section(bank.slice(3), 2)]
    }
    const record = await create(page, 'tests', fields)
    assert.equal(record.can_publish, true)
    const card = await firstPublication(page, sql, record, bank)
    const original = version(sql, 1)
    const first = JSON.parse(original)
    seedAssignments(sql)
    const history = learningHistory(sql)
    const groups = JSON.parse(history)
    assert.deepEqual(groups.map(group => group.length), [2, 1, 6, 6, 1, 1, 6])
    assert.ok(groups[0].every(a => a.test_version_id === first.id))
    console.log('Проверены первая публикация, карточка, справочник и снимок шести типов')

    const { current, changed, text } = await changeSource(page, editor, card, fields, bank)
    assert.equal(version(sql, 1), original)
    await retryAndRace(page, editor, sql, current, changed, text)
    assert.equal(learningHistory(sql), history)
    console.log('Проверены конфликты редакций, потеря ответа и одновременная публикация')

    const question = await changeQuestion(editor, changed, {
        status: 'archive', confirmation: { tests_count: 1 }
    })
    const archived = await admin(page, 'tests/' + card.id)
    assert.equal(archived.can_publish, false)
    const error = await admin(page, 'tests/' + card.id + '/publish', publish(archived), 400)
    assert.equal(error.error, 'test_validation_failed')
    assert.equal(error.question_id, changed.id)
    assert.equal(error.field, 'sections[0].items[0].question.status')
    assert.equal(sql('SELECT count(*) FROM test_versions'), '3')
    const previous = [1, 2, 3].map(n => version(sql, n))
    await restoreWithDraft(page, sql, archived, first)
    const fourth = version(sql, 4)
    await restoreMixed(page, sql, archived)
    await checkAccess(page, await admin(page, 'tests/' + card.id))
    assert.equal(sql('SELECT count(*) FROM test_versions'), '5')
    const fifth = version(sql, 5)
    await restoreExtended(page, editor, sql, archived, fields, question)
    console.log('Проверены восстановление 1/1, 2/2 и 3/3 и достижимость порогов после изменения банка')
    assert.equal(version(sql, 5), fifth)
    assert.equal(version(sql, 4), fourth)
    assert.deepEqual([1, 2, 3].map(n => version(sql, n)), previous)
    assert.equal(version(sql, 1), original)
    assert.equal(learningHistory(sql), history)
})
if (!process.exitCode) {
    console.log('PASS Firefox E2E: публикации, восстановление, права и сохранность результатов')
}
