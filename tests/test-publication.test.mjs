import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createElement } from '../admin/node_modules/react/index.js'
import { renderToStaticMarkup } from '../admin/node_modules/react-dom/server.js'
import {
    getTestState,
    isTestChanged,
    newTest
} from '../admin/src/Tests/helpers.js'
import {
    getTransition,
    readPreview,
    submitPreview
} from '../admin/src/Tests/preview.js'
import {
    mergeTestQuestions,
    placeQuestions
} from '../admin/src/Tests/structure.js'
import {
    closePreview,
    createPublisher,
    createRestorer,
    getVersionPageInfo,
    readVersion,
    runRestore,
    runTestAction
} from '../admin/src/Tests/publication.js'
import {
    checkPreviewStart,
    checkPublication
} from '../admin/src/Tests/testResponse.js'
import { createTestRequests } from '../admin/src/Tests/testSave.js'
import {
    useVersionDetails
} from
    '../admin/src/Tests/TestCard/Publications/VersionDetails/useVersionDetails.js'
import {
    getQuestionFields,
    getSectionFields,
    getSettingsFields,
    getVersionFields
} from '../admin/src/Tests/TestCard/Publications/VersionDetails/helpers.js'
import {
    history,
    mixedVersionDetails,
    preview,
    publication,
    publishedTest,
    readmeExamples,
    readmeExtendedTest,
    readmeTest,
    restoredVersion,
    savedTest,
    versionDetails,
    versionPage
} from './test-publication-fixtures.mjs'

function setup(t, saved = savedTest()) {
    const requests = createTestRequests()
    const { original, questions } = getTestState({ record: saved })
    const calls = []
    const errors = []
    const prompts = []
    const replies = []
    const writes = []
    const updates = []
    const previews = []
    const busy = []
    const params = {
        saved, card: original, questions, dirty: false,
        publish: createPublisher(),
        restore: createRestorer(),
        ask(prompt) {
            prompts.push(prompt)
            return true
        },
        onSaved: (result, changed) => writes.push({ ...result, changed }),
        onRefresh: (record, message) => updates.push({ record, message }),
        async onPreview({ start }) {
            const result = await start()
            previews.push(result)
        },
        onBusy: value => busy.push(value),
        onError: problem => errors.push(problem)
    }
    t.mock.method(globalThis, 'fetch', async (url, options) => {
        const { method, signal, headers } = options
        const key = headers['Idempotency-Key']
        const body = options.body && JSON.parse(options.body)
        calls.push({ url, method, key, body, signal })
        const reply = replies.shift()
        if (reply instanceof Error) {
            throw reply
        }
        assert.ok(reply, 'Лишний запрос ' + url)
        return reply
    })
    t.after(requests.abort)
    const run = action => requests.run({ ...params, action }, runTestAction)
    const restore = source => requests.run({ ...params, source }, runRestore)
    return {
        saved, params, calls, prompts, replies, writes, updates, previews,
        busy, errors, requests, run, restore
    }
}

function conflict(error, details = {}) {
    return Response.json({ error, ...details }, { status: 409 })
}

test('README согласует выпуск, историю и восстановление с Admin', async t => {
    const { publication: examples, preview: player } = readmeExamples()
    const { snapshot, publish, published, versions, version, restore } = examples
    const saved = readmeTest(examples)
    const context = setup(t, saved)
    const { replies, calls, run } = context
    const path = 'tests/' + saved.id + '/versions'
    const info = getVersionPageInfo(versions, path, 0)
    const latest = { ...saved, ...info }
    const issued = Response.json(published, { status: 201 })
    const refreshed = Response.json(latest)
    replies.push(issued, refreshed)
    const ok = await run('publish')
    assert.equal(ok, true)
    assert.deepEqual(calls[0].body, publish)
    assert.equal(info.published_at, published.published_at)
    const [row] = versions.items
    assert.deepEqual(row, {
        ...published, is_latest: true, restored_from_version: null
    })
    const controller = new AbortController()
    const historyRow = Response.json(version)
    replies.push(historyRow)
    const details = await readVersion(row, controller.signal)
    assert.deepEqual(details.settings, snapshot.test.data)
    const [section] = details.sections
    assert.deepEqual(section.settings, snapshot.sections[0].data)
    for (const [i, item] of section.items.entries()) {
        const source = snapshot.sections[0].items[i]
        assert.equal(item.question_content, source.question.content)
        assert.equal(item.question_revision, source.question.revision)
        assert.equal(item.effective_points, source.effective_points)
        assert.equal(item.data, undefined)
        assert.equal(item.question, undefined)
    }
    const third = publishedTest(saved, 3)
    const fourth = restoredVersion(third, row)
    const restored = Response.json(fourth, { status: 201 })
    replies.push(restored)
    await context.params.restore(third, row, controller.signal)
    assert.equal(calls[3].url, '/api/admin/' + path + '/1/restore')
    assert.deepEqual(calls[3].body, restore)
    const initial = Response.json(player.state)
    replies.push(initial)
    const started = await run('preview')
    assert.equal(started, true)
    assert.deepEqual(calls[4].body, player.start)
})

