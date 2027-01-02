import assert from 'node:assert/strict'
import test from 'node:test'
import { readmeExamples } from './test-publication-fixtures.mjs'
import { structureApi } from '../admin/src/structure-api.js'
import {
    useExportDialog
} from '../admin/src/TestAnalytics/Export/useAnalyticsExport.js'
import {
    getExportChoices,
    getExportSettings
} from '../admin/src/TestAnalytics/Export/helpers.js'
import { readExport } from '../admin/src/TestAnalytics/exportApi.js'
import {
    getDetailOrder,
    getDetailRow,
    getDetailSummary,
    getMemberQuery,
    hasMetricChanged
} from '../admin/src/TestAnalytics/Details/helpers.js'
import {
    useRecordDialog
} from '../admin/src/AdminWorkspace/RecordDialog/useRecordDialog.js'
import { useTestResult } from '../admin/src/TestResults/useTestResult.js'
import {
    useDetailsDialog
} from '../admin/src/TestAnalytics/useAnalyticsDetails.js'
import * as results from './test-result-fixtures.mjs'
import {
    getCards,
    getReading
} from '../admin/src/TestAnalytics/Metric/helpers.js'
import {
    getCharts,
    getPointLabel
} from '../admin/src/TestAnalytics/Charts/helpers.js'
import {
    getHintPosition,
    getPlot
} from '../admin/src/TestAnalytics/Charts/geometry.js'
import {
    getDashboard,
    getSelection
} from '../admin/src/TestAnalytics/Dashboard/helpers.js'
import {
    getCurrentRow,
    getTable,
    handleRowKey
} from '../admin/src/TestAnalytics/Reports/helpers.js'
import {
    getQuestionActions
} from '../admin/src/TestAnalytics/Questions/helpers.js'
import {
    getProtocolPage
} from '../admin/src/TestResults/ResultCard/Protocol/helpers.js'
import { getIdentifiers } from '../admin/src/TestAnalytics/Reports/groups.js'
import { formatAmount } from '../admin/src/TestAnalytics/Metric/helpers.js'
import { act } from '../admin/node_modules/react/index.js'
import {
    changeFilter,
    changeSelection,
    describeFilters,
    getControls,
    getFilterQuery,
    getSelectedRows,
    getValueByField,
    getOptionPage,
    getOptionsQuery,
    getOptionTitle
} from '../admin/src/TestAnalytics/Filters/helpers.js'
import {
    describePeriod,
    editCalendar,
    getCalendar,
    getTimezones
} from '../admin/src/TestAnalytics/Filters/period.js'
import {
    getFieldsByReport,
    getReportFields,
    getReportLabels
} from '../admin/src/TestAnalytics/Filters/fields.js'
import { openAdminCard } from './admin-card-helpers.mjs'
import {
    useAdminWorkspace
} from '../admin/src/AdminWorkspace/useAdminWorkspace.js'
import {
    getListPath,
    getStatesAfterSave
} from '../admin/src/AdminWorkspace/helpers.js'
import {
    getTestNumberText,
    parseTestJSON
} from '../admin/src/Tests/numbers.js'
import {
    prepareAnalytics,
    readAnalytics,
    readAnalyticsDetails,
    readAnalyticsOptions
} from '../admin/src/TestAnalytics/analyticsApi.js'
import {
    getAnalyticsDraft
} from '../admin/src/TestAnalytics/helpers.js'
import {
    analyticsPage,
    dashboard,
    distributionPage,
    publicationPage,
    tablePage,
    group,
    metric,
    mountAnalytics,
    overview,
    periodQuery,
    questionId,
    rate,
    response,
    testId
} from './test-analytics-fixtures.mjs'

test('README. Сводка по «Мерам длины» связывает запуски и зачёт', async t => {
    const { analytics, publication, attempt, player, result } = readmeExamples()
    const query = analytics['summary-request']
    const { card } = result
    const issued = publication['extended-published']
    assert.deepEqual(query.filters.test_ids, [issued.test_id])
    assert.equal(card.test_version_id, issued.id)
    const final = player.sequence.at(-1)
    const credited = attempt.result.credited_attempt_number
    assert.equal(card.id, final.response.assignment_id)
    assert.equal(card.credited_attempt_number, credited)
    t.mock.method(globalThis, 'fetch', async (path, request) => {
        assert.equal(path, '/api/admin/test-analytics/summary')
        assert.equal(request.method, 'POST')
        const body = parseTestJSON(request.body)
        assert.deepEqual(body, query)
        return response(analytics.summary)
    })
    const page = await readAnalytics(query)
    const [launches, passed] = page.totals
    const numbers = attempt.history.map(event => event.run_number)
    const runs = new Set(numbers)
    const successes = Number(attempt.result.is_passed)
    assert.equal(launches.value, runs.size)
    assert.equal(launches.value, card.attempts_started)
    assert.equal(launches.comparison.relative, null)
    assert.equal(passed.numerator, successes)
    assert.equal(passed.denominator, result.list.total)
    assert.equal(passed.value, 100)
    const [point] = page.series[0].points
    assert.equal(point.metrics[0].cumulative, launches.value)
    assert.equal(point.selection.to, query.period.to)
})

test('README. Запросы отчётов сохраняют отбор, UUID и точные границы', () => {
    const { analytics, assignment, result } = readmeExamples()
    const reports = [
        'assignments', 'results', 'groups', 'publications', 'attempts',
        'sections', 'questions', 'distribution', 'events', 'dynamics',
        'invalidated', 'legacy'
    ]
    const names = [
        ...reports, 'summary-request', 'summary', 'details', 'export',
        'validation-error'
    ]
    const actual = Object.keys(analytics)
    actual.sort()
    names.sort()
    assert.deepEqual(actual, names)
    for (const name of reports) {
        const query = analytics[name]
        const prepared = prepareAnalytics(query)
        const text = JSON.stringify(prepared)
        const body = parseTestJSON(text)
        for (const [key, value] of Object.entries(query)) {
            assert.deepEqual(body[key], value, name + '.' + key)
        }
    }
    const operation = assignment.created.operation_id
    const filtersByOperation = analytics.assignments.filters
    assert.deepEqual(filtersByOperation.creation_operation_ids, [operation])
    const { score, test_version_ids } = analytics.results.filters
    const maximum = getTestNumberText(score.max)
    assert.equal(maximum, '99999999999999.9999')
    assert.equal(score.min, result.card.score)
    assert.deepEqual(test_version_ids, [result.card.test_version_id])
    const invalidated = analytics.invalidated.filters
    assert.deepEqual(invalidated.test_version_ids, test_version_ids)
    assert.equal(invalidated.validity, 'invalidated')
    assert.equal(analytics.legacy.filters.legacy, true)
    const [row] = result.protocol.items
    const filters = analytics.distribution.filters
    assert.deepEqual(filters.question_ids, [row.question_id])
    assert.equal(filters.question_revision, row.question_revision)
    assert.deepEqual(analytics.sections.filters.section_ids, [row.section_id])
    assert.deepEqual(analytics.events.filters.item_ids, [row.item_id])
})

test('README. Выгрузка числителя сложности требует подтверждения', async t => {
    const { analytics, result } = readmeExamples()
    const query = analytics.details
    const { question_id, question_revision } = result.protocol.items[0]
    assert.deepEqual(query.selection, { question_id, question_revision })
    assert.deepEqual(query.filters, analytics.questions.filters)
    const { limit, offset, ...details } = prepareAnalytics(query, 'details')
    assert.equal(limit, 50)
    assert.equal(offset, 0)
    const { format, include_personal_data, ...body } = analytics.export
    assert.deepEqual(body, details)
    assert.equal(include_personal_data, true)
    const error = analytics['validation-error']
    const fetch = t.mock.method(globalThis, 'fetch', async (path, request) => {
        assert.equal(path, '/api/admin/test-analytics/export')
        assert.equal(request.method, 'POST')
        const submitted = parseTestJSON(request.body)
        assert.deepEqual(submitted, analytics.export)
        const file = exportFile(format, query.report)
        return file.reply
    })
    const unconfirmed = readExport({ query, format })
    await assert.rejects(unconfirmed, { field: error.field })
    assert.equal(fetch.mock.calls.length, 0)
    await readExport({ query, format, confirmed: true })
    assert.equal(fetch.mock.calls.length, 1)
})

test('Обзор охватывает 30 местных календарных дней с текущим', () => {
    const now = new Date(2027, 0, 1, 23, 40)
    const draft = getAnalyticsDraft(now)
    const start = new Date(2026, 11, 3)
    const end = new Date(2027, 0, 2)
    assert.equal(draft.report, 'summary')
    assert.equal(draft.interval, 'day')
    assert.equal(draft.period.basis, 'assigned_at')
    const from = start.toISOString()
    const to = end.toISOString()
    assert.equal(draft.period.from, from)
    assert.equal(draft.period.to, to)
    const local = Intl.DateTimeFormat()
    const options = local.resolvedOptions()
    assert.equal(draft.timezone, options.timeZone)
})

test('POST без строки поиска сохраняет точные границы, нули и false', async t => {
    const query = periodQuery()
    const upper = testId.toUpperCase()
    query.filters = {
        test_ids: [upper, testId],
        score: { min: 0, max: '99999999999999,9999' },
        duration_seconds: { min: '0.000001' },
        missing: ['grade', 'org_id'], legacy: false,
        percent_bounds: [0, '10.01', 100]
    }
    query.offset = 9007199254740992n
    query.limit = 1
    t.mock.method(globalThis, 'fetch', async (path, request) => {
        assert.equal(path, '/api/admin/test-analytics/report')
        assert.equal(request.method, 'POST')
        assert.deepEqual(request.headers, { 'Content-Type': 'application/json' })
        assert.match(request.body, /"max":99999999999999\.9999/)
        assert.match(request.body, /"offset":9007199254740992/)
        const body = parseTestJSON(request.body)
        assert.deepEqual(body.filters.test_ids, [testId])
        assert.deepEqual(body.filters.percent_bounds, [0, 10.01, 100])
        assert.equal(body.filters.score.min, 0)
        assert.equal(body.filters.legacy, false)
        assert.equal(body.group_by, 'outcome')
        assert.equal(body.attempt_scope, 'credited')
        const total = JSON.rawJSON('9007199254740993')
        const exact = JSON.rawJSON('99.12345678901234567')
        const count = metric('results', total)
        count.sample_size = total
        const average = metric('average_percent', exact)
        average.unit = 'percent'
        const row = group({ value: 'failed' }, average)
        const fields = { total, totals: [count], items: [row] }
        const page = analyticsPage(body, fields)
        page.period.from = '2026-12-01T03:00:00.000001+03:00'
        return response(page)
    })
    const data = await readAnalytics(query)
    const [count] = data.totals
    for (const value of [data.total, count.sample_size, count.value]) {
        const text = getTestNumberText(value)
        assert.equal(text, '9007199254740993')
    }
    const [average] = data.items[0].metrics
    const exact = getTestNumberText(average.value)
    assert.equal(exact, '99.12345678901234567')
    assert.equal(data.server_time, '2026-12-31T00:00:00.123456Z')
    assert.deepEqual(query.filters.test_ids, [upper, testId])
})

test('Поиск без периода и детализация передают int64 без округления', async t => {
    const revision = '9223372036854775807'
    const lookup = { report: 'questions', q: '  Архив  ' }
    t.mock.method(globalThis, 'fetch', async (path, request) => {
        const body = parseTestJSON(request.body)
        if (path === '/api/admin/test-analytics/options') {
            assert.deepEqual(body, {
                report: 'questions', q: 'Архив', filters: {}, limit: 50, offset: 0
            })
            const id = questionId
            const exact = JSON.rawJSON(revision)
            const items = [{ id, name: 'Архив', revision: exact }]
            const page = analyticsPage(body, { items, total: 1, totals: [] })
            return response(page)
        }
        assert.equal(path, '/api/admin/test-analytics/details')
        assert.match(request.body, /"question_revision":9223372036854775807/)
        const issued = metric('issued')
        const fields = { metric: issued, totals: [issued] }
        const page = analyticsPage(body, fields)
        return response(page)
    })
    const options = await readAnalyticsOptions(lookup)
    const query = periodQuery('questions')
    const [question] = options.items
    query.selection = {
        question_id: question.id, question_revision: question.revision
    }
    query.metric = 'issued'
    query.detail_part = 'records'
    const data = await readAnalyticsDetails(query)
    const value = getTestNumberText(data.selection.question_revision)
    assert.equal(value, revision)
})

test('Недопустимые фильтры и страницы не расширяют выборку', async t => {
    const fetch = t.mock.method(globalThis, 'fetch')
    const base = periodQuery()
    const invalid = [
        [{ report: 'unknown' }, 'report'],
        [{ limit: 101 }, 'limit'],
        [{ offset: -1 }, 'offset'],
        [{ offset: 9223372036854775808n }, 'offset'],
        [{ timezone: ' ' }, 'timezone'],
        [{ group_by: 'status' }, 'group_by'],
        [{ sort: { field: 'score desc', direction: 'asc' } }, 'sort.field'],
        [{ sort: { field: 'score', direction: '-' } }, 'sort.direction'],
        [{ filters: [] }, 'filters'],
        [{ filters: { credited: 'false' } }, 'filters.credited'],
        [{ filters: { credited: false } }, 'filters.credited'],
        [{ filters: { active: true } }, 'filters.active'],
        [{ filters: { org_ids: testId } }, 'filters.org_ids'],
        [{ filters: { org_ids: [] } }, 'filters.org_ids'],
        [{ filters: { grades: [' '] } }, 'filters.grades'],
        [{ filters: { test_ids: ['bad'] } }, 'filters.test_ids'],
        [{ filters: { score: {} } }, 'filters.score'],
        [{ filters: { score: { min: false } } }, 'filters.score.min'],
        [{ filters: { score: { min: '1.2.3' } } }, 'filters.score.min'],
        [{ filters: { score: { max: NaN } } }, 'filters.score.max'],
        [{ filters: { score: { min: '0.0000001' } } }, 'filters.score'],
        [{ filters: { question_revision: 0 } }, 'filters.question_revision'],
        [{ filters: { question_revision: 1 } }, 'filters.question_revision'],
        [{ filters: { percent_bounds: [0] } }, 'filters.percent_bounds'],
        [{ filters: { percent_bounds: [0, 0] } }, 'filters.percent_bounds'],
        [{ period: { ...base.period, to: base.period.from } }, 'period.to']
    ]
    for (const [patch, field] of invalid) {
        const call = readAnalytics({ ...base, ...patch })
        await assert.rejects(call, { field })
    }
    const calls = fetch.mock.callCount()
    assert.equal(calls, 0)
})

test('Ошибки детализации и поиска не приводят к запросу полного отчёта',
    async t => {
        const fetch = t.mock.method(globalThis, 'fetch')
        const query = periodQuery()
        const details = { ...query, metric: 'passed_rate' }
        await assert.rejects(readAnalyticsDetails(query), { field: 'metric' })
        await assert.rejects(readAnalyticsDetails(details), {
            field: 'detail_part'
        })
        await assert.rejects(readAnalyticsOptions(query), { field: 'report' })
        const distribution = periodQuery('distribution')
        await assert.rejects(readAnalytics(distribution), {
            field: 'filters.question_revision'
        })
        const assignments = periodQuery('assignments')
        assignments.period.basis = 'due_at'
        assignments.filters = { has_due: false }
        await assert.rejects(readAnalytics(assignments), {
            field: 'filters.has_due'
        })
        const { from, to } = assignments.period
        assignments.filters = { due_at: { from: to, to: from } }
        await assert.rejects(readAnalytics(assignments), {
            field: 'filters.due_at'
        })
        assert.equal(fetch.mock.callCount(), 0)
    })

