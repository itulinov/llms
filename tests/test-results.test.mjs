import assert from 'node:assert/strict'
import test from 'node:test'
import { readmeExamples } from './test-publication-fixtures.mjs'
import {
    readResult as readPortalResult, readAttempts, readReview
} from '../portal/test-results/api.js'
import {
    checkResult, checkAttempts, checkReview
} from '../portal/test-results/response.js'
import { resultContent } from '../portal/test-results/result.js'
import { nodes, stubDocument, visibleText } from './portal-dom-helpers.mjs'
import { createResultSession } from '../portal/test-results/session.js'
import { act } from '../admin/node_modules/react/index.js'
import { openAdminCard } from './admin-card-helpers.mjs'
import {
    getListPath,
    getSectionEntities,
    getStatesAfterSave
} from '../admin/src/AdminWorkspace/helpers.js'
import {
    getEditorCallbacks,
    getRelatedCallbacks
} from '../admin/src/AdminWorkspace/RecordDialog/helpers.js'
import {
    useRelatedResults,
    useResultLinks
} from '../admin/src/TestResults/RelatedResults/useResultLinks.js'
import { getTestPages } from '../admin/src/Tests/TestCard/helpers.js'
import {
    getCellValue,
    getIndicatorByField,
    getRowStateByEntity
} from '../admin/src/AdminWorkspace/RecordTable/RecordRow/helpers.js'
import {
    getFilterForm
} from '../admin/src/TestAssignments/AssignmentFilters/helpers.js'
import {
    getResultFilters,
    getSnapshotPickers
} from '../admin/src/TestResults/ResultFilters/helpers.js'
import {
    getTestNumberText,
    parseTestJSON
} from '../admin/src/Tests/numbers.js'
import {
    getInvalidationRequest,
    getResultColumns,
    positiveInt64
} from '../admin/src/TestResults/helpers.js'
import {
    readResult,
    readResultAttempt,
    readResultAttempts,
    readResultEvents,
    readResultQuestions
} from '../admin/src/TestResults/resultApi.js'
import {
    checkInvalidationConfirmation,
    checkResultAttempt,
    checkResultAttempts,
    checkResultResponse,
    getResultPageInfo
} from '../admin/src/TestResults/resultResponse.js'
import {
    checkResultEvents,
    checkResultQuestions
} from '../admin/src/TestResults/protocolResponse.js'
import { useTestResult } from '../admin/src/TestResults/useTestResult.js'

import {
    getClosePrompt,
    getInvalidationPrompt,
    getRecoveryByState
} from '../admin/src/TestResults/ResultCard/Invalidation/helpers.js'
import {
    getAttemptFields
} from '../admin/src/TestResults/ResultCard/Attempts/helpers.js'
import {
    getAssignmentFields,
    getOutcomeFields,
    getRelatedFields
} from '../admin/src/TestResults/ResultCard/General/helpers.js'
import {
    getSectionFields,
    getSectionRule,
    getSectionTitle
} from '../admin/src/TestResults/ResultCard/Sections/helpers.js'
import {
    getProtocolPage,
    getSectionLabels,
    protocolTime
} from '../admin/src/TestResults/ResultCard/Protocol/helpers.js'
import {
    getQuestionFields,
    getQuestionReview,
    getQuestionSummary
} from '../admin/src/TestResults/ResultCard/Protocol/Question/helpers.js'
import {
    getOptionsByType
} from '../admin/src/TestResults/ResultCard/Protocol/Question/Options/helpers.js'
import {
    getAnswerHistory
} from '../admin/src/TestResults/ResultCard/Protocol/AnswerHistory/helpers.js'
import {
    getAttemptTitle,
    getRequestByPage,
    getResultStatus
} from '../admin/src/TestResults/ResultCard/helpers.js'
import {
    displayTime
} from '../admin/src/TestAssignments/AssignmentCard/helpers.js'
import {
    id,
    employee,
    testId,
    version,
    admin,
    first,
    second,
    section,
    item,
    other,
    start,
    submitted,
    end,
    now,
    base,
    attemptsPath,
    questionsPath,
    reason,
    paging,
    saved,
    confirmation,
    invalidated,
    credited,
    last,
    part,
    attempt,
    question,
    event,
    markup,
    longAnswer,
    protocolQuestions,
    protocolEvents,
    hiddenResult,
    cancelledResult,
    portalSection,
    portalSummary,
    portalResult,
    portalAttempt,
    reviewQuestion,
    reviewItems
} from './test-result-fixtures.mjs'

const protocol = { saved, attempt, ...paging }
const history = { ...protocol, question }
const detail = { saved, attemptId: first }
const page = (...items) => ({ items, total: items.length })

function openResult(t, response = Response.json(saved)) {
    const useModel = useTestResult
    const params = { initialId: id, first: response, useModel, admin }
    return openAdminCard(t, params)
}

test('README: карточка, зачёт, разделы, протокол и события Admin связаны с прохождением', () => {
    const { player, publication, result } = readmeExamples()
    const { list, card, attempts, sections, protocol, events } = result
    const final = player.sequence.at(-1).response
    assert.equal(getResultPageInfo(list, null, 0, 50), 1)
    for (const [field, value] of Object.entries(list.items[0])) {
        if (field !== 'server_time') assert.deepEqual(card[field], value, field)
    }
    checkResultResponse(card, final.assignment_id)
    assert.equal(card.test_version_id, publication['extended-version'].id)
    assert.equal(card.revision, final.revision)
    assert.equal(card.credited_attempt_number, final.credited_result.attempt_number)
    const query = { ...paging, saved: card }
    checkResultAttempts(attempts, query)
    checkResultAttempt(sections, { ...query, attemptId: card.credited_attempt_id })
    const [part] = sections.sections
    const filter = { ...query, attempt: sections, sectionId: part.section_id }
    checkResultQuestions(protocol, filter)
    const [question] = protocol.items
    checkResultEvents(events, { ...filter, question })
    const finish = player.sequence.find(step => step.request.attempt_id === sections.id)
    assert.equal(question.item_id, finish.request.item_id)
    assert.deepEqual(question.answer, finish.request.answer)
    assert.equal(events.items[0].score, final.credited_result.score)
})

test('README: Admin отправляет причину с редакцией карточки и распознаёт конфликт', async t => {
    const { card, invalidate, confirmation, conflict } = readmeExamples().result
    const request = getInvalidationRequest(card, invalidate.reason)
    assert.deepEqual(request.body, invalidate)
    checkInvalidationConfirmation(confirmation, request)
    const view = await openAdminCard(t, {
        admin, initialId: card.id, first: Response.json(card), useModel: useTestResult
    })
    await view.call('setReason', invalidate.reason)
    view.replies.push(Response.json(conflict, { status: 409 }))
    assert.equal(await view.call('invalidate'), false)
    const post = view.calls.at(-1)
    assert.equal(post.path, '/api/admin/test-results/' + card.id + '/invalidate')
    assert.equal(post.method, 'POST')
    assert.deepEqual(parseTestJSON(post.body), invalidate)
    assert.equal(view.card().conflict, conflict.error)
    assert.equal(view.card().error, conflict.message)
    assert.equal(view.card().command.reason, invalidate.reason)
})

test('README: Portal читает зачёт, историю, разбор и только сообщение при ограничении доступа', async t => {
    const { result, player } = readmeExamples()
    const { replies } = portalRequests(t)
    replies.push(result.portal, result['portal-attempts'], result.review, result.hidden, result.invalidated)
    const { id } = result.card
    const { summary } = await readPortalResult(id)
    const history = await readAttempts({ id, summary })
    const selected = history.items.find(row => row.is_credited)
    assert.equal(selected.attempt_number, result.sections.attempt_number)
    assert.equal(selected.score, result.card.score)
    const sectionId = summary.sections[0].section_id
    const review = await readReview({ id, summary, sectionId })
    const [question] = result.protocol.items
    for (const key of ['item_id', 'answer', 'is_correct', 'correct_conditions', 'feedback', 'explanation']) {
        assert.deepEqual(review.items[0][key], question[key], key)
    }
    assert.deepEqual(await readPortalResult(player.hidden.assignment_id), player.hidden.result)
    assert.deepEqual(await readPortalResult(id), { completion_message: 'Результат аннулирован' })
    assert.equal(replies.length, 0)
})

test('Вложенная запись результата обновляет результаты и назначения', () => {
    const entity = 'test-results'
    assert.deepEqual(getSectionEntities().tests, [
        'questions', 'tests', 'test-assignments', entity, 'test-analytics'
    ])
    const results = {
        q: 'Петров', filters: { validity: 'current' }, selected: id,
        revision: 1, filtersOpen: true, filterDraft: { outcome: 'passed' }
    }
    const assignments = { revision: 2, filters: { status: 'completed' } }
    const lists = {
        [entity]: results, 'test-assignments': assignments,
        tests: { revision: 3 }, collaborators: { revision: 4 }
    }
    let updated
    const changed = { current: false }
    const nested = getEditorCallbacks({
        entity, changed,
        refreshLists(name) {
            updated = getStatesAfterSave(lists, name)
        }
    })
    nested.onSaved()
    assert.equal(changed.current, true)
    assert.deepEqual(updated, {
        ...lists, [entity]: { ...results, revision: 2 },
        'test-assignments': { ...assignments, revision: 3 }
    })
    for (const name of ['tests', 'collaborators', 'test-assignments']) {
        assert.equal(getStatesAfterSave(lists, name)[entity], results)
    }
})

test('Вкладка результатов доступна только после сохранения теста', () => {
    const draft = { sections: [] }
    assert.equal(getTestPages(draft).results, undefined)
    const pages = getTestPages(draft, testId)
    assert.equal(pages.results.label, 'Результаты')
    assert.deepEqual(Object.keys(pages).slice(-2), ['assignments', 'results'])
})

for (const [scope, firstColumn] of [
    [{ test_id: testId }, 'collaborator_fullname'],
    [{ collaborator_id: employee }, 'test_name']
]) {
    const [field] = Object.keys(scope)
    test('Связанные результаты сохраняют отбор по ' + field, async t => {
        t.mock.timers.enable({ apis: ['setTimeout'] })
        const opened = []
        function useModel(props) {
            const onOpenRelated = (...args) => opened.push(args)
            const links = useResultLinks({ ...props, onOpenRelated }, scope)
            const list = useRelatedResults(links)
            const { result, setSelected } = list.table
            return { ...list, ...links, setSelected, marker: result.marker }
        }
        const precise = {
            ...saved, score: JSON.rawJSON('99999999999999.9998'),
            max_score: JSON.rawJSON('99999999999999.9999')
        }
        const first = Response.json(page(precise))
        const view = await openAdminCard(t, { admin, useModel, first })
        const { card, call, calls, replies } = view
        await call('changeFilters', { [field]: other, outcome: 'failed' })
        await call('marker', {})
        const settle = () => act(async () => t.mock.timers.tick(0))
        await settle()
        const entity = 'test-results'
        const { columns, result } = card().table
        assert.equal(columns[entity][0][0], firstColumn)
        assert.equal(getTestNumberText(result.items[0].score), '99999999999999.9998')
        assert.equal(calls.length, 1)
        const query = new URL(calls[0].path, 'http://localhost')
        assert.equal(query.pathname, '/api/admin/test-results')
        assert.deepEqual(Object.fromEntries(query.searchParams), {
            ...scope, outcome: 'failed', limit: '50', offset: '0'
        })
        await call('setSelected', id)
        const origin = { isConnected: true }
        await act(() => card().table.open(id, { currentTarget: origin }))
        const [[name, target, trigger, refresh]] = opened
        assert.deepEqual([name, target, trigger], [entity, id, origin])
        assert.equal(card().revision, 0)
        replies.push(Response.json(page(invalidated)))
        await act(refresh)
        await settle()
        assert.equal(card().revision, 1)
        assert.equal(card().table.selected, id)
        assert.equal(card().table.result.items[0].validity, 'invalidated')
        assert.equal(calls[1].path, calls[0].path)

        // Пока список обновлялся, пользователь мог уже перейти к фильтрам.
        await act(() => card().table.open(id, { currentTarget: origin }))
        const refreshAgain = opened[1][3]
        const focus = t.mock.fn()
        card().search.current = { focus }
        document.body = {}
        document.activeElement = scope.test_id ? document.body : {}
        origin.isConnected = false
        replies.push(Response.json(page()))
        await act(refreshAgain)
        await settle()
        assert.equal(card().table.selected, null)
        assert.equal(card().canOpen, false)
        assert.equal(focus.mock.callCount(), scope.test_id ? 1 : 0)
        assert.equal(view.log.saved, 0)
        assert.deepEqual(view.log.dirty, [])
    })
}

