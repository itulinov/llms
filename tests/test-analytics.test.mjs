import assert from 'node:assert/strict'
import test from 'node:test'
import { act } from '../admin/node_modules/react/index.js'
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
    group,
    metric,
    mountAnalytics,
    overview,
    periodQuery,
    questionId,
    response,
    testId
} from './test-analytics-fixtures.mjs'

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
        [{ sort: { field: 'score', direction: '-' } }, 'sort.direction'],
        [{ filters: { active: true } }, 'filters.active'],
        [{ filters: { org_ids: [] } }, 'filters.org_ids'],
        [{ filters: { test_ids: ['bad'] } }, 'filters.test_ids'],
        [{ filters: { score: { min: '1.2.3' } } }, 'filters.score.min'],
        [{ filters: { score: { max: NaN } } }, 'filters.score.max'],
        [{ filters: { question_revision: 1 } }, 'filters.question_revision'],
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
        { items: [{ ...row, selection: {} }] }, { totals: [count, count] },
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
        { sequence_number: 0 }, { event_offset: undefined }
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