test('README согласует смешанную публикацию и запуск с Admin', async t => {
    const { publication: examples, preview: player } = readmeExamples()
    const original = readmeTest(examples)
    const saved = publishedTest(original)
    const second = saved.sections[0].items[1]
    second.question_revision += 1
    saved.has_changed_questions = true
    saved.changed_questions_count = 1
    const { replies, calls, run } = setup(t, saved)
    const issued = publication(saved, 2)
    const latest = publishedTest(saved, 2)
    const response = Response.json(issued, { status: 201 })
    const refreshed = Response.json(latest)
    const started = Response.json(player.state)
    replies.push(response, refreshed, started)
    const published = await run('publish')
    assert.equal(published, true)
    assert.deepEqual(calls[0].body, examples['mixed-publish'])
    const opened = await run('preview')
    assert.equal(opened, true)
    assert.deepEqual(calls[2].body, player['mixed-start'])
})

test('README согласует публикацию 3/3 и запуск с конструктором', async t => {
    const examples = readmeExamples()
    const saved = readmeExtendedTest(examples)
    const { calls, replies, run } = setup(t, saved)
    const version = examples.publication['extended-version']
    const issued = examples.publication['extended-published']
    const first = examples.preview.sequence[0]
    replies.push(
        Response.json(issued, { status: 201 }),
        Response.json({ ...publishedTest(saved), published_at: issued.published_at }),
        Response.json(version),
        Response.json(first.response)
    )
    assert.equal(await run('publish'), true)
    assert.deepEqual(calls[0].body, examples.publication['extended-publish'])
    const details = await readVersion(issued, new AbortController().signal)
    assert.deepEqual(details.settings, saved.data)
    assert.equal(details.passing_points, saved.passing_points)
    const [section] = details.sections
    assert.equal(section.settings.passing_mode, 'none')
    const [item] = section.items
    assert.equal(item.default_max_answer_attempts, 3)
    assert.equal(item.effective_max_answer_attempts, 1)
    assert.equal(item.max_answer_attempts, saved.sections[0].items[0].max_answer_attempts)
    assert.equal(await run('preview'), true)
    assert.deepEqual(calls[3].body, first.request)
})

test('README описывает конфликты редакций и последней версии', async t => {
    const { publication: examples } = readmeExamples()
    const saved = readmeTest(examples)
    const { replies, errors, run, updates } = setup(t, saved)
    const questions = examples['questions-conflict']
    const latest = examples['version-conflict']
    const updated = structuredClone(saved)
    updated.sections[0].items[0].question_revision = 3
    const changed = Response.json(questions, { status: 409 })
    const refreshed = Response.json(updated)
    replies.push(changed, refreshed)
    const started = await run('preview')
    assert.equal(started, false)
    assert.match(errors[0].message, /Столица России/)
    assert.equal(errors[0].field, 'sections[0].items[0].question_id')
    const published = publishedTest(updated)
    const outdated = Response.json(latest, { status: 409 })
    const current = Response.json(published)
    replies.push(outdated, current)
    const issued = await run('publish')
    assert.equal(issued, false)
    assert.equal(errors[1].message, latest.message)
    assert.deepEqual(updates[1].record, published)
})

test('Публикация передаёт редакции всего сохранённого состава', async t => {
    const context = setup(t)
    const { saved, params, calls, prompts, replies, updates, run } = context
    const [main, practice] = saved.sections
    const first = main.items[0].question_id
    params.questions[first].revision = 7
    params.questions.deleted = { revision: 1 }
    const version = publication(saved)
    const latest = publishedTest(savedTest())
    latest.sections[0].items[0].question_revision = 7
    replies.push(Response.json(version), Response.json(latest))
    assert.equal(await run('publish'), true)
    assert.equal(prompts.length, 1)
    assert.match(prompts[0].title, /версию 1/)
    assert.match(prompts[0].message, /Устный счёт.*редакция 6/)
    assert.doesNotMatch(prompts[0].message, /Изменений/)
    assert.equal(calls.length, 2)
    assert.equal(calls[0].url, '/api/admin/tests/' + saved.id + '/publish')
    assert.match(calls[0].key, /^[\da-f-]{36}$/)
    assert.equal(calls[0].method, 'POST')
    assert.deepEqual(calls[0].body, {
        revision: 6, expected_published_version: null,
        question_revisions: [
            { question_id: first, revision: 7 },
            { question_id: practice.items[0].question_id, revision: 1 },
            { question_id: practice.items[1].question_id, revision: 2 }
        ]
    })
    assert.equal(calls[1].method, 'GET')
    const message = 'Опубликована версия 1'
    assert.deepEqual(updates, [{ record: latest, message }])
    assert.deepEqual(context.errors, [])
})

test('Отмена до записи и после неё останавливает выбранное действие', async t => {
    const { params, saved, calls, replies, writes, run } = setup(t)
    params.dirty = true
    params.card.name = 'Новая редакция'
    params.ask = () => false
    assert.equal(await run('preview'), false)
    assert.equal(await run('publish'), false)
    assert.equal(calls.length, 0)
    assert.equal(params.card.name, 'Новая редакция')
    const record = { ...saved, revision: 7, name: params.card.name }
    replies.push(Response.json(record))
    params.ask = prompt => prompt.confirm === 'Сохранить и продолжить'
    assert.equal(await run('publish'), false)
    assert.equal(calls.length, 1)
    assert.equal(calls[0].method, 'PUT')
    assert.deepEqual(writes, [{ record, written: true, changed: [] }])
})