test('Повторное открытие того же результата обновляет исходную карточку',
async t => {
    const opened = []
    const onOpenRelated = (...args) => opened.push(args)
    const useModel = props => useTestResult({ ...props, onOpenRelated })
    const first = Response.json(saved)
    const view = await openAdminCard(t, { admin, initialId: id, first, useModel })
    const { card, call, calls, replies } = view
    const entity = 'test-results'
    const editor = { entity, id }
    const events = []
    const refreshLists = (...args) => events.push(args)
    const changed = { current: false }
    for (const target of [other, id]) {
        await call('openRelated', 'test-assignments', id, {})
        const [, , , refresh] = opened.at(-1)
        const parent = getRelatedCallbacks({ editor, changed, refresh, refreshLists })
        const child = getRelatedCallbacks({
            editor: { entity: 'test-assignments', id },
            changed: { current: false }, refreshLists: parent.refreshLists
        })
        child.refreshLists(entity, target)
        child.refresh()
        assert.equal(calls.length, 1)
        if (target === id) {
            replies.push(Response.json(invalidated))
        }
        await act(async () => { await parent.refresh() })
    }
    assert.deepEqual(events, [[entity, other], [entity, id]])
    assert.equal(changed.current, true)
    assert.equal(calls.length, 2)
    assert.equal(calls[1].path, base)
    assert.equal(card().saved.invalidation_reason, reason)
    assert.equal(view.log.saved, 0)
})

test('Фильтры передают UUID и время в UTC отдельно от поиска', () => {
    const q = 'Петров + 5 & 1'
    const draft = {
        ...saved, subdivision_id: section, org_id: other,
        q: 'чужой поиск', offset: 100, limit: 1, status: 'completed',
        outcome: 'failed', finished_from: '2026-12-30T23:45:07.012',
        finished_to: '2027-01-01T00:00'
    }
    const filters = getResultFilters(draft)
    const path = getListPath('test-results', { q, filters })
    const url = new URL(path, 'http://localhost/api/admin/')
    assert.equal(url.pathname, '/api/admin/test-results')
    assert.deepEqual(Object.fromEntries(url.searchParams), {
        q, test_id: testId, test_version_id: version, collaborator_id: employee,
        subdivision_id: section, org_id: other, outcome: 'failed',
        validity: 'current',
        finished_from: new Date(2026, 11, 30, 23, 45, 7, 12).toISOString(),
        finished_to: new Date(2027, 0, 1).toISOString()
    })
    assert.deepEqual(getResultFilters({
        test_version_id: version, outcome: '', validity: '', finished_from: ''
    }), {})
    for (const [field, value] of [
        ['test_id', 'x'], ['org_id', '0'], ['outcome', 'toString'],
        ['validity', 'completed'], ['finished_from', '2026-02-29T12:00']
    ]) {
        assert.throws(() => getResultFilters({ [field]: value }), { field })
    }
})

test('Организация и подразделение снимка выбираются независимо', () => {
    const card = {}
    const change = patch => Object.assign(card, patch)
    const picker = () => getSnapshotPickers({ card, change })
    const org = { id, name: 'Филиал', code: '01' }
    const unit = { id: section, name: 'Отдел', org_name: 'Новая организация' }
    picker().org.onChange(org)
    assert.equal(picker().subdivision.path, 'subdivisions')
    picker().subdivision.onChange(unit)
    const selected = picker()
    assert.equal(selected.org.name, org.name)
    assert.equal(selected.subdivision.name, unit.name)
    assert.equal(selected.org.columns[1][1](org), org.code)
    assert.equal(selected.subdivision.columns[0][1](unit), unit.name)
    assert.equal(selected.subdivision.columns[1][1](unit), unit.org_name)
    selected.org.onChange(null)
    assert.deepEqual(getResultFilters(card), { subdivision_id: unit.id })
    selected.subdivision.onChange(null)
    assert.deepEqual(getResultFilters(card), {})
})

test('Ошибка периода сохраняет выдачу, сброс сохраняет поиск', () => {
    const filters = { validity: 'expired' }
    const state = { filters, filterValues: filters, q: 'Архив', selected: id }
    const updateState = patch => Object.assign(state, patch)
    const params = patch => updateState({ ...patch, selected: null })
    const model = { state, params, updateState }
    const form = () => getFilterForm(model, getResultFilters)
    let focused
    const event = {
        preventDefault() {},
        currentTarget: {
            querySelector: field => ({ focus() { focused = field } })
        }
    }
    const local = '2026-12-31T12:00'
    form().change({ finished_from: local, finished_to: '2026-12-31T11:59' })
    form().apply(event)
    assert.match(state.filterError, /периода/)
    assert.match(focused, /finished_to/)
    assert.equal(state.filters, filters)
    assert.equal(state.selected, id)
    form().change({ finished_to: local, outcome: 'diagnostic' })
    form().apply(event)
    assert.equal(state.filterError, null)
    assert.equal(state.selected, null)
    assert.equal(form().card.finished_from, local)
    const utc = new Date(local).toISOString()
    assert.deepEqual(state.filters, {
        ...filters, outcome: 'diagnostic', finished_from: utc, finished_to: utc
    })
    form().reset()
    assert.deepEqual(form().card, {})
    assert.deepEqual(state.filters, {})
    assert.equal(state.q, 'Архив')
})

test('Список проверяет состав страницы, UUID, сроки и точность до показа', () => {
    const info = (value, offset = 0) =>
        getResultPageInfo(value, 'test-results', offset, 50)
    assert.equal(info(page()), 0)
    assert.equal(info({ ...page(saved), total: 51 }, 50), 51)
    assert.equal(info({ ...page(), total: 49 }, 50), 49)
    for (const value of [
        null, {}, { total: -1, items: [] }, { ...page(saved), total: 2 },
        page(saved, saved), page({ ...saved, credited_attempt_id: 'x' }),
        page({ ...saved, valid_until: start }), page({ ...saved, score: '0' })
    ]) {
        assert.throws(() => info(value), /результатов/)
    }
})

test('Публикация без названия не скрывает остальные результаты страницы', () => {
    const entity = 'test-results'
    for (const test_name of ['', '   ']) {
        const broken = { ...saved, id: other, test_name }
        const mixed = page(broken, saved)
        assert.equal(getResultPageInfo(mixed, entity, 0, 50), 2)
        const label = 'Название теста недоступно'
        assert.equal(getCellValue(entity, 'test_name', broken), label)
        assert.ok(getRowStateByEntity(entity, broken).description.startsWith(label))
        assert.equal(getCellValue(entity, 'test_name', saved), saved.test_name)
        assert.throws(() => checkResultResponse(broken, other), /карточку/)
    }
})

test('Итог и состояние действия независимы от округлённого процента', () => {
    const entity = 'test-results'
    const value = (field, row = saved) => getCellValue(entity, field, row)
    const columns = getResultColumns()
    assert.equal(columns.length, 11)
    assert.equal(value('finished_at'), displayTime(saved.finished_at))
    assert.equal(value('score'), '7,4999 из 10')
    assert.equal(value('score_percent'), '75,00 %')
    assert.equal(value('grade'), '—')
    assert.equal(value('valid_until'), 'Бессрочно')
    const big = {
        ...saved, score: parseTestJSON('99999999999999.9998'),
        max_score: parseTestJSON('99999999999999.9999')
    }
    const expected = '99999999999999,9998 из 99999999999999,9999'
    assert.equal(value('score', big), expected)
    assert.equal(value('score', last), '0 из 10')
    assert.equal(value('score_percent', last), '0,00 %')
    for (const [passed, status, label] of [
        [null, 'diagnostic', 'Диагностический тест'],
        [false, 'failed', 'Не пройден'], [true, 'passed', 'Пройден']
    ]) {
        for (const [validity, text] of [
            ['current', 'Действует'], ['expired', 'Срок истёк'],
            ['invalidated', 'Аннулирован']
        ]) {
            const row = { ...saved, is_passed: passed, validity }
            assert.equal(value('is_passed', row), label)
            assert.equal(value('validity', row), text)
            assert.equal(getIndicatorByField(entity, 'is_passed', row), status)
            assert.equal(getIndicatorByField(entity, 'validity', row), validity)
            const { description } = getRowStateByEntity(entity, row)
            const title = 'Проверка, версия 3, ' + label + ', ' + text
            assert.equal(description, title)
        }
    }
})

test('Маршруты Admin, точные баллы, микросекунды и зачёт', async t => {
    const replies = [
        saved, page(credited, last), attempt, page(question),
        { items: [event], total: 2 }
    ]
    const fetch = t.mock.method(globalThis, 'fetch', () => {
        const data = replies.shift()
        return Response.json(data)
    })
    const { signal } = new AbortController()
    const record = await readResult(id, signal)
    assert.deepEqual(record, saved)
    assert.equal(record.is_passed, false)
    assert.equal(record.score_percent, 75)
    const attempts = await readResultAttempts({ saved }, signal)
    assert.deepEqual(attempts.items, [credited, last])
    assert.deepEqual(await readResultAttempt(detail, signal), attempt)
    const sectionId = section.toUpperCase()
    const result = await readResultQuestions({ ...protocol, sectionId }, signal)
    assert.deepEqual(result.items, [question])
    const query = { ...history, offset: 1, limit: 1 }
    const events = await readResultEvents(query, signal)
    assert.deepEqual(events.items, [event])
    const paths = fetch.mock.calls.map(call => call.arguments[0])
    assert.deepEqual(paths, [
        base, attemptsPath + '?limit=50&offset=0', attemptsPath + '/' + first,
        questionsPath + '?limit=50&offset=0&section_id=' + section,
        questionsPath + '/' + item + '/events?limit=1&offset=1'
    ])
    assert.ok(fetch.mock.calls.every(call => call.arguments[1].method === 'GET'))
})

test('Граница срока, диагностика и целые PostgreSQL без округления', () => {
    const maximum = parseTestJSON('99999999999999.9999')
    const score = parseTestJSON('99999999999999.9998')
    const revision = parseTestJSON('9223372036854775807')
    const big = { ...saved, revision, score, max_score: maximum, is_passed: null }
    checkResultResponse(big, id)
    assert.equal(positiveInt64(big.revision), 9223372036854775807n)
    assert.equal(getTestNumberText(big.score), '99999999999999.9998')
    const excess = { ...big, max_score: score, score: maximum }
    assert.throws(() => checkResultResponse(excess, id))
    checkResultResponse({ ...saved, valid_until: now, validity: 'expired' }, id)
    const future = '2026-12-31T14:02:00.000001Z'
    checkResultResponse({ ...saved, valid_until: future }, id)
    checkResultResponse({ ...invalidated, valid_until: start }, id)
    assert.throws(() => checkResultResponse(saved, id, 8n), /устаревшая/)
    for (const change of [
        { revision: parseTestJSON('9223372036854775808') }, { revision: 1.5 },
        { revision: '7' }, { id: other }, { org_id: 1 }, { source_type: 'foo' },
        { score: '0' }, { score: -1 }, { score: 0.00001 }, { max_score: 0 },
        { score_percent: 75.001 }, { score_percent: 101 }, { grade: {} },
        { version: null }, { result_policy: 'last' }, { attempts_started: 0 },
        { duration_seconds: 0.0000001 }, { duration_seconds: '0' },
        { finish_reason: 'cancelled' }, { is_passed: 1 }, { test_name: '' },
        { credited_finished_at: '2026-12-31T11:59:59.999999Z' },
        { valid_until: now }, { validity: 'invalidated' },
        { invalidated_by: admin },
        { validity: 'expired' }, { valid_until: '2026-02-29T15:00:00Z' },
        { test_version_id: null }, { credited_attempt_id: 1 }
    ]) {
        assert.throws(() => checkResultResponse({ ...saved, ...change }, id),
            /карточку/)
    }
})