test('Проверка отчёта отклоняет чужую выборку и повреждённые поля', async t => {
    const query = periodQuery()
    query.filters = { test_ids: [testId] }
    const body = prepareAnalytics(query)
    const count = metric('results')
    const row = group({ value: 'passed' }, count)
    const page = analyticsPage(body, { items: [row], total: 1 })
    const badTime = { ...body.period, from: '2026-12-01T00:00:00.000002Z' }
    const bad = [
        { filters: {} }, { period: badTime }, { group_by: 'grade' },
        { timezone: 'UTC' }, { report: 'tests' },
        { attempt_scope: 'all_completed' },
        { server_time: '2026-02-30T01:00:00Z' }, { total: -1 }, { items: [] },
        { warnings: [1] }, { excluded: [{ reason: 'legacy', count: -1 }] },
        { items: [{ ...row, selection: {} }] },
        { items: [{ ...row, metrics: [] }] },
        { items: [{ ...row, metrics: null }] },
        { totals: [] }, { totals: [count, count] },
        { totals: [{ ...count, value: '2' }] },
        { totals: [{ ...count, detail_parts: ['bad'] }] },
        { totals: [{ ...count, sample_size: -2 }] }
    ]
    const fetch = t.mock.method(globalThis, 'fetch')
    for (const patch of bad) {
        fetch.mock.mockImplementation(async () => response({ ...page, ...patch }))
        const request = readAnalytics(query)
        await assert.rejects(request, /прочитать/)
    }
})

test('Детализация проверяет идентификаторы события и страницы', async t => {
    const query = periodQuery('events')
    query.detail_part = 'records'
    query.metric = 'submitted'
    const body = prepareAnalytics(query, 'details')
    const record = {
        assignment_id: testId, result_id: testId, test_id: testId,
        test_version_id: questionId, collaborator_id: testId,
        attempt_id: questionId, attempt_number: 52, attempt_offset: 50,
        section_id: questionId, protocol_section_id: questionId,
        item_id: testId, position: 101, section_position: 2,
        question_offset: 0, section_offset: 0, sequence_number: 51,
        event_offset: 50, value: null
    }
    const submitted = metric('submitted')
    const fields = { metric: submitted, totals: [submitted], total: 1 }
    const page = analyticsPage(body, fields)
    let reply = { ...page, items: [record] }
    t.mock.method(globalThis, 'fetch', async () => response(reply))
    const data = await readAnalyticsDetails(query)
    assert.deepEqual(data.items, [record])
    for (const patch of [
        { result_id: questionId }, { attempt_id: 'bad' }, { attempt_offset: 1 },
        { protocol_section_id: testId }, { question_offset: -50 },
        { sequence_number: 0 }, { event_offset: undefined },
        { staff_label: {} }, { staff_source: [] },
        { attempt_offset: JSON.rawJSON('9007199254741050') }
    ]) {
        reply = { ...page, items: [{ ...record, ...patch }] }
        const request = readAnalyticsDetails(query)
        await assert.rejects(request, /прочитать/)
    }
})

test('В options сервер сам добавляет действительность по дате аннулирования',
    async t => {
        const query = periodQuery('questions')
        query.period.basis = 'invalidated_at'
        t.mock.method(globalThis, 'fetch', async (path, request) => {
            const body = JSON.parse(request.body)
            assert.deepEqual(body.filters, {})
            const filters = { validity: 'invalidated' }
            const page = analyticsPage(body, { totals: [], filters })
            return response(page)
        })
        const page = await readAnalyticsOptions(query)
        assert.equal(page.filters.validity, 'invalidated')
    })

async function resolve(pending, data) {
    const reply = response(data)
    await act(async () => pending.resolve(reply))
}

// Даже при совпадении данных каждый fetch получает собственное тело.
function queueReplies(app, count) {
    const pending = Promise.withResolvers()
    for (let i = 0; i < count; i++) {
        const reply = pending.promise.then(value => value.clone())
        app.replies.push(reply)
    }
    return pending
}

test('Черновик не меняет применённую выборку и запрос до применения', async t => {
    const app = await mountAnalytics(t)
    const initial = app.body
    assert.equal(app.calls[0].path, '/api/admin/test-analytics/summary')
    assert.equal(initial.limit, undefined)
    const summary = overview(initial)
    await resolve(app.pending, summary)
    const filters = { test_ids: [testId], has_due: false, percent: { min: 0 } }
    await app.call('edit', { filters })
    assert.deepEqual(app.model.draft.filters, filters)
    assert.deepEqual(app.model.applied.filters, {})
    assert.equal(app.model.data.server_time, summary.server_time)
    await app.call('edit', { filters: { test_ids: ['no'] } })
    await app.call('apply')
    assert.equal(app.model.issue.field, 'filters.test_ids')
    assert.equal(app.calls.length, 1)
    await app.call('edit', { filters })
    const pending = Promise.withResolvers()
    app.replies.push(pending.promise)
    await app.call('apply')
    assert.equal(app.model.busy, true)
    assert.equal(app.model.issue, undefined)
    assert.deepEqual(app.body.filters, filters)
    const updated = overview(app.body, 3)
    await resolve(pending, updated)
    assert.equal(app.model.data.totals[0].value, 3)
    filters.test_ids.push(questionId)
    assert.deepEqual(app.model.applied.filters.test_ids, [testId])
})

test('Смена отчёта отменяет устаревший ответ и сохраняет совместимые фильтры',
    async t => {
        const app = await mountAnalytics(t)
        const stale = app.body
        const filters = { test_ids: [testId], outcomes: ['passed'] }
        const first = Promise.withResolvers()
        app.replies.push(first.promise)
        await app.call('edit', { filters })
        await app.call('apply')
        assert.equal(app.calls[0].signal.aborted, true)
        const next = Promise.withResolvers()
        app.replies.push(next.promise)
        await app.call('selectReport', 'assignments')
        assert.equal(app.calls[1].signal.aborted, true)
        const query = app.body
        assert.deepEqual(query.filters, { test_ids: [testId] })
        assert.equal(query.interval, undefined)
        assert.equal(query.group_by, 'status')
        assert.match(app.model.notice, /сброшены/i)
        const page = analyticsPage(query)
        await resolve(next, page)
        const staleSummary = overview(stale)
        await resolve(app.pending, staleSummary)
        const expired = response({}, 401)
        await act(async () => first.resolve(expired))
        assert.equal(app.model.data.report, 'assignments')
        assert.equal(app.model.error, undefined)
        assert.equal(app.log.unauthorized, 0)
    })

test('Страница и сортировка детализации независимы от отчёта', async t => {
    const app = await mountAnalytics(t)
    const sorted = { field: 'results', direction: 'desc' }
    const waiting = queueReplies(app, 3)
    await app.call('selectReport', 'results')
    await resolve(app.pending, {})
    await app.call('sortBy', sorted)
    await app.call('page', 50)
    const report = app.body
    const count = metric('results')
    const row = group({ value: 'passed' }, count)
    const data = analyticsPage(report, { total: 51, items: [row] })
    await resolve(waiting, data)
    assert.deepEqual(report.sort, sorted)
    const selection = row.selection
    const params = { metric: 'results', selection, detail_part: 'records' }
    const loading = queueReplies(app, 3)
    await app.call('openDetails', params)
    assert.equal(app.body.offset, 0)
    assert.equal(app.body.sort, undefined)
    assert.deepEqual(app.body.selection, selection)
    await app.call('pageDetails', 50)
    const detailSort = { field: 'value', direction: 'asc' }
    await app.call('sortDetails', detailSort)
    assert.equal(app.body.offset, 0)
    assert.deepEqual(app.body.sort, detailSort)
    assert.equal(app.model.applied.offset, 50)
    assert.deepEqual(app.model.applied.sort, sorted)
    assert.equal(app.model.data.total, 51)
    const detail = analyticsPage(app.body, { metric: count })
    await resolve(loading, detail)
    assert.equal(app.model.details.data.metric.id, 'results')
    await app.call('closeDetails')
    assert.equal(app.model.details.data, undefined)
    assert.equal(app.calls.length, 7)
    const empty = analyticsPage(report)
    const first = response(empty)
    app.replies.push(first)
    await app.call('sortBy', undefined)
    assert.equal(app.body.offset, 0)
    assert.equal(app.body.sort, undefined)
})

test('Повтор чтения использует применённые параметры и сохраняет ошибку API',
    async t => {
        const app = await mountAnalytics(t)
        const query = app.body
        const problem = {
            error: 'test_analytics_validation_failed',
            message: 'Выберите период', field: 'period'
        }
        const failure = response(problem, 400)
        await act(async () => app.pending.resolve(failure))
        assert.equal(app.model.error.message, problem.message)
        assert.equal(app.model.error.field, 'period')
        assert.equal(app.model.error.code, problem.error)
        const filters = { collaborator_ids: [testId] }
        await app.call('edit', { filters })
        const network = new TypeError('network')
        app.replies.push(network)
        await app.call('retry')
        assert.match(app.model.error.message, /сервером/)
        const ok = overview(query)
        const reply = response(ok)
        app.replies.push(reply)
        await app.call('retry')
        assert.deepEqual(app.body, query)
        assert.equal(app.model.data.report, 'summary')
        assert.deepEqual(app.model.draft.filters, filters)
        assert.equal(app.model.error, undefined)
    })

test('Поиск и детализация отменяются при выходе, новый вход начинает с обзора',
    async t => {
        const app = await mountAnalytics(t, false)
        assert.equal(app.calls.length, 0)
        await app.show(true)
        const old = queueReplies(app, 4)
        const options = { report: 'employees', q: 'Иван' }
        const filters = { collaborator_ids: [testId] }
        await app.call('edit', { filters })
        await app.call('apply')
        await app.call('searchOptions', options)
        await app.call('searchOptions', { ...options, q: 'Иванов' })
        assert.equal(app.calls[2].signal.aborted, true)
        const detail = { metric: 'assigned', detail_part: 'records' }
        await app.call('openDetails', detail)
        await app.logout()
        await resolve(app.pending, {})
        const cancelled = app.calls.every(call => call.signal.aborted)
        assert.ok(cancelled)
        const latest = Promise.withResolvers()
        app.replies.push(latest.promise)
        await app.login('second')
        assert.equal(app.body.report, 'summary')
        assert.deepEqual(app.body.filters, {})
        assert.deepEqual(app.model.draft.filters, {})
        assert.equal(app.model.details.busy, false)
        assert.equal(app.model.options.busy, false)
        const summary = overview(app.body)
        await resolve(latest, summary)
        const forbidden = response({}, 403)
        await act(async () => old.resolve(forbidden))
        assert.equal(app.log.unauthorized, 0)
        app.replies.push(forbidden)
        await app.call('refresh')
        assert.equal(app.log.unauthorized, 1)
        assert.equal(app.model.data, undefined)
    })

test('Динамика сохраняет точные сравнения и разрывы в будущих точках',
    async t => {
        const query = periodQuery('dynamics')
        query.metric = 'passed_rate'
        query.interval = 'month'
        const { from, to } = query.period
        const cut = '2026-12-10T10:10:10.101112Z'
        const ratio = metric('passed_rate', null)
        ratio.unit = 'percent'
        ratio.detail_parts = ['numerator', 'denominator']
        ratio.numerator = 0
        ratio.denominator = 0
        ratio.sample_size = 0
        const delta = JSON.rawJSON('-0.000000000000000123')
        ratio.comparison = {
            previous: 1, absolute: delta, relative: null, percentage_points: delta
        }
        const first = group({ from, to: cut }, ratio)
        first.partial = true
        const future = metric('passed_rate', null)
        future.detail_parts = []
        future.unit = 'percent'
        const last = group({ from: cut, to }, future)
        last.future = true
        const points = [first, last]
        const series = [{ group_by: 'interval', metric: 'passed_rate', points }]
        const body = prepareAnalytics(query)
        const fields = { total: 2, items: points, totals: [ratio], series }
        const page = analyticsPage(body, fields)
        t.mock.method(globalThis, 'fetch', async () => response(page))
        const data = await readAnalytics(query)
        const [result] = data.totals
        assert.equal(result.denominator, 0)
        assert.equal(result.value, null)
        const text = getTestNumberText(result.comparison.percentage_points)
        assert.equal(text, '-0.000000000000000123')
        assert.equal(data.series[0].points[0].selection.to, cut)
        const truncated = { ...series[0], points: [first] }
        for (const broken of [[], [null], [truncated]]) {
            page.series = broken
            await assert.rejects(() => readAnalytics(query), /прочитать/)
        }
        page.series = series
        future.value = 0
        await assert.rejects(() => readAnalytics(query), /прочитать/)
        future.value = null
        series[0].metric = 'assigned'
        await assert.rejects(() => readAnalytics(query), /прочитать/)
    })

test('Сервер может уточнить конец текущего интервала и предыдущую публикацию',
    async t => {
        const query = periodQuery('summary')
        query.group_by = 'interval'
        query.metric = 'assigned'
        query.detail_part = 'records'
        query.selection = {
            from: query.period.from, to: '2026-12-01T10:00:00.000009Z'
        }
        let selection = { ...query.selection, to: '2026-12-01T10:00:00.000011Z' }
        t.mock.method(globalThis, 'fetch', async (path, request) => {
            const body = parseTestJSON(request.body)
            const selected = metric(body.metric)
            const page = analyticsPage(body, { metric: selected, selection })
            return response(page)
        })
        const interval = await readAnalyticsDetails(query)
        assert.equal(interval.selection.to, selection.to)
        selection.to = '2026-12-01T10:00:00.000008Z'
        await assert.rejects(() => readAnalyticsDetails(query), /прочитать/)
        const previous = periodQuery('publications')
        previous.comparison_side = 'previous'
        previous.selection = { id: testId }
        previous.metric = 'results_change'
        previous.detail_part = 'records'
        selection = { id: questionId }
        const page = await readAnalyticsDetails(previous)
        assert.equal(page.selection.id, questionId)
        previous.comparison_side = 'current'
        await assert.rejects(() => readAnalyticsDetails(previous), /прочитать/)
    })

test('Размещения, редакции, пары и диапазоны имеют разные ключи группировки',
    async t => {
        const id = questionId
        const version = JSON.rawJSON('9223372036854775807')
        const filters = { question_ids: [id], question_revision: version }
        const placement = {
            test_version_id: testId, section_id: id, item_id: id, max_score: 1
        }
        const revision = { question_id: id, question_revision: version }
        const cases = [
            ['questions', 'question', revision],
            ['events', 'placement', placement],
            ['distribution', 'answer', { left_id: id, right_id: testId }],
            ['distribution', 'answer', { id, number: 2 }],
            ['distribution', 'answer', { bin: 0 }],
            ['results', 'max_score', { max_score: 7.5 }],
            ['results', 'percent_bin', { bin: 1 }],
            ['results', 'grade', { missing: true }],
            ['attempts', 'attempt_number', { number: 2 }],
            ['employees', 'employees', { id }]
        ]
        let selection
        t.mock.method(globalThis, 'fetch', async (path, request) => {
            const body = parseTestJSON(request.body)
            const issued = metric('issued')
            const row = group(selection, issued)
            if (body.group_by === 'placement') {
                Object.assign(row, revision)
            }
            const fields = { total: 1, items: [row], totals: [issued] }
            const page = analyticsPage(body, fields)
            return response(page)
        })
        for (const [report, groupBy, key] of cases) {
            const query = periodQuery(report)
            query.group_by = groupBy
            query.filters = filters
            selection = key
            const page = await readAnalytics(query)
            assert.deepEqual(page.items[0].selection, key)
        }
    })