test('Предпросмотр использует UUID и редакции проверенного POST', async t => {
    const fresh = newTest()
    const { params, calls, prompts, replies, previews, run } = setup(t, fresh)
    const record = savedTest()
    const { original, questions } = getTestState({ record })
    Object.assign(params, { card: original, questions, dirty: true })
    const started = preview(record)
    replies.push(Response.json(record, { status: 201 }), Response.json(started))
    assert.equal(await run('preview'), true)
    assert.match(prompts[0].title, /перед предпросмотром/)
    assert.equal(calls[0].key, fresh.createKey)
    assert.equal(calls[0].url, '/api/admin/tests')
    assert.equal(calls[1].url, '/api/admin/tests/' + record.id + '/preview')
    assert.equal(calls[1].key, undefined)
    const expected = Object.values(questions).map(({ id, revision }) => ({
        question_id: id, revision
    }))
    assert.deepEqual(calls[1].body, {
        action: 'start', revision: record.revision, question_revisions: expected
    })
    assert.deepEqual(previews, [started])
})

test('Для отсчёта берётся только время подготовки варианта', async t => {
    const { saved, replies, run, previews } = setup(t)
    const start = preview(saved)
    for (const timing of ['proxy;dur=200, preview;dur=4000, db;dur=100',
        'preview;dur=-20', 'proxy;dur=500', 'preview;dur=1000ms']) {
        const headers = { 'Server-Timing': timing }
        replies.push(Response.json(start, { headers }))
        assert.equal(await run('preview'), true)
    }
    assert.deepEqual(previews, [
        { ...start, preparationMs: 4000 }, start, start, start
    ])
})

test('Независимый запуск заново сверяет редакции и открывает новое назначение',
    async t => {
        const { saved, params, calls, replies, run, errors } = setup(t)
        saved.data = mixedVersionDetails(publication(saved), true).settings
        const first = preview(saved)
        assert.equal(first.assignment.attempt_limit, 4)
        const fresh = { ...first, preview_id: 'another' }
        const reused = {
            ...first.assignment, attempt_number: 2, attempts_remaining: 2
        }
        const started = []
        params.onPreview = async ({ start, path, signal }) => {
            const previous = await start()
            await closePreview(previous, path, signal)
            started.push(await start())
        }
        for (const response of [
            first, { ...fresh, assignment: reused },
            { ...fresh, state_version: 5 },
            { ...fresh, assignment: undefined }, fresh
        ]) {
            const closed = new Response(null, { status: 204 })
            replies.push(Response.json(first), closed, Response.json(response))
            assert.equal(await run('preview'), response === fresh)
            const [start, close, restart] = calls.splice(0)
            assert.equal(start.body.action, 'start')
            assert.equal(start.body.revision, saved.revision)
            const revisions = start.body.question_revisions
            assert.equal(revisions.length, saved.questions_count)
            assert.deepEqual(close.body, {
                action: 'close', preview_id: first.preview_id, state_version: 1
            })
            assert.deepEqual(restart.body, start.body)
        }
        assert.equal(errors.length, 4)
        assert.deepEqual(started, [fresh])
    })

test('Перед запуском проверяются попытки и срок вопроса', async t => {
    const { saved, replies, run, errors, previews, calls } = setup(t)
    const start = preview(saved)
    start.question_deadline = '2026-12-29T10:01:00Z'
    Object.assign(start.state.question, { max_attempts: 2, hint: 'Подсказка' })
    Object.assign(start.state, {
        attempts_used: 0, attempts_remaining: 2, answer_locked: false,
        time_expired: false, section_expired: [false]
    })
    for (const change of [{ attempts_remaining: 1 }, { time_expired: true }]) {
        const state = { ...start.state, ...change }
        replies.push(Response.json({ ...start, state }))
        assert.equal(await run('preview'), false)
        assert.match(errors.at(-1).message, /предпросмотра/)
        assert.deepEqual(previews, [])
    }
    replies.push(Response.json(start))
    assert.equal(await run('preview'), true)
    assert.deepEqual(previews, [start])
    const actions = calls.map(call => call.body.action)
    assert.deepEqual(actions, ['start', 'start', 'start'])
})

test('После обратного обмена тип и редакция берутся из обновлённого банка',
    async t => {
        const { saved, params, calls, replies, run, errors } = setup(t)
        const [first, previous] = Object.values(params.questions)
        const second = {
            ...previous, revision: previous.revision + 1, type: 'multiple_choice'
        }
        const revision = first.revision + 1
        const updated = { ...first, revision, type: 'gap_fill' }
        const { card } = params
        const sectionId = card.sections[0].id
        const swap = { sectionId, current: first }
        const changed = placeQuestions(card.sections, swap, [second])
        assert.notDeepEqual(changed, card.sections)
        const back = { sectionId, current: second }
        const sections = placeQuestions(changed, back, [updated])
        params.card = { ...card, sections }
        params.dirty = isTestChanged(card, params.card)
        assert.equal(params.dirty, false)
        params.questions = mergeTestQuestions(params.questions, [updated, second])
        const start = preview(saved)
        start.state.question.type = updated.type
        delete start.state.question.options
        const next = preview(saved)
        const section = saved.sections[1]
        next.state_version = 2
        Object.assign(next.state, {
            section_number: 2, section_name: section.name, question_number: 2,
            section_instructions: section.data.instructions,
            navigation: section.data.navigation, answered_count: 1
        })
        next.state.question.item_id = section.items[0].id
        const responses = [start, next, next].map(data => Response.json(data))
        replies.push(...responses)
        params.onPreview = async session => {
            const initial = await session.start()
            const { body } = getTransition(initial, { text: 'Четыре' }, null)
            const moved = await submitPreview(session, initial, body)
            const reread = await readPreview(session, moved)
            assert.deepEqual(reread, next)
        }
        assert.ok(await run('preview'))
        assert.deepEqual(errors, [])
        assert.equal(calls[0].body.question_revisions[0].revision, revision)
        const sent = calls[0].body.question_revisions[1]
        const expected = { question_id: second.id, revision: second.revision }
        assert.deepEqual(sent, expected)
        const actions = calls.map(call => call.body.action)
        assert.deepEqual(actions, ['start', 'move', 'state'])
        assert.equal(saved.sections[0].items[0].question_type, first.type)
    })