test('Ошибки HTTP и JSON, отмена и параметры запроса до отправки', async t => {
    const replies = [
        Response.json({ error: 'test_result_not_found' }, { status: 404 }),
        new Response('{'), new Response(null, { status: 204 })
    ]
    const fetch = t.mock.method(globalThis, 'fetch', () => replies.shift())
    const controller = new AbortController()
    const { signal } = controller
    await assert.rejects(readResult(id, signal), {
        status: 404, code: 'test_result_not_found'
    })
    await assert.rejects(readResult(id, signal), /ответ сервера/)
    await assert.rejects(readResult(id, signal), /карточку/)
    await assert.rejects(readResult('../x', signal), /идентификатор/)
    const wrong = { ...attempt, assignment_id: other }
    await assert.rejects(readResultQuestions({ saved, attempt: wrong }, signal))
    await assert.rejects(readResultAttempt({ saved, attemptId: '!' }, signal))
    const wrongPart = { ...protocol, sectionId: other }
    await assert.rejects(readResultQuestions(wrongPart, signal))
    const foreign = { ...question, attempt_id: second }
    const invalid = { ...question, item_id: '../' }
    for (const question of [foreign, invalid]) {
        const query = { ...history, question }
        await assert.rejects(readResultEvents(query, signal))
    }
    const queries = [
        { limit: 101 }, { limit: 0 }, { offset: -1 }, { offset: '0' },
        { offset: 9223372036854775808n }
    ]
    for (const query of queries) {
        await assert.rejects(readResultAttempts({ saved, ...query }, signal))
    }
    controller.abort()
    await assert.rejects(readResult(id, signal), { name: 'AbortError' })
    assert.equal(fetch.mock.callCount(), 3)
})

test('Принадлежность попыток, зачёт, порядок и целостность разделов', () => {
    const query = { ...paging, saved }
    checkResultAttempts({ items: [], total: 2 }, { ...query, offset: 3 })
    for (const bad of [
        null, {}, page(credited), page(last, credited), page(credited, credited),
        page(credited, { ...last, assignment_id: other }),
        page({ ...credited, score: 7.5 }, last),
        page({ ...credited, is_credited: false }, last),
        page(credited, { ...last, is_credited: true }),
        page(credited, { ...last, effective_due_at: 'сегодня' }),
        { total: 2, items: [credited] }
    ]) {
        assert.throws(() => checkResultAttempts(bad, query))
    }
    const unopened = {
        ...part, section_id: other, section_number: 2, started_at: null,
        finished_at: null, duration_seconds: null, finish_reason: null,
        passing_percent: null, passing_points: 0.0001, answered_count: 0,
        score: 0, score_percent: 0
    }
    const sections = [part, unopened]
    const timed = { ...attempt, ...last, issued_count: 2, sections }
    checkResultAttempt(timed, { saved, attemptId: second })
    const legacy = { ...attempt, legacy: true, sections: [], issued_count: 0 }
    checkResultAttempt(legacy, detail)
    const diagnostic = { ...part, passing_percent: null, is_passed: null }
    checkResultAttempt({ ...attempt, sections: [diagnostic] }, detail)
    for (const change of [
        { id: other }, { sections: null }, { sections: [] }, { issued_count: 2 },
        { sections: [part, { ...part, section_number: 2 }], issued_count: 2 },
        { sections: [{ ...part, passing_points: 1 }] },
        { sections: [{ ...part, answered_count: 2 }] },
        { sections: [{ ...part, section_number: 0 }] },
        { sections: [{ ...part, passing_percent: null }] },
        { sections: [{ ...part, started_at: null }] }
    ]) {
        assert.throws(() => checkResultAttempt({ ...attempt, ...change }, detail))
    }
})

const options = [{ id: first, text: 'А' }, { id: second, text: 'Б' }]
const pairs = [
    { left_id: first, right_id: item },
    { left_id: second, right_id: section }
]
const right = [{ id: item, text: 'А' }, { id: section, text: 'А' }]

function withAnswer(type, answer, fields = {}) {
    const row = { ...question, type, answer, ...fields }
    delete row.correct_conditions
    return { ...row, correct_answers: [answer] }
}

test('Выданные варианты, решения шести типов, условия и текст ответов', () => {
    const choice = { option_id: first }
    const single = withAnswer('multiple_choice', choice, { options })
    const multiple = withAnswer('multiple_response', {
        option_ids: [first, second]
    }, { options, max_choices: 2 })
    const ranking = { ordered_ids: [second, first] }
    const order = withAnswer('order', ranking, { options })
    const match = withAnswer('match_item', { pairs }, { left: options, right })
    const text = withAnswer('gap_fill', { text: '<a>\nтекст' })
    const number = withAnswer('numerical_fill_in_blank', { value: -0.000001 })
    const condition = { operator: 'contains', text: 'текст' }
    const gap = { ...question, type: text.type, answer: text.answer,
        correct_conditions: [condition] }
    for (const row of [single, multiple, order, match, text, number, gap]) {
        checkResultQuestions(page(row), protocol)
    }
    for (const row of [
        { ...single, options: undefined },
        { ...single, options: [options[0], options[0]] },
        { ...single, answer: { option_id: other } },
        { ...single, correct_answers: [{ option_id: 'чужой' }] },
        { ...multiple, answer: { option_ids: [first, first.toUpperCase()] } },
        { ...multiple, max_choices: 1 },
        { ...order, answer: { ordered_ids: [first] } },
        { ...match, answer: { pairs: [pairs[0], pairs[0]] } },
        { ...match, answer: { pairs: null } }, { ...match, right: [] },
        { ...number, answer: { value: 1, text: '1' } },
        { ...text, answer: { text: ' ' } }, { ...gap, correct_answers: [] },
        { ...gap, correct_conditions: [{ operator: 'eq', text: '' }] }
    ]) {
        assert.throws(() => checkResultQuestions(page(row), protocol), /вопрос/)
    }
})

test('Протокол проверяет размещения, оценки и лимиты с учётом legacy', () => {
    const missing = { ...question, attempts_used: 0, started_at: null,
        question_deadline: null, time_expired: false, answer: null,
        is_correct: null, answered_at: null }
    checkResultQuestions(page(missing), protocol)
    const legacy = { ...attempt, legacy: true, sections: [] }
    const query = { ...protocol, attempt: legacy }
    const row = withAnswer('multiple_choice', { option_id: first }, {
        position: 7, section_position: 2, is_correct: null, score: null,
        attempts_used: 0, answered_at: null, max_attempts: undefined,
        question_deadline: null, time_expired: false
    })
    checkResultQuestions(page(row), query)
    const migrated = { event_type: 'legacy', sequence_number: 1,
        attempt_number: null, answered_at: null, score: null,
        answer: row.answer, is_correct: null }
    checkResultEvents(page(migrated), { ...query, question: row })
    const events = page(migrated)
    assert.throws(() => checkResultEvents(events, { ...history, question: row }))
    assert.throws(() => checkResultQuestions(page(row), protocol))
    assert.throws(() => checkResultQuestions(page(missing, question), protocol))
    for (const change of [
        { attempt_id: second }, { section_id: other }, { item_id: '!' },
        { position: 2 }, { section_position: 2 }, { question_revision: 0 },
        { question_id: null }, { type: 'unknown' }, { max_attempts: 1 },
        { attempts_used: 0 }, { attempts_used: 3 }, { attempts_used: -1 },
        { is_correct: null }, { cleared: true }, { answer: null },
        { question_deadline: start }, { question_deadline: null },
        { started_at: end }, { answered_at: null }, { time_expired: 1 },
        { score: 10.0001 }, { score: null }, { max_score: 100000000 },
        { score: 0.00001 }, { answer: { value: 0.0000001 } },
        { explanation: 42 }, { feedback: 42 }, { correct_conditions: [] },
        { correct_conditions: [{ operator: 'range', value: 1, upper_bound: 0 }] },
        { correct_conditions: [
            { operator: 'tolerance', value: 1, tolerance: -1 }
        ] }
    ]) {
        const invalid = page({ ...question, ...change })
        assert.throws(() => checkResultQuestions(invalid, protocol))
    }
})

test('После переноса номер отправки может отличаться от номера события', () => {
    const migrated = {
        ...event, event_type: 'legacy', sequence_number: 1,
        attempt_number: null, answer: { value: 3 }
    }
    const query = {
        ...history, attempt: { ...attempt, legacy: true },
        question: { ...question, attempts_used: 3, max_attempts: 3 }
    }
    const latest = { ...event, attempt_number: 3 }
    checkResultEvents(page(migrated, latest), query)
    assert.throws(() => checkResultEvents(page(migrated, event), query), /Событие/)
})

test('События проверяются по последовательности и последнему ответу', () => {
    const original = {
        ...event, sequence_number: 1, attempt_number: 1, answer: { value: 3 }
    }
    checkResultEvents(page(original, event), history)
    for (const change of [
        { sequence_number: 1 }, { attempt_number: 1 },
        { attempt_number: null }, { attempt_number: 3 },
        { answer: { value: 2 } }, { answer: { text: 'нет' } }, { score: 1 },
        { is_correct: true }, { answered_at: null }, { event_type: 'other' }
    ]) {
        const events = page(original, { ...event, ...change })
        assert.throws(() => checkResultEvents(events, history))
    }
    const cleared = {
        ...question, max_attempts: 1, attempts_used: 0, cleared: true,
        answer: null, is_correct: null, answered_at: null
    }
    const query = { ...history, question: cleared }
    const submitted = { ...original, attempt_number: null }
    const erased = {
        ...event, event_type: 'cleared', attempt_number: null,
        answer: null, is_correct: null, answered_at: end
    }
    const events = page(submitted, erased)
    checkResultQuestions(page(cleared), protocol)
    checkResultEvents(events, query)
    assert.throws(() => checkResultEvents(page(), query))
    assert.throws(() => checkResultEvents(page(submitted), query))
    assert.throws(() => checkResultEvents(page(original, erased), query))
    const skipped = { ...cleared, cleared: false }
    checkResultEvents(page(), { ...query, question: skipped })
    const empty = { ...query, question: skipped }
    assert.throws(() => checkResultEvents(events, empty))
})

test('Смена результата скрывает запоздалые ответы и ошибки', async t => {
    const pending = Promise.withResolvers()
    const view = await openResult(t, pending.promise)
    const { calls, replies, card, log } = view
    assert.ok(card().busy)
    assert.equal(getRequestByPage(card()).status, 'Загрузка результата…')
    replies.push(Response.json({ ...saved, id: other }))
    await view.show(other)
    assert.ok(calls[0].signal.aborted)
    assert.equal(card().saved.id, other)
    await act(async () => pending.resolve(Response.json({}, { status: 401 })))
    assert.equal(log.unauthorized, 0)
    assert.equal(card().saved.id, other)
    assert.equal(card().error, undefined)
    replies.push(Response.json({}, { status: 403 }))
    await view.show(id)
    assert.equal(log.unauthorized, 1)
    assert.equal(card().saved, undefined)
    assert.match(card().error, /запрещён/)
    const failed = getRequestByPage(card())
    assert.equal(failed.error, card().error)
    assert.equal(failed.data, undefined)
    replies.push(Response.json(saved))
    await act(failed.retry)
    assert.equal(card().attemptId, first)
    assert.equal(getRequestByPage(card()).data.id, id)
    assert.equal(card().error, undefined)
})

test('Хук сбрасывает зависимые данные и отменяет старые запросы', async t => {
    const { card, calls, replies, call, log } = await openResult(t)
    assert.equal(card().attemptId, first)
    assert.equal(calls.length, 1)
    replies.push(Response.json(page(credited, last)))
    await call('setPage', 'attempts')
    assert.deepEqual(card().attempts.data.items, [credited, last])
    replies.push(Response.json({ items: [], total: 2 }))
    await call('showAttempts', 50)
    assert.equal(card().attempts.offset, 50)
    assert.deepEqual(card().attempts.data.items, [])
    const pending = Promise.withResolvers()
    replies.push(pending.promise)
    await call('setPage', 'sections')
    const loading = calls.at(-1)
    assert.ok(card().selected.busy)
    const otherPart = { ...part, section_id: other }
    replies.push(Response.json({ ...attempt, ...last, sections: [otherPart] }))
    await call('selectAttempt', second)
    assert.ok(loading.signal.aborted)
    assert.equal(card().selected.data.id, second)
    await act(async () => pending.resolve(Response.json(attempt)))
    assert.equal(card().selected.data.id, second)
    await call('selectSection', other)
    const oldQuestions = Promise.withResolvers()
    replies.push(oldQuestions.promise)
    await call('setPage', 'protocol')
    const filtering = calls.at(-1)
    assert.ok(filtering.path.endsWith('section_id=' + other))
    replies.push(Response.json(attempt), Response.json(page(question)))
    await call('selectAttempt', first)
    assert.ok(filtering.signal.aborted)
    assert.equal(card().sectionId, null)
    assert.equal(card().questions.data.items[0].attempt_id, first)
    await act(async () => oldQuestions.reject(new Error('старый запрос')))
    assert.equal(card().questions.error, undefined)
    const oldEvents = Promise.withResolvers()
    replies.push(oldEvents.promise)
    await call('selectQuestion', item)
    assert.deepEqual(card().question, question)
    const eventRequest = calls.at(-1)
    assert.ok(eventRequest.path.includes('/' + item + '/events?'))
    replies.push(Response.json(page(question)))
    await call('selectSection', section)
    assert.ok(eventRequest.signal.aborted)
    assert.equal(card().question, undefined)
    assert.equal(card().events.data, undefined)
    await act(async () => oldEvents.resolve(Response.json({}, { status: 403 })))
    assert.equal(log.unauthorized, 0)
    assert.equal(card().sectionId, section)
    assert.equal(card().events.error, undefined)
    assert.equal(card().questions.data.items[0].item_id, item)
})