test('Отчёт по попыткам использует собственный период, сроки и область',
    async t => {
        const app = await mountAnalytics(t)
        const pending = queueReplies(app, 4)
        await app.call('selectReport', 'results')
        await resolve(app.pending, {})
        await app.call('selectReport', 'attempts')
        assert.equal(app.body.attempt_scope, 'all_completed')
        const period = { ...app.body.period, basis: 'attempt_started_at' }
        const due = { from: period.from, to: period.to }
        const filters = {
            due_at: due, has_due: true, missing: ['org_id', 'grade']
        }
        await app.call('edit', { period, filters })
        await app.call('apply')
        assert.deepEqual(app.body.filters.due_at, due)
        await app.call('selectReport', 'assignments')
        assert.equal(app.body.period.basis, 'assigned_at')
        assert.deepEqual(app.body.filters.missing, ['org_id'])
        const data = analyticsPage(app.body)
        await resolve(pending, data)
        const clean = Promise.withResolvers()
        app.replies.push(clean.promise)
        await app.call('reset')
        assert.deepEqual(app.body.filters, {})
        const summary = overview(app.body)
        await resolve(clean, summary)
    })

test('Числовые границы, p90_duration и значения int64 в параметрах', () => {
    const query = periodQuery('distribution')
    query.filters = {
        question_ids: [questionId],
        question_revision: '9223372036854775807',
        question_types: ['numerical_fill_in_blank'],
        numeric_bounds: ['-999999999.999999', '0,000001', 2]
    }
    const distribution = prepareAnalytics(query)
    const json = JSON.stringify(distribution)
    assert.match(json, /"question_revision":9223372036854775807/)
    assert.match(json, /"numeric_bounds":\[-999999999.999999,0.000001,2\]/)
    const results = periodQuery()
    results.sort = { field: 'p90_duration', direction: 'asc' }
    const prepared = prepareAnalytics(results)
    assert.deepEqual(prepared.sort, results.sort)
    const filters = {
        score: { min: '99999999999999.9999', max: '99999999999999.9998' }
    }
    assert.throws(() => prepareAnalytics({ ...results, filters }), {
        field: 'filters.score'
    })
})

test('Переход из попыток в результаты возвращает область зачёта', async t => {
    const app = await mountAnalytics(t)
    const pending = queueReplies(app, 2)
    await app.call('selectReport', 'attempts')
    await resolve(app.pending, {})
    await app.call('selectReport', 'results')
    const data = analyticsPage(app.body)
    await resolve(pending, data)
    assert.equal(app.body.attempt_scope, 'credited')
    assert.equal(app.model.draft.attempt_scope, 'credited')
})

test('Повтор детализации и поиска не перезагружает основной отчёт', async t => {
    const app = await mountAnalytics(t)
    const query = app.body
    const summary = overview(query)
    await resolve(app.pending, summary)
    const timeout = response({ error: 'test_analytics_timeout' }, 503)
    const offline = new TypeError('offline')
    app.replies.push(timeout, offline)
    const detail = { metric: 'assigned', detail_part: 'records' }
    await app.call('openDetails', detail)
    const details = app.body
    await app.call('searchOptions', { report: 'employees', q: 'Смена' })
    const lookup = app.body
    assert.equal(app.model.details.error.status, 503)
    assert.ok(app.model.options.error)
    const count = metric('assigned')
    const data = analyticsPage(details, { metric: count })
    const items = analyticsPage(lookup, { totals: [] })
    const retryDetail = response(data)
    const retryOptions = response(items)
    app.replies.push(retryDetail, retryOptions)
    await app.call('retryDetails')
    assert.deepEqual(app.body, details)
    await app.call('retryOptions')
    assert.deepEqual(app.body, lookup)
    assert.equal(app.calls.length, 5)
    assert.equal(app.model.data.report, 'summary')
    assert.equal(app.model.details.data.metric.id, 'assigned')
    assert.deepEqual(app.model.options.data.items, [])
    const fresh = queueReplies(app, 2)
    await app.call('refresh')
    assert.equal(app.calls.length, 7)
    assert.equal(app.model.details.busy, true)
    await app.call('closeDetails')
    assert.equal(app.calls[6].signal.aborted, true)
    await resolve(fresh, summary)
    assert.equal(app.model.details.data, undefined)
})

test('Одновременные правки применяются вместе и сбрасывают старую сортировку',
    async t => {
        const app = await mountAnalytics(t)
        const pending = queueReplies(app, 3)
        await app.call('selectReport', 'results')
        await resolve(app.pending, {})
        const sort = { field: 'outcome', direction: 'asc' }
        await app.call('sortBy', sort)
        const model = app.model
        const filters = { grades: ['Хорошо'] }
        await act(async () => {
            model.edit({ filters })
            model.edit({ group_by: 'grade' })
            model.apply()
        })
        const page = analyticsPage(app.body)
        await resolve(pending, page)
        assert.equal(app.body.group_by, 'grade')
        assert.deepEqual(app.body.filters, filters)
        assert.equal(app.body.sort, undefined)
        assert.equal(app.calls.length, 4)
    })

test('Аналитика не открывает редактор и не запрашивает список', async t => {
    const pending = Promise.withResolvers()
    const app = await openAdminCard(t, {
        useModel: useAdminWorkspace, admin: 'first', first: pending.promise
    })
    const key = 'test-analytics'
    assert.equal(getListPath(key), null)
    await app.call('setSection', 'tests')
    await app.call('params', { q: 'Вопрос' })
    await app.call('setEntity', 'test-results')
    const filters = { validity: 'expired' }
    await app.call('params', { filters })
    assert.equal(app.calls.length, 0)
    await app.call('setEntity', key)
    await app.call('open', null, {})
    await app.call('open', testId, {})
    assert.equal(app.card().editor, null)
    assert.deepEqual(app.calls.map(row => row.method + ' ' + row.path), [
        'POST /api/admin/test-analytics/summary'
    ])
    const query = JSON.parse(app.calls[0].body)
    const summary = overview(query)
    await resolve(pending, summary)
    const draft = { test_ids: [testId] }
    await act(() => app.card().analytics.edit({ filters: draft }))
    await app.call('setEntity', 'test-results')
    assert.deepEqual(app.card().state.filters, filters)
    await app.call('refreshLists', 'questions')
    await app.call('setEntity', key)
    assert.equal(app.calls.length, 1)
    assert.deepEqual(app.card().analytics.data.totals, summary.totals)
    await app.call('setEntity', 'questions')
    assert.equal(app.card().state.q, 'Вопрос')
    for (const entity of ['tests', 'test-assignments', 'collaborators']) {
        await app.call('refreshLists', entity)
    }
    assert.equal(app.calls.length, 1)
    const updated = overview(query, 2)
    const reply = response(updated)
    app.replies.push(reply)
    await app.call('setEntity', key)
    assert.equal(app.calls.length, 2)
    assert.deepEqual(app.card().analytics.data.totals, updated.totals)
    assert.deepEqual(app.card().analytics.draft.filters, draft)
    assert.deepEqual(app.card().analytics.applied.filters, {})
    const next = Promise.withResolvers()
    app.replies.push(next.promise)
    await app.call('refreshLists', 'test-results')
    assert.equal(app.calls.length, 3)
    await app.call('setSection', 'structure')
    assert.ok(app.calls[2].signal.aborted)
    await resolve(next, summary)
    assert.equal(app.card().analytics.data, undefined)
})

test('Изменение кадровых связей и тестирования обновляет только зависимые списки',
    () => {
        const key = 'test-analytics'
        const state = { revision: 3, selected: 'metric' }
        const lists = { [key]: state, questions: { revision: 1 } }
        for (const name of [
            'orgs', 'positions', 'subdivisions', 'collaborators',
            'tests', 'test-results', 'test-assignments'
        ]) {
            const next = getStatesAfterSave(lists, name)
            assert.deepEqual(next[key], { ...state, revision: 4 })
            assert.equal(next.questions, lists.questions)
        }
        assert.equal(getStatesAfterSave(lists, 'questions')[key], state)
    })

test('Включительная дата окончания и смена зоны сохраняют местные даты', () => {
    const draft = getAnalyticsDraft()
    const dates = { from: '2026-03-29', to: '2026-03-29' }
    const day = editCalendar(draft, { ...dates, timezone: 'Europe/Berlin' })
    assert.deepEqual(day.period, {
        basis: 'assigned_at',
        from: '2026-03-28T23:00:00.000Z',
        to: '2026-03-29T22:00:00.000Z'
    })
    const utc = editCalendar(day, { timezone: 'UTC' })
    assert.equal(utc.period.from, '2026-03-29T00:00:00.000Z')
    assert.equal(utc.period.to, '2026-03-30T00:00:00.000Z')
    const sent = prepareAnalytics(day)
    assert.deepEqual(getCalendar(sent), dates)
    const at = '2026-03-29T22:30:00Z'
    const berlin = describePeriod(sent, at)
    assert.equal(berlin.range, '29.03.2026 — 29.03.2026')
    assert.match(berlin.generated, /30.03.2026.*00:30:00/)
    const before = describePeriod(utc, at)
    assert.match(before.generated, /29.03.2026.*22:30:00/)
    for (const to of ['', '2026-03-28', '2026-02-30']) {
        const invalid = editCalendar(day, { to })
        assert.throws(() => prepareAnalytics(invalid), { field: 'period.to' })
    }
    const autumn = editCalendar(day, {
        from: '2026-11-01', to: '2026-11-01', timezone: 'America/Havana'
    })
    assert.equal(autumn.period.from, '2026-11-01T04:00:00.000Z')
    assert.equal(autumn.period.to, '2026-11-02T05:00:00.000Z')
    const samoa = editCalendar(day, {
        from: '2011-12-29', to: '2011-12-29', timezone: 'Pacific/Apia'
    })
    assert.equal(samoa.period.to, '2011-12-30T10:00:00.000Z')
    for (const boundary of ['from', 'to']) {
        const skipped = editCalendar(samoa, { [boundary]: '2011-12-30' })
        assert.equal(skipped.period[boundary], '')
        assert.throws(() => prepareAnalytics(skipped), { field: 'period.to' })
    }
    const both = editCalendar(samoa, { to: '2011-12-31' })
    const { period } = prepareAnalytics(both)
    assert.equal(period.from, '2011-12-29T10:00:00.000Z')
    assert.equal(period.to, '2011-12-31T10:00:00.000Z')
})

test('Поиск публикаций учитывает тесты и сохраняет совместимые версии', () => {
    const draft = getAnalyticsDraft()
    const first = { id: testId, name: 'Закрытый тест' }
    const second = { id: questionId, name: 'Второй' }
    const selected = changeSelection(draft, 'test_ids', [first, second])
    const name = 'test_version_ids'
    const query = getOptionsQuery(selected, name, '  Архив  ', 50n)
    const body = prepareAnalytics(query, 'options')
    assert.deepEqual(body, {
        report: 'publications', q: 'Архив', limit: 50, offset: 50,
        filters: { test_ids: [questionId, testId] }
    })
    const a = { ...first, test_id: testId, version: 1 }
    const b = { ...second, test_id: questionId, version: 2 }
    const versions = changeSelection(selected, name, [a, b])
    const changed = changeSelection(versions, 'test_ids', [second])
    assert.deepEqual(changed.filters[name], [b.id])
    assert.deepEqual(versions.filters[name], [a.id, b.id])
    assert.deepEqual(changed.choices[name], [b])
    assert.match(getOptionTitle(b), /Второй.*2/)
    const allTests = changeSelection(changed, 'test_ids', [])
    assert.deepEqual(allTests.filters, { [name]: [b.id] })
    const other = changeSelection(allTests, 'test_ids', [first])
    assert.deepEqual(other.filters, { test_ids: [testId] })
    assert.equal(other.choices[name], undefined)
    const search = getOptionsQuery(versions, 'test_ids', '')
    assert.deepEqual(search.filters, {})
    assert.deepEqual(draft.filters, {})
})

test('Кадровые справочники ограничены родителями и отличают отсутствие связи',
    () => {
        const draft = getAnalyticsDraft()
        const company = { id: testId, name: 'Завод', staff_source: 'snapshot' }
        const org = changeSelection(draft, 'org_ids', [company])
        const units = changeSelection(org, 'subdivision_ids', [company])
        const staff = changeSelection(units, 'collaborator_ids', [company])
        const missing = changeFilter(staff, 'missing', ['org_id', 'grade'])
        assert.deepEqual(missing.filters, {
            org_ids: [testId], missing: ['org_id', 'grade']
        })
        assert.equal(missing.choices.subdivision_ids, undefined)
        const filters = { ...missing.filters, staff_sources: ['snapshot'] }
        const query = getOptionsQuery({ filters }, 'subdivision_ids', '')
        assert.deepEqual(query.filters, {
            org_ids: [testId], missing: ['org_id'], staff_sources: ['snapshot']
        })
        assert.equal(query.report, 'subdivisions')
        const positions = getOptionsQuery(staff, 'position_ids', 'Архив')
        assert.deepEqual(positions.filters, units.filters)
        const same = changeSelection(staff, 'org_ids', [company])
        assert.deepEqual(same.filters, staff.filters)
        const cleared = changeSelection(staff, 'org_ids', [])
        assert.deepEqual(cleared.filters, {})
        const changed = changeFilter(staff, 'active', false)
        assert.equal(changed.filters.active, false)
        const items = describeFilters(changed.filters, staff.choices)
        assert.equal(items.length, 4)
        assert.match(items[0], /Завод.*Исторический снимок/)
        assert.match(items[3], /Нет/)
        const none = changeFilter(changed, 'active', '')
        assert.deepEqual(none.filters, staff.filters)
    })

test('Поля, группировки и подписи учитывают правила выбранного отчёта', () => {
    const labels = getReportLabels()
    assert.deepEqual(Object.keys(labels), [
        'summary', 'assignments', 'results', 'tests', 'publications',
        'employees', 'organizations', 'subdivisions', 'positions',
        'attempts', 'sections', 'questions', 'dynamics'
    ])
    const zones = getTimezones('Asia/Kolkata')
    assert.equal(zones['Asia/Kolkata'], 'Asia/Kolkata')
    assert.equal(zones.UTC, 'UTC')
    for (const report of Object.keys(labels)) {
        const draft = periodQuery(report)
        const fields = getReportFields(draft)
        for (const field of fields) {
            assert.ok(field.label)
            assert.ok(Object.hasOwn(field.labels, field.value))
        }
        const filters = getFieldsByReport(report)
        assert.ok(filters.staff_sources)
        assert.equal(Boolean(filters.validity), report !== 'assignments')
        const statuses = ['results', 'attempts', 'sections', 'questions',
            'dynamics']
        assert.equal(Boolean(filters.statuses), !statuses.includes(report))
    }
    const page = getOptionPage({ offset: 50n, limit: 50 }, { total: 51 })
    assert.equal(page.next, null)
    assert.equal(page.previous, 0n)
    const total = JSON.rawJSON('9007199254740993')
    const start = getOptionPage({ offset: 0, limit: 50 }, { total })
    assert.equal(start.next, 50n)
    assert.equal(start.previous, null)
    assert.match(start.label, /9007199254740993/)
})

test('Фильтры сохраняют UUID, явное «нет» и подписи только для показа', () => {
    const draft = getAnalyticsDraft()
    const rows = [{ id: testId, name: 'Архив', test_code: 'A-1' }]
    const chosen = changeSelection(draft, 'test_ids', rows)
    const selection = { ...draft, ...chosen }
    const basic = getControls(selection, false)
    assert.deepEqual(basic.map(field => field.name), [
        'test_ids', 'test_version_ids'
    ])
    assert.equal(basic[0].title, 'Архив · A-1')
    const more = getControls(selection, true)
    const active = more.find(field => field.name === 'active')
    const operation = more.find(field => field.name === 'creation_operation_ids')
    assert.deepEqual(getValueByField(operation, ' ' + testId), [testId])
    assert.deepEqual(getValueByField(operation, ' '), [])
    assert.equal(getValueByField(active, 'false'), false)
    assert.equal(getValueByField(active, 'true'), true)
    assert.equal(getValueByField(active, ''), '')
    const body = prepareAnalytics(selection)
    assert.equal(body.choices, undefined)
    assert.deepEqual(body.filters, { test_ids: [testId] })
    const changed = changeFilter(chosen, 'staff_sources', ['snapshot'])
    assert.deepEqual(changed.filters.test_ids, [testId])
})