test('После PUT подтверждение и запрос используют новую редакцию', async t => {
    const { params, saved, prompts, calls, replies, run } = setup(t)
    params.dirty = true
    params.card.name = 'Новый заголовок'
    params.card.data.attempts.limit = '4'
    params.card.data.attempts.result_policy = 'last'
    params.card.sections[0].items[0].max_answer_attempts = '3'
    const updated = { ...saved, name: params.card.name, revision: 12 }
    const attempts = {
        limit: 4, result_policy: 'last', allow_after_pass: false,
        interval_seconds: 0, reselect_questions: true
    }
    updated.data = {
        ...saved.data, schema_version: 2, passing_mode: 'percent', attempts
    }
    updated.sections = structuredClone(saved.sections)
    updated.sections[0].items[0].max_answer_attempts = 3
    const record = publishedTest(updated)
    record.has_unpublished_changes = true
    const next = publication(record, 2)
    replies.push(Response.json(record), Response.json(next), new TypeError())
    assert.equal(await run('publish'), true)
    assert.deepEqual(calls[0].body.data.attempts, attempts)
    assert.equal(calls[0].body.sections[0].items[0].max_answer_attempts, 3)
    assert.equal(calls[0].body.revision, 6)
    assert.equal(calls[1].body.revision, 12)
    assert.equal(calls[1].body.expected_published_version, 1)
    assert.match(prompts[0].title, /перед публикацией/)
    assert.match(prompts[1].title, /версию 2/)
    assert.match(prompts[1].message, /Новый заголовок.*редакция 12/)
})

test('Ошибки записи и изменение вопросов исключают продолжение', async t => {
    const context = setup(t)
    const { params, saved, calls, replies, writes, errors, run } = context
    params.dirty = true
    params.card.name = ' '
    assert.equal(await run('publish'), false)
    assert.equal(calls.length, 0)
    params.card.name = 'Правки'
    const changed = savedTest()
    changed.name = params.card.name
    changed.revision++
    changed.sections[0].items[0].question_revision++
    replies.push(new TypeError(), Response.json(saved), Response.json(changed))
    assert.equal(await run('publish'), false)
    assert.equal(await run('preview'), false)
    assert.equal(await run('publish'), false)
    assert.equal(errors.length, 3)
    assert.equal(writes.length, 1)
    assert.deepEqual(writes[0].changed, ['01 «Сложение»'])
    assert.deepEqual(calls.map(call => call.method), ['PUT', 'PUT', 'PUT'])
})

test('Восстановление потерянного POST не выпускает версию', async t => {
    const { params, calls, replies, writes, run } = setup(t, newTest())
    const record = savedTest()
    params.dirty = true
    params.card.name = 'Местные изменения'
    replies.push(conflict('test_creation_conflict', { id: record.id }))
    replies.push(Response.json(record))
    assert.equal(await run('publish'), false)
    assert.equal(calls.length, 2)
    assert.equal(writes[0].keepDraft, true)
    assert.equal(writes[0].written, false)
})

test('Конфликт редакции до и после записи требует нового действия', async t => {
    const { params, saved, calls, replies, writes, run } = setup(t)
    const latest = { ...saved, revision: 10 }
    params.dirty = true
    params.ask = prompt => prompt.confirm === 'Сохранить и продолжить'
    replies.push(conflict('test_revision_conflict'))
    assert.equal(await run('publish'), false)
    assert.equal(writes.length, 0)
    params.ask = () => true
    replies.push(conflict('test_revision_conflict'), Response.json(latest))
    assert.equal(await run('preview'), false)
    assert.equal(writes[0].written, false)
    params.dirty = false
    replies.push(conflict('test_revision_conflict'), Response.json(latest))
    assert.equal(await run('publish'), false)
    assert.equal(writes[1].record.revision, 10)
    assert.deepEqual(calls.map(call => call.method), [
        'PUT', 'PUT', 'GET', 'POST', 'GET'
    ])
})

test('Обрыв и неполный ответ сохраняют ключ до подтверждения', async t => {
    const context = setup(t, publishedTest(savedTest()))
    const { saved, calls, replies, prompts, updates, run } = context
    const version = publication(saved, 2)
    const latest = publishedTest(saved, 3)
    replies.push(new TypeError(), Response.json({ ...version, version: 3 }))
    replies.push(Response.json(version), Response.json(latest))
    assert.equal(await run('publish'), false)
    assert.equal(await run('publish'), false)
    assert.equal(await run('publish'), true)
    assert.equal(calls[0].key, calls[1].key)
    assert.equal(calls[1].key, calls[2].key)
    assert.match(prompts[0].message, /Изменений с последней публикации нет/)
    assert.deepEqual(updates[0].record, latest)
    assert.equal(updates[0].message, 'Опубликована версия 2')
    replies.push(new TypeError())
    assert.equal(await run('publish'), false)
    assert.notEqual(calls[4].key, calls[0].key)
    context.params.questions[saved.sections[0].items[0].question_id].revision++
    replies.push(new TypeError())
    assert.equal(await run('publish'), false)
    assert.notEqual(calls[5].key, calls[4].key)
})