test('Повтор страницы сохраняет выбор и не перезагружает карточку', async t => {
    const { card, call, calls, replies, log } = await openResult(t)
    replies.push(Response.json(attempt), new TypeError('offline'))
    await call('setPage', 'protocol')
    const failed = getRequestByPage(card())
    assert.match(failed.error, /связаться/)
    assert.equal(failed.keepPanel, true)
    replies.push(Response.json(page(question)))
    await act(failed.retry)
    assert.equal(calls.at(-1).path, calls.at(-2).path)
    assert.equal(card().questions.error, undefined)
    replies.push(Response.json({}, { status: 401 }))
    await call('selectQuestion', item)
    assert.equal(log.unauthorized, 1)
    assert.match(card().events.error, /Сессия/)
    replies.push(Response.json({ total: 2, items: [event] }))
    await call('showEvents', 1)
    assert.deepEqual(card().events.data.items, [event])
    assert.equal(card().itemId, item)
    replies.push(Response.json({ total: 1, items: [] }))
    await call('showQuestions', 50)
    assert.equal(card().itemId, null)
    assert.equal(card().events.data, undefined)
    assert.deepEqual(card().questions.data.items, [])
    assert.equal(calls.filter(call => call.path === base).length, 1)
})

test('Причина обязательна, учитываются байты JSON и пределы редакции', () => {
    const invalid = ['', null, ' \n\u0085', 'a\0b', '\ud800', 'я'.repeat(4096)]
    for (const input of invalid) {
        const build = () => getInvalidationRequest(saved, input)
        assert.throws(build, { field: 'reason' })
    }
    assert.throws(() => getInvalidationRequest(invalidated, reason))
    const request = getInvalidationRequest(saved, ' \n' + reason + '\u0085')
    assert.deepEqual(request.body, { revision: 7, reason })
    assert.equal(request.id, id)
    assert.match(request.key, /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/)
    checkInvalidationConfirmation(confirmation, request)
    for (const reply of [
        null, { ...confirmation, assignment_id: other },
        { ...confirmation, revision: 7 }, { ...confirmation, revision: 9 },
        { ...confirmation, operation_id: 'bad' }
    ]) {
        assert.throws(() => checkInvalidationConfirmation(reply, request),
            /подтвердить/)
    }
})

test('Пустая причина и отмена подтверждения не приводят к POST', async t => {
    const { card, call, calls, log } = await openResult(t)
    const origin = {}
    const prompt = () => getInvalidationPrompt(card(), origin)
    assert.equal(prompt(), null)
    await call('setReason', '  ')
    assert.equal(prompt().origin, origin)
    assert.match(prompt().message, /Петров.*\n.*Проверка.*версия 3/)
    assert.match(prompt().message, /необратимо/)
    await act(async () => {
        assert.equal(await prompt().answer(true), false)
    })
    assert.match(card().error, /причину/)
    assert.equal(card().interrupted, false)
    assert.equal(getRequestByPage(card()).data.id, id)
    await call('setReason', reason)
    assert.equal(card().error, undefined)
    await act(() => prompt().answer(false))
    assert.equal(prompt(), null)
    assert.equal(card().dirty, false)
    assert.equal(card().command, null)
    assert.equal(log.saved, 0)
    assert.equal(calls.length, 1)
})

test('После нового входа черновик не отправляется без подтверждения', async t => {
    const view = await openResult(t)
    const { card, call, calls } = view
    await call('setReason', reason)
    await view.expire()
    await view.show(null)
    await view.login(admin)
    assert.equal(card().command.reason, reason)
    assert.ok(card().confirming)
    assert.equal(calls.length, 1)
    await view.logout()
    await view.login(admin)
    assert.equal(card().command, undefined)
    assert.equal(card().dirty, false)
})

test('Обрыв POST, двойное нажатие, повторный вход и точный повтор', async t => {
    const revision = parseTestJSON('9007199254740993')
    const next = parseTestJSON('9007199254740994')
    const max_score = parseTestJSON('99999999999999.9999')
    const score = parseTestJSON('99999999999999.9998')
    const record = { ...saved, score, max_score, revision,
        valid_until: end, validity: 'expired' }
    const view = await openResult(t, Response.json(record))
    const { card, call, calls, log, replies } = view
    assert.equal(await call('retry'), false)
    assert.equal(await call('invalidate'), false)
    assert.match(card().error, /причину/)
    await call('setReason', ' ' + reason + ' ')
    const wait = Promise.withResolvers()
    replies.push(wait.promise)
    const submit = card().invalidate
    await act(async () => {
        const pending = submit()
        assert.equal(await submit(), false)
        wait.reject(new TypeError('обрыв'))
        assert.equal(await pending, false)
    })
    assert.equal(calls.length, 2)
    const sent = calls[1]
    assert.equal(sent.method, 'POST')
    assert.equal(sent.path, base + '/invalidate')
    assert.equal(sent.headers['Content-Type'], 'application/json')
    const body = '{"revision":9007199254740993,"reason":"' + reason + '"}'
    assert.equal(sent.body, body)
    assert.match(card().error, /связаться/)
    assert.ok(card().dirty)
    assert.ok(card().interrupted)
    assert.equal(getInvalidationPrompt(card()), null)
    const recovery = getRecoveryByState(card())
    assert.equal(recovery.resume, card().retry)
    assert.match(recovery.warning, /Сервер мог аннулировать/)
    const decisions = []
    const close = {
        confirming: true, finish: () => decisions.push('finish'),
        cancel: () => decisions.push('cancel')
    }
    assert.equal(getClosePrompt(null), null)
    const closePrompt = getClosePrompt(close, recovery.warning)
    closePrompt.answer(false)
    closePrompt.answer(true)
    assert.deepEqual(decisions, ['cancel', 'finish'])
    assert.equal(card().pending.key, sent.headers['Idempotency-Key'])
    assert.equal(await call('reload'), false)
    await call('setReason', 'изменить')
    assert.equal(await call('invalidate'), false)
    await view.expire()
    await view.show(null)
    await view.login(admin)
    assert.equal(calls.length, 2)
    assert.equal(card().pending.key, sent.headers['Idempotency-Key'])
    assert.equal(card().command.reason, ' ' + reason + ' ')
    const updated = { ...invalidated, score, max_score, revision: next,
        valid_until: end }
    replies.push(Response.json({ ...confirmation, revision: next }))
    replies.push(Response.json(updated))
    assert.equal(await call('retry'), true)
    assert.equal(calls[2].method, 'POST')
    assert.equal(calls[2].body, sent.body)
    assert.deepEqual(calls[2].headers, sent.headers)
    assert.equal(calls[3].method, 'GET')
    assert.deepEqual(card().saved, updated)
    assert.equal(card().pending, undefined)
    assert.equal(card().dirty, false)
    assert.equal(log.saved, 1)
    assert.equal(await call('invalidate'), false)
    assert.equal(calls.length, 4)
})

test('Ошибочное подтверждение требует POST, после принятия нужен только GET',
    async t => {
        const view = await openResult(t)
        const { call, calls, card, replies, log } = view
        await call('setReason', reason)
        replies.push(Response.json({ ...confirmation, assignment_id: other }))
        assert.equal(await call('invalidate'), false)
        assert.match(card().error, /подтвердить/)
        assert.equal(card().pending.confirmation, undefined)
        replies.push(Response.json(confirmation), new Error('GET оборван'))
        assert.equal(await call('retry'), false)
        assert.equal(log.saved, 1)
        const recovery = getRecoveryByState(card())
        assert.equal(recovery.title, 'Результат аннулирован')
        assert.equal(recovery.resume, card().retry)
        assert.deepEqual(card().pending.confirmation, confirmation)
        assert.equal(card().error, 'GET оборван')
        assert.deepEqual(calls[1].headers, calls[2].headers)
        await view.expire()
        await view.show(null)
        await view.login(admin)
        for (const record of [
            saved, { ...invalidated, revision: 9 },
            { ...invalidated, invalidation_reason: 'другая' },
            { ...invalidated, test_version_id: other },
            { ...invalidated, score: 8 }
        ]) {
            replies.push(Response.json(record))
            assert.equal(await call('retry'), false)
            assert.deepEqual(card().pending.confirmation, confirmation)
            assert.equal(card().saved.validity, 'current')
        }
        replies.push(Response.json(invalidated))
        assert.ok(await call('retry'))
        assert.equal(log.saved, 1)
        assert.equal(card().saved.validity, 'invalidated')
        assert.ok(calls.slice(3).every(row => row.method === 'GET'))
    })

test('Конфликт редакции сохраняет причину до явного обновления', async t => {
    const { call, calls, card, replies } = await openResult(t)
    await call('setReason', reason)
    replies.push(Response.json({
        error: 'test_assignment_revision_conflict',
        field: 'revision', message: 'Редакция изменилась'
    }, { status: 409 }))
    assert.equal(await call('invalidate'), false)
    assert.equal(card().pending, null)
    assert.equal(card().conflict, 'test_assignment_revision_conflict')
    assert.ok(card().interrupted)
    assert.equal(getRecoveryByState(card()).resume, card().reload)
    assert.equal(card().error, 'Редакция изменилась')
    await call('setReason', 'другая')
    assert.equal(card().command.reason, reason)
    assert.equal(await call('retry'), false)
    assert.equal(await call('invalidate'), false)
    assert.equal(calls.length, 2)
    replies.push(Response.json(saved))
    assert.equal(await call('reload'), false)
    assert.match(card().error, /устаревшая/)
    assert.equal(card().command.reason, reason)
    replies.push(Response.json(invalidated))
    assert.ok(await call('reload'))
    assert.equal(card().command, undefined)
    assert.equal(card().conflict, undefined)
    assert.equal(card().dirty, false)
})

test('Другая сессия не получает незавершённую операцию', async t => {
    const view = await openResult(t)
    const { call, card, replies, log } = view
    await call('setReason', reason)
    replies.push(Response.json({}, { status: 401 }))
    assert.equal(await call('invalidate'), false)
    assert.equal(log.unauthorized, 1)
    assert.ok(card().pending)
    await view.expire()
    await view.show(null)
    await view.login(other)
    assert.equal(card().saved, undefined)
    assert.equal(card().pending, undefined)
    assert.equal(card().command, undefined)
    assert.equal(await call('retry'), false)
})

test('Смена карточки отменяет аннулирование и запоздалое чтение', async t => {
    const view = await openResult(t)
    const { call, card, calls, replies, log } = view
    await call('setReason', reason)
    const pending = Promise.withResolvers()
    replies.push(Response.json(confirmation), pending.promise)
    let sending
    await act(() => {
        sending = card().invalidate()
    })
    assert.deepEqual(card().pending.confirmation, confirmation)
    replies.push(Response.json({ ...saved, id: other }))
    await view.show(other)
    assert.ok(calls[2].signal.aborted)
    await act(async () => {
        pending.resolve(Response.json(invalidated))
        assert.equal(await sending, false)
    })
    assert.equal(card().saved.id, other)
    assert.equal(card().pending, undefined)
    assert.equal(card().dirty, false)
    assert.equal(card().busy, false)
    assert.equal(log.saved, 0)
    assert.deepEqual(log.busy, [true, false])
})