test('Аналитика открывает только существующие записи разрешённых типов',
    async t => {
        const app = await openAdminCard(t, {
            useModel: useAdminWorkspace, admin: 'first'
        })
        const focus = t.mock.fn()
        const event = { currentTarget: { isConnected: true, focus } }
        const name = 'openAnalyticsRecord'
        await app.call(name, 'test-results', testId, event)
        assert.equal(app.card().editor, null)
        await app.call('setSection', 'tests')
        const wait = Promise.withResolvers()
        app.replies.push(wait.promise)
        await app.call('setEntity', 'test-analytics')
        await app.call(name, 'test-analytics', testId, event)
        await app.call(name, 'test-assignments', null, event)
        await app.call('openBulk', event)
        assert.equal(app.card().editor, null)
        globalThis.requestAnimationFrame = callback => callback()
        t.after(() => delete globalThis.requestAnimationFrame)
        const entities = [
            'test-assignments', 'test-results', 'collaborators', 'tests'
        ]
        for (const entity of entities) {
            await app.call(name, entity, testId, event)
            assert.deepEqual(app.card().editor, { entity, id: testId })
            await app.call('close')
        }
        assert.equal(focus.mock.callCount(), 4)
        assert.equal(app.calls.length, 1)
        const query = JSON.parse(app.calls[0].body)
        const summary = overview(query)
        await resolve(wait, summary)
    })

test('Ошибки фильтров видны до отправки и сохраняют применённый отчёт',
    async t => {
        const app = await mountAnalytics(t)
        const initial = overview(app.body)
        await resolve(app.pending, initial)
        const pending = Promise.withResolvers()
        app.replies.push(pending.promise)
        await app.call('selectReport', 'results')
        const page = analyticsPage(app.body)
        await resolve(pending, page)
        const period = { ...app.body.period, basis: 'invalidated_at' }
        const filters = { validity: 'current' }
        await app.call('edit', { period, filters })
        await app.call('apply')
        assert.equal(app.model.issue.field, 'filters.validity')
        await app.call('edit', { filters: { credited: false } })
        await app.call('apply')
        assert.equal(app.model.issue.field, 'filters.credited')
        assert.equal(app.calls.length, 2)
        assert.equal(app.model.data.report, 'results')
        assert.equal(app.model.applied.period.basis, 'assigned_at')
        await app.call('edit', { attempt_scope: 'all_completed' })
        const draft = app.model.draft
        const prepared = prepareAnalytics(draft)
        assert.equal(prepared.filters.validity, 'invalidated')
        assert.equal(prepared.filters.credited, false)
        const fields = getControls(draft, true)
        const validity = fields.find(field => field.name === 'validity')
        assert.equal(validity.value, 'invalidated')
        const assignments = periodQuery('assignments')
        assignments.period.basis = 'due_at'
        assignments.filters = { has_due: false }
        assert.throws(() => prepareAnalytics(assignments), {
            field: 'filters.has_due'
        })
    })

test('Карточки берут итог, исключения и сравнение непосредственно из API', () => {
    const data = dashboard(periodQuery('summary'))
    const cards = getCards(data)
    const ids = cards.map(card => card.metric.id)
    assert.deepEqual(ids, ['assigned', 'results', 'passed_rate'])
    const card = cards.at(-1)
    assert.match(card.formula, /диагностич/)
    assert.equal(card.value, '20,00 %')
    assert.equal(card.ratio, '2 из 10')
    assert.equal(card.basis, 'По дате завершения')
    assert.equal(card.excluded, '1')
    assert.match(card.change, /-30,00 п\. п\./)
    assert.deepEqual(card.query, {
        metric: 'passed_rate', detail_part: 'numerator'
    })
    const empty = rate('passed_rate', null, 0, 0)
    const unknown = getReading(empty)
    assert.equal(unknown.value, 'Нет данных')
    assert.equal(unknown.ratio, '0 из 0')
    assert.equal(unknown.change, '')
    const percent = rate('average_percent', 74.999, 0, 1)
    const rounded = getReading(percent)
    assert.equal(rounded.value, '75,00 %')
    const big = JSON.rawJSON('9007199254740993')
    const participants = metric('participants', big)
    const reading = getReading(participants)
    const digits = reading.value.replace(/\s/g, '')
    assert.equal(digits, '9007199254740993шт.')
    const duration = metric('average_duration', JSON.rawJSON('0.000001'))
    duration.unit = 'seconds'
    const time = getReading(duration)
    assert.equal(time.value, '0,000001 с')
})

test('Сводка сохраняет ключи API и не подменяет отсутствующие доли', () => {
    const data = dashboard(periodQuery('summary'))
    const charts = getCharts(data)
    const status = charts.find(chart => chart.id === 'status')
    assert.equal(status.rows[0].label, 'Назначен')
    const bins = charts.find(chart => chart.id === 'percent_bin')
    assert.equal(bins.rows[0].value, '0 шт.')
    assert.deepEqual(bins.rows[0].query, {
        group_by: 'percent_bin', selection: { bin: 0 },
        detail_part: 'records', metric: 'percent_count'
    })
    const tests = charts.find(chart => chart.id === 'publications')
    const [first, other] = tests.rows
    assert.match(first.label, /Меры длины.*3/)
    assert.equal(other.value, '20,00 %')
    assert.match(other.hint, /11 шт\./)
    assert.deepEqual(other.query.selection, { other: true })
    const org = charts.find(chart => chart.id === 'organizations')
    assert.equal(org.rows[0].query.metric, 'results')
    assert.deepEqual(org.rows[0].query.selection, { missing: true })
    assert.equal(org.rows[0].value, '11 шт.')
})

test('График сохраняет календарный порядок, разрывы и исходные интервалы', () => {
    const query = periodQuery('dynamics')
    query.interval = 'day'
    query.metric = 'passed_rate'
    const points = [0, null, 100, 50, null].map((value, index) => {
        const from = '2026-12-0' + (index + 1) + 'T00:00:00.000001Z'
        const to = '2026-12-0' + (index + 2) + 'T00:00:00.000001Z'
        const m = rate(query.metric, value, 0, 0)
        const point = group({ from, to }, m)
        point.label = from.slice(0, 10)
        return point
    })
    points[3].partial = true
    points[4].future = true
    points[4].metrics[0].detail_parts = []
    const items = points.toReversed()
    const line = { metric: query.metric, group_by: 'interval', points }
    const data = analyticsPage(query, { items, series: [line] })
    const [chart] = getCharts(data)
    assert.equal(chart.rows[0].label, '01.12.2026')
    assert.equal(chart.rows[0].value, '0,00 %')
    assert.equal(chart.rows[1].value, 'Нет данных')
    assert.match(chart.rows[3].hint, /Неполный интервал/)
    assert.match(chart.rows[4].hint, /Будущий интервал/)
    assert.equal(chart.rows[4].query, null)
    const plot = getPlot(chart)
    assert.equal(plot.marks.length, 3)
    assert.match(plot.lines[0].d, /^M[^L]+M[^L]+L/)
    const [zero, full, half] = plot.marks
    assert.equal(full.shape.y + zero.shape.y, 2 * half.shape.y)
    assert.equal(half.row.query.group_by, 'interval')
    assert.equal(half.row.query.selection, points[3].selection)
    assert.equal(half.row.metric, points[3].metrics[0])
    assert.equal(plot.labels.at(-1).text, '05.12.2026')
    assert.equal(data.items[0], points[4])
})

test('Ряды сводки имеют общую шкалу и отдельный выбор при совпадении', () => {
    const query = periodQuery('summary')
    const data = overview(query, 5)
    const item = metric('launches', 10)
    item.cumulative = JSON.rawJSON('9223372036854775807')
    const key = data.series[0].points[0].selection
    const point = group(key, item)
    const launches = { metric: 'launches', group_by: 'interval', points: [point] }
    data.series.push(launches)
    const [chart] = getCharts(data)
    const plot = getPlot(chart)
    assert.equal(plot.lines.length, 2)
    assert.equal(plot.marks[0].shape.x, '50%')
    assert.equal(plot.marks[1].shape.x, '50%')
    assert.ok(plot.marks[0].shape.y > plot.marks[1].shape.y)
    const one = getPlot(chart, 1)
    assert.equal(one.marks.length, 1)
    const { row } = one.marks[0]
    assert.equal(row.query.metric, 'launches')
    assert.match(row.description, /Накоплено/)
    assert.equal(row.query.selection, key)
})

test('Нулевые сегменты и интервалы не создают ложных ненулевых столбцов', () => {
    const data = dashboard(periodQuery('summary'))
    const statuses = data.series.find(line => line.group_by === 'status')
    const second = metric('assigned', 30)
    statuses.points.push(group({ value: 'completed' }, second))
    const charts = getCharts(data)
    const status = charts.find(chart => chart.id === 'status')
    const stack = getPlot(status)
    assert.equal(stack.marks[0].shape.width, '25%')
    assert.equal(stack.marks[1].shape.x, '25%')
    assert.equal(stack.marks[1].shape.width, '75%')
    const bins = charts.find(chart => chart.id === 'percent_bin')
    const histogram = getPlot(bins)
    assert.equal(histogram.marks[0].shape.height, 0)
    assert.ok(histogram.marks[0].hit.height > 0)
    assert.equal(histogram.marks[0].name.text, '[0, 10) %')
    const empty = { ...status, rows: [] }
    assert.equal(getPlot(empty), null)
    const zero = { ...status, rows: bins.rows }
    const segment = getPlot(zero)
    assert.equal(segment.marks[0].shape.width, '0%')
    const published = charts.find(chart => chart.id === 'publications')
    const bars = getPlot(published)
    assert.equal(bars.marks[1].shape.width, '20%')
    assert.equal(published.report, 'publications')
})

test('Матрица различает UUID, позиции и неполные строки страницы', () => {
    const query = periodQuery('distribution')
    const selected = metric('choices', 0)
    const a = group({ left_id: testId, right_id: questionId }, selected)
    const b = group({ left_id: questionId, right_id: testId }, selected)
    a.right_label = b.right_label = 'Общее название'
    const data = analyticsPage(query, { items: [a, b] })
    const [matrix] = getCharts(data)
    assert.equal(matrix.kind, 'matrix')
    const plot = getPlot(matrix)
    assert.equal(plot.marks.length, 2)
    assert.notEqual(plot.marks[0].shape.x, plot.marks[1].shape.x)
    assert.notEqual(plot.marks[0].shape.y, plot.marks[1].shape.y)
    assert.equal(plot.marks[0].row.label, 'Группа → Общее название')
    assert.equal(plot.marks[1].row.query.selection, b.selection)
    const count = metric('choices', 8)
    const first = group({ id: testId, number: 1 }, count)
    const last = group({ id: testId, number: 3 }, selected)
    data.items = [first, last]
    const [positions] = getCharts(data)
    const cells = getPlot(positions)
    assert.equal(cells.marks[0].shape.y, cells.marks[1].shape.y)
    assert.equal(cells.labels[1].text, '№ 3')
    assert.match(positions.rows[1].hint, /Позиция 3/)
    assert.ok(cells.marks[0].shape.fillOpacity > cells.marks[1].shape.fillOpacity)
    const choice = group({ id: testId }, count)
    const bin = group({ number: 1 }, metric('bin_count', 1))
    data.items = [choice, bin]
    const [variant, amount] = getCharts(data)
    assert.equal(variant.kind, 'bars')
    assert.equal(amount.kind, 'columns')
    assert.deepEqual(amount.rows[0].query.selection, { number: 1 })
    const answer = group({ bin: 0 }, metric('bin_count', 0))
    data.items = [answer]
    const [ranges] = getCharts(data)
    assert.equal(ranges.rows[0].query.selection.bin, 0)
})

test('Подсказки учитывают положение указателя, фокус и узкое окно', () => {
    const viewport = { innerWidth: 280, innerHeight: 480 }
    const box = { left: 30, width: 20, top: 380, height: 40 }
    const currentTarget = { getBoundingClientRect: () => box }
    const keyboard = getHintPosition({ currentTarget }, viewport)
    assert.equal(keyboard.bottom, 94)
    const event = { currentTarget, clientX: 272, clientY: 10 }
    const pointer = getHintPosition(event, viewport)
    assert.equal(pointer.top, 24)
    assert.ok(pointer.left + pointer.width < viewport.innerWidth)
})

test('Обзор поясняет исключения и не подменяет пропуски нулевыми долями', () => {
    const query = periodQuery('summary')
    query.interval = 'day'
    const applied = prepareAnalytics(query)
    const data = dashboard(applied)
    data.previous_period = query.period
    data.excluded = [{ reason: 'diagnostic', count: 8 }]
    data.warnings = ['Проверка']
    const report = getDashboard(data, applied)
    assert.equal(getTable(data, applied), null)
    assert.equal(report.messages[0], 'Проверка')
    assert.match(report.messages[1], /Период сравнения/)
    assert.match(report.messages[2], /Без оценки успешности.*8/)
    const future = { ...data, future: true }
    const waiting = getDashboard(future, applied)
    assert.match(waiting.messages.at(-1), /ещё не наступил/)
    assert.equal(getDashboard(undefined, applied), null)
    const empty = analyticsPage(periodQuery('distribution'))
    const blank = getDashboard(empty, applied)
    assert.match(blank.messages[0], /Нет данных/)
    const attempt = group({ number: 1 }, rate('passed_rate', null, 0, 0))
    const title = getPointLabel('attempt_number', attempt)
    assert.equal(title, 'Попытка 1')
    const diagnostic = group({ value: 'diagnostic' }, metric('results'))
    const outcome = getPointLabel('outcome', diagnostic)
    assert.equal(outcome, 'Диагностический тест')
})

test('Выбор с диаграммы отправляет часть доли, период и применённые фильтры',
    async t => {
        const app = await mountAnalytics(t)
        const data = dashboard(app.body)
        await resolve(app.pending, data)
        const filters = { test_ids: [testId] }
        await app.call('edit', { filters })
        const cards = getCards(app.model.data)
        const row = cards.at(-1)
        const first = queueReplies(app, 1)
        await app.call('openDetails', row.query)
        assert.equal(app.body.detail_part, 'numerator')
        assert.equal(app.body.group_by, undefined)
        assert.deepEqual(app.body.filters, {})
        const details = analyticsPage(app.body, { metric: row.metric })
        await resolve(first, details)
        const info = getSelection(row, app.model.details)
        assert.match(info.status, /выборке — 0/)
        assert.equal(info.value, '20,00 %')
        const second = queueReplies(app, 1)
        await app.call('openDetails', info.options[1].params)
        assert.equal(app.body.detail_part, 'denominator')
        const current = analyticsPage(app.body, { metric: row.metric })
        await resolve(second, current)
        const total = getSelection(row, app.model.details)
        const third = queueReplies(app, 1)
        await app.call('openDetails', total.comparison)
        assert.equal(app.body.detail_part, 'denominator')
        assert.equal(app.body.comparison_side, 'previous')
        const previous = analyticsPage(app.body, { metric: row.metric })
        await resolve(third, previous)
        const earlier = getSelection(row, app.model.details)
        assert.equal(earlier.value, '50,00 %')
        assert.equal(earlier.ratio, '')
        assert.equal(earlier.comparison.comparison_side, 'current')
        const charts = getCharts(app.model.data)
        const tests = charts.find(item => item.id === 'publications')
        const other = tests.rows[1]
        const fourth = queueReplies(app, 1)
        await app.call('openDetails', other.query)
        assert.deepEqual(app.body.selection, { other: true })
        assert.equal(app.body.group_by, 'publications')
        assert.equal(app.body.metric, 'passed_rate')
        assert.equal(app.body.comparison_side, undefined)
        const reply = analyticsPage(app.body, { metric: other.metric })
        await resolve(fourth, reply)
        assert.equal(app.model.details.error, undefined)
        assert.deepEqual(app.model.draft.filters, filters)
    })