test('Конкурирующая публикация и занятый ключ обновляют карточку', async t => {
    const { saved, calls, replies, updates, run } = setup(t)
    for (const code of [
        'test_published_version_conflict', 'test_publication_conflict'
    ]) {
        replies.push(conflict(code), Response.json(publishedTest(saved)))
        assert.equal(await run('publish'), false)
    }
    assert.equal(updates.length, 2)
    assert.equal(updates[0].record.published_version, 1)
    assert.notEqual(calls[0].key, calls[2].key)
    const methods = calls.map(call => call.method)
    assert.deepEqual(methods, ['POST', 'GET', 'POST', 'GET'])
})

test('Конфликт вопросов показывает заголовки и первое размещение', async t => {
    const { saved, replies, updates, writes, errors, run } = setup(t)
    const changes = saved.sections[1].items.map(item => ({
        question_id: item.question_id, title: item.question_title, revision: 4
    }))
    const details = { field: 'question_revisions', changed_questions: changes }
    const latest = savedTest()
    latest.sections[1].items[0].question_revision = 4
    replies.push(conflict('test_question_revision_conflict', details))
    replies.push(Response.json(latest))
    assert.equal(await run('preview'), false)
    assert.deepEqual(updates[0].record, latest)
    assert.match(errors[0].message, /Умножение, Порядок действий/)
    assert.equal(errors[0].field, 'sections[1].items[0].question_id')
    replies.push(conflict('test_question_revision_conflict', details))
    replies.push(Response.json({ ...latest, revision: 10 }))
    assert.equal(await run('publish'), false)
    assert.equal(updates.length, 1)
    assert.equal(writes[0].record.revision, 10)
    assert.equal(writes[0].written, false)
})

test('Ошибка готовности с UUID указывает нужный вопрос', async t => {
    const { saved, replies, errors, run } = setup(t)
    const item = saved.sections[1].items[1]
    const problem = {
        question_id: item.question_id, field: 'question.data',
        message: 'Некорректный эталон'
    }
    replies.push(Response.json(problem, { status: 400 }))
    assert.equal(await run('publish'), false)
    assert.equal(errors[0].message, problem.message)
    assert.equal(errors[0].field, 'sections[1].items[1].question_id')
    const field = 'passing_percent'
    replies.push(Response.json({ field }, { status: 400 }))
    assert.equal(await run('preview'), false)
    assert.equal(errors[1].field, field)
})

test('После публикации не заменяем конструктор чужой редакцией', async t => {
    const { saved, replies, updates, run } = setup(t)
    const latest = publishedTest({ ...saved, name: 'Чужой тест', revision: 20 })
    replies.push(Response.json(publication(saved)), Response.json(latest))
    assert.equal(await run('publish'), true)
    assert.deepEqual(updates[0].record, publishedTest(saved))
    assert.match(updates[0].message, /Опубликована версия 1.*Обновите/)
})

test('Запоздалый ответ и повторный ввод игнорируются', async t => {
    const context = setup(t)
    const { saved, params, requests, calls, replies, updates, run } = context
    const delayed = Promise.withResolvers()
    const sent = Promise.withResolvers()
    replies.push(delayed.promise)
    params.ask = () => {
        sent.resolve()
        return true
    }
    const pending = run('publish')
    await sent.promise
    assert.equal(await run('preview'), false)
    assert.equal(await requests.save(params), false)
    requests.abort()
    delayed.resolve(Response.json(publication(saved)))
    assert.equal(await pending, false)
    assert.equal(calls.length, 1)
    assert.ok(calls[0].signal.aborted)
    assert.deepEqual(updates, [])
    assert.deepEqual(context.errors, [])
})

test('Чужую или повреждённую выдачу сервера отклоняем', () => {
    const saved = savedTest()
    const version = publication(saved)
    checkPublication(version, saved)
    for (const patch of [
        { id: null }, { test_id: crypto.randomUUID() }, { source_revision: 10 },
        { published_by: 'admin' }, { published_by_login: null },
        { restored_from_version_id: version.id }, { published_at: 'вчера' }
    ]) {
        assert.throws(() => checkPublication({ ...version, ...patch }, saved))
    }
    const start = preview(saved)
    checkPreviewStart(start, saved)
    for (const patch of [
        { state: null }, { state_version: 0 }, { preview_id: '' },
        { state: { ...start.state, question: { content: 'Чужой вопрос' } } }
    ]) {
        assert.throws(() => checkPreviewStart({ ...start, ...patch }, saved))
    }
})

test('Закрытие после таймера сверяет состояние предпросмотра', async t => {
    const { saved, requests, calls, replies } = setup(t)
    const { signal } = requests
    const path = 'tests/' + saved.id + '/preview'
    const result = preview(saved)
    const { preview_id } = result
    const code = 'test_preview_state_conflict'
    replies.push(conflict(code), Response.json({ preview_id, state_version: 3 }))
    replies.push(new Response(null, { status: 204 }))
    await closePreview(result, path, signal)
    assert.deepEqual(calls.map(call => call.body), [
        { action: 'close', preview_id, state_version: 1 },
        { action: 'state', preview_id },
        { action: 'close', preview_id, state_version: 3 }
    ])
    replies.push(conflict(code), Response.json({ preview_id: 'чужой' }))
    await assert.rejects(closePreview(result, path, signal), { code })
    replies.push(Response.json({}, { status: 410 }))
    await closePreview(result, path, signal)
    assert.equal(calls.length, 6)
})