test('Соседние sequence_number за пределами точности Number', async t => {
    const total = parseTestJSON('9007199254740993')
    const submitted = { ...event, attempt_number: null, sequence_number: total }
    const single = { ...question, max_attempts: 1, attempts_used: 0 }
    const offset = 9007199254740992n
    const query = { ...history, question: single, offset, limit: 1 }
    const fetch = t.mock.method(globalThis, 'fetch', () => {
        return Response.json({ items: [submitted], total })
    })
    const { signal } = new AbortController()
    const data = await readResultEvents(query, signal)
    const sequence = getTestNumberText(data.items[0].sequence_number)
    assert.equal(sequence, '9007199254740993')
    const [url] = fetch.mock.calls[0].arguments
    assert.ok(url.endsWith('limit=1&offset=9007199254740992'))
    const wrong = { ...submitted, sequence_number: 9007199254740992 }
    const bad = { items: [wrong], total }
    assert.throws(() => checkResultEvents(bad, query))
})

test('Общие сведения разделяют даты назначения и зачёта, снимок и связи', () => {
    const fields = Object.fromEntries(getAssignmentFields(saved))
    assert.equal(fields['Правило зачёта'], 'Лучшая попытка')
    assert.equal(fields['Источник назначения'], 'Вручную')
    assert.equal(fields['Номер публикации'], 3)
    const finished = displayTime(saved.finished_at)
    assert.equal(fields['Окончательное завершение'], finished)
    const alternate = { ...saved, result_policy: 'last', source_type: 'self' }
    const self = Object.fromEntries(getAssignmentFields(alternate))
    assert.equal(self['Правило зачёта'], 'Последняя попытка')
    assert.equal(self['Источник назначения'], 'Самостоятельно')
    const summary = 'Версия 3 · Засчитана попытка №1 из 2 · Действует'
    assert.equal(getResultStatus(saved), summary)
    const result = Object.fromEntries(getOutcomeFields(saved))
    assert.equal(result['Завершение'], displayTime(end))
    assert.equal(result['Продолжительность'], '12,000001 с')
    assert.equal(result['Результат прохождения'], 'Не пройден')
    assert.equal(result['Срок действия'], 'Бессрочно')
    assert.equal(result['Состояние результата'], 'Действует')
    assert.ok(!('Дата аннулирования' in result))
    const old = { ...invalidated, invalidated_by_login: null, valid_until: end }
    const fieldsOld = Object.fromEntries(getOutcomeFields(old))
    assert.equal(fieldsOld['Состояние результата'], 'Аннулирован')
    assert.equal(fieldsOld['Срок действия'], displayTime(end))
    assert.equal(fieldsOld['Автор аннулирования'], admin)
    assert.equal(fieldsOld['Причина аннулирования'], reason)
    assert.deepEqual(getRelatedFields(saved).map(row => row.slice(2)), [
        ['collaborators', employee], ['tests', testId], ['test-assignments', id]
    ])
})

test('Попытка сохраняет свой срок, нулевые баллы и признак диагностики', () => {
    assert.equal(getAttemptTitle(credited), 'Попытка №1 · Засчитана')
    assert.equal(getAttemptTitle(last), 'Попытка №2')
    const fields = Object.fromEntries(getAttemptFields(last))
    assert.equal(fields['Фактический срок'], displayTime(last.effective_due_at))
    assert.equal(fields['Причина завершения'], 'Истёк срок назначения')
    assert.equal(fields['Продолжительность'], '1 ч 59 мин 47,999999 с')
    const duration_seconds = parseTestJSON('360000000000.000001')
    const long = getAttemptFields({ ...last, duration_seconds })
    assert.equal(Object.fromEntries(long)['Продолжительность'],
        '100000000 ч 0,000001 с')
    assert.equal(fields['UUID попытки'], second)
    assert.equal(fields['Засчитана'], 'Нет')
    assert.equal(fields['Баллы'], '0 из 10')
    assert.equal(fields['Процент'], '0,00 %')
    const row = { ...credited, is_passed: null, legacy: true, issued_count: 0 }
    const legacy = Object.fromEntries(getAttemptFields(row))
    assert.equal(legacy['Засчитана'], 'Да')
    assert.equal(legacy['Результат прохождения'], 'Диагностический тест')
    assert.equal(legacy['Выдано вопросов'], '0')
    assert.equal(legacy['Фактический срок'], 'Не задан')
    assert.match(getSectionRule({ ...row, sections: [] }), /не сохранены/)
})

test('Разделы используют сохранённую успешность и точные пороги', () => {
    const fields = Object.fromEntries(getSectionFields(part))
    assert.equal(fields['Процент'], '75,00 %')
    assert.equal(fields['Проходной порог'], '75 %')
    assert.equal(fields['Выполнение условия'], 'Порог не достигнут')
    assert.match(getSectionRule(attempt), /нужно пройти все/)
    const optional = { ...attempt, require_all_sections: false }
    assert.match(getSectionRule(optional), /не требуется/)
    const points = {
        ...part, passing_points: parseTestJSON('99999999999999.9999'),
        passing_percent: null, is_passed: true
    }
    const exact = Object.fromEntries(getSectionFields(points))
    assert.equal(exact['Проходной порог'], '99999999999999,9999 балла')
    assert.equal(exact['Выполнение условия'], 'Порог достигнут')
    const noPoints = { ...points, passing_points: 0 }
    const zero = Object.fromEntries(getSectionFields(noPoints))
    assert.equal(zero['Проходной порог'], '0 баллов')
    const skipped = {
        ...part, started_at: null, finished_at: null, finish_reason: null,
        duration_seconds: null, score: 0, score_percent: 0, answered_count: 0,
        name: '', is_passed: null, passing_percent: null
    }
    const empty = Object.fromEntries(getSectionFields(skipped))
    assert.equal(getSectionTitle(skipped), 'Раздел 1. Без названия')
    assert.equal(empty['Прохождение'], 'Раздел не открыт')
    assert.equal(empty['Вопросов с ответом'], '0')
    assert.equal(empty['Выполнение условия'], 'Нет самостоятельного условия')
    assert.equal(empty['Баллы'], '0 из 10')
    for (const name of ['Начало', 'Завершение', 'Продолжительность']) {
        assert.ok(!(name in empty))
    }
    assert.match(getSectionRule({ sections: [skipped] }), /не заданы/)
})

test('История открывается на странице зачёта и повторяет запрос без сброса',
async t => {
    const record = { ...saved, credited_attempt_number: 51, attempts_started: 51 }
    const view = await openResult(t, Response.json(record))
    const { card, call, calls, replies } = view
    const state = () => getRequestByPage(card())
    assert.equal(state().data.id, id)
    const pending = Promise.withResolvers()
    replies.push(pending.promise)
    await call('setPage', 'attempts')
    assert.equal(calls.at(-1).path, attemptsPath + '?limit=50&offset=50')
    assert.equal(state().status, 'Загрузка истории попыток…')
    assert.ok(state().busy)
    await act(async () => pending.reject(new TypeError('offline')))
    assert.match(state().error, /связаться/)
    const selected = { ...credited, attempt_number: 51 }
    replies.push(Response.json({ total: 51, items: [selected] }))
    await act(state().retry)
    assert.equal(calls.at(-1).path, calls.at(-2).path)
    assert.equal(state().data.items[0].id, card().attemptId)
    replies.push(Response.json({ ...selected, sections: [], legacy: false }))
    await call('setPage', 'sections')
    assert.match(state().error, /результаты разделов/)
    const legacy = { ...attempt, ...selected, sections: [], legacy: true }
    replies.push(Response.json(legacy))
    await act(state().retry)
    assert.deepEqual(state().data, legacy)
    assert.equal(card().attemptId, first)
    assert.equal(calls.filter(request => request.path === base).length, 1)
})

test('Порядок выдачи и пометки единственного и множественного выбора', () => {
    const [single, multiple] = protocolQuestions
    const one = getOptionsByType(single).items
    assert.deepEqual(one.map(item => item.text), ['Б', 'А', markup])
    assert.deepEqual(one.map(item => item.mark), [
        '', 'Лишний выбор', 'Пропущен правильный вариант'
    ])
    assert.equal(one[1].chosen, true)
    assert.equal(one[2].expected, true)
    assert.equal(getQuestionReview(single).actual, 'А')
    assert.equal(getQuestionReview(single).correct, markup)
    const many = getOptionsByType(multiple).items
    assert.deepEqual(many.map(item => item.mark), [
        'Лишний выбор', 'Выбрано верно', 'Пропущен правильный вариант'
    ])
    assert.equal(getQuestionReview(multiple).actual, 'А, Б')
    assert.equal(getQuestionReview(multiple).correct, 'А, ' + markup)
    assert.deepEqual(getQuestionFields(multiple).at(-1), [
        'Максимум вариантов', '2'
    ])
    const empty = getOptionsByType({ ...single, answer: null })
    assert.equal(empty.items[2].mark, 'Правильный вариант')
})

test('Версии 1 и 2 сохраняют эталоны, операнды, пробелы и переносы', () => {
    const [, , text, numeric, , , gapV1, numberV1] = protocolQuestions
    assert.equal(getOptionsByType(text), null)
    assert.equal(getOptionsByType(numeric), null)
    assert.equal(getQuestionReview(text).actual, longAnswer)
    assert.deepEqual(getQuestionReview(text).conditions, [
        'Равно « Условие\n1 »', 'Содержит «<текст>»'
    ])
    const review = getQuestionReview(numeric)
    assert.equal(review.actual, '0')
    assert.deepEqual(review.conditions, [
        'Равно -999999999,999999', 'Больше 0', 'Больше или равно 0,000001',
        'Меньше -1', 'Меньше или равно -0,000002',
        'От -10 до -0,000002 включительно', '1 ± 0'
    ])
    assert.equal(getQuestionReview(gapV1).correct, 'один\nдва')
    assert.equal(getQuestionReview(numberV1).actual, '-0,000001')
    assert.equal(getQuestionReview(numberV1).correct, '0\n999999999,999999')
})

test('Пары с равнозначными правыми частями и три порядка ранжирования', () => {
    const match = protocolQuestions[4]
    const group = getOptionsByType(match)
    assert.deepEqual(group.items.map(item => item.text), ['Б', 'А'])
    assert.deepEqual(group.right.map(item => item.text), [' Да ', 'ДА'])
    assert.equal(getQuestionReview(match).actual, 'Б → ДА\nА →  Да ')
    assert.equal(getQuestionReview(match).correct, 'Б →  Да \nА → ДА')
    const summary = getQuestionSummary(match, getSectionLabels(attempt))
    assert.equal(summary.state, 'Верно')
    assert.equal(summary.points, 'Баллы — 7,4999 из 7,4999')
    assert.equal(summary.location, 'Раздел 1. Раздел · Позиция 5')
    const order = protocolQuestions[5]
    assert.deepEqual(getOptionsByType(order).items, order.options)
    const review = getQuestionReview(order)
    assert.equal(review.actual, markup + ' → Б → А')
    assert.equal(review.correct, 'А → Б → ' + markup)
})

test('Время, пропуск, очистка и отправки учитываются независимо', () => {
    const labels = getSectionLabels(attempt)
    const [cleared, skipped, unopened] = protocolQuestions.slice(8)
    assert.equal(getQuestionSummary(unopened, labels).state,
        'Вопрос не открывался')
    assert.equal(getQuestionSummary(skipped, labels).state, 'Нет ответа')
    assert.equal(getQuestionReview(skipped).actual, 'Пропущено')
    assert.equal(getQuestionSummary(cleared, labels).state, 'Ответ очищен')
    assert.equal(getQuestionReview(cleared).actual, 'Ответ очищен')
    const fields = Object.fromEntries(getQuestionFields(question))
    assert.equal(fields['Первое открытие'], displayTime(start))
    assert.equal(fields['Индивидуальный срок ответа'],
        displayTime(question.question_deadline))
    assert.equal(fields['Последний принятый ответ'], displayTime(submitted))
    assert.equal(fields['Использовано отправок'], '2 из 2')
    assert.equal(getQuestionSummary(question, labels).state, 'Неверно')
    assert.equal(getQuestionSummary(question, labels).points, 'Баллы — 0 из 10')
    assert.equal(protocolTime(end), displayTime(end) + ',000001')
    assert.equal(getQuestionFields(cleared).at(-1)[1], '0 из 1')
})