test('Сложность и матрица сохраняют редакцию, отдельный черновик и малую группу',
    async t => {
        const app = await mountAnalytics(t)
        const initial = overview(app.body)
        await resolve(app.pending, initial)
        const filters = { test_ids: [testId] }
        const wait = queueReplies(app, 1)
        await app.call('selectReport', 'questions', { filters })
        const question_revision = JSON.rawJSON('9007199254740993')
        const key = { question_id: questionId, question_revision }
        const difficulty = rate('difficulty', 25, 1, 4)
        const point = group(key, difficulty)
        point.label = 'Длинная подпись '.repeat(18)
        point.small_sample = true
        point.incomplete = true
        const fields = { items: [point], totals: [difficulty], total: 1 }
        const data = analyticsPage(app.body, fields)
        await resolve(wait, data)
        const { applied } = app.model
        const panel = getDashboard(app.model.data, applied)
        const [chart] = panel.charts
        assert.equal(chart.sortable, true)
        const plot = getPlot(chart)
        const [mark] = plot.marks
        assert.match(mark.name.text, /….*n = 4.*⚠/)
        assert.ok(mark.row.label.startsWith(point.label))
        assert.match(mark.row.label, /9007199254740993/)
        assert.match(mark.row.hint, /Малая выборка.*Неполные данные/)
        const draft = { ...filters, has_retry: true }
        await app.call('edit', { filters: draft })
        const loading = queueReplies(app, 1)
        await app.call('openDetails', mark.row.query)
        const request = app.calls.at(-1)
        assert.match(request.body, /"question_revision":9007199254740993/)
        const info = getSelection(mark.row, app.model.details)
        const answer = queueReplies(app, 1)
        await app.call('selectReport', 'distribution', info.distribution)
        await resolve(loading, {})
        const distribution = app.calls.at(-1)
        const body = parseTestJSON(distribution.body)
        assert.deepEqual(body.filters.question_ids, [questionId])
        assert.deepEqual(body.filters.test_ids, [testId])
        assert.equal(body.filters.has_retry, undefined)
        assert.equal(app.model.draft.filters.has_retry, true)
        const labels = describeFilters(body.filters)
        assert.ok(labels.includes('Редакция вопроса — 9007199254740993'))
        const reply = analyticsPage(body)
        await resolve(answer, reply)
        const back = queueReplies(app, 1)
        await app.call('selectReport', 'questions')
        const result = analyticsPage(app.body, fields)
        await resolve(back, result)
        assert.deepEqual(app.model.draft.filters, draft)
        assert.deepEqual(app.model.applied.filters, filters)
    })

test('Сравнение групп учитывает доступный показатель и страницу API', () => {
    const query = periodQuery('organizations')
    query.offset = 9007199254741000n
    const applied = prepareAnalytics(query)
    const total = JSON.rawJSON('9007199254741001')
    const item = group({ id: testId }, metric('results', 12))
    const data = analyticsPage(applied, { items: [item], total })
    const report = getDashboard(data, applied)
    const table = getTable(data, applied)
    const page = getProtocolPage(table.request)
    assert.equal(page.next, null)
    assert.equal(page.previous, 9007199254740950n)
    assert.equal(report.charts[0].rows[0].metric.id, 'results')
    const ratio = rate('passed_rate', 75, 9, 12)
    data.totals.push(ratio)
    item.metrics.push(ratio)
    const [chart] = getCharts(data)
    assert.equal(chart.rows[0].metric.id, 'passed_rate')
    assert.equal(chart.rows[0].value, '75,00 %')
    assert.equal(chart.rows[0].query.selection.id, testId)
    const filtered = analyticsPage(periodQuery('questions'))
    const hidden = getCharts(filtered)
    assert.deepEqual(hidden, [])
})

function reportQuery(report, group_by, patch) {
    const query = periodQuery(report)
    return prepareAnalytics({ ...query, group_by, ...patch })
}

test('У назначений и итогов ключи и значения подписаны по справочникам', () => {
    const cases = [
        ['assignments', 'status', 'in_progress', 'В процессе'],
        ['assignments', 'source_type', 'self', 'Самостоятельно'],
        ['assignments', 'issuance', 'unknown', 'Не определена'],
        ['assignments', 'availability', 'available', 'Доступен'],
        ['results', 'validity', 'invalidated', 'Аннулирован'],
        ['results', 'outcome', 'failed', 'Не пройден'],
        ['attempts', 'finish_reason', 'timeout', 'Время вышло'],
        ['events', 'event_type', 'legacy', 'Перенос']
    ]
    for (const [report, groupBy, value, expected] of cases) {
        const applied = reportQuery(report, groupBy)
        const count = metric('assigned', 0)
        const data = tablePage(applied, [count], { value })
        const table = getTable(data, applied)
        assert.equal(table.headers[0].field, groupBy)
        assert.equal(table.headers[0].next.direction, 'asc')
        assert.equal(table.rows[0].label, expected)
        assert.equal(table.rows[0].cells[0].value, '0 шт.')
    }
    const applied = reportQuery('results', 'max_score')
    const maximum = { ...metric('max_score', 4.1234), unit: 'points' }
    const page = tablePage(applied, [maximum], { max_score: 6 })
    const table = getTable(page, applied)
    assert.equal(table.headers[0].next.field, 'max_score')
    assert.equal(table.headers[1].next, undefined)
    assert.equal(table.rows[0].label, '6 б.')
    assert.equal(table.rows[0].cells[0].value, '4,1234 б.')
})

test('Кадровые строки показывают источник и общий итог уникальных людей', () => {
    const reports = ['employees', 'organizations', 'subdivisions', 'positions']
    for (const report of reports) {
        const applied = reportQuery(report)
        const people = metric('participants', 7)
        const row = { label: 'Отдел №1', staff_source: 'snapshot' }
        const data = tablePage(applied, [people], { id: testId }, row)
        const other = group({ id: questionId }, people)
        data.items.push({ ...other, staff_source: 'current' })
        data.totals = [metric('participants', 8)]
        if (report !== 'employees') {
            const unknown = group({ missing: true }, people)
            data.items.push({ ...unknown, label: 'Нет данных' })
        }
        const { rows, headers, total } = getTable(data, applied)
        assert.equal(headers[0].field, 'name')
        assert.equal(rows[0].note, 'Исторический снимок')
        assert.equal(rows[1].note, 'Текущие сведения')
        if (report !== 'employees') {
            assert.equal(rows[2].label, 'Нет данных')
            assert.equal(rows[2].note, '')
        }
        assert.equal(total.cells[0].value, '8 шт.')
        assert.equal(total.readings[0].query.selection, undefined)
        assert.equal(rows[0].readings[0].query.selection.id, testId)
    }
})

test('Сравнение версий использует числа сервера, зону и ограничение', () => {
    const applied = reportQuery('publications')
    const data = publicationPage(applied)
    const table = getTable(data, applied)
    const [row] = table.rows
    assert.match(row.note, /Д-42.*Лучшая попытка.*Порог в баллах/)
    assert.match(row.note, /7,1234–12.*3 → 5.*Сопоставимость ограничена/)
    assert.equal(table.headers[1].field, 'version')
    assert.equal(table.headers[2].field, 'published_at')
    assert.equal(row.cells[0].value, 5)
    assert.match(row.cells[1].value, /13\.12\.2026.*01:34:00,123456/)
    assert.equal(row.cells.at(-2).value, '2,75 п. п.')
    assert.equal(row.cells.at(-1).value, 'Нет данных')
    assert.equal(table.total.cells.at(-2).value, '—')
    assert.equal(table.total.cells[2].value, '29 шт.')
    const comparison = getTable(data, applied, 'Сравнение публикаций')
    assert.equal(comparison.headers.length, 5)
    const all = getTable(data, applied, 'Все показатели')
    assert.equal(all.total.cells[3].value, '7 шт.')
    const item = data.items[0]
    delete item.previous_version
    delete item.limited_comparability
    item.min_possible_score = 12
    const first = getTable(data, applied)
    assert.match(first.rows[0].note, /Максимум баллов 12 · Нет предыдущей/)
    const tests = reportQuery('tests')
    const testData = tablePage(tests, data.totals, item.selection, {
        test_code: 'Код', label: 'Тест'
    })
    const testTable = getTable(testData, tests)
    assert.equal(testTable.rows[0].note, 'Код')
})

test('Попытки и разделы различают объём зачёта, нули и пробелы до 013', () => {
    const duration = { ...metric('average_duration', null), unit: 'seconds' }
    const pass = rate('passed_rate', null, 0, 0)
    const runs = metric('launches', 5)
    const applied = reportQuery('attempts', 'attempt_number')
    const median = { ...duration, id: 'median_duration' }
    const valuesByRun = [runs, pass, duration, median]
    const data = tablePage(applied, valuesByRun, { number: 2 })
    const table = getTable(data, applied)
    assert.match(table.scope, /все завершённые попытки/)
    assert.equal(table.rows[0].label, 'Попытка 2')
    assert.equal(table.rows[0].cells[1].value, 'Нет данных')
    assert.equal(table.rows[0].cells[1].ratio, '0 из 0')
    data.attempt_scope = 'credited'
    const credited = getTable(data, applied, 'Время')
    assert.match(credited.scope, /только засчитанные/)
    assert.equal(credited.total.cells[0].value, 'Нет данных')
    const query = reportQuery('sections')
    const selection = { section_id: testId, test_version_id: questionId }
    const values = [metric('issued', 5), metric('opened', 0), pass, duration]
    const page = tablePage(query, values, selection, { version: 2 })
    page.excluded = [{ reason: 'legacy_missing_sections', count: 3 }]
    const panel = getDashboard(page)
    assert.match(panel.messages[0], /без итогов разделов.*3/)
    const sections = getTable(page, query, 'Все показатели')
    assert.match(sections.rows[0].label, /Версия 2/)
    assert.equal(sections.rows[0].cells.at(-1).value, 'Нет данных')
    assert.equal(formatAmount(0, 'seconds'), '0 с')
    assert.equal(formatAmount(0.000001, 'seconds'), '0,000001 с')
})

test('Таблица динамики сохраняет страницу и границы сравнения от API', () => {
    const query = reportQuery('dynamics', 'interval', { metric: 'assigned' })
    const item = metric('assigned', 7)
    item.cumulative = 12
    item.comparison = { previous: 5, absolute: 2, relative: 40 }
    const { from, to } = query.period
    const first = group({ from, to }, item)
    first.partial = true
    first.previous_period = query.period
    const empty = metric('assigned', null)
    empty.detail_parts = []
    const later = group({ from: to, to: '2027-01-01T00:00:00Z' }, empty)
    later.future = true
    const page = analyticsPage(query, {
        items: [later, first], total: 2, totals: [item],
        previous_period: query.period, observed_to: to
    })
    const table = getTable(page, query)
    assert.equal(table.headers[0].field, 'from')
    assert.match(table.rows[0].note, /Будущий/)
    assert.equal(table.rows[0].readings[0].query, null)
    assert.equal(table.rows[0].cells[0].value, 'Нет данных')
    const current = table.rows[1]
    assert.match(current.note, /Неполный/)
    assert.match(current.label, /03:00:00,000001.*03:00:00,000002/)
    assert.deepEqual(current.cells.slice(0, 5).map(cell => cell.value), [
        '7 шт.', '5 шт.', '+2 шт.', '40,00 %', '12 шт.'
    ])
    assert.equal(current.cells.at(-1).value, current.label)
    const success = rate('passed_rate', 25, 1, 4)
    success.comparison = {
        previous: 0, absolute: 25, percentage_points: 25, relative: null
    }
    const rates = tablePage(query, [success], { from, to })
    const comparison = getTable(rates, query)
    assert.equal(comparison.headers.length, 6)
    assert.equal(comparison.total.cells[2].value, '+25,00 п. п.')
    assert.equal(comparison.total.cells[3].value, 'Нет данных')
})

test('Размещения показывают редакцию, выборку и ограничения переноса', () => {
    const applied = reportQuery('questions', 'placement')
    const values = [
        metric('issued', 13), metric('sample_size', 4),
        rate('difficulty', 75, 3, 4)
    ]
    const selection = {
        test_version_id: testId, section_id: questionId, item_id: testId,
        max_score: 2.1234
    }
    const revision = JSON.rawJSON('9007199254740993')
    const fields = {
        label: 'Проверка', question_type: 'match_item', version: 2,
        section_name: 'Теория', question_id: questionId,
        question_revision: revision, small_sample: true, incomplete: true
    }
    const data = tablePage(applied, values, selection, fields)
    const table = getTable(data, applied)
    const [row] = table.rows
    assert.match(row.label, /9007199254740993.*Версия 2.*Теория/)
    assert.match(row.note, /Соответствие.*2,1234.*Малая выборка.*Неполные/)
    assert.equal(row.cells[0].value, '13 шт.')
    assert.equal(row.cells[1].value, '4 шт.')
    assert.equal(row.cells[2].ratio, '3 из 4')
    assert.deepEqual(row.readings[2].query.selection, selection)
    const ids = getIdentifiers(row.point)
    assert.equal(ids.length, 4)
    const actions = getQuestionActions('questions', row.point)
    assert.deepEqual(actions.map(action => action.report), [
        'distribution', 'events'
    ])
    for (const { patch } of actions) {
        assert.deepEqual(patch.filters.question_ids, [questionId])
        assert.equal(patch.filters.question_revision, revision)
    }
    const events = getQuestionActions('questions')
    assert.equal(events[0].report, 'events')
    assert.equal(events[0].patch, undefined)
    const back = getQuestionActions('distribution')
    assert.equal(back[0].report, 'questions')
})

test('Шесть типов распределения различают варианты, пары, позиции и интервалы',
    () => {
        const filters = { question_ids: [questionId], question_revision: 42 }
        const query = reportQuery('distribution', 'answer', { filters })
        const cases = [
            ['multiple_choice', { id: testId }, 'Единица'],
            ['multiple_response', { number: 3 }, 'Выбрано вариантов · 3'],
            ['match_item', { left_id: testId, right_id: questionId },
                'Левая → Правая'],
            ['order', { id: testId, number: 2 }, 'Событие · Позиция 2'],
            ['gap_fill', { bin: 1 }, 'Длина ответа в символах · 11–30'],
            ['numerical_fill_in_blank', { bin: 0 }, '[-12.000001, 0)']
        ]
        for (const [type, key, expected] of cases) {
            const data = distributionPage(query, type, key)
            data.excluded = [{ reason: 'legacy_unrecognized_answer', count: 2 }]
            const report = getDashboard(data)
            assert.match(report.messages[0], /Не распознаны.*2/)
            const table = getTable(data, query)
            const [row] = table.rows
            assert.equal(row.label, expected)
            assert.ok(row.note)
            assert.equal(row.readings[0].query.selection, key)
            const values = row.cells.map(cell => cell.value)
            assert.ok(values.includes('50,00 %'))
            const totals = table.total.cells[0].value
            assert.match(totals, /Отвечено — 4.*Пропущено — 1/)
            if (type === 'multiple_response') {
                assert.deepEqual(values, ['—', '—', '2 шт.', '50,00 %'])
            }
            if (type === 'numerical_fill_in_blank') {
                const text = table.total.cells[0].value.replaceAll(/\s/g, '')
                assert.match(text, /9007199254740993,000001/)
            }
            if (type === 'gap_fill') {
                assert.match(table.total.cells[0].value, /Верно — 3.*Неверно — 1/)
            }
            if (type === 'order') {
                assert.equal(values[2], '1,75')
            }
        }
    })