test('Старый ответ и отказ от загрузки не меняют тест', async t => {
    const { params, saved, replies, writes, updates, errors, run } = setup(t)
    const code = 'test_published_version_conflict'
    const older = { ...saved, revision: 1 }
    replies.push(conflict(code), Response.json(older))
    assert.equal(await run('publish'), false)
    assert.match(errors[0].message, /устаревшая редакция/)
    const newer = { ...saved, revision: 13 }
    params.ask = prompt => prompt.confirm === 'Опубликовать'
    replies.push(conflict(code), Response.json(newer))
    assert.equal(await run('publish'), false)
    assert.deepEqual(writes, [])
    assert.deepEqual(updates, [])
})

test('Потеря сессии после выпуска сохраняет подтверждение версии', async t => {
    const { saved, replies, errors, updates, run } = setup(t)
    const result = publication(saved)
    replies.push(Response.json(result), Response.json({}, { status: 401 }))
    assert.equal(await run('publish'), false)
    assert.equal(errors[0].status, 401)
    assert.equal(updates[0].record.published_version, 1)
})

test('История проверяет тест, порядок, источник и сводку каждой страницы', () => {
    const saved = publishedTest(savedTest(), 53)
    const rows = history(saved, 53)
    const path = 'tests/' + saved.id + '/versions'
    const page = versionPage(saved, rows)
    const info = getVersionPageInfo(page, path, 0)
    assert.equal(info.published_version, 53)
    assert.equal(info.has_changed_questions, false)
    assert.ok(!Object.hasOwn(info, 'items'))
    const last = versionPage(saved, rows, 50)
    assert.deepEqual(getVersionPageInfo(last, path, 50), info)
    const empty = versionPage(savedTest(), [])
    assert.equal(getVersionPageInfo(empty, path, 0).published_version, null)
    for (const patch of [
        { items: null }, { items: [] }, { total: -1 }, { can_publish: 'да' },
        { published_version: 52 }, { items: rows.toReversed() }
    ]) {
        assert.throws(() => getVersionPageInfo({ ...page, ...patch }, path, 0))
    }
    for (const patch of [
        { test_id: crypto.randomUUID() }, { is_latest: false },
        { restored_from_version: 1 }, { published_at: null },
        { restored_from_version: 53, restored_from_version_id: rows[0].id }
    ]) {
        const items = [{ ...rows[0], ...patch }]
        assert.throws(() => getVersionPageInfo({ ...page, items }, path, 0))
    }
})

test('Исторические настройки, навигация и точные баллы', async t => {
    const { saved, requests, calls, replies } = setup(t)
    const [, , row] = history(saved)
    const past = versionDetails(savedTest(), row)
    past.sections[0].items[0].question_title = 'Прежний текст'
    replies.push(Response.json(past))
    const record = await readVersion(row, requests.signal)
    assert.equal(calls[0].url, '/api/admin/tests/' + saved.id + '/versions/1')
    assert.deepEqual(record, past)
    const fields = Object.fromEntries(getVersionFields(record))
    assert.equal(fields['Редакция теста'], 2)
    assert.match(fields['Шкала'], /От 75 % — Хорошо/)
    assert.equal(fields['Автор'], 'admin')
    const settings = Object.fromEntries(getSettingsFields(record))
    assert.match(settings['Состав результата'], /обратная связь/)
    assert.match(settings['Политика времени'], /только таймер/)
    assert.equal(settings['Попыток прохождения'], 1)
    assert.equal(settings['Засчитываемый результат'], 'Лучшая попытка')
    assert.equal(settings['Карта вопросов'], 'Автоматически по режиму навигации')
    const [main, practice] = record.sections
    const parent = record.settings.navigation
    const first = Object.fromEntries(getSectionFields(main, parent))
    assert.equal(first['Проходной балл'], '60,01 %')
    assert.equal(first['Карта вопросов'], 'Скрыта (автоматически)')
    assert.match(first['Навигация'], /Возврат запрещён/)
    const second = Object.fromEntries(getSectionFields(practice, parent))
    assert.match(second['Навигация'], /Возврат разрешён/)
    assert.match(second['Выбор вопросов'], /Случайная выборка — 1/)
    assert.equal(second['Проходной балл'], 'Без проходного балла')
    assert.equal(second['Карта вопросов'], 'Видна (автоматически)')
    const points = Object.fromEntries(getQuestionFields(practice.items[0]))
    assert.equal(points['Баллы'], '2,5001')
    assert.equal(points['Источник баллов'], 'Тест')
    const regular = Object.fromEntries(getQuestionFields(main.items[0]))
    assert.equal(regular['Источник баллов'], 'Банк вопросов')
    assert.equal(regular['Попыток ответа'], 1)
    assert.equal(saved.sections[0].items[0].question_title, 'Сложение')
    record.settings.grading_scale.enabled = false
    const updated = Object.fromEntries(getVersionFields(record))
    assert.equal(updated['Шкала'], 'Отключена')
    for (const policy of ['hard', 'require_full_time']) {
        record.settings.deadline_policy = policy
        assert.notDeepEqual(getSettingsFields(record), getSettingsFields(past))
    }
})