test('История событий сохраняет порядок, номера и исходные значения', () => {
    assert.deepEqual(getAnswerHistory(question), [])
    for (const row of protocolQuestions.slice(0, 11)) {
        const events = protocolEvents(row)
        const data = page(...events)
        const query = { ...history, question: row, limit: 100 }
        checkResultEvents(data, query)
        const rows = getAnswerHistory(row, data)
        assert.deepEqual(rows.map(item => item.sequence),
            events.map(event => String(event.sequence_number)))
        if (row.answer) {
            assert.equal(rows.at(-1).answer, getQuestionReview(row).actual)
        }
        if (row.max_attempts === 2) {
            assert.deepEqual(rows.map(item => item.action),
                ['Отправка №1', 'Отправка №2'])
            assert.equal(rows[0].answer, '-0,000001')
            assert.equal(rows[1].points, 'Баллы — 0')
        } else {
            assert.ok(rows.every(item => !item.action.includes('Отправка')))
        }
        if (row.cleared) {
            assert.equal(rows[0].action, 'Ответ принят')
            assert.equal(rows.at(-1).action, 'Ответ очищен')
            assert.equal(rows.at(-1).answer, '')
            assert.equal(rows.at(-1).grade, '')
        }
    }
})

test('Выбор без исторической оценки отмечается нейтрально, решение доступно отдельно', () => {
    const marks = [
        ['', 'Выбор сотрудника', ''],
        ['Выбор сотрудника', 'Выбор сотрудника', '']
    ]
    for (const [i, source] of protocolQuestions.slice(0, 2).entries()) {
        const row = { ...source, is_correct: null, score: null }
        const { items } = getOptionsByType(row)
        assert.deepEqual(items.map(item => item.mark), marks[i])
        assert.ok(items.every(item => item.expected === undefined))
        assert.equal(getQuestionSummary(row, {}).state, 'Без оценки')
        assert.equal(getQuestionReview(row).correct, getQuestionReview(source).correct)
    }
})

test('В legacy без порядка показаны только известные UUID, оценки и даты', () => {
    for (const index of [0, 1, 4, 5]) {
        const row = {
            ...protocolQuestions[index], options: undefined, left: undefined,
            right: undefined, answered_at: null, score: null, is_correct: null,
            max_attempts: undefined
        }
        const review = getQuestionReview(row)
        assert.equal(getOptionsByType(row).items, undefined)
        assert.match(review.actual, /81000000-/)
        assert.match(review.correct, /81000000-/)
        const summary = getQuestionSummary(row, {})
        assert.equal(summary.state, 'Без оценки')
        assert.ok(summary.location.includes(row.section_id))
        assert.match(summary.points, /^Максимум баллов — /)
        const fields = Object.fromEntries(getQuestionFields(row))
        assert.equal(fields['Использовано отправок'], 'Нет данных')
        const imported = { ...protocolEvents(row)[0], event_type: 'legacy' }
        assert.deepEqual(getAnswerHistory(row, page(imported)), [{
            sequence: '1', action: 'Перенесённый ответ', time: '—',
            grade: 'Без оценки', points: '', answer: review.actual
        }])
    }
})

test('Переходы и номера событий сохраняют целые PostgreSQL до границы int64',
    () => {
        assert.equal(getProtocolPage({}), null)
        assert.deepEqual(getProtocolPage({ data: page(), offset: 0 }), {
            total: '0', range: '', previous: null, next: null
        })
        const total = parseTestJSON('9223372036854775807')
        const offset = 9223372036854775806n
        const items = [{ ...event, sequence_number: total }]
        const data = { total, items }
        const end = getProtocolPage({ data, offset })
        assert.equal(end.range, ' · 9223372036854775807–9223372036854775807')
        assert.equal(end.next, null)
        assert.equal(end.previous, offset - 50n)
        assert.equal(getAnswerHistory(question, data)[0].sequence, end.total)
        assert.equal(getProtocolPage({ data, offset: 0 }).next, 1n)
    })

const portalPath = '/api/portal/test-assignments/' + id + '/result'
const portalQuery = { ...paging, id, summary: portalSummary }

const portalQuestion = reviewQuestion(question)

function resultView(model, session = {}) {
    const root = document.createElement('section')
    root.append(...resultContent({ id, view: 'result', offset: 0, sectionId: null, ...model }, session))
    return root
}

function portalRequests(t) {
    const replies = [], calls = []
    t.mock.method(globalThis, 'fetch', async (url, options) => {
        calls.push({ url, options })
        const reply = replies.shift()
        if (reply instanceof Error) throw reply
        if (reply instanceof Response || reply instanceof Promise) return reply
        return Response.json(reply)
    })
    return { replies, calls }
}

// Те же шесть флагов, что и в TestPostgresSessions/TestResults/Portal/Matrix.
// Настройки публикации не передаются в Portal, ответ проверяем целиком.
test('Portal принимает только разрешённую выдачу во всех 64 сочетаниях настроек', async t => {
    stubDocument(t)
    const { replies, calls } = portalRequests(t)
    for (let mask = 0; mask < 64; mask++) {
        const before = calls.length
        const score = { is_passed: false }
        if (mask & 2) Object.assign(score, { score: 7.4999, max_score: 10 })
        if (mask & 4) score.score_percent = 75
        const totals = { ...score }
        if (mask & 8) totals.grade = 'Незачёт'
        const part = { section_id: section, ...score }
        if (!(mask & 4)) part.name = 'Раздел'
        const summary = {
            test_name: 'Тест', version: 1, finished_at: end, credited_attempt_number: 1,
            valid_until: null, validity: 'current', legacy: false, can_review: Boolean(mask & 48),
            sections: [part], ...totals
        }
        const expected = mask & 1 ? { ...hiddenResult, summary } : hiddenResult
        replies.push(expected)
        const result = await readPortalResult(id)
        assert.deepEqual(result, expected, String(mask))
        const overview = visibleText(resultView({ result }))
        if (!result.summary) assert.equal(overview, hiddenResult.completion_message)
        else {
            assert.equal(overview.includes('Баллы'), Boolean(mask & 2))
            assert.equal(overview.includes('Выполнение'), Boolean(mask & 4))
            assert.equal(overview.includes('Оценка'), Boolean(mask & 8))
            assert.equal(overview.includes('Разбор вопросов'), summary.can_review)
            assert.match(overview, /История попыток/)
        }
        const query = { id, summary: result.summary }
        if (result.summary) {
            const attempts = page({
                attempt_number: 1, is_credited: true, started_at: start, finished_at: end, ...totals
            })
            replies.push(attempts)
            assert.deepEqual(await readAttempts(query), attempts)
        } else {
            await assert.rejects(readAttempts(query), RangeError)
        }
        if (result.summary?.can_review) {
            const { type, content, answer, is_correct, correct_conditions, feedback, explanation } = question
            const row = { item_id: item, section_id: section, type, content }
            if (!(mask & 2)) row.question_number = 1
            if (mask & 16) Object.assign(row, { answer, is_correct, correct_conditions })
            if (mask & 32) row.feedback = feedback
            if ((mask & 48) === 48) row.explanation = explanation
            replies.push(page(row))
            const review = await readReview(query)
            assert.deepEqual(review, page(row))
            const card = resultView({ result, view: 'review', page: review }).querySelector('article')
            const rendered = visibleText(card)
            assert.equal(rendered.includes('Вопрос 1'), !(mask & 2))
            assert.equal(rendered.includes('Ваш ответ'), Boolean(mask & 16))
            assert.equal(rendered.includes('Неверно'), Boolean(mask & 16))
            assert.equal(rendered.includes('Допустимые условия'), Boolean(mask & 16))
            assert.equal(rendered.includes(feedback), Boolean(mask & 32))
            assert.equal(rendered.includes(explanation), (mask & 48) === 48)
        } else {
            await assert.rejects(readReview(query), RangeError)
        }
        assert.equal(calls.length - before, mask & 1 ? (mask & 48 ? 3 : 2) : 1)
    }
})

test('Portal читает только GET своего назначения и не отправляет UUID попытки или сотрудника', async t => {
    const { calls, replies } = portalRequests(t)
    const query = { ...portalQuery, attempt_id: first, collaborator_id: employee, limit: 1, offset: 1 }
    const secondPage = { total: 2, items: [reviewItems[1]] }
    replies.push(portalResult, { total: 1, items: [] }, secondPage)
    await readPortalResult(id)
    await readAttempts(query)
    assert.deepEqual(await readReview({ ...query, sectionId: section.toUpperCase() }), secondPage)
    assert.deepEqual(calls.map(call => call.url), [
        portalPath, portalPath + '/attempts?limit=1&offset=1',
        portalPath + '/review?limit=1&offset=1&section_id=' + section
    ])
    for (const { options } of calls) {
        assert.equal(options.method ?? 'GET', 'GET')
        assert.equal(options.body, undefined)
        assert.equal(options.cache, 'no-store')
        assert.equal(options.credentials, 'same-origin')
        assert.equal(options.mode, 'same-origin')
        assert.ok(options.signal instanceof AbortSignal)
    }
    await assert.rejects(readPortalResult('../admin'), RangeError)
    for (const change of [
        { id: 'bad' }, { limit: 0 }, { limit: 101 }, { offset: -1 }, { offset: 2 ** 53 }, { limit: 1.1 }
    ]) {
        await assert.rejects(readAttempts({ ...portalQuery, ...change }), RangeError)
        await assert.rejects(readReview({ ...portalQuery, ...change }), RangeError)
    }
    for (const sectionId of [other, '../', section + '&attempt_id=' + first]) {
        await assert.rejects(readReview({ ...portalQuery, sectionId }), RangeError)
    }
    const controller = new AbortController()
    controller.abort()
    await assert.rejects(readPortalResult(id, controller.signal), { name: 'AbortError' })
    assert.equal(calls.length, 3)
})

test('Portal различает скрытый, аннулированный, просроченный и диагностический результат', () => {
    for (const result of [hiddenResult, cancelledResult]) {
        checkResult(result)
        for (const extra of [
            { summary: null }, { score: null }, { is_passed: false }, { grade: '' },
            { credited_attempt_number: 1 }, { invalidation_reason: reason }, { invalidated_by: admin }
        ]) assert.throws(() => checkResult({ ...result, ...extra }))
    }
    const diagnostic = {
        ...portalSummary, is_passed: undefined, validity: 'expired', valid_until: end
    }
    checkResult({ completion_message: '', summary: diagnostic })
    checkAttempts(page({ ...portalAttempt, is_passed: undefined }), { ...paging, summary: diagnostic })
    const legacy = { ...portalSummary, sections: [], legacy: true, can_review: false }
    checkResult({ ...hiddenResult, summary: legacy })
    assert.throws(() => checkReview(page(portalQuestion), { ...paging, summary: legacy }))
    for (const change of [
        { test_name: ' ' }, { version: '1' }, { finished_at: '2026-02-30T00:00:00Z' },
        { valid_until: 0 }, { validity: 'expired' }, { validity: 'invalidated' }, { legacy: null },
        { credited_attempt_number: 0 }, { can_review: 1 }, { snapshot: {} }, { test_id: testId },
        { score: -1 }, { max_score: 0 }, { score: '0' }, { max_score: 7.4998 },
        { score: 1.00001 }, { score_percent: 75.001 }, { score_percent: 101 },
        { is_passed: null }, { grade: 5 }, { sections: [] }, { sections: null },
        { sections: [portalSection, { ...portalSection, section_id: section.toUpperCase() }] }
    ]) assert.throws(() => checkResult({ ...hiddenResult, summary: { ...portalSummary, ...change } }))
    for (const change of [
        { section_id: 1 }, { name: '' }, { score: null }, { grade: 'Да' }, { passing_percent: 75 },
        { score_percent: undefined }, { score: undefined, max_score: undefined }, { review: [] }
    ]) {
        const summary = { ...portalSummary, sections: [{ ...portalSection, ...change }] }
        assert.throws(() => checkResult({ ...hiddenResult, summary }))
    }
})

test('Portal сверяет зачёт с сохранёнными баллами до десятитысячной и не пересчитывает 75,00 %', async t => {
    stubDocument(t)
    const { replies } = portalRequests(t)
    const precise = data => new Response(JSON.stringify(data)
        .replaceAll('"score":7.4999', '"score":99999999999999.9998')
        .replaceAll('"max_score":10', '"max_score":99999999999999.9999'))
    replies.push(precise(portalResult), precise(page(portalAttempt)))
    const { summary } = await readPortalResult(id)
    assert.equal(JSON.stringify(summary.score), '99999999999999.9998')
    assert.equal(JSON.stringify(summary.sections[0].max_score), '99999999999999.9999')
    const history = await readAttempts({ id, summary })
    const attempts = resultView({ result: { summary }, page: history, view: 'attempts' })
    assert.match(visibleText(attempts), /Попытка 1 · Засчитана/)
    assert.match(visibleText(attempts), /99999999999999,9998 из 99999999999999,9999/)
    assert.equal(JSON.stringify(history.items[0].score), '99999999999999.9998')
    assert.throws(() => checkAttempts(page({ ...history.items[0], score: summary.max_score }), { ...paging, summary }))
    replies.push(portalResult)
    const result = await readPortalResult(id)
    assert.equal(result.summary.score_percent, 75)
    assert.equal(result.summary.is_passed, false)
    assert.equal(result.summary.sections[0].is_passed, false)
    const overview = visibleText(resultView({ result }))
    assert.match(overview, /Тест не пройден/)
    assert.match(overview, /Раздел не пройден/)
    assert.match(overview, /75,00 %/)
})