test('Сортировка и страницы меняют запрос, выбор столбцов остаётся местным',
    async t => {
        const app = await mountAnalytics(t)
        await resolve(app.pending, overview(app.body))
        const loading = queueReplies(app, 1)
        await app.call('selectReport', 'employees')
        const count = metric('participants', 6)
        const percent = rate('passed_rate', 25, 1, 4)
        const metrics = [count, percent, metric('current'), metric('invalidated')]
        const items = Array.from({ length: 50 }, () => ({
            ...group({ id: crypto.randomUUID() }, count), metrics
        }))
        const fields = { total: 51, items, totals: metrics }
        const page = analyticsPage(app.body, fields)
        await resolve(loading, page)
        const currentTable = () => {
            const { data, applied, mode } = app.model
            return getTable(data, applied, mode)
        }
        const table = currentTable()
        const calls = app.calls.length
        const first = table.rows[0]
        await app.call('selectRow', first.key)
        await app.call('showColumns', 'Результаты')
        const changed = currentTable()
        assert.equal(changed.selector.value, 'Результаты')
        assert.equal(changed.headers[1].field, 'current')
        assert.equal(getCurrentRow(changed, app.model.selected).key, first.key)
        assert.equal(getCurrentRow(changed, 'total'), changed.total)
        assert.equal(app.calls.length, calls)
        const pager = getProtocolPage(changed.request)
        assert.equal(pager.range, ' · 1–50')
        const next = queueReplies(app, 1)
        await app.call('page', pager.next)
        assert.equal(app.body.offset, 50)
        assert.equal(app.body.limit, 50)
        assert.equal(app.model.selected, undefined)
        assert.equal(currentTable(), null)
        const lastPage = { ...page, items: [items[0]] }
        await resolve(next, lastPage)
        const end = currentTable()
        assert.equal(end.selector.value, 'Результаты')
        assert.equal(getProtocolPage(end.request).previous, 0n)
        const sorted = queueReplies(app, 1)
        await app.call('sortBy', end.headers[1].next)
        assert.equal(app.body.offset, 0)
        assert.deepEqual(app.body.sort, { field: 'current', direction: 'desc' })
        await resolve(sorted, page)
        const ordered = currentTable()
        assert.equal(ordered.headers[1].aria, 'descending')
        assert.equal(ordered.headers[1].next.direction, 'asc')
        assert.match(ordered.sort, /Действующие по убыванию/)
        const refresh = queueReplies(app, 1)
        await app.call('sortBy', ordered.headers[1].next)
        await resolve(refresh, page)
        const ascending = currentTable()
        assert.equal(ascending.headers[1].aria, 'ascending')
        const stale = queueReplies(app, 1)
        await app.call('page', 50n)
        const removed = analyticsPage(app.body, { totals: metrics })
        await resolve(stale, removed)
        assert.ok(currentTable().missing)
        const reload = queueReplies(app, 1)
        await app.call('page', 0)
        await resolve(reload, removed)
        assert.equal(currentTable().missing, false)
    })

test('Enter открывает строку один раз, в том числе при вложенной кнопке', () => {
    const target = {}
    let opened = 0
    let prevented = false
    const open = () => opened++
    const preventDefault = () => {
        prevented = true
    }
    const event = { target, currentTarget: target, preventDefault }
    handleRowKey({ ...event, key: 'Escape' }, open)
    handleRowKey({ ...event, target: {}, key: 'Enter' }, open)
    assert.equal(opened, 0)
    handleRowKey({ ...event, key: 'Enter' }, open)
    assert.equal(opened, 1)
    assert.equal(prevented, true)
})

test('Фильтр правильности снимает сортировку по скрытой сложности', async t => {
    const app = await mountAnalytics(t)
    const initial = overview(app.body)
    await resolve(app.pending, initial)
    const waiting = queueReplies(app, 2)
    await app.call('selectReport', 'questions')
    await app.call('sortBy', { field: 'difficulty', direction: 'desc' })
    const item = metric('sample_size', 18)
    const selection = { question_id: questionId, question_revision: 1 }
    const data = tablePage(app.body, [item], selection)
    await resolve(waiting, data)
    const draft = {
        correctness: ['correct'], min_sample: '10',
        difficulty: { min: '0', max: '50,5' }
    }
    const fields = getControls({ ...app.model.draft, filters: draft }, true)
    assert.ok(fields.some(field => field.name === 'difficulty' && field.range))
    await app.call('edit', { filters: draft })
    const loading = queueReplies(app, 1)
    await app.call('apply')
    assert.equal(app.body.sort, undefined)
    assert.deepEqual(app.body.filters.difficulty, { min: 0, max: 50.5 })
    assert.equal(app.body.filters.min_sample, 10)
    const text = describeFilters(app.body.filters, {}, 'questions')
    assert.ok(text.includes('Сложность, % от 0 до 50.5'))
    assert.ok(text.includes('Минимум оценённых ответов — 10'))
    const report = tablePage(app.body, [item], selection)
    await resolve(loading, report)
    const table = getTable(app.model.data, app.model.applied)
    assert.equal(table.headers.length, 2)
    assert.equal(table.headers[1].id, 'sample_size')
})

test('История отправок доступна по редакции и по типу события', async t => {
    const app = await mountAnalytics(t)
    const first = queueReplies(app, 1)
    const filters = { question_types: ['gap_fill', 'order'] }
    await app.call('selectReport', 'questions', { filters })
    await resolve(app.pending, {})
    const key = { question_id: questionId, question_revision: 3 }
    const data = tablePage(app.body, [metric('issued')], key)
    await resolve(first, data)
    const [, action] = getQuestionActions('questions', data.items[0])
    const second = queueReplies(app, 1)
    await app.call('selectReport', action.report, action.patch)
    assert.equal(app.body.filters.question_revision, 3)
    const metrics = [metric('submitted'), metric('cleared'), metric('legacy')]
    const events = tablePage(app.body, metrics, key, { incomplete: true })
    events.excluded = [{ reason: 'legacy_incomplete_history', count: 7 }]
    await resolve(second, events)
    const table = getTable(app.model.data, app.model.applied)
    const messages = getDashboard(app.model.data).messages
    assert.match(messages[0], /неполной историей.*7/)
    assert.match(table.rows[0].note, /Неполные/)
    assert.deepEqual(table.headers.map(item => item.label), [
        'Редакция вопроса', 'Отправки', 'Очистки', 'Перенесено'
    ])
    const next = queueReplies(app, 1)
    await app.call('edit', {
        group_by: 'event_type', filters: { ...app.body.filters,
            event_types: ['submitted'] }
    })
    await app.call('apply')
    assert.equal(app.body.group_by, 'event_type')
    assert.deepEqual(app.body.filters.event_types, ['submitted'])
    const typed = tablePage(app.body, metrics, { value: 'submitted' })
    await resolve(next, typed)
    const back = getQuestionActions('events')[0]
    const returning = queueReplies(app, 1)
    await app.call('selectReport', back.report)
    assert.deepEqual(app.body.filters, filters)
    await resolve(returning, data)
    const [distribution] = getQuestionActions('questions', data.items[0])
    const final = queueReplies(app, 1)
    await app.call('selectReport', distribution.report, distribution.patch)
    assert.equal(app.body.filters.question_types, undefined)
    assert.deepEqual(app.body.filters.question_ids, [questionId])
    const reply = distributionPage(app.body, 'gap_fill', { bin: 1 })
    await resolve(final, reply)
    assert.equal(app.model.error, undefined)
})

test('Сведения для подписей проверяются до передачи в JSX', async t => {
    const query = reportQuery('publications')
    const data = publicationPage(query)
    data.items[0].test_code = {}
    t.mock.method(globalThis, 'fetch', () => response(data))
    await assert.rejects(readAnalytics(query), /прочитать ответ аналитики/)
})

test('Границы распределения сохраняют точность и типы вопросов', async t => {
    const app = await mountAnalytics(t)
    const pending = queueReplies(app, 1)
    const filters = { question_ids: [questionId], question_revision: 1 }
    await app.call('selectReport', 'distribution', { filters })
    await resolve(app.pending, {})
    const kind = 'numerical_fill_in_blank'
    const page = distributionPage(app.body, kind, { bin: 0 })
    page.totals.push({ ...metric('min_value', 0), unit: 'number' })
    await resolve(pending, page)
    const fields = getControls(app.model.draft, true, app.model.data)
    assert.ok(fields.some(item => item.name === 'numeric_bounds'))
    assert.ok(!fields.some(item => item.name === 'question_types'))
    const invalid = { ...filters, numeric_bounds: '3  2' }
    await app.call('edit', { filters: invalid })
    await app.call('apply')
    assert.equal(app.model.issue.field, 'filters.numeric_bounds')
    const bounds = '-1 0  0,000001'
    const change = changeFilter(app.model.draft, 'numeric_bounds', bounds)
    await app.call('edit', change)
    const reading = queueReplies(app, 1)
    await app.call('apply')
    assert.deepEqual(app.body.filters.numeric_bounds, [-1, 0, 0.000001])
    assert.deepEqual(app.body.filters.question_types, [kind])
    const titles = describeFilters(app.body.filters, {}, 'distribution')
    assert.ok(titles.some(title => title.endsWith('-1 0 0.000001')))
    const updated = { ...page, filters: app.body.filters }
    await resolve(reading, updated)
    const back = queueReplies(app, 1)
    await app.call('selectReport', 'questions')
    assert.deepEqual(app.body.filters, {})
    await resolve(back, analyticsPage(app.body))
})

const observation = {
    assignment_id: results.id, collaborator_id: results.employee,
    test_id: results.testId, test_version_id: results.version, value: 0
}

test('Ссылки учитывают доступные уровни протокола и точный номер события', () => {
    const query = { metric: 'launches' }
    const run = {
        ...observation, attempt_id: results.second, attempt_number: 2,
        attempt_offset: 0
    }
    const active = getDetailRow(run, query)
    assert.deepEqual(active.links.map(link => link.entity), [
        'test-assignments', 'collaborators', 'tests'
    ])
    const result = { ...run, result_id: results.id }
    const completed = { ...observation, result_id: results.id }
    const count = { metric: 'results' }
    assert.equal(getDetailRow(completed, count).links[0].label, 'Результат')
    assert.equal(getDetailRow(result, count).links[0].label, 'Результат')
    const assigned = { metric: 'assigned' }
    assert.equal(getDetailRow(completed, assigned).links[0].label, 'Назначение')
    const section = { ...result, section_id: results.section }
    const issued = {
        ...section, item_id: results.item, position: 151, section_position: 7,
        question_offset: 50, section_offset: 0
    }
    const event = {
        ...issued, sequence_number: JSON.rawJSON('9007199254740993'),
        event_offset: JSON.rawJSON('9007199254740950'),
        staff_label: 'Филиал', staff_source: 'snapshot'
    }
    for (const [record, label] of [
        [result, 'Попытка №2'], [section, 'Раздел'], [issued, 'Вопрос №151'],
        [event, 'Событие №9007199254740993']
    ]) {
        const row = getDetailRow(record, query)
        const [link] = row.links
        assert.equal(link.id, results.id)
        assert.equal(link.entity, 'test-results')
        assert.equal(link.label, label)
        assert.equal(link.initialResult, record)
        assert.equal(row.value, '0')
        assert.ok(row.links.some(item => item.label === 'Результат'))
    }
    const row = getDetailRow(event, query)
    assert.match(row.description, /Филиал · Исторический снимок/)
    assert.match(row.key, /9007199254740993$/)
    const operation = { ...observation, operation_id: results.operation }
    assert.match(getDetailRow(operation, query).description, /Операция/)
})

test('Стороны сравнения включают первую попытку и предыдущую публикацию', () => {
    const query = periodQuery('publications')
    const data = publicationPage(query)
    const table = getTable(data, query)
    const readings = table.rows[0].readings
    const row = readings.find(item => item.metric.id === 'passed_rate_change')
    const current = getSelection(row, { query: row.query })
    assert.equal(current.side, 'Версия 5')
    assert.equal(current.caption, 'Версия 3')
    assert.equal(current.comparison.comparison_side, 'previous')
    const previous = getSelection(row, { query: current.comparison })
    assert.equal(previous.value, row.value)
    assert.equal(previous.comparison.comparison_side, 'current')
    const attempt = getReading(metric('average_change', -3))
    const last = getSelection(attempt, { query: attempt.query })
    assert.equal(last.caption, 'Первая попытка')
    assert.equal(last.side, 'Последняя попытка')
})

test('Суммы и изменения выборки различаются до округления', () => {
    const query = periodQuery()
    const average = { ...metric('average_duration', 2), sum: 4, unit: 'seconds' }
    const data = analyticsPage(query, { metric: average })
    const info = getDetailSummary(data)
    assert.match(info.note, /Сумма — 4 с/)
    assert.match(info.generated, /03:00:00,123456 · Europe\/Moscow/)
    const weighted = rate('weighted_percent', 0, 0, 15.1234)
    const summary = getDetailSummary({ ...data, metric: weighted })
    assert.match(summary.note, /Набрано — 0 б. · Возможно — 15,1234 б./)
    assert.ok(hasMetricChanged(average, { ...average, sample_size: 2 }))
    const before = { ...weighted, value: JSON.rawJSON('0.000000000000001') }
    assert.ok(hasMetricChanged(before, weighted))
    const sorted = getDetailOrder({ metric: 'p90_duration' })
    assert.equal(sorted.aria, 'ascending')
    assert.deepEqual(sorted.next, { field: 'value', direction: 'desc' })
    assert.equal(getDetailOrder({ sort: sorted.next }).aria, 'descending')
})

test('Раскрытие участника сохраняет отбор, сортировку, страницу и черновик',
    async t => {
        const app = await mountAnalytics(t)
        const report = queueReplies(app, 1)
        await app.call('selectReport', 'results')
        const query = app.body
        const count = metric('participants', 51)
        const data = tablePage(query, [count], { value: 'passed' })
        await resolve(report, data)
        const table = getTable(data, query)
        const row = table.rows[0].readings[0]
        const draft = { test_ids: [testId] }
        await app.call('edit', { filters: draft })
        const pending = queueReplies(app, 3)
        await app.call('openDetails', row.query, row)
        const order = { field: 'value', direction: 'desc' }
        await app.call('sortDetails', order)
        await app.call('pageDetails', 50n)
        const original = app.body
        const details = analyticsPage(original, {
            total: 51, items: [observation], metric: count
        })
        await resolve(pending, details)
        assert.equal(app.model.details.changed, false)
        assert.equal(getDetailRow(observation, original).id, results.employee)
        await app.call('openParticipant', testId)
        assert.equal(app.model.details.data.total, 51)
        const member = queueReplies(app, 1)
        await app.call('openParticipant', results.employee)
        const expected = { collaborator_ids: [results.employee] }
        assert.deepEqual(app.body.filters, expected)
        assert.deepEqual(app.body.selection, { value: 'passed' })
        assert.equal(app.body.metric, 'results')
        assert.equal(app.body.offset, 0)
        assert.equal(app.body.sort, undefined)
        const personal = analyticsPage(app.body, {
            metric: metric('results'), total: 1, items: [observation]
        })
        await resolve(member, personal)
        const selection = getSelection(row, app.model.details)
        assert.match(selection.title, /Назначения сотрудника/)
        const back = queueReplies(app, 1)
        await app.call('backToParticipants')
        assert.deepEqual(app.body, original)
        await resolve(back, details)
        assert.equal(app.model.details.source, row)
        assert.deepEqual(app.model.draft.filters, draft)
        assert.deepEqual(app.model.data.items, data.items)
        await app.call('closeDetails')
        assert.equal(app.model.details.source, undefined)
        await resolve(app.pending, {})
    })