test('Смешанный снимок 2/2 сохраняет лимиты обоих типов вопросов', async t => {
    const { saved, requests, replies } = setup(t)
    const [row] = history(saved)
    const past = mixedVersionDetails(row)
    replies.push(Response.json(past))
    const record = await readVersion(row, requests.signal)
    const [main, practice] = record.sections
    const [first] = main.items
    const [numeric] = practice.items
    const regular = Object.fromEntries(getQuestionFields(first))
    assert.equal(regular['Попыток ответа'], 1)
    const fields = Object.fromEntries(getQuestionFields(numeric))
    assert.equal(fields['Попыток ответа'], 7)
    assert.equal(fields['Источник лимита'], 'Банк вопросов')
    const rules = Object.fromEntries(getSettingsFields(record))
    assert.equal(rules['Попыток прохождения'], 1)
    assert.equal(rules['Улучшение результата'], 'Нет')
    assert.equal(rules['Интервал между попытками'], '0 с')
})

test('Снимок 3/3 показывает сохранённые правила и точные пороги', async t => {
    const { saved, requests, calls, replies } = setup(t)
    const [row] = history(saved)
    const past = mixedVersionDetails(row, true)
    past.passing_points = JSON.rawJSON('99999999999999.9999')
    past.sections[1].passing_points = JSON.rawJSON('90071992547409.1234')
    replies.push(Response.json(past))
    const record = await readVersion(row, requests.signal)
    assert.equal(calls.length, 1)
    const fields = Object.fromEntries(getVersionFields(record))
    assert.equal(fields['Проходной балл'], '99999999999999,9999 балла')
    const rules = Object.fromEntries(getSettingsFields(record))
    assert.equal(rules['Попыток прохождения'], 4)
    assert.equal(rules['Улучшение результата'], 'Да')
    assert.equal(rules['Интервал между попытками'], '90 с')
    assert.equal(rules['Засчитываемый результат'], 'Последняя попытка')
    assert.equal(rules['Повторная выборка вопросов'], 'Нет')
    assert.equal(rules['Карта вопросов'], 'Видна')
    const [main, practice] = record.sections
    const parent = record.settings.navigation
    const first = Object.fromEntries(getSectionFields(main, parent))
    assert.equal(first['Карта вопросов'], 'Видна (как в тесте)')
    assert.equal(first['Проходной балл'], '60,01 %')
    const second = Object.fromEntries(getSectionFields(practice, parent))
    assert.equal(second['Карта вопросов'], 'Скрыта')
    assert.equal(second['Проходной балл'], '90071992547409,1234 балла')
    const placement = Object.fromEntries(getQuestionFields(practice.items[0]))
    assert.equal(placement['Попыток ответа'], 2)
    assert.equal(placement['Источник лимита'], 'Тест (в банке — 7)')
    const diagnostic = mixedVersionDetails(row, true)
    diagnostic.settings.passing_mode = 'none'
    delete diagnostic.passing_points
    replies.push(Response.json(diagnostic))
    const updated = await readVersion(row, requests.signal)
    const summary = Object.fromEntries(getVersionFields(updated))
    assert.equal(summary['Проходной балл'], 'Без общего порога')
})

test('История отклоняет несогласованные пороги, лимиты и эталоны', async t => {
    const { saved, requests, replies } = setup(t)
    const [row] = history(saved)
    const mixed = mixedVersionDetails(row)
    const extended = mixedVersionDetails(row, true)
    const legacy = versionDetails(saved, row)
    for (const [details, patch] of [
        [legacy, { passing_percent: null }],
        [extended, { passing_points: null }],
        [extended, { passing_points: JSON.rawJSON('99999999999999.99999') }],
        [extended, { passing_percent: 0 }],
        [extended, { settings: { ...extended.settings, attempts: null } }]
    ]) {
        replies.push(Response.json({ ...details, ...patch }))
        await assert.rejects(readVersion(row, requests.signal), /версию теста/)
    }
    for (const [details, patch] of [
        [legacy, { effective_max_answer_attempts: 1 }],
        [mixed, { max_answer_attempts: 7 }],
        [mixed, { effective_max_answer_attempts: 0 }],
        [mixed, {
            effective_max_answer_attempts: undefined,
            default_max_answer_attempts: undefined
        }],
        [extended, { default_max_answer_attempts: 0 }],
        [extended, { max_answer_attempts: null }],
        [extended, { effective_max_answer_attempts: 3 }],
        [extended, {
            max_answer_attempts: 1.5, effective_max_answer_attempts: 1.5
        }],
        [extended, { data: { answers: ['Эталон'] } }],
        [extended, { question: { data: {} } }],
        [extended, { correct_answers: ['Эталон'] }],
        [extended, { explanation: 'Объяснение' }]
    ]) {
        const version = structuredClone(details)
        Object.assign(version.sections[1].items[0], patch)
        replies.push(Response.json(version))
        await assert.rejects(readVersion(row, requests.signal), /версию теста/)
    }
    for (const value of [undefined, null]) {
        const version = structuredClone(extended)
        version.sections[1].passing_points = value
        replies.push(Response.json(version))
        await assert.rejects(readVersion(row, requests.signal), /версию теста/)
    }
})

test('Закрытие версии не передаёт событие родительской карточке', () => {
    const [row] = history(savedTest())
    const events = []
    let view
    function Details() {
        view = useVersionDetails({ row }, () => events.push('close'))
        return null
    }

    const details = createElement(Details)
    renderToStaticMarkup(details)
    assert.equal(view.record, null)
    assert.equal(view.error, '')
    view.dismiss({
        preventDefault: () => events.push('prevent'),
        stopPropagation: () => events.push('stop')
    })
    assert.deepEqual(events, ['prevent', 'stop', 'close'])
})