test('История Portal сверяет номер, дату, видимость и показатели засчитанной попытки', () => {
    const next = {
        ...portalAttempt, attempt_number: 2, is_credited: false, started_at: end,
        finished_at: saved.finished_at, score: 0, score_percent: 0
    }
    const verify = value => checkAttempts(value, portalQuery)
    verify(page(portalAttempt, next))
    for (const row of [
        { ...next, is_credited: true }, { ...next, started_at: submitted },
        { ...next, finished_at: now }, { ...next, score_percent: undefined },
        { ...next, grade: 'Закрыто' }, { ...next, is_passed: undefined }
    ]) assert.throws(() => verify(page(portalAttempt, row)))
    for (const change of [
        { attempt_number: 2 }, { is_credited: false }, { started_at: now }, { score: 7.5 },
        { is_passed: true }, { score_percent: 74.99 }, { attempt_id: first }, { sections: [] }
    ]) assert.throws(() => verify(page({ ...portalAttempt, ...change })))
    for (const value of [
        page(), { ...page(portalAttempt), total: 2 }, { ...page(portalAttempt), events: [] },
        { items: null, total: 1 }, { total: 1.1, items: [] }
    ]) assert.throws(() => verify(value))
})

test('Разбор Portal сохраняет шесть типов, оба формата эталонов, ноль и пропуски', async t => {
    const { replies } = portalRequests(t)
    const rows = reviewItems.slice(0, 10)
    const result = page(...rows)
    replies.push(result)
    assert.deepEqual(await readReview(portalQuery), result)
    assert.equal(new Set(rows.map(row => row.type)).size, 6)
    const filtered = { ...portalQuery, sectionId: section, offset: 1 }
    const row = { ...portalQuestion, question_number: 5 }
    checkReview({ items: [row], total: 2 }, filtered)
    checkReview({ items: [], total: 1 }, filtered)
    checkReview(page(), filtered)
    assert.throws(() => checkReview({ items: [portalQuestion], total: 2 }, filtered))
    assert.throws(() => checkReview({ items: [row], total: 2 ** 31 }, { ...filtered, limit: 1 }))
    for (const change of [
        { item_id: null }, { section_id: other }, { question_number: 0 },
        { question_number: 2 }, { question_id: item }, { attempt_id: first }, { max_attempts: 2 },
        { score: 0 }, { hint: 'Текст' }, { data: {} }, { content: '' }, { type: 'other' },
        { answer: { value: '0' } }, { answer: { value: 0.0000001 } }, { answer: { value: 0, score: 1 } },
        { answer: null }, { is_correct: null }, { is_correct: 1 }, { feedback: {} }, { explanation: 1 },
        { correct_conditions: [] }, { correct_answers: [{ value: 0 }] }
    ]) assert.throws(() => checkReview(page({ ...portalQuestion, ...change }), portalQuery))
    for (const condition of [
        { operator: 'unknown', value: 0 }, { operator: 'gt', value: 0, tolerance: 0 },
        { operator: 'range', value: 0 }, { operator: 'range', value: 0, upper_bound: -1 },
        { operator: 'tolerance', value: -1, tolerance: -0.000001 }, { operator: 'eq', value: 1e9 },
        { operator: 'eq', value: 1, id: first }, { operator: 'eq', text: '2' }
    ]) {
        const row = { ...portalQuestion, correct_conditions: [condition] }
        assert.throws(() => checkReview(page(row), portalQuery))
    }
    for (const condition of [
        { operator: 'contains', text: ' ' }, { operator: 'gt', text: '1' },
        { operator: 'eq', text: 'Да', case_sensitive: true }
    ]) {
        const row = { ...rows[2], question_number: 1, correct_conditions: [condition] }
        assert.throws(() => checkReview(page(row), portalQuery))
    }
})

test('Разбор отклоняет посторонние UUID, неполные решения и служебные поля даже внутри ответа', () => {
    const [choice, multiple, , , match, order] = reviewItems
    const [a, b] = choice.options
    const { pairs } = match.answer
    for (const row of [
        { ...choice, answer: { option_id: id } },
        { ...choice, correct_answers: [{ option_id: id }] },
        { ...choice, correct_answers: [null] },
        { ...choice, correct_answers: [choice.answer, choice.answer] },
        { ...choice, options: [a, { ...b, is_correct: false }] },
        { ...choice, options: [a, { ...a, id: a.id.toUpperCase() }] },
        { ...multiple, answer: { option_ids: [first, first] } },
        { ...multiple, answer: { option_ids: [first, second, other] } },
        { ...match, answer: { pairs: [pairs[0], { ...pairs[1], score: 10 }] } },
        { ...order, correct_answers: [{ ordered_ids: [first, second] }] }
    ]) assert.throws(() => checkReview(page({ ...row, question_number: 1 }), portalQuery))

    const feedback = { item_id: item, section_id: section, type: 'gap_fill', content: 'Вопрос', feedback: 'Верно' }
    checkReview(page(feedback), portalQuery)
    for (const change of [
        { answer: null }, { is_correct: null }, { correct_answers: [{ text: 'Да' }] },
        { correct_conditions: [] }, { explanation: 'Решение' }, { score: 0 }
    ]) assert.throws(() => checkReview(page({ ...feedback, ...change }), portalQuery))
    for (const second of [
        { ...feedback, question_number: 2 }, { ...reviewItems[1], item_id: choice.item_id.toUpperCase() },
        { ...reviewItems[1], question_number: 3 }, { ...reviewItems[1], question_number: undefined }
    ]) assert.throws(() => checkReview(page(choice, second), portalQuery))
})

test('Только неполный legacy допускает отсутствие вариантов, оценки и пропуски в нумерации', t => {
    stubDocument(t)
    const summary = { ...portalSummary, legacy: true, sections: [] }
    const rows = [0, 1, 4, 5].map(i => {
        const { options, left, right, ...row } = reviewItems[i]
        return { ...row, is_correct: null }
    })
    const query = { ...portalQuery, summary }
    checkReview(page(...rows), query)
    const view = resultView({ result: { summary }, view: 'review', page: page(...rows) })
    assert.equal(view.querySelector('select'), undefined)
    const text = visibleText(view)
    assert.match(text, /Доступны только сохранённые сведения/)
    assert.match(text, /Порядок вариантов не сохранился/)
    assert.doesNotMatch(text, /Неверно|\nПроверка\n|Исходный порядок|Результаты разделов/)
    assert.ok(text.includes(first.toUpperCase()) && text.includes(other))
    const ungraded = { ...reviewItems[0], is_correct: null }
    const savedOptions = resultView({ result: { summary }, view: 'review', page: page(ungraded) })
    assert.match(visibleText(savedOptions), /Ваш выбор/)
    assert.doesNotMatch(visibleText(savedOptions), /Выбрано верно|Лишний выбор|Неверно/)
    for (const row of rows) {
        const normal = { ...row, question_number: 1, is_correct: true }
        assert.throws(() => checkReview(page(normal), portalQuery))
    }
    const bad = { ...rows[1], answer: { option_ids: [first, first.toUpperCase()] } }
    assert.throws(() => checkReview(page(bad), query))
    assert.throws(() => checkReview(page({ ...rows[0], answer: { option_id: 'x' } }), query))
})

function portalSession(t) {
    const transport = portalRequests(t)
    const expired = t.mock.fn()
    const rendered = []
    const session = createResultSession(state => rendered.push(state), expired)
    session.onAuthChange({ action: 'check', user: { id: employee } })
    t.after(session.close)
    return { ...transport, session, rendered, expired }
}

test('После обрыва Portal повторяет только нужный GET с исходным фильтром и смещением', async t => {
    const { session, calls, replies } = portalSession(t)
    replies.push(new TypeError('сеть'), portalResult, new Response('{"items":'), page(portalAttempt))
    await session.open(id)
    assert.equal(session.state.problem.status, 0)
    assert.equal(session.state.result, null)
    await session.retry()
    await session.attempts()
    assert.equal(session.state.page, null)
    assert.ok(session.state.problem)
    await session.retry()
    assert.deepEqual(session.state.page, page(portalAttempt))
    const lastPage = { items: [reviewItems.at(-1)], total: 51 }
    replies.push(new Response('{"error":"test_result_invalid_data","message":"Секрет"}', { status: 500 }), lastPage)
    await session.review(section, 50)
    assert.equal(session.state.page, null)
    assert.doesNotMatch(session.state.problem.message, /Секрет/)
    assert.equal(session.state.problem.status, 500)
    await session.retry()
    assert.deepEqual(session.state.page, lastPage)
    assert.equal(session.state.problem, null)
    await session.retry()
    assert.equal(calls.length, 6)
    assert.deepEqual(calls.map(call => call.url), [
        portalPath, portalPath,
        ...Array(2).fill(portalPath + '/attempts?limit=50&offset=0'),
        ...Array(2).fill(portalPath + '/review?limit=50&offset=50&section_id=' + section)
    ])
})

test('После аннулирования между GET Portal удаляет прежние данные до запроса сообщения', async t => {
    const { session, calls, replies, rendered } = portalSession(t)
    replies.push(portalResult, page(portalQuestion), new Response('', { status: 404 }), cancelledResult)
    await session.open(id)
    await session.review()
    assert.deepEqual(session.state.page, page(portalQuestion))
    await session.attempts()
    assert.equal(rendered.at(-2).result, null)
    assert.equal(rendered.at(-2).page, null)
    assert.deepEqual(session.state.result, cancelledResult)
    assert.equal(session.state.view, 'result')
    assert.equal(session.state.problem, null)
    await session.attempts()
    await session.review()
    assert.equal(calls.length, 4)
    assert.equal(calls.at(-1).url, portalPath)
    replies.push(hiddenResult)
    await session.open(other)
    await session.attempts()
    await session.review()
    assert.equal(calls.length, 5)
    assert.deepEqual(session.state.result, hiddenResult)
})

test('При 403, 404 и оборванном 401 в модели Portal не остаётся итога или решений', async t => {
    const { session, calls, replies, expired } = portalSession(t)
    const denied = status => new Response('{"error":', { status })
    replies.push(portalResult, page(portalQuestion), denied(403), denied(404), portalResult, denied(401))
    await session.open(id)
    await session.review()
    await session.attempts()
    assert.equal(session.state.problem.status, 403)
    assert.equal(session.state.result, null)
    assert.equal(session.state.page, null)
    await session.retry()
    assert.equal(session.state.problem.status, 404)
    assert.equal(expired.mock.callCount(), 0)
    await session.retry()
    await session.review()
    assert.equal(expired.mock.callCount(), 1)
    assert.equal(session.state.id, null)
    assert.equal(session.state.result, null)
    assert.equal(session.state.page, null)
    await session.open(id)
    assert.equal(calls.length, 6)
})

test('Выбор страницы, назначения и закрытие отменяют даже чтение начатого тела ответа', async t => {
    const { session, calls, replies, expired } = portalSession(t)
    const reading = Promise.withResolvers()
    const body = Promise.withResolvers()
    const history = Promise.withResolvers()
    const stale = Promise.withResolvers()
    replies.push(portalResult, Promise.resolve({
        status: 200, text() { reading.resolve(); return body.promise }
    }), history.promise, hiddenResult, stale.promise)
    await session.open(id)
    const old = session.review()
    await reading.promise
    const attempts = session.attempts()
    await session.open(other)
    assert.ok(calls[1].options.signal.aborted && calls[2].options.signal.aborted)
    body.resolve(JSON.stringify(page(portalQuestion)))
    history.resolve(new Response('', { status: 401 }))
    await Promise.all([old, attempts])
    assert.deepEqual(session.state.result, hiddenResult)
    assert.equal(session.state.id, other)
    assert.equal(session.state.page, null)
    assert.equal(expired.mock.callCount(), 0)
    const closing = session.open(id)
    session.close()
    assert.ok(calls.at(-1).options.signal.aborted)
    stale.resolve(Response.json(portalResult))
    await closing
    assert.equal(session.state.result, null)
    assert.equal(session.state.id, null)
})