test('Для сотрудника учитываются границы точки и часть доли получателей', () => {
    const id = results.employee
    const query = { ...periodQuery('dynamics'), metric: 'participants' }
    const data = analyticsPage(query, {
        items: [observation], previous_period: query.period
    })
    const selected = {
        ...query, group_by: 'interval', comparison_side: 'previous'
    }
    const member = getMemberQuery({ data, query: selected }, id)
    assert.equal(member.report, 'summary')
    assert.equal(member.metric, 'results')
    assert.equal(member.comparison_side, undefined)
    assert.deepEqual(member.period, query.period)
    const filters = { statuses: ['assigned', 'cancelled'] }
    const rate = {
        metric: 'participant_rate', detail_part: 'denominator', filters
    }
    const assignments = getMemberQuery({ data, query: rate }, id)
    assert.equal(assignments.metric, 'assigned')
    assert.deepEqual(assignments.filters.statuses, ['assigned'])
    assert.deepEqual(filters.statuses, ['assigned', 'cancelled'])
})

function useDialogWorkspace(props) {
    const workspace = useAdminWorkspace(props)
    const root = useRecordDialog(workspace)
    const nested = useRecordDialog(root.nested ?? {})
    const handle = { showModal() {}, close() {} }
    root.dialog.current = handle
    nested.dialog.current = handle
    const { id: initialId, initialResult } = root.nested?.editor ?? {}
    const result = useTestResult({ ...nested.card, initialId, initialResult })
    return { ...workspace, root, nested, result }
}

test('Вложенное аннулирование обновляет открытые данные без потери черновика',
    async t => {
        const pending = Promise.withResolvers()
        const app = await openAdminCard(t, {
            useModel: useDialogWorkspace, admin: 'first', first: pending.promise
        })
        globalThis.requestAnimationFrame = fn => fn()
        t.after(() => delete globalThis.requestAnimationFrame)
        const analytics = () => app.card().analytics
        await app.call('setSection', 'tests')
        await app.call('setEntity', 'test-analytics')
        const query = JSON.parse(app.calls[0].body)
        const summary = overview(query)
        await resolve(pending, summary)
        const row = getCards(summary)[0]
        const filters = { test_ids: [testId] }
        await act(() => analytics().edit({ filters }))
        const opened = queueReplies(app, 1)
        await act(() => analytics().openDetails(row.query, row))
        const original = JSON.parse(app.calls[1].body)
        const details = analyticsPage(original, {
            metric: row.metric, items: [observation], total: 1
        })
        await resolve(opened, details)
        const fallback = { isConnected: true, focus: t.mock.fn() }
        const dialog = { querySelector: () => fallback }
        const element = { isConnected: true, closest: () => dialog, focus() {} }
        const origin = { currentTarget: element }
        const target = {
            result_id: results.id, attempt_id: results.second,
            attempt_number: 2, attempt_offset: 0
        }
        const open = 'openAnalyticsRecord'
        await app.call(open, 'test-results', testId, origin, target)
        assert.equal(app.card().editor, null)
        await app.call(open, 'test-results', results.id, origin, target)
        assert.equal(app.card().editor.initialResult, target)
        await app.call('close')
        await app.call(open, 'tests', testId, origin)
        const parent = app.card().root.card
        const button = {
            focus: t.mock.fn(() => { document.activeElement = button })
        }
        const refresh = t.mock.fn()
        const context = { initialResult: target }
        const history = { items: [results.credited, results.last], total: 2 }
        app.replies.push(response(results.saved), response(history))
        await act(() => {
            parent.onDirty(true)
            const open = parent.onOpenRelated
            open('test-results', results.id, button, refresh, context)
        })
        assert.equal(app.card().result.page, 'attempts')
        assert.equal(app.card().result.attemptId, results.second)
        assert.deepEqual(app.card().result.attempts.data, history)
        await act(() => app.card().result.setReason(results.reason))
        assert.equal(app.calls.length, 4)
        const report = Promise.withResolvers()
        const records = Promise.withResolvers()
        const accepted = response(results.confirmation)
        const saved = response(results.invalidated)
        app.replies.push(accepted, saved)
        app.replies.push(report.promise, records.promise, response(history))
        await act(async () => {
            assert.ok(await app.card().result.invalidate())
        })
        assert.deepEqual(JSON.parse(app.calls[6].body), query)
        assert.deepEqual(JSON.parse(app.calls[7].body), original)
        assert.ok(analytics().busy && analytics().details.busy)
        assert.equal(analytics().details.data.total, 1)
        const next = overview(query, 0)
        await resolve(report, next)
        const empty = analyticsPage(original, { metric: next.totals[0] })
        await resolve(records, empty)
        assert.equal(analytics().details.changed, true)
        assert.equal(analytics().details.data.total, 0)
        assert.equal(analytics().details.source, row)
        assert.deepEqual(analytics().draft.filters, filters)
        assert.deepEqual(analytics().applied.filters, {})
        await act(app.card().nested.close)
        assert.equal(refresh.mock.callCount(), 1)
        assert.equal(button.focus.mock.callCount(), 1)
        await act(parent.onClose)
        assert.ok(app.card().root.card.closePrompt.confirming)
        element.isConnected = false
        await act(app.card().root.card.closePrompt.finish)
        assert.equal(fallback.focus.mock.callCount(), 1)
        assert.equal(app.card().editor, null)
    })

test('Смена страницы замечает изменение размера и игнорирует поздний ответ',
    async t => {
        const app = await mountAnalytics(t)
        const summary = overview(app.body)
        await resolve(app.pending, summary)
        const row = getCards(summary)[0]
        const first = queueReplies(app, 1)
        await app.call('openDetails', row.query, row)
        const items = Array.from({ length: 50 }, () => ({
            ...observation, assignment_id: crypto.randomUUID()
        }))
        const original = analyticsPage(app.body, {
            metric: row.metric, items, total: 51
        })
        await resolve(first, original)
        const late = queueReplies(app, 1)
        await app.call('pageDetails', 50n)
        const request = app.calls.at(-1)
        const pending = queueReplies(app, 1)
        await app.call('retryDetails')
        const empty = analyticsPage(app.body, { metric: row.metric, total: 50 })
        await resolve(pending, empty)
        assert.ok(request.signal.aborted)
        await resolve(late, { error: 'Устаревший ответ' })
        assert.equal(app.model.details.changed, true)
        assert.equal(app.model.details.data.total, 50)
        assert.equal(app.model.details.error, undefined)
        const back = queueReplies(app, 1)
        await app.call('pageDetails', 0)
        assert.equal(app.body.offset, 0)
        assert.deepEqual(app.body.filters, original.filters)
        await resolve(back, { ...original, total: 50 })
        assert.equal(app.model.details.data.items.length, 50)
        assert.equal(app.model.details.changed, true)
    })

test('После исчезновения строки и закрытия окна фокус остаётся доступным',
    async t => {
        const fallback = { focus: t.mock.fn() }
        const fallbackFocus = { current: fallback }
        const close = { focus: t.mock.fn() }
        const origin = { isConnected: true, closest: () => null }
        const modal = { showModal() {}, close() {} }
        globalThis.requestAnimationFrame = fn => fn()
        t.after(() => delete globalThis.requestAnimationFrame)
        function useModel({ initialId }) {
            document.body ??= {}
            document.activeElement = initialId === 1 ? origin : document.body
            const details = { data: initialId }
            const controls = useDetailsDialog({ fallbackFocus, details })
            controls.dialog.current = modal
            controls.close.current = close
            return controls
        }
        const app = await openAdminCard(t, {
            admin: 'first', initialId: 1, useModel
        })
        assert.equal(close.focus.mock.callCount(), 0)
        await app.show(2)
        assert.deepEqual(close.focus.mock.calls[0].arguments, [
            { preventScroll: true }
        ])
        origin.isConnected = false
        await app.logout()
        assert.equal(fallback.focus.mock.callCount(), 1)
    })

function exportFile(format = 'csv', report = 'summary', extra = {}) {
    const types = {
        csv: 'text/csv; charset=utf-8',
        xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        pdf: 'application/pdf'
    }
    const dates = '_20261201T000000Z_20261231T000000Z_20270101T120000Z'
    const name = report + dates + '.' + format
    const headers = {
        'Content-Type': types[format],
        'Content-Disposition': 'attachment; filename="' + name + '"',
        ...extra
    }
    const bytes = new Uint8Array([239, 187, 191, 0, 255])
    const reply = new Response(bytes, { headers })
    return { reply, bytes, name }
}

test('Экспорт читает три бинарных формата и сохраняет серверное имя', async t => {
    const query = periodQuery()
    const sort = { field: 'results', direction: 'desc' }
    query.sort = sort
    query.offset = 50
    query.limit = 5
    query.filters = {
        collaborator_ids: [testId], percent_bounds: [0, '10.000001', 100]
    }
    const fetch = t.mock.method(globalThis, 'fetch')
    for (const format of ['csv', 'xlsx', 'pdf']) {
        const { reply, bytes, name } = exportFile(format, query.report)
        fetch.mock.mockImplementationOnce(() => reply)
        const file = await readExport({ query, format })
        assert.equal(file.name, name)
        const content = await file.blob.bytes()
        assert.deepEqual(content, bytes)
        const call = fetch.mock.calls.at(-1)
        const [path, options] = call.arguments
        assert.equal(path, '/api/admin/test-analytics/export')
        assert.equal(options.method, 'POST')
        const body = JSON.parse(options.body)
        assert.equal(body.format, format)
        assert.equal(body.include_personal_data, false)
        assert.equal(body.group_by, 'outcome')
        assert.deepEqual(body.filters.collaborator_ids, [testId])
        assert.deepEqual(body.sort, sort)
        assert.match(options.body, /10\.000001/)
        assert.ok(!('limit' in body || 'offset' in body))
        assert.equal(query.offset, 50)
    }
})

test('Передача персональных данных требует явного согласия', async t => {
    const fetch = t.mock.method(globalThis, 'fetch')
    const staff = periodQuery('employees')
    const format = 'pdf'
    const detail = {
        ...periodQuery('summary'), group_by: 'status', metric: 'assigned',
        detail_part: 'records', selection: { value: 'assigned' }
    }
    for (const query of [staff, detail]) {
        for (const confirmed of [undefined, false, 'true']) {
            const exportRequest = readExport({ query, format, confirmed })
            const field = 'include_personal_data'
            await assert.rejects(exportRequest, { field })
        }
    }
    const query = periodQuery()
    const request = readExport({ query, format: 'html' })
    await assert.rejects(request, { field: 'format' })
    assert.equal(fetch.mock.callCount(), 0)
})

test('Вместо файла не скачиваются JSON, HTML, чужой формат и обрыв', async t => {
    const query = periodQuery('summary')
    const fetch = t.mock.method(globalThis, 'fetch')
    const problems = [
        response({ error: 'test_analytics_export_busy' }),
        new Response('<html>', { headers: { 'Content-Type': 'text/html' } }),
        exportFile('pdf').reply,
        new Response(null, { status: 204 }),
        new Response('', { headers: { 'Content-Type': 'text/csv' } }),
        exportFile('csv', 'summary', { 'Content-Length': '10' }).reply,
        exportFile('csv', 'summary', { 'Content-Length': '33554433' }).reply
    ]
    for (const reply of problems) {
        fetch.mock.mockImplementationOnce(() => reply)
        const request = readExport({ query, format: 'csv' })
        await assert.rejects(request, /файл|ответ|объём/i)
    }
    const header = { 'Content-Disposition': 'attachment; filename="../x.html"' }
    const { reply } = exportFile('csv', 'summary', header)
    fetch.mock.mockImplementationOnce(() => reply)
    const file = await readExport({ query, format: 'csv' })
    assert.equal(file.name, 'summary.csv')
})

test('Поток выгрузки прерывается при превышении лимита во время чтения',
    async t => {
        const fetch = t.mock.method(globalThis, 'fetch')
        const options = { binary: true, maxBytes: 4 }
        const path = 'test-analytics/export'
        for (const encoded of [false, true]) {
            const headers = new Headers({ 'Content-Type': 'text/csv' })
            if (encoded) {
                headers.set('Content-Encoding', 'gzip')
                headers.set('Content-Length', '3')
            }
            for (const size of [5, 4]) {
                let cancelled = false
                let reads = 0
                const body = new ReadableStream({
                    pull(controller) {
                        if (reads === size) {
                            controller.close()
                            return
                        }
                        reads += 1
                        const chunk = Uint8Array.of(reads)
                        controller.enqueue(chunk)
                    },
                    cancel() {
                        cancelled = true
                    }
                }, { highWaterMark: 0 })
                const reply = new Response(body, { headers })
                fetch.mock.mockImplementationOnce(() => reply)
                const result = structureApi(path, 'POST', {}, null, options)
                if (size > options.maxBytes) {
                    await assert.rejects(result, /ответ/)
                    assert.ok(cancelled)
                } else {
                    const { blob } = await result
                    const bytes = await blob.bytes()
                    const expected = Uint8Array.of(1, 2, 3, 4)
                    assert.deepEqual(bytes, expected)
                    assert.equal(blob.type, 'text/csv')
                    assert.equal(cancelled, false)
                }
                assert.equal(body.locked, false)
            }
        }
    })

test('Экспорт сохраняет HTTP-статус, поле и текст ошибки API', async t => {
    const fetch = t.mock.method(globalThis, 'fetch')
    for (const status of [400, 413, 422, 429, 503]) {
        const message = 'Ошибка формирования ' + status
        const code = 'test_analytics_validation_failed'
        const field = 'period.to'
        const reply = response({ error: code, field, message }, status)
        fetch.mock.mockImplementationOnce(() => reply)
        const query = periodQuery()
        const request = readExport({ query, format: 'xlsx' })
        await assert.rejects(request, { status, message, code, field })
    }
})

function mockDownloads(t) {
    const links = []
    const files = []
    const revoked = []
    document.createElement = tag => {
        assert.equal(tag, 'a')
        return { click() { links.push([this.href, this.download]) } }
    }
    t.mock.method(URL, 'createObjectURL', file => {
        files.push(file)
        return 'blob:test-' + files.length
    })
    t.mock.method(URL, 'revokeObjectURL', url => revoked.push(url))
    return { links, files, revoked }
}

async function showExport(t) {
    const app = await mountAnalytics(t)
    const log = mockDownloads(t)
    const data = overview(app.body)
    await resolve(app.pending, data)
    await app.call('openExport')
    const update = (key, value) => {
        return act(() => app.model.exportDialog.update(key, value))
    }
    const submit = () => {
        const event = { preventDefault() {} }
        return act(() => app.model.exportDialog.submit(event))
    }
    return { app, log, update, submit }
}

test('Выгрузка берёт все страницы из применённого отчёта, каждый раз заново',
    async t => {
        const { app, log, update, submit } = await showExport(t)
        const draft = { collaborator_ids: [testId] }
        const initial = app.body
        await app.call('edit', { filters: draft })
        const choices = app.model.exportDialog.choices
        assert.equal(choices.labels.summary, 'Обзор')
        assert.equal(choices.labels.dynamics, 'Динамика')
        assert.equal(choices.labels.employees, 'Сотрудники')
        assert.equal(choices.labels.distribution, undefined)
        for (const format of ['csv', 'pdf', 'xlsx']) {
            await update('format', format)
            const file = exportFile(format)
            app.replies.push(file.reply)
            await submit()
            const body = { ...initial, format, include_personal_data: false }
            assert.deepEqual(app.body, body)
            assert.equal(app.model.exportDialog.busy, false)
            assert.match(app.model.exportDialog.status, /Скачивание/)
            const link = log.links.at(-1)
            assert.deepEqual(link, ['blob:test-' + log.links.length, file.name])
        }
        assert.deepEqual(app.model.draft.filters, draft)
        assert.equal(log.files.length, 3)
        await new Promise(resolve => setTimeout(resolve, 5))
        const urls = ['blob:test-1', 'blob:test-2', 'blob:test-3']
        assert.deepEqual(log.revoked, urls)
        await act(app.model.exportDialog.close)
        assert.equal(app.model.exportDialog, null)
    })