test('Чужая версия и повреждённое содержимое не открываются', async t => {
    const { saved, requests, replies } = setup(t)
    const [row] = history(saved)
    const past = versionDetails(saved, row)
    const [section] = past.sections
    const question = { ...section.items[0], question_content: {} }
    for (const patch of [
        { test_id: crypto.randomUUID() }, { id: crypto.randomUUID() },
        { version: 1 }, { source_revision: 20 }, { settings: {} },
        { sections: [] }, { sections: [{ ...section, items: [question] }] }
    ]) {
        replies.push(Response.json({ ...past, ...patch }))
        await assert.rejects(readVersion(row, requests.signal), /версию теста/)
    }
})

test('Восстановление пропускает запись и оставляет черновик с прежней revision',
    async t => {
        const context = setup(t, publishedTest(savedTest(), 3))
        const { saved, params, calls, prompts, replies, updates } = context
        const [last, , source] = history(saved)
        params.card.name = ''
        params.dirty = true
        assert.equal(await context.restore(last), false)
        const other = { ...source, test_id: crypto.randomUUID() }
        assert.equal(await context.restore(other), false)
        assert.equal(prompts.length, 0)
        params.ask = () => false
        assert.equal(await context.restore(source), false)
        assert.equal(calls.length, 0)
        params.ask = prompt => prompts.push(prompt)
        const result = restoredVersion(saved, source)
        const latest = {
            ...publishedTest(saved, 4), name: 'Чужая правка', revision: 22,
            has_unpublished_changes: true, has_changed_questions: true,
            changed_questions_count: 2, has_archived_questions: true
        }
        const response = Response.json(result, { status: 201 })
        replies.push(response, Response.json(latest))
        assert.equal(await context.restore(source), true)
        assert.equal(prompts.length, 1)
        assert.match(prompts[0].message, /версия 4 на основе версии 1/)
        assert.equal(prompts[0].confirm, 'Восстановить')
        assert.deepEqual(calls.map(call => call.method), ['POST', 'GET'])
        const root = '/api/admin/tests/' + saved.id
        assert.equal(calls[0].url, root + '/versions/1/restore')
        assert.match(calls[0].key, /^[\da-f-]{36}$/)
        assert.deepEqual(calls[0].body, { expected_published_version: 3 })
        assert.equal(calls[1].url, root)
        assert.equal(updates[0].record.revision, saved.revision)
        assert.equal(updates[0].record.name, saved.name)
        assert.equal(updates[0].record.published_version, 4)
        assert.equal(updates[0].record.changed_questions_count, 2)
        assert.equal(updates[0].record.has_archived_questions, true)
        assert.match(updates[0].message, /изменён другим администратором/)
        assert.equal(params.card.name, '')
        assert.deepEqual(context.writes, [])
    })

test('Повтор восстановления проверяет источник и сохраняет ключ', async t => {
    const context = setup(t, publishedTest(savedTest(), 3))
    const { saved, calls, replies, updates, restore } = context
    const [, other, source] = history(saved)
    const result = restoredVersion(saved, source)
    replies.push(new TypeError(), Response.json(publication(saved, 4)))
    replies.push(Response.json({ ...result, restored_from_version_id: other.id }))
    replies.push(Response.json({ ...result, source_revision: 8 }))
    const latest = publishedTest(saved, 5)
    replies.push(Response.json(result), Response.json(latest))
    for (let attempt = 0; attempt < 4; attempt++) {
        assert.equal(await restore(source), false)
    }
    assert.deepEqual(updates, [])
    assert.equal(await restore(source), true)
    assert.equal(new Set(calls.slice(0, 5).map(call => call.key)).size, 1)
    assert.deepEqual(updates[0].record, latest)
    assert.match(updates[0].message, /Создана версия 4 на основе версии 1/)
    replies.push(new TypeError(), new TypeError())
    assert.equal(await restore(source), false)
    assert.equal(await restore(other), false)
    assert.notEqual(calls[6].key, calls[0].key)
    assert.notEqual(calls[7].key, calls[6].key)
})

test('Конкурирующий выпуск останавливает восстановление до нового согласия',
    async t => {
        const context = setup(t, publishedTest(savedTest(), 3))
        const { saved, prompts, replies, writes, updates, errors } = context
        const [, source] = history(saved)
        const latest = { ...publishedTest(saved, 4), revision: 9 }
        replies.push(conflict('test_published_version_conflict', {
            message: 'Последняя публикация изменилась'
        }), Response.json(latest))
        assert.equal(await context.restore(source), false)
        assert.equal(prompts.length, 1)
        assert.equal(context.calls.length, 2)
        assert.equal(updates[0].record.published_version, 4)
        assert.equal(updates[0].record.revision, saved.revision)
        assert.match(errors[0].message, /публикация изменилась.*администратором/)
        assert.deepEqual(writes, [])
    })

test('Обрыв чтения после восстановления не отменяет версию', async t => {
    const context = setup(t, publishedTest(savedTest(), 3))
    const { saved, replies, updates } = context
    const [, source] = history(saved)
    replies.push(Response.json(restoredVersion(saved, source)), new TypeError())
    assert.equal(await context.restore(source), true)
    assert.equal(updates[0].record.published_version, 4)
    assert.match(updates[0].message, /Создана версия 4.*Обновите/)
})