test('Разбор Portal отображает исходные варианты, ответы, решения и условия без повторной проверки', t => {
    stubDocument(t)
    const view = resultView({ result: portalResult, view: 'review', page: page(...reviewItems.slice(0, 10)) })
    const cards = nodes(view).filter(node => node.tag === 'article')
    const [single, multi, gap, number, match, order, textV1, numV1, skipped] = cards.map(visibleText)
    assert.ok(single.includes('Ваш ответ\nА\nПроверка\nНеверно\nПравильный ответ\n' + markup))
    assert.match(multi, /Б\nЛишний выбор\nА\nВыбрано верно/)
    assert.ok(multi.includes(markup + '\nПропущен правильный вариант'))
    assert.ok(gap.includes(longAnswer))
    assert.ok(gap.includes('Равно « Условие\n1 »\nСодержит «<текст>»'))
    assert.ok(gap.includes('Обратная связь\nОтзыв\n' + markup + '\nОбъяснение\nРазбор\n' + markup))
    assert.match(number, /Ваш ответ\n0\n/)
    assert.ok(number.endsWith([
        'Равно -999999999,999999', 'Больше 0', 'Больше или равно 0,000001',
        'Меньше -1', 'Меньше или равно -0,000002', 'От -10 до -0,000002 включительно', '1 ± 0'
    ].join('\n')))
    assert.ok(match.includes('Б → ДА\nА →  Да \nПроверка\nВерно\nПравильный ответ\nБ →  Да \nА → ДА'))
    assert.ok(order.includes('Исходный порядок\nБ\nА\n' + markup))
    assert.ok(order.includes('Ваш ответ\n' + markup + ' → Б → А'))
    assert.ok(order.endsWith('А → Б → ' + markup))
    assert.ok(textV1.endsWith('один\nдва'))
    assert.match(numV1, /-0,000001\nПроверка\nНеверно\nПравильный ответ\n0\n999999999,999999/)
    assert.match(skipped, /Ваш ответ\nНет ответа\nПравильный ответ\nОбразец/)
    assert.doesNotMatch(skipped, /Неверно/)
})

test('Диагностический результат, история и сообщение об аннулировании в Portal', t => {
    stubDocument(t)
    const summary = {
        ...portalSummary, validity: 'expired', valid_until: now, is_passed: undefined,
        sections: [{ ...portalSection, name: undefined, is_passed: undefined }], can_review: false
    }
    const result = { ...portalResult, summary }
    const text = visibleText(resultView({ result }))
    assert.match(text, /Диагностический тест/)
    assert.match(text, /Срок истёк/)
    assert.match(text, /Раздел 1/)
    assert.doesNotMatch(text, /пройден|Разбор вопросов|Разобрать/)
    const history = page({ ...portalAttempt, is_passed: undefined })
    assert.doesNotMatch(visibleText(resultView({ result, view: 'attempts', page: history })), /пройден/)
    assert.equal(visibleText(resultView({ result: cancelledResult })), 'Результат аннулирован')
})

test('В режиме обратной связи варианты показаны без отметок выбора и правильности', t => {
    stubDocument(t)
    const { item_id, section_id, content, type, options } = reviewItems[1]
    const row = { item_id, section_id, content, type, options }
    for (const feedback of ['Попробуйте ещё раз', undefined]) {
        const data = page({ ...row, feedback })
        checkReview(data, portalQuery)
        const view = resultView({ result: portalResult, view: 'review', page: data })
        const text = visibleText(view)
        assert.ok(text.includes(feedback || 'Нет обратной связи.'))
        assert.ok(text.includes(options[0].text))
        assert.doesNotMatch(text, /Ваш ответ|Правильный|Лишний выбор|Выбрано верно|Объяснение/)
    }
})

test('Навигация Portal сохраняет фильтр раздела на страницах и сбрасывает смещение при его смене', async t => {
    stubDocument(t)
    const { session, replies, calls } = portalSession(t)
    const view = () => resultView(session.state, session)
    const click = label => nodes(view()).find(node => node.tag === 'button' && node.textContent === label).onclick()
    const firstPage = { total: reviewItems.length, items: reviewItems.slice(0, 50) }
    const lastPage = { total: reviewItems.length, items: reviewItems.slice(50) }
    replies.push(portalResult, firstPage, lastPage, firstPage, page(reviewItems[0]))
    await session.open(id)
    await click('Разобрать вопросы раздела')
    assert.equal(view().querySelector('select').value, section)
    await click('Следующая страница')
    assert.match(visibleText(view()), /Страница 2 из 2/)
    await click('Предыдущая страница')
    assert.deepEqual(calls.slice(1).map(call => call.url), [0, 50, 0].map(offset =>
        portalPath + '/review?limit=50&offset=' + offset + '&section_id=' + section))
    const filter = view().querySelector('select')
    filter.value = ''
    await filter.onchange()
    assert.equal(calls.at(-1).url, portalPath + '/review?limit=50&offset=0')
    replies.push(page(), page(portalAttempt), portalResult)
    await session.review(section)
    assert.match(visibleText(view()), /Нет вопросов для показа/)
    await click('История попыток')
    assert.match(visibleText(view()), /Попытка 1 · Засчитана/)
    await click('Итог')
    assert.equal(calls.at(-1).url, portalPath)
    assert.ok(calls.every(call => !call.options.body))
})

function directResult(t, initialResult) {
    const pending = Promise.withResolvers()
    const useModel = props => useTestResult({ ...props, initialResult })
    const params = { initialId: id, first: pending.promise, useModel, admin }
    return openAdminCard(t, params).then(app => {
        async function load(record, ...pages) {
            const responses = pages.map(data => Response.json(data))
            app.replies.push(...responses)
            const card = Response.json(record)
            await act(async () => pending.resolve(card))
        }
        return { ...app, load }
    })
}

const directAttempt = {
    result_id: id, attempt_id: second, attempt_number: 51, attempt_offset: 50
}
const manyAttempts = { ...saved, attempts_started: 51 }
const run51 = { ...last, attempt_number: 51 }
const directItem = {
    ...directAttempt, section_id: section, protocol_section_id: section,
    item_id: item, position: 151, section_position: 51, question_offset: 50,
    sequence_number: 51, event_offset: 50
}
const issued51 = {
    ...question, attempt_id: second, position: 151, section_position: 51,
    max_attempts: 1, attempts_used: 0
}
const modernRun = {
    ...attempt, ...run51, issued_count: 151,
    sections: [
        { ...part, section_id: other, issued_count: 100 },
        { ...part, section_number: 2, issued_count: 51 }
    ]
}
const sent51 = { ...event, attempt_number: null, sequence_number: 51 }

test('Прямой вход в незасчитанную попытку открывает страницу её запуска',
    async t => {
        const app = await directResult(t, directAttempt)
        await app.load(manyAttempts, { total: 51, items: [run51] })
        assert.equal(app.card().page, 'attempts')
        assert.equal(app.calls[1].path, attemptsPath + '?limit=50&offset=50')
        assert.equal(app.card().attemptId, second)
        assert.deepEqual(app.card().attempts.data.items, [run51])
        app.replies.push(Response.json(attempt))
        await app.call('selectAttempt', first)
        await app.call('setPage', 'sections')
        assert.equal(app.card().selected.data.id, first)
    })

test('Из аналитики открывается раздел выбранной попытки', async t => {
    const app = await directResult(t, { ...directAttempt, section_id: section })
    await app.load(manyAttempts, modernRun)
    assert.equal(app.card().page, 'sections')
    assert.equal(app.card().sectionId, section)
    assert.equal(app.card().selected.data.id, second)
    assert.equal(app.calls.length, 2)
})

test('Фильтр раздела, вторая страница протокола и события независимы',
    async t => {
        const app = await directResult(t, directItem)
        const records = { total: 51, items: [issued51] }
        const events = { total: 51, items: [sent51] }
        await app.load(manyAttempts, modernRun, records, events)
        const path = attemptsPath + '/' + second
        const protocol = path + '/questions'
        assert.deepEqual(app.calls.map(request => request.path), [
            base, path, protocol + '?limit=50&offset=50&section_id=' + section,
            protocol + '/' + item + '/events?limit=50&offset=50'
        ])
        assert.equal(app.card().page, 'protocol')
        assert.equal(app.card().question.item_id, item)
        assert.equal(app.card().sequence, '51')
        assert.deepEqual(app.card().events.data, events)
        app.replies.push(Response.json(records))
        await app.call('showQuestions', 50)
        assert.equal(app.card().sequence, undefined)
        assert.equal(app.card().itemId, null)
        app.replies.push(Response.json({ total: 51, items: [run51] }))
        await app.call('setPage', 'attempts')
        assert.equal(app.card().attempts.offset, 50)
        assert.equal(app.card().attemptId, second)
    })

test('Для legacy с пропусками используется ранг выдачи во всём протоколе',
    async t => {
        const target = { ...directItem, protocol_section_id: undefined }
        const app = await directResult(t, target)
        const old = { ...modernRun, legacy: true, sections: [], issued_count: 51 }
        const late = Promise.withResolvers()
        app.replies.push(Response.json(old))
        app.replies.push(Response.json({ total: 51, items: [issued51] }))
        app.replies.push(late.promise)
        await app.load(manyAttempts)
        assert.ok(app.calls[2].path.endsWith('/questions?limit=50&offset=50'))
        assert.equal(app.card().sectionId, null)
        assert.equal(app.card().question.position, 151)
        await app.call('selectQuestion', null)
        assert.ok(app.calls[3].signal.aborted)
        await act(async () => late.resolve(Response.json({}, { status: 403 })))
        assert.equal(app.log.unauthorized, 0)
        assert.equal(app.card().events.data, undefined)
        assert.equal(app.card().sequence, undefined)
    })

test('При несовпадении размещения история другого вопроса не загружается',
    async t => {
        const app = await directResult(t, directItem)
        const wrong = { ...issued51, item_id: other }
        await app.load(manyAttempts, modernRun, { total: 51, items: [wrong] })
        assert.match(app.card().questions.error, /вопрос/i)
        assert.equal(app.calls.length, 3)
        assert.equal(app.card().question, undefined)
        app.replies.push(Response.json({ total: 51, items: [issued51] }))
        app.replies.push(Response.json({ total: 50, items: [] }))
        await act(app.card().questions.retry)
        assert.equal(app.card().question.item_id, item)
        assert.match(app.card().events.error, /событи/i)
        assert.equal(app.card().events.data, undefined)
    })

test('Контекст другого результата не заменяет засчитанную попытку', async t => {
    const app = await directResult(t, { ...directItem, result_id: other })
    await app.load(saved)
    assert.equal(app.card().page, 'general')
    assert.equal(app.card().attemptId, first)
    assert.equal(app.calls.length, 1)
})

test('Прямой переход сохраняет int64 события и смещения при чтении истории',
    async t => {
        const offset = 9007199254741050n
        const sequence = String(offset + 1n)
        const literal = JSON.rawJSON(sequence)
        const pageStart = String(offset)
        const target = {
            ...directItem, event_offset: JSON.rawJSON(pageStart),
            sequence_number: literal
        }
        const app = await directResult(t, target)
        const sent = { ...sent51, sequence_number: literal }
        const records = { total: 51, items: [issued51] }
        const history = { total: literal, items: [sent] }
        await app.load(manyAttempts, modernRun, records, history)
        assert.ok(app.calls[3].path.endsWith('/events?limit=50&offset=' + offset))
        assert.equal(app.card().sequence, sequence)
        assert.equal(app.card().events.offset, offset)
        assert.deepEqual(app.card().events.data, history)
    })

test('История и разделы подтверждают UUID и номер выбранного запуска', () => {
    const query = {
        ...paging, offset: 50, saved: manyAttempts, attemptId: second,
        expected: directAttempt
    }
    const page = { total: 51, items: [{ ...run51, id: other }] }
    assert.throws(() => checkResultAttempts(page, query), /выбранной попытки/)
    const wrong = { ...modernRun, attempt_number: 50 }
    assert.throws(() => checkResultAttempt(wrong, query), /попытку/)
    query.expected = { ...directAttempt, section_id: item }
    assert.throws(() => checkResultAttempt(modernRun, query), /Раздел/)
})