test('Выбор типа не меняет экран, согласие относится к одному документу',
    async t => {
        const { app, log, update, submit } = await showExport(t)
        await update('target', 'employees')
        await submit()
        assert.equal(app.calls.length, 1)
        await update('confirmed', true)
        await update('format', 'pdf')
        await submit()
        assert.equal(app.calls.length, 1)
        await update('confirmed', true)
        const file = exportFile('pdf', 'employees')
        app.replies.push(file.reply)
        await submit()
        assert.equal(app.body.report, 'employees')
        assert.equal(app.body.include_personal_data, true)
        assert.equal(app.model.applied.report, 'summary')
        assert.equal(app.model.exportDialog.confirmed, false)
        await submit()
        assert.equal(log.files.length, 1)
        assert.equal(app.calls.length, 2)
        await update('target', 'dynamics')
        const next = exportFile('pdf', 'dynamics')
        app.replies.push(next.reply)
        await submit()
        assert.equal(app.body.report, 'dynamics')
        assert.equal(app.body.metric, 'assigned')
        assert.equal(app.body.include_personal_data, false)
    })

test('Детализация сохраняет часть доли, сравнение и сортировку', async t => {
    const { app, update, submit } = await showExport(t)
    await act(app.model.exportDialog.close)
    const waiting = queueReplies(app, 3)
    const params = {
        metric: 'passed_rate', detail_part: 'denominator',
        comparison_side: 'previous', group_by: 'interval',
        selection: { from: app.body.period.from, to: app.body.period.to }
    }
    await app.call('openDetails', params)
    const sort = { field: 'value', direction: 'asc' }
    await app.call('sortDetails', sort)
    await app.call('pageDetails', 50)
    const ratio = rate('passed_rate', 100, 1, 1)
    const data = analyticsPage(app.body, { metric: ratio })
    await resolve(waiting, data)
    await app.call('openExport')
    const settings = getExportSettings(app.model.exportDialog)
    assert.equal(settings.required, true)
    assert.match(settings.description, /Знаменатель.*предыдущая/)
    await submit()
    assert.equal(app.calls.length, 4)
    await update('confirmed', true)
    await update('target', 'report')
    assert.equal(app.model.exportDialog.confirmed, false)
    assert.equal(app.model.exportDialog.query, app.model.applied)
    await update('target', 'detail')
    await update('confirmed', true)
    const file = exportFile()
    app.replies.push(file.reply)
    await submit()
    assert.equal(app.body.include_personal_data, true)
    assert.equal(app.body.offset, undefined)
    assert.equal(app.body.limit, undefined)
    assert.deepEqual(app.body.sort, sort)
    const entries = Object.entries(params)
    for (const [field, value] of entries) {
        assert.deepEqual(app.body[field], value)
    }
    await app.call('closeDetails')
    assert.equal(app.model.exportDialog, null)
})

test('Отмена исключает позднее скачивание и допускает новый запуск', async t => {
    const { app, log, submit, update } = await showExport(t)
    const pending = queueReplies(app, 1)
    await submit()
    const old = app.calls.at(-1)
    assert.equal(app.model.exportDialog.busy, true)
    await update('format', 'pdf')
    await submit()
    await app.call('openExport')
    assert.equal(app.calls.length, 2)
    assert.equal(app.model.exportDialog.format, 'csv')
    await act(app.model.exportDialog.cancel)
    assert.ok(old.signal.aborted)
    assert.match(app.model.exportDialog.status, /отменена/)
    const second = queueReplies(app, 1)
    await submit()
    const stale = exportFile()
    await act(async () => pending.resolve(stale.reply))
    assert.equal(app.model.exportDialog.busy, true)
    assert.equal(log.files.length, 0)
    const fresh = exportFile()
    await act(async () => second.resolve(fresh.reply))
    assert.equal(log.links.length, 1)
    assert.equal(app.model.exportDialog.busy, false)
})

test('При смене экрана, запроса и сессии старый экспорт отменяется', async t => {
    const { app, log, submit } = await showExport(t)
    const pending = queueReplies(app, 4)
    await submit()
    const first = app.calls.at(-1)
    await act(app.model.exportDialog.close)
    assert.ok(first.signal.aborted)
    await app.call('openExport')
    await submit()
    const second = app.calls.at(-1)
    await app.show(false)
    assert.ok(second.signal.aborted)
    assert.equal(app.model.exportDialog, null)
    await app.show(true)
    await app.call('openExport')
    await submit()
    const third = app.calls.at(-1)
    await app.call('refresh')
    assert.ok(third.signal.aborted)
    assert.equal(app.model.exportDialog, null)
    const fresh = overview(app.body)
    await resolve(pending, fresh)
    await app.call('openExport')
    const old = queueReplies(app, 1)
    await submit()
    const request = app.calls.at(-1)
    await app.logout()
    assert.ok(request.signal.aborted)
    const current = queueReplies(app, 1)
    await app.login('other')
    const data = overview(app.body)
    await resolve(current, data)
    const file = exportFile()
    await act(async () => old.resolve(file.reply))
    assert.equal(log.files.length, 0)
    assert.equal(app.model.exportDialog, null)
    assert.equal(app.log.unauthorized, 0)
})

test('Отзыв сессии во время формирования очищает отчёт и закрывает экспорт',
    async t => {
        const { app, log, submit } = await showExport(t)
        const failure = response({}, 401)
        app.replies.push(failure)
        await submit()
        assert.equal(app.log.unauthorized, 1)
        assert.equal(app.model.exportDialog, null)
        assert.equal(app.model.data, undefined)
        assert.equal(log.files.length, 0)
        await app.call('openExport')
        assert.equal(app.model.exportDialog, null)
    })

test('Лимиты, тайм-аут и потеря связи допускают повтор без скачивания ошибки',
    async t => {
        const { app, log, submit } = await showExport(t)
        const code = 'test_analytics_timeout'
        const cases = [
            [response({}, 422), /Сузьте/],
            [response({}, 429), /Дождитесь/],
            [response({ error: code }, 503), /Время/],
            [new TypeError('network'), /связь/],
            [new DOMException('', 'AbortError'), /Время/],
            [response({ message: 'Нет группы' }, 404), /Нет группы/]
        ]
        for (const [reply, text] of cases) {
            app.replies.push(reply)
            await submit()
            assert.match(app.model.exportDialog.error, text)
            assert.equal(app.model.exportDialog.busy, false)
            assert.equal(log.links.length, 0)
        }
        const file = exportFile()
        app.replies.push(file.reply)
        await submit()
        assert.equal(app.model.exportDialog.error, undefined)
        assert.equal(log.links.length, 1)
    })

test('Тайм-аут экспорта охватывает чтение тела и независим от обычного GET',
    async t => {
        t.mock.timers.enable({ apis: ['setTimeout'] })
        const signals = []
        t.mock.method(globalThis, 'fetch', async (path, options) => {
            const { signal } = options
            signals.push(signal)
            function wait() {
                return new Promise((resolve, reject) => {
                    const aborted = () => reject(signal.reason)
                    signal.addEventListener('abort', aborted, { once: true })
                })
            }
            const headers = new Headers()
            return { ok: true, status: 200, headers, blob: wait, json: wait }
        })
        const query = periodQuery()
        const file = readExport({ query, format: 'xlsx' })
        const normal = structureApi('health')
        const custom = structureApi('health', 'GET', null, null, { timeout: 50 })
        await Promise.resolve()
        const aborted = { name: 'AbortError' }
        t.mock.timers.tick(50)
        await assert.rejects(custom, aborted)
        assert.ok(!signals[1].aborted)
        t.mock.timers.tick(9950)
        await assert.rejects(normal, aborted)
        t.mock.timers.tick(109999)
        assert.ok(!signals[0].aborted)
        t.mock.timers.tick(1)
        await assert.rejects(file, aborted)
    })

test('Доступны только типы отчёта с сохранением применённых ограничений', () => {
    const base = periodQuery('attempts')
    base.filters = { question_ids: [questionId], collaborator_ids: [testId] }
    const applied = prepareAnalytics(base)
    const choices = getExportChoices(applied)
    assert.equal(choices.labels.assignments, undefined)
    assert.equal(choices.labels.summary, undefined)
    assert.equal(choices.queries.attempts, applied)
    assert.equal(choices.queries.questions.attempt_scope, 'all_completed')
    assert.deepEqual(choices.queries.questions.filters, applied.filters)
    const query = choices.queries.questions
    const view = getExportSettings({
        choices, target: 'questions', query, format: 'pdf'
    })
    assert.ok(view.personal && !view.required)
    assert.match(view.limit, /200 страниц/)
    assert.match(view.settings, /Все завершённые/)
    const report = periodQuery('distribution')
    report.filters = {
        question_ids: [questionId], question_revision: '9223372036854775807'
    }
    const distribution = prepareAnalytics(report)
    const local = getExportChoices(distribution)
    assert.deepEqual(local.labels, { distribution: 'Распределение ответов' })
    const dialog = { choices: local, query: distribution, format: 'csv' }
    const specific = getExportSettings(dialog)
    assert.match(specific.description, /Все строки/)
    assert.equal(specific.personal, false)
})

test('В фильтрах сводки UUID сотрудников включаются по отдельному согласию',
    async t => {
        const { app, update, submit } = await showExport(t)
        await act(app.model.exportDialog.close)
        const filters = { collaborator_ids: [testId] }
        await app.call('edit', { filters })
        const pending = queueReplies(app, 1)
        await app.call('apply')
        const data = overview(app.body)
        await resolve(pending, data)
        await app.call('openExport')
        const settings = getExportSettings(app.model.exportDialog)
        assert.ok(settings.personal && !settings.required)
        assert.match(settings.description, /Итоги/)
        await update('confirmed', true)
        for (const confirmed of [true, false]) {
            const file = exportFile()
            app.replies.push(file.reply)
            await submit()
            assert.equal(app.body.include_personal_data, confirmed)
            assert.deepEqual(app.body.filters, filters)
        }
    })

test('Отмена во время чтения файла не создаёт ссылку для скачивания', async t => {
    const { app, log, submit } = await showExport(t)
    const body = Promise.withResolvers()
    const file = exportFile()
    const blob = await file.reply.blob()
    const headers = file.reply.headers
    const read = t.mock.fn(() => body.promise)
    app.replies.push({ status: 200, ok: true, headers, blob: read })
    await submit()
    assert.equal(read.mock.callCount(), 1)
    await act(app.model.exportDialog.cancel)
    await act(async () => body.resolve(blob))
    assert.equal(log.files.length, 0)
    assert.match(app.model.exportDialog.status, /отменена/)
})

test('Ссылка освобождается и при отказе браузера начать скачивание', async t => {
    const { app, log, submit } = await showExport(t)
    function click() {
        throw new Error('Браузер не начал загрузку')
    }
    document.createElement = () => ({ click })
    const file = exportFile()
    app.replies.push(file.reply)
    await submit()
    await new Promise(resolve => setTimeout(resolve, 5))
    assert.match(app.model.exportDialog.error, /Браузер/)
    assert.deepEqual(log.revoked, ['blob:test-1'])
})

test('После закрытия экспорта фокус возвращается к вызвавшей кнопке', async t => {
    const origin = { isConnected: true, focus: t.mock.fn() }
    const modal = { showModal: t.mock.fn(), close: t.mock.fn() }
    globalThis.requestAnimationFrame = fn => fn()
    t.after(() => delete globalThis.requestAnimationFrame)
    function useModel({ initialId }) {
        const dialog = initialId ? { origin } : null
        const ref = useExportDialog(dialog)
        ref.current = modal
        return ref
    }
    const app = await openAdminCard(t, { admin: 'first', initialId: 0, useModel })
    document.body = {}
    document.activeElement = document.body
    await app.show(1)
    await app.show(2)
    await app.show(0)
    assert.equal(modal.showModal.mock.callCount(), 1)
    assert.equal(modal.close.mock.callCount(), 1)
    assert.equal(origin.focus.mock.callCount(), 1)
    await app.show(1)
    document.activeElement = {}
    await app.show(0)
    assert.equal(origin.focus.mock.callCount(), 1)
})

test('Первую полночь учитывают обе границы соседних суток', () => {
    const draft = getAnalyticsDraft()
    const timezone = 'America/St_Johns'
    const before = editCalendar(draft, {
        from: '2010-11-06', to: '2010-11-06', timezone
    })
    const after = editCalendar(draft, {
        from: '2010-11-07', to: '2010-11-07', timezone
    })
    assert.equal(before.period.to, '2010-11-07T02:30:00.000Z')
    assert.equal(after.period.from, before.period.to)
    assert.equal(after.period.to, '2010-11-08T03:30:00.000Z')
})

test('Нулевая граница совпадает с нормализованным ответом Go', async t => {
    const query = periodQuery('distribution')
    const filters = {
        question_ids: [questionId], question_revision: 1,
        question_types: ['numerical_fill_in_blank']
    }
    t.mock.method(globalThis, 'fetch', async (url, request) => {
        const body = parseTestJSON(request.body)
        const normalized = { ...filters, numeric_bounds: [0, 1] }
        assert.deepEqual(body.filters, normalized)
        return response(analyticsPage(body, { filters: normalized }))
    })
    for (const zero of ['-0', '-0,000000']) {
        query.filters = { ...filters, numeric_bounds: [zero, '1'] }
        const data = await readAnalytics(query)
        assert.equal(data.filters.numeric_bounds[0], 0)
    }
})

test('Фильтры дат ограничиваются местными сутками и допускают одну границу',
    () => {
        const draft = periodQuery('assignments')
        draft.timezone = 'America/St_Johns'
        draft.filters = {
            available_from: { to: '2010-11-06' },
            due_at: { from: '2010-11-07', to: '2010-11-07' }
        }
        const prepared = getFilterQuery(draft)
        const { filters } = prepareAnalytics(prepared)
        const from = '2010-11-07T02:30:00.000Z'
        const to = '2010-11-08T03:30:00.000Z'
        assert.deepEqual(filters.due_at, { from, to })
        assert.equal(filters.available_from.to, from)
        const labels = describeFilters(filters, {}, draft.report, draft.timezone)
        assert.match(labels[0], /по 06.11.2010/)
        assert.match(labels[1], /с 07.11.2010 по 07.11.2010/)
        assert.equal(draft.filters.due_at.from, '2010-11-07')
    })

test('Выбор редакции и раздела учитывает публикацию и сброс родителей', () => {
    const draft = periodQuery('results')
    draft.filters = { test_ids: [testId], test_version_ids: [results.version] }
    const revision = JSON.rawJSON('9223372036854775807')
    const row = { id: questionId, name: 'Город', revision }
    const section = { id: results.section, name: 'География' }
    const part = changeSelection(draft, 'section_ids', [section])
    for (const name of ['section_ids', 'question_ids']) {
        const search = getOptionsQuery(part, name, 'Архив')
        assert.deepEqual(search.filters, draft.filters)
    }
    const question = changeSelection(part, 'question_ids', [row])
    const selected = getSelectedRows(question, 'question_ids')
    assert.deepEqual(selected, [row])
    assert.match(getOptionTitle(row), /Редакция 9223372036854775807/)
    const previous = { ...row, revision: 2 }
    const old = changeSelection(question, 'question_ids', [previous])
    assert.equal(old.filters.question_revision, 2)
    const selection = changeFilter(old, 'item_ids', testId + ' ' + questionId)
    const query = getFilterQuery({ ...draft, ...selection })
    const { filters } = prepareAnalytics(query)
    assert.deepEqual(filters.item_ids, [questionId, testId])
    assert.deepEqual(filters.section_ids, [section.id])
    assert.equal(filters.question_revision, 2)
    const clear = changeSelection(selection, 'test_version_ids', [])
    assert.deepEqual(clear.filters, { test_ids: [testId] })
    assert.deepEqual(clear.choices, {})
})
