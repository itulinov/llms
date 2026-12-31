import assert from 'node:assert/strict'
import test from 'node:test'
import { createSelfAssignment } from '../portal/self-assignment.js'
import {
    useAssignmentLinks
} from '../admin/src/TestAssignments/RelatedAssignments/useAssignmentLinks.js'
import {
    useRelatedAssignments
} from '../admin/src/TestAssignments/RelatedAssignments/useRelatedAssignments.js'
import {
    assignLabel, discardPrompt, findBulkField, getPreviewBody, newBulkAssignment
} from '../admin/src/TestAssignments/BulkAssignment/helpers.js'
import {
    bulkRequest, readPreview, writeBulk
} from '../admin/src/TestAssignments/BulkAssignment/bulkApi.js'
import {
    useBulkAssignment
} from '../admin/src/TestAssignments/BulkAssignment/useBulkAssignment.js'
import {
    getRecipientGroups, recipientOption, toggleRecipient
} from '../admin/src/TestAssignments/RecipientPicker/helpers.js'
import {
    useRecipientPicker
} from '../admin/src/TestAssignments/RecipientPicker/useRecipientPicker.js'
import {
    getCandidateDetails, getDecisionFilters
} from '../admin/src/TestAssignments/RecipientPreview/helpers.js'
import {
    act,
    createElement,
    useState
} from '../admin/node_modules/react/index.js'
import { createRoot } from '../admin/node_modules/react-dom/client.js'
import { renderToStaticMarkup } from '../admin/node_modules/react-dom/server.js'
import {
    CardSession,
    useCardSession
} from '../admin/src/App/useCardSession.js'
import {
    changeAssignment,
    getAssignmentPeriod,
    getAssignmentState,
    getAssignmentTest,
    getAvailableActions,
    getBodyByAction,
    newAssignment
} from '../admin/src/TestAssignments/helpers.js'
import {
    formatAssignmentDate,
    isAssignmentTime,
    isEarlier,
    parseAssignmentDate
} from '../admin/src/TestAssignments/dates.js'
import {
    getAssignmentRequest,
    readAssignment
} from '../admin/src/TestAssignments/assignmentApi.js'
import {
    checkAssignmentResponse,
    checkAssignmentWrite,
    checkConfirmation
} from '../admin/src/TestAssignments/assignmentResponse.js'
import {
    useTestAssignment
} from '../admin/src/TestAssignments/useTestAssignment.js'
import {
    getAssignmentFilters,
    getFilterForm
} from '../admin/src/TestAssignments/AssignmentFilters/helpers.js'
import { getListPath } from '../admin/src/AdminWorkspace/helpers.js'
import { useAdminWorkspace } from '../admin/src/AdminWorkspace/useAdminWorkspace.js'
import {
    getCellValue,
    getRowStateByEntity
} from '../admin/src/AdminWorkspace/RecordTable/RecordRow/helpers.js'
import {
    getCommandByAction, getGeneralFields, getHistoryFields, getProgressFields,
    getScheduleFields, parseHistory
} from '../admin/src/TestAssignments/AssignmentCard/helpers.js'
import {
    getPublicationColumns, getTestColumns, parseTestOptions, publicationText
} from '../admin/src/TestAssignments/AssignmentCard/publications.js'
import {
    history, publishedTest, readmeExamples, savedTest, versionDetails, versionPage
} from './test-publication-fixtures.mjs'

const id = '10000000-0000-4000-8000-000000000001'
const employee = '10000000-0000-4000-8000-000000000002'
const testId = '10000000-0000-4000-8000-000000000003'
const versionId = '10000000-0000-4000-8000-000000000004'
const operation = '10000000-0000-4000-8000-000000000005'
const admin = '10000000-0000-4000-8000-000000000006'
const other = '10000000-0000-4000-8000-000000000007'
const newer = '10000000-0000-4000-8000-000000000008'
const now = '2026-12-31T08:15:30.123456Z'
const due = '2027-01-08T12:00:00+03:00'
const base = '/api/admin/test-assignments'
const period = { available_from: null, due_at: null, time_limit_seconds: null }
const publication = {
    test_version_id: versionId,
    expected_published_version: 4
}
const selection = {
    ...getAssignmentTest({
        test_id: testId, name: 'Основы', test_version_id: versionId,
        published_version: 4, published_at: now, published_by_login: 'author'
    }),
    collaborator_id: employee,
    collaborator_fullname: 'Петров Пётр'
}

function assignment(changes = {}) {
    return {
        id, revision: 7,
        collaborator_id: employee, collaborator_fullname: 'Петров Пётр',
        test_id: testId, test_name: 'Основы', test_version_id: versionId,
        version: 4, status: 'assigned', source_type: 'manual',
        creation_method: 'manual', creation_operation_id: operation,
        assigned_by: admin, assigned_by_login: 'admin',
        previous_assignment_id: null,
        assigned_at: now, created_at: now, updated_at: now, server_time: now,
        available_from: null, due_at: due, time_limit_seconds: 90,
        started_at: null, finished_at: null, expires_at: null,
        last_activity_at: null, next_attempt_at: null, effective_due_at: null,
        attempts_started: 0, attempts_remaining: 2, attempts_limit: 2,
        availability: 'available', can_start: true, can_continue: false,
        can_start_next_attempt: false,
        ...changes
    }
}

function inProgress(changes) {
    return assignment({
        status: 'in_progress', availability: 'in_progress', started_at: now,
        attempts_started: 1, attempts_remaining: 1, effective_due_at: due,
        can_start: false, can_continue: true, ...changes
    })
}

function confirmation(revision = 8, assignment_id = id) {
    return { operation_id: operation, assignment_id, revision }
}

function inZone(t, zone) {
    const previous = process.env.TZ
    process.env.TZ = zone
    t.after(() => {
        if (previous === undefined) {
            delete process.env.TZ
        } else {
            process.env.TZ = previous
        }
    })
}

test('README содержит запросы карточки назначения и подтверждение создания', t => {
    inZone(t, 'Europe/Moscow')
    const { assignment: examples } = readmeExamples()
    const fresh = getAssignmentState(newAssignment(selection))
    const draft = changeAssignment(fresh, {
        available_from: '2027-01-05T09:00', due_at: '2027-01-08T12:00',
        time_limit_seconds: '90'
    })
    const request = getAssignmentRequest('create', draft)
    assert.deepEqual(request.body, examples.create)
    checkConfirmation(examples.created, request)
    const saved = assignment({ ...examples.create, revision: examples.created.revision })
    checkAssignmentWrite(saved, fresh.saved, { ...request, confirmation: examples.created })
    const changed = changeAssignment(getAssignmentState(saved), { available_from: '' })
    assert.deepEqual(getBodyByAction('update', changed), examples.update)

    const active = getAssignmentState(inProgress({ revision: 3 }))
    const extension = { due_at: '2027-01-10T12:00' }
    assert.deepEqual(getBodyByAction('extend', active, extension), examples.extend)
    const extended = getAssignmentState(inProgress({ revision: 4, due_at: examples.extend.due_at }))
    const reason = 'Сотрудник переведён на другую программу'
    assert.deepEqual(getBodyByAction('cancel', extended, { reason }), examples.cancel)
    const closed = getAssignmentState(assignment({ revision: 5, status: 'cancelled' }))
    assert.deepEqual(getBodyByAction('reassign', closed, selection), examples.reassign)
})

test('README связывает расчёт, подтверждение массовой выдачи и конфликт', async t => {
    const { assignment: examples } = readmeExamples()
    const { preview, conflict } = examples
    const card = {
        ...newBulkAssignment(), ...selection, include_reassignments: true,
        collaborator_ids: [{ id: preview.items[0].collaborator_id }],
        org_ids: [{ id: '40000000-0000-4000-8000-000000000001' }],
        excluded_collaborator_ids: [{ id: preview.items[2].collaborator_id }]
    }
    const body = getPreviewBody(card)
    assert.deepEqual(body, examples['bulk-preview'])
    const replies = [
        Response.json(preview),
        Response.json(examples['bulk-created'], { status: 201 }),
        Response.json(conflict, { status: 409 })
    ]
    t.mock.method(globalThis, 'fetch', async () => replies.shift())
    const { signal } = new AbortController()
    const page = await readPreview({ body }, signal)
    const request = bulkRequest(page)
    assert.deepEqual(request.body, examples.bulk)
    assert.deepEqual(await writeBulk(request, signal), examples['bulk-created'])
    await assert.rejects(readPreview({ body, previous: page }, signal), {
        status: 409, code: 'test_assignment_preview_changed', field: 'preview_revision',
        message: conflict.message
    })
})

test('README показывает запрос сотрудника из Portal', async t => {
    const { assignment: examples } = readmeExamples()
    const { self, calls, replies, view } = portalAssignment(t)
    replies.push(openPage(), Response.json(confirmation(1), { status: 201 }))
    await self.open()
    self.choose(view().items[0])
    await self.confirm()
    verifyWrite(calls[1], 'POST', '/api/portal/tests/' + testId + '/self-assign', examples.self)
    assert.equal(view().step, 'done')
})

test('После повторного входа под черновиком открыт справочник назначений', () => {
    const entity = 'test-assignments'
    const value = { restored: { entity, draft: selection } }
    function Workspace() {
        const model = useAdminWorkspace({})
        assert.equal(model.section, 'tests')
        assert.equal(model.entity, entity)
        assert.equal(model.entities[entity], 'Назначения')
        const editor = value.restored.bulk ? { entity, bulk: true } : { entity, id: null }
        assert.deepEqual(model.editor, editor)
        return null
    }
    const workspace = createElement(Workspace)
    const provider = createElement(CardSession.Provider, { value }, workspace)
    renderToStaticMarkup(provider)
    value.restored.bulk = true
    renderToStaticMarkup(provider)
})

test('Справочник передаёт только параметры отбора, даты в UTC и поиск', t => {
    inZone(t, 'Europe/Moscow')
    const filters = getAssignmentFilters({
        ...selection, status: 'assigned', source_type: 'manual',
        operation_id: ' ' + operation + ' ', available_from: '2026-12-31T01:30',
        due_from: '2027-01-08T12:00', due_to: '2027-01-08T12:00',
        offset: 50, limit: 500, q: 'лишнее'
    })
    const q = 'Иванов & тест + 1'
    const path = getListPath('test-assignments', { q, filters })
    const url = new URL(path, 'http://localhost/api/admin/')
    assert.equal(url.pathname, base)
    assert.deepEqual(Object.fromEntries(url.searchParams), {
        q, test_id: testId, test_version_id: versionId, collaborator_id: employee,
        status: 'assigned', source_type: 'manual', operation_id: operation,
        available_from: '2026-12-30T22:30:00.000Z',
        due_from: '2027-01-08T09:00:00.000Z', due_to: '2027-01-08T09:00:00.000Z'
    })
    assert.deepEqual(getAssignmentFilters({
        operation_id: ' ', test_version_id: versionId, status: '', due_from: ''
    }), {})
    assert.equal(getListPath('test-assignments', {}), 'test-assignments')
    assert.equal(getListPath(null), null)
})

test('Изменения фильтров применяются явно, ошибки не сбрасывают список', () => {
    const state = { filters: { source_type: 'api' }, q: 'Сидоров' }
    const updateState = patch => Object.assign(state, patch)
    const params = patch => updateState({ ...patch, selected: null })
    const form = () => getFilterForm({ state, updateState, params })
    let focused
    const event = {
        preventDefault() {},
        currentTarget: {
            querySelector: field => ({ focus() { focused = field } })
        }
    }
    form().update('operation_id', 'некорректный UUID')
    form().apply(event)
    assert.match(state.filterError, /UUID/)
    assert.match(focused, /operation_id/)
    form().change({
        operation_id: '', due_from: '2027-01-08T12:00', due_to: '2027-01-07T12:00'
    })
    form().apply(event)
    assert.match(state.filterError, /граница/)
    assert.match(focused, /due_to/)
    assert.deepEqual(state.filters, { source_type: 'api' })
    form().change({ due_from: '', due_to: '', status: 'completed' })
    assert.equal(state.filterError, null)
    form().apply(event)
    assert.deepEqual(state.filters, { status: 'completed' })
    form().reset()
    assert.deepEqual(state.filters, {})
    assert.deepEqual(form().card, {})
    assert.equal(state.q, 'Сидоров')
})

test('Статусы, источники и число попыток в строках назначений', () => {
    const entity = 'test-assignments'
    const statuses = {
        assigned: 'Назначен', in_progress: 'В процессе', expired: 'Срок истёк',
        completed: 'Завершён', cancelled: 'Отменён'
    }
    for (const [status, label] of Object.entries(statuses)) {
        const row = assignment({ status })
        assert.equal(getCellValue(entity, 'status', row), label)
        const { description } = getRowStateByEntity(entity, row)
        assert.equal(description, 'Основы, версия 4, ' + label)
    }
    const row = assignment({ source_type: 'self', due_at: null })
    assert.equal(getCellValue(entity, 'source_type', row), 'Самостоятельно')
    assert.equal(getCellValue(entity, 'attempts_started', row), '0 из 2')
    assert.equal(getCellValue(entity, 'available_from', row), 'Сразу')
    assert.equal(getCellValue(entity, 'due_at', row), 'Не задан')
})

test('Новая карточка отделяет выбор публикации от исходных данных', () => {
    const state = getAssignmentState(newAssignment())
    assert.deepEqual(getAvailableActions(), {})
    assert.deepEqual(getAvailableActions(state.saved), { create: true })
    assert.equal(state.original.due_at, '')
    const chosen = changeAssignment(state, selection)
    assert.equal(chosen.draft.version, 4)
    assert.equal(chosen.draft.expected_published_version, 4)
    assert.equal(chosen.draft.published_by_login, 'author')
    assert.equal(chosen.original.test_id, null)
    assert.equal(chosen.saved.collaborator_id, null)
    const previous = changeAssignment(chosen, {
        version: 2, test_version_id: other,
        status: 'completed', time_limit_seconds: '180', revision: 400
    })
    assert.deepEqual(getBodyByAction('create', previous), {
        test_id: testId, collaborator_id: employee,
        ...publication, test_version_id: other,
        ...period, time_limit_seconds: 180
    })
    const cleared = changeAssignment(chosen, getAssignmentTest(null))
    assert.equal(cleared.draft.test_version_id, null)
    assert.equal(cleared.draft.expected_published_version, null)
    assert.equal(changeAssignment(cleared, state.original).draft, null)
})

test('PUT сохраняет исходную редакцию, снимает ограничения явными null', () => {
    const record = Object.freeze(assignment({ available_from: now }))
    const state = getAssignmentState(record)
    const changed = changeAssignment(state, {
        collaborator_id: other, test_id: other, test_version_id: other,
        revision: 16, available_from: '', due_at: '', time_limit_seconds: ''
    })
    assert.equal(changed.draft.test_id, testId)
    assert.equal(changed.draft.test_version_id, versionId)
    assert.equal(changed.draft.collaborator_id, employee)
    assert.equal(changed.original.time_limit_seconds, '90')
    assert.equal(changed.saved.available_from, now)
    assert.deepEqual(getBodyByAction('update', changed), {
        revision: 7, ...period
    })
    assert.equal(changeAssignment(changed, state.original).draft, null)
    assert.deepEqual(getBodyByAction('update', state), {
        revision: 7, available_from: now, due_at: due, time_limit_seconds: 90
    })
})

test('Состояние и время сервера определяют доступные действия', () => {
    assert.deepEqual(getAvailableActions(assignment()), {
        update: true, cancel: true
    })
    const active = getAssignmentState(inProgress())
    assert.deepEqual(getAvailableActions(active.saved), {
        extend: true, cancel: true
    })
    const elapsed = inProgress({ server_time: due })
    const unlimited = inProgress({ due_at: null })
    const capped = inProgress({ effective_due_at: '2027-01-08T08:59:59.999999Z' })
    const same = inProgress({ effective_due_at: '2027-01-08T09:00:00Z' })
    assert.equal(getAvailableActions(elapsed).extend, false)
    assert.equal(getAvailableActions(unlimited).extend, false)
    assert.equal(getAvailableActions(capped).extend, false)
    assert.equal(getAvailableActions(same).extend, true)
    assert.equal(changeAssignment(active, { due_at: '' }), active)
    assert.throws(() => getBodyByAction('update', active), /недоступна/)
    assert.throws(() => getBodyByAction('extend', active), { field: 'due_at' })
    assert.deepEqual(getBodyByAction('cancel', active, { reason: '  Перенос ' }),
        { revision: 7, reason: 'Перенос' })
    for (const status of ['completed', 'expired', 'cancelled']) {
        const closed = getAssignmentState(assignment({ status }))
        assert.deepEqual(getAvailableActions(closed.saved), { reassign: true })
        assert.throws(() => getBodyByAction('cancel', closed), /недоступна/)
        assert.deepEqual(getBodyByAction('reassign', closed, selection), {
            revision: 7, ...publication, ...period
        })
    }
})

test('Проверка полей до запроса возвращает путь для useCardError', () => {
    const state = getAssignmentState(newAssignment())
    const bad = [
        ['collaborator_id', null],
        ['test_id', '1'],
        ['test_version_id', null],
        ['expected_published_version', 0, 'test_version_id'],
        ['available_from', '2026-02-29T14:30'],
        ['due_at', '2026-11-02'],
        ['time_limit_seconds', '0'],
        ['time_limit_seconds', '2147483648'],
        ['time_limit_seconds', '1.5']
    ]
    for (const [name, value, field = name] of bad) {
        const edited = changeAssignment(state, { ...selection, [name]: value })
        assert.throws(() => getBodyByAction('create', edited), { field })
    }
    const saved = getAssignmentState(assignment())
    assert.throws(() => getBodyByAction('cancel', saved, { reason: '  ' }),
        { field: 'reason' })
    const start = '2026-10-01T12:00'
    for (const end of [start, '2026-10-01T11:59']) {
        const card = { due_at: end, available_from: start }
        assert.throws(() => getAssignmentPeriod(card), { field: 'due_at' })
    }
})

test('Локальные даты, смена суток и микросекунды при повторном открытии', t => {
    inZone(t, 'Asia/Kathmandu')
    assert.equal(formatAssignmentDate(null), '')
    assert.equal(parseAssignmentDate('', 'due_at', due), null)
    assert.equal(formatAssignmentDate(now), '2026-12-31T14:00:30.123')
    const local = '2027-01-01T01:02'
    const timestamp = parseAssignmentDate(local, 'available_from')
    assert.equal(timestamp, '2026-12-31T19:17:00.000Z')
    assert.equal(formatAssignmentDate(timestamp), local)
    assert.equal(parseAssignmentDate(local + ':59.2', 'due_at'),
        '2026-12-31T19:17:59.200Z')
    const next = '2026-12-31T11:15:30.123457+03:00'
    assert.ok(isEarlier(now, next))
    const record = assignment({ available_from: now, due_at: next })
    const saved = getAssignmentState(record)
    const edited = changeAssignment(saved, { time_limit_seconds: '15' })
    assert.deepEqual(getBodyByAction('update', edited), {
        revision: 7, available_from: now, due_at: next, time_limit_seconds: 15
    })
    for (const value of ['2026-02-30T01:00', '2026-01-02T24:00',
        '0000-01-01T00:00', '0001-01-01T00:00', '12:34', local + 'Z']) {
        const parse = () => parseAssignmentDate(value, 'due_at')
        assert.throws(parse, { field: 'due_at' })
    }
})

test('Переход часов не меняет повторяющийся час и запрещает пропущенный', t => {
    inZone(t, 'America/New_York')
    const first = '2026-11-01T01:30:00-04:00'
    const second = '2026-11-01T01:30:00-05:00'
    const wall = formatAssignmentDate(second)
    assert.equal(wall, '2026-11-01T01:30')
    assert.equal(formatAssignmentDate(first), wall)
    assert.equal(parseAssignmentDate(wall, 'due_at', second), second)
    assert.equal(parseAssignmentDate(wall, 'due_at', first), first)
    assert.throws(() => parseAssignmentDate('2026-03-08T02:30', 'due_at'),
        { field: 'due_at' })
})

test('Ответ с датой без часового пояса или невозможной датой отклоняется', () => {
    assert.ok(isAssignmentTime(due))
    assert.ok(isAssignmentTime(now))
    for (const time of [null, 1, '', '2026-04-31T00:00:00Z',
        '2026-12-31T09:30:00', '2026-12-31T09:30:00+24:00',
        '0000-01-01T00:00:00Z', '9999-12-31T23:59:00-01:00']) {
        assert.equal(isAssignmentTime(time), false)
    }
})

test('Проверка карточки, подтверждения и связи с созданным назначением', () => {
    const record = assignment()
    checkAssignmentResponse(record, id)
    for (const changes of [
        { id: other }, { version: 0 }, { revision: 1.5 }, { due_at: '' },
        { test_version_id: null }, { attempts_started: -1 }, { can_start: null },
        { status: 'unknown' }, { assigned_by: 'admin' }, { updated_at: null },
        { time_limit_seconds: '1' }, { creation_operation_id: 0 }
    ]) {
        assert.throws(() => checkAssignmentResponse(assignment(changes), id),
            /карточку/)
    }
    const update = getAssignmentRequest('update', getAssignmentState(record))
    for (const reply of [null, confirmation(7), confirmation(8, other),
        { ...confirmation(), operation_id: '1' }]) {
        assert.throws(() => checkConfirmation(reply, update), /подтвердить/)
    }
    const state = changeAssignment(getAssignmentState(newAssignment()), selection)
    const create = getAssignmentRequest('create', state)
    const accepted = { ...create, confirmation: confirmation(1) }
    const assigned = assignment({ revision: 1, ...period })
    checkAssignmentWrite(assigned, state.saved, accepted)
    for (const changes of [
        { test_id: other }, { test_version_id: other },
        { collaborator_id: other }, { version: 5 },
        { creation_operation_id: other }, { previous_assignment_id: id },
        { due_at: due }, { time_limit_seconds: 100 }
    ]) {
        const wrong = { ...assigned, ...changes }
        const check = () => checkAssignmentWrite(wrong, state.saved, accepted)
        assert.throws(check, /не соответствует/)
    }
})

test('Чтение отклоняет неверный UUID и отменённый запрос', async t => {
    const fetch = t.mock.method(globalThis, 'fetch', () => assert.fail())
    const controller = new AbortController()
    const invalid = readAssignment('../other', controller.signal)
    await assert.rejects(invalid, /идентификатор/)
    controller.abort()
    const aborted = readAssignment(id, controller.signal)
    await assert.rejects(aborted, { name: 'AbortError' })
    assert.equal(fetch.mock.callCount(), 0)
})

// Подменяем только транспорт. Хуки карточки и сессии монтируются вместе,
// чтобы проверить регистрацию снимка, эффекты, размонтирование и новый вход.
async function openCard(t, initialId, first, useModel = useTestAssignment) {
    const doc = new EventTarget()
    globalThis.document = doc
    globalThis.window = Object.assign(new EventTarget(), {
        document: doc, HTMLIFrameElement: class {}
    })
    globalThis.IS_REACT_ACT_ENVIRONMENT = true
    const root = createRoot({
        nodeType: 1, nodeName: 'DIV', tagName: 'DIV', ownerDocument: doc,
        addEventListener() {}
    })
    t.after(async () => {
        await act(() => root.unmount())
        delete globalThis.IS_REACT_ACT_ENVIRONMENT
        delete globalThis.window
        delete globalThis.document
    })
    const calls = []
    const replies = first ? [first] : []
    t.mock.method(globalThis, 'fetch', async (path, options) => {
        const { method, headers, body, signal } = options
        calls.push({ path, method, headers, body, signal })
        const reply = replies.shift()
        if (!reply) {
            throw new Error('Лишний запрос ' + method + ' ' + path)
        }
        if (reply instanceof Error) {
            throw reply
        }
        return reply
    })
    const log = { busy: [], dirty: [], saved: 0, unauthorized: 0 }
    const props = {
        onBusy: value => log.busy.push(value),
        onDirty: value => log.dirty.push(value),
        onSaved: () => log.saved++,
        onUnauthorized: () => log.unauthorized++
    }
    let model, auth
    function Screen({ target }) {
        model = useModel({ ...props, initialId: target })
        return null
    }
    function Shell({ target }) {
        const [user, setUser] = useState({ id: admin })
        const session = useCardSession(user)
        auth = (action, next) => {
            session.onAuthChange({ action, user: next })
            setUser(next)
        }
        if (!user) {
            return null
        }
        const value = session.cardSession
        const child = createElement(Screen, { key: user.id, target })
        return createElement(CardSession.Provider, { value }, child)
    }
    function show(target) {
        const shell = createElement(Shell, { target })
        return act(() => root.render(shell))
    }
    await show(initialId)
    const login = account => act(() => auth('login', { id: account }))
    const expire = () => act(() => auth('check', null))
    const logout = () => act(() => auth('logout', null))
    const call = async (method, ...args) => {
        let result
        await act(async () => {
            result = await model[method](...args)
        })
        return result
    }
    return {
        card: () => model, call, calls, replies, show, expire, login, logout, log
    }
}

function verifyWrite(request, method, path, body) {
    assert.equal(request.method, method)
    assert.equal(request.path, path)
    assert.deepEqual(JSON.parse(request.body), body)
    assert.equal(request.headers['Content-Type'], 'application/json')
    const key = request.headers['Idempotency-Key']
    assert.match(key, /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/)
    return key
}

function guarded() {
    const event = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(event)
    return event.defaultPrevented
}

test('Новая карточка сохраняется один раз и переходит к PUT с новой редакцией',
    async t => {
        const { card, call, log, replies, calls } = await openCard(t)
        assert.equal(calls.length, 0)
        assert.equal(guarded(), false)
        assert.equal(await call('retry'), false)
        assert.equal(await call('reload'), false)
        assert.equal(await call('save'), false)
        assert.match(card().error, /сотрудника/)
        assert.equal(calls.length, 0)
        await call('change', selection)
        assert.ok(guarded())
        assert.equal(card().error, undefined)
        const created = assignment({ ...period, revision: 1 })
        const wait = Promise.withResolvers()
        replies.push(wait.promise, Response.json(created))
        const event = new Event('submit', { cancelable: true })
        const save = card().save
        await act(async () => {
            const pending = save(event)
            assert.equal(await save(), false)
            wait.resolve(Response.json(confirmation(1), { status: 201 }))
            assert.equal(await pending, true)
        })
        assert.ok(event.defaultPrevented)
        assert.equal(await save(), false)
        assert.equal(calls.length, 2)
        const key = verifyWrite(calls[0], 'POST', base, {
            ...period, ...publication, collaborator_id: employee, test_id: testId
        })
        assert.equal(calls[1].method, 'GET')
        assert.equal(calls[1].path, base + '/' + id)
        assert.deepEqual(card().saved, created)
        assert.equal(card().dirty, false)
        assert.equal(guarded(), false)
        await call('update', 'time_limit_seconds', '30')
        replies.push(Response.json(confirmation(2)), Response.json({
            ...created, revision: 2, time_limit_seconds: 30
        }))
        assert.equal(await call('save'), true)
        const second = verifyWrite(calls[2], 'PUT', base + '/' + id, {
            ...period, revision: 1, time_limit_seconds: 30
        })
        assert.notEqual(second, key)
        assert.equal(card().saved.revision, 2)
        assert.equal(card().draft, null)
        assert.equal(log.saved, 2)
        assert.deepEqual(log.busy, [true, false, true, false, true, false])
        assert.deepEqual(log.dirty, [false, true, false, true, false])
    })

test('Обрыв POST и истечение сессии сохраняют точный запрос до явного повтора',
    async t => {
        const view = await openCard(t)
        const { card, call, calls, replies } = view
        await call('change', selection)
        await call('setPage', 'history')
        replies.push(new TypeError('Нет соединения'))
        assert.equal(await call('save'), false)
        assert.match(card().error, /связаться/)
        assert.equal(card().pending.action, 'create')
        const draft = card().draft
        await call('update', 'time_limit_seconds', '15')
        assert.deepEqual(card().draft, draft)
        await view.expire()
        assert.ok(guarded())
        await view.login(admin)
        assert.equal(calls.length, 1)
        assert.equal(card().page, 'history')
        assert.deepEqual(card().draft, draft)
        assert.equal(card().pending.key, calls[0].headers['Idempotency-Key'])
        const created = assignment({ revision: 1, ...period })
        replies.push(Response.json(confirmation(1)), Response.json(created))
        assert.equal(await call('save'), true)
        assert.equal(calls.length, 3)
        assert.equal(calls[1].body, calls[0].body)
        assert.deepEqual(calls[1].headers, calls[0].headers)
        assert.equal(card().pending, undefined)
        assert.equal(card().dirty, false)
        await view.expire()
        await view.login(admin)
        assert.equal(card().saved.id, undefined)
        assert.equal(guarded(), false)
    })

test('Конфликт редакции оставляет черновик до явной загрузки новой карточки',
    async t => {
        const original = assignment()
        const view = await openCard(t, id, Response.json(original))
        const { card, call, calls, replies, log } = view
        await call('update', 'time_limit_seconds', '120')
        replies.push(Response.json({
            error: 'test_assignment_revision_conflict', field: 'revision',
            message: 'Состояние назначения изменилось'
        }, { status: 409 }))
        assert.equal(await call('save'), false)
        assert.equal(card().conflict, true)
        assert.match(card().error, /изменилось/)
        assert.deepEqual(card().saved, original)
        assert.equal(card().draft.time_limit_seconds, '120')
        assert.equal(card().pending, null)
        assert.equal(calls.length, 2)
        await view.expire()
        await view.show(null)
        await view.login(admin)
        assert.equal(calls.length, 2)
        assert.equal(card().saved.revision, 7)
        assert.equal(card().conflict, true)
        replies.push(Response.json(original))
        await call('reload')
        assert.match(card().error, /устаревшая/)
        assert.equal(card().draft.time_limit_seconds, '120')
        assert.equal(log.saved, 0)
        const actual = inProgress({ revision: 9 })
        replies.push(Response.json(actual))
        await call('reload')
        assert.deepEqual(card().saved, actual)
        assert.ok(!card().conflict)
        assert.equal(card().dirty, false)
        assert.equal(log.saved, 1)
        const methods = calls.map(row => row.method)
        assert.deepEqual(methods, ['GET', 'PUT', 'GET', 'GET'])
    })

test('Отказ при выборе версии позволяет исправить запрос и сменить ключ',
    async t => {
        const { call, card, replies, calls } = await openCard(t)
        await call('change', selection)
        replies.push(Response.json({
            error: 'test_assignment_version_conflict',
            field: 'expected_published_version', message: 'Публикация изменилась'
        }, { status: 409 }))
        assert.equal(await call('save'), false)
        assert.match(card().error, /Публикация/)
        assert.equal(card().draft.test_version_id, versionId)
        assert.ok(!card().conflict)
        await call('change', {
            test_version_id: newer, version: 5, expected_published_version: 5
        })
        const actual = assignment({ version: 5, test_version_id: newer })
        replies.push(Response.json(confirmation(1)), Response.json(actual))
        assert.equal(await call('save'), true)
        assert.notEqual(calls[0].headers['Idempotency-Key'],
            calls[1].headers['Idempotency-Key'])
        assert.equal(card().saved.revision, 7)
        assert.match(card().notice, /более поздняя/)
    })

test('Продление после обрыва GET повторяет только чтение подтверждённой записи',
    async t => {
        inZone(t, 'Europe/Moscow')
        const view = await openCard(t, id, Response.json(inProgress()))
        const { call, calls, card, replies, log } = view
        const deadline = '2027-01-09T11:00'
        const updated = '2027-01-09T08:00:00Z'
        await call('begin', 'extend')
        await call('update', 'due_at', deadline)
        replies.push(Response.json(confirmation()), new TypeError('Обрыв GET'))
        assert.equal(await call('answer', true), false)
        verifyWrite(calls[1], 'POST', base + '/' + id + '/extend', {
            revision: 7, due_at: '2027-01-09T08:00:00.000Z'
        })
        assert.equal(card().saved.revision, 7)
        assert.equal(card().draft, null)
        assert.equal(card().dirty, true)
        assert.deepEqual(card().pending.confirmation, confirmation())
        assert.equal(await call('reload'), false)
        await call('begin', 'extend')
        await call('update', 'due_at', '2027-01-09T12:00')
        assert.equal(card().command, null)
        assert.equal(card().pending.body.due_at, '2027-01-09T08:00:00.000Z')
        assert.equal(calls.length, 3)
        await view.expire()
        await view.show(null)
        await view.login(admin)
        assert.equal(calls.length, 3)
        assert.equal(card().pending.action, 'extend')
        replies.push(Response.json(inProgress()))
        assert.equal(await call('retry'), false)
        assert.match(card().error, /устаревшая/)
        assert.equal(log.saved, 0)
        const record = inProgress({
            revision: 8, due_at: updated, effective_due_at: updated
        })
        replies.push(Response.json(record))
        assert.equal(await call('retry'), true)
        assert.equal(log.saved, 1)
        assert.deepEqual(card().saved, record)
        assert.equal(card().dirty, false)
        const methods = calls.map(row => row.method)
        assert.deepEqual(methods, ['GET', 'POST', 'GET', 'GET', 'GET'])
    })

test('Отмена без черновика и повторная выдача с новой публикацией',
    async t => {
        const view = await openCard(t, id, Response.json(assignment()))
        const { card, call, calls, replies } = view
        replies.push(new Response('{', { status: 200 }))
        await call('begin', 'cancel')
        await call('update', 'reason', ' Причина ')
        assert.equal(await call('answer', true), false)
        assert.equal(card().dirty, true)
        assert.equal(card().draft, null)
        assert.match(card().error, /прочитать ответ/)
        const key = verifyWrite(calls[1], 'POST', base + '/' + id + '/cancel', {
            revision: 7, reason: 'Причина'
        })
        const closed = assignment({
            revision: 8, status: 'cancelled', availability: 'cancelled',
            can_start: false, attempts_remaining: 0, finished_at: now
        })
        replies.push(Response.json(confirmation()), Response.json(closed))
        assert.equal(await call('retry'), true)
        assert.equal(calls[2].headers['Idempotency-Key'], key)
        assert.equal(calls[2].body, calls[1].body)
        assert.deepEqual(card().allowed, { reassign: true })
        const publication = publishedTest({ ...savedTest(), id: testId }, 5)
        const rows = history(publication, 5)
        const version = { test_version_id: rows[0].id, expected_published_version: 5 }
        replies.push(Response.json(versionPage(publication, rows, 0, 1)),
            Response.json(versionDetails(publication, rows[0])))
        await call('begin', 'reassign')
        await call('update', 'time_limit_seconds', '300')
        const repeated = assignment({
            ...period, id: other, revision: 1, previous_assignment_id: id,
            test_version_id: rows[0].id, version: 5, time_limit_seconds: 300
        })
        const receipt = confirmation(1, other)
        replies.push(Response.json(receipt), Response.json(repeated))
        assert.equal(await call('answer', true), true)
        const path = base + '/' + id + '/reassign'
        const nextKey = verifyWrite(calls.at(-2), 'POST', path, {
            revision: 8, ...version, ...period, time_limit_seconds: 300
        })
        assert.notEqual(key, nextKey)
        assert.equal(calls.at(-1).path, base + '/' + other)
        assert.deepEqual(card().saved, repeated)
    })

test('Другой администратор и явный выход не получают ожидающую операцию',
    async t => {
        const view = await openCard(t)
        const { call, card, calls, replies, log } = view
        await call('change', selection)
        replies.push(Response.json({}, { status: 401 }))
        assert.equal(await call('save'), false)
        assert.equal(log.unauthorized, 1)
        assert.ok(card().pending.key)
        await view.expire()
        await view.login(other)
        assert.equal(card().dirty, false)
        assert.equal(card().saved.collaborator_id, null)
        assert.equal(card().pending, undefined)
        assert.equal(guarded(), false)
        await view.logout()
        await view.login(admin)
        assert.equal(card().dirty, false)
        await call('change', selection)
        await view.logout()
        await view.login(admin)
        assert.equal(card().dirty, false)
        assert.equal(calls.length, 1)
    })

test('Смена карточки отменяет отложенные чтение, ошибку и запись', async t => {
    const pending = Promise.withResolvers()
    const view = await openCard(t, id, pending.promise)
    const { show, card, calls, replies, log } = view
    assert.equal(card().saved, undefined)
    const actual = assignment({ id: other })
    replies.push(Response.json(actual))
    await show(other)
    assert.ok(calls[0].signal.aborted)
    await act(async () => pending.resolve(Response.json(assignment())))
    assert.deepEqual(card().saved, actual)
    const late = Promise.withResolvers()
    replies.push(late.promise)
    await view.call('begin', 'cancel')
    await view.call('update', 'reason', 'Причина')
    let request
    await act(() => {
        request = card().answer(true)
    })
    assert.equal(card().busy, true)
    replies.push(Response.json(assignment()))
    await show(id)
    assert.ok(calls[2].signal.aborted)
    await act(async () => {
        late.resolve(Response.json(confirmation(8, other)))
        assert.equal(await request, false)
    })
    assert.equal(calls.length, 4)
    assert.equal(log.saved, 0)
    assert.equal(card().busy, false)
    assert.deepEqual(log.busy, [true, false])
    assert.deepEqual(card().saved, assignment())
    replies.push(Response.json({}, { status: 403 }))
    await show(other)
    assert.equal(log.unauthorized, 1)
    assert.equal(card().saved, undefined)
    assert.match(card().error, /запрещён/)
})

test('До следующего рендера повторный вызов не создаёт новый ключ', async t => {
    const { card, call, calls, replies } = await openCard(t)
    await call('change', selection)
    replies.push(new TypeError('Потеря подтверждения'))
    const save = card().save
    await act(async () => {
        assert.equal(await save(), false)
        assert.equal(await save(), false)
    })
    assert.equal(calls.length, 1)
    assert.equal(card().pending.key, calls[0].headers['Idempotency-Key'])
})

test('Ошибка публикации открывает вкладку с полем выбора версии', async t => {
    const { card, call, replies } = await openCard(t)
    await call('change', selection)
    await call('setPage', 'history')
    const attributes = new Map()
    let focused = false
    const target = {
        dataset: { field: 'test_version_id' },
        closest: () => ({ dataset: { page: 'general' } }),
        getAttribute: name => attributes.get(name) ?? null,
        setAttribute: (name, value) => attributes.set(name, value),
        removeAttribute: name => attributes.delete(name),
        scrollIntoView() {},
        focus() {
            focused = true
        }
    }
    card().form.current = {
        querySelectorAll: () => [{ dataset: { field: 'test_id' } }, target]
    }
    replies.push(Response.json({
        error: 'test_assignment_version_conflict',
        field: 'expected_published_version', message: 'Обновите публикацию'
    }, { status: 409 }))
    assert.equal(await call('save'), false)
    assert.equal(card().page, 'general')
    assert.ok(focused)
    assert.equal(attributes.get('aria-invalid'), 'true')
    assert.equal(attributes.get('aria-describedby'), card().errorId)
    await call('change', getAssignmentTest(null))
    assert.equal(attributes.size, 0)
    await call('change', selection)
    replies.push(Response.json({ field: 'body' }, { status: 400 }))
    assert.equal(await call('save'), false)
    assert.equal(card().pending, null)
})

test('При истечении сессии во время PUT поздний ответ не меняет черновик',
    async t => {
        const view = await openCard(t, id, Response.json(assignment()))
        const { card, call, calls, replies, log } = view
        await call('update', 'time_limit_seconds', '240')
        const delayed = Promise.withResolvers()
        replies.push(delayed.promise)
        let first
        await act(() => {
            first = card().save()
        })
        await view.expire()
        await view.show(null)
        await view.login(admin)
        assert.equal(calls.length, 2)
        assert.equal(card().draft.time_limit_seconds, '240')
        assert.equal(card().saved.revision, 7)
        const key = calls[1].headers['Idempotency-Key']
        assert.equal(card().pending.key, key)
        delayed.resolve(Response.json(confirmation()))
        assert.equal(await first, false)
        assert.equal(log.saved, 0)
        assert.equal(calls.length, 2)
        const updated = assignment({ revision: 8, time_limit_seconds: 240 })
        replies.push(Response.json(confirmation()), Response.json(updated))
        assert.equal(await call('retry'), true)
        assert.equal(calls[2].headers['Idempotency-Key'], key)
        assert.equal(calls[2].body, calls[1].body)
        assert.deepEqual(card().saved, updated)
        assert.equal(log.saved, 1)
    })

test('В карточке видны нулевые счётчики, источник и прежнее назначение', () => {
    const record = assignment({
        previous_assignment_id: newer, assigned_by_login: null
    })
    const fields = getGeneralFields(record)
    assert.deepEqual(fields.at(-1), [
        'Предыдущее назначение', newer, 'test-assignments', newer
    ])
    assert.equal(fields[3][1], null)
    assert.deepEqual(getGeneralFields(assignment())[3],
        ['Автор назначения', 'admin', 'accounts', 'admin'])
    const self = assignment({
        source_type: 'self', creation_method: 'self', assigned_by: null,
        assigned_by_login: 'petrov'
    })
    assert.deepEqual(getGeneralFields(self)[3],
        ['Автор назначения', 'petrov', 'collaborators', employee])
    const legacy = { ...self, assigned_by_login: null, creation_operation_id: null }
    assert.equal(getGeneralFields(legacy)[3][1], record.collaborator_fullname)
    const progress = Object.fromEntries(getProgressFields(record))
    assert.equal(progress['Использовано попыток'], '0')
    assert.equal(progress['Состояние доступности'], 'Доступен')
    assert.equal(progress['Можно продолжить'], 'Нет')
    assert.equal(progress['Срок текущей попытки'], '—')
    assert.equal(getScheduleFields(record)[2][1], '90 с')
    assert.equal(getScheduleFields(period)[2][1], 'По публикации')
    assert.match(getCommandByAction('extend', record).message, /Текущий срок/)
    assert.match(getCommandByAction('cancel', record, true).message, /потеряны/)
    assert.match(getCommandByAction('reassign', record).message, /4/)
})

test('У каждой строки истории собственный ключ и ссылки операции', () => {
    const items = [
        { action: 'cancel', reason: 'Ошибка', operation_id: operation },
        { action: 'bulk_create', operation_id: other, previous_assignment_id: id }
    ]
    const data = parseHistory(JSON.stringify({ items, total: 2 }))
    const [cancel, bulk] = data.items
    assert.equal(cancel.id, operation)
    assert.equal(bulk.id, other)
    assert.equal(getHistoryFields(cancel).at(-1)[1], 'Ошибка')
    assert.equal(getHistoryFields(bulk).at(-2)[1], other)
    assert.equal(getHistoryFields(bulk).at(-1)[3], id)
    assert.throws(() => parseHistory('{"items":[{}]}'), /операцию/)
})

test('Варианты тестов используют UUID теста и название из публикации', () => {
    const record = publishedTest(savedTest(), 2)
    const [row] = history(record, 2)
    const option = {
        ...record, test_id: record.id, test_version_id: row.id,
        published_by_login: row.published_by_login
    }
    delete option.id
    const page = parseTestOptions(JSON.stringify({ items: [option], total: 1 }))
    assert.equal(page.items[0].id, option.test_id)
    const columns = getTestColumns()
    const values = columns.map(([, display]) => display(option))
    assert.equal(values[0], record.name)
    const metadata = getPublicationColumns()
    assert.deepEqual(metadata.map(([, display]) => display(row)), values.slice(2))
    assert.equal(publicationText(newAssignment()), '')
    assert.match(publicationText(getAssignmentTest(option)), /Версия 2 .*admin/)
    assert.throws(() => parseTestOptions('{"items":[{}]}'), /тест/)
})

test('Прежняя версия требует подтверждения при сохранении формы', async t => {
    const { card, call, replies, calls } = await openCard(t)
    const record = publishedTest({ ...savedTest(), id: testId }, 4)
    const rows = history(record, 4)
    const row = rows[2]
    const details = versionDetails(record, row)
    details.name = 'На момент публикации'
    await call('change', selection)
    await call('chooseVersion', null)
    assert.equal(card().card.test_version_id, null)
    replies.push(Response.json(details))
    await call('chooseVersion', row, record)
    assert.equal(card().card.test_name, details.name)
    assert.equal(card().card.version, 2)
    let saving
    await act(() => { saving = card().save() })
    assert.match(card().prompt.message, /предыдущая версия 2/)
    await act(() => card().prompt.answer(false))
    assert.equal(await saving, false)
    assert.equal(calls.length, 1)
    await act(() => { saving = card().save() })
    replies.push(Response.json(confirmation(1)), Response.json(assignment({
        ...period, version: 2, test_version_id: row.id, revision: 1
    })))
    await act(async () => {
        card().prompt.answer(true)
        assert.equal(await saving, true)
    })
    assert.equal(JSON.parse(calls[1].body).expected_published_version, 4)
})

test('Повторное назначение начинает с последней версии и пустых сроков',
    async t => {
        const closed = assignment({ status: 'completed' })
        const { card, call, replies, calls } =
            await openCard(t, id, Response.json(closed))
        const record = publishedTest({ ...savedTest(), id: testId }, 5)
        const rows = history(record, 5)
        replies.push(Response.json(versionPage(record, rows, 0, 1)),
            Response.json(versionDetails(record, rows[0])))
        await call('begin', 'reassign')
        assert.equal(card().command.input.version, 5)
        assert.equal(card().command.input.due_at, undefined)
        assert.equal(guarded(), true)
        await call('update', 'time_limit_seconds', '60')
        replies.push(new TypeError('Обрыв соединения'))
        assert.equal(await call('answer', true), false)
        assert.equal(card().command, null)
        assert.equal(card().pending.action, 'reassign')
        assert.equal(JSON.parse(calls.at(-1).body).time_limit_seconds, 60)
        replies.push(Response.json({
            error: 'test_assignment_invalid_period', field: 'time_limit_seconds',
            message: 'Проверьте лимит времени'
        }, { status: 400 }))
        assert.equal(await call('retry'), false)
        assert.equal(card().pending, null)
        assert.equal(card().command.input.test_version_id, rows[0].id)
        assert.equal(card().command.input.time_limit_seconds, '60')
        assert.equal(card().error, 'Проверьте лимит времени')
        await call('update', 'time_limit_seconds', '90')
        assert.equal(card().command.input.time_limit_seconds, '90')
        assert.equal(card().error, undefined)
    })

test('Причина отмены восстанавливается без отправки и не меняет срок',
    async t => {
        const view = await openCard(t, id, Response.json(assignment()))
        const { card, call, calls } = view
        await call('update', 'time_limit_seconds', '100')
        await call('begin', 'cancel')
        await call('answer', true)
        assert.match(card().error, /причину/)
        await call('update', 'reason', 'Смена группы')
        await view.expire()
        await view.show(null)
        await view.login(admin)
        assert.equal(card().command.input.reason, 'Смена группы')
        assert.equal(card().card.time_limit_seconds, '100')
        assert.equal(calls.length, 1)
        await call('answer', false)
        assert.equal(card().command, null)
        assert.equal(card().dirty, true)
    })

test('Конфликт при продлении сохраняет введённую дату до явной загрузки',
    async t => {
        const record = inProgress()
        const view = await openCard(t, id, Response.json(record))
        const { card, call, replies, calls } = view
        const next = '2027-03-01T12:00'
        await call('begin', 'extend', { isConnected: false })
        await call('update', 'due_at', next)
        replies.push(Response.json({
            error: 'test_assignment_revision_conflict', field: 'revision',
            message: 'Состояние назначения изменилось'
        }, { status: 409 }))
        await call('answer', true)
        assert.ok(card().conflict)
        assert.equal(card().command.input.due_at, next)
        const labels = getCommandByAction('extend', record, null, true)
        assert.equal(labels.confirm, 'Загрузить актуальную карточку')
        replies.push(Response.json(inProgress({ revision: 9 })))
        await call('answer', true)
        assert.equal(card().saved.revision, 9)
        assert.equal(card().command, undefined)
        assert.equal(card().dirty, false)
        assert.deepEqual(calls.map(row => row.method), ['GET', 'POST', 'GET'])
    })

test('Отказ после обрыва и повторного входа возвращает параметры продления',
    async t => {
        const view = await openCard(t, id, Response.json(inProgress()))
        const { card, call, replies, calls } = view
        const next = '2027-03-01T12:00'
        await call('begin', 'extend')
        await call('update', 'due_at', next)
        replies.push(new TypeError('Обрыв связи'))
        assert.equal(await call('answer', true), false)
        assert.equal(card().command, null)
        await view.expire()
        await view.show(null)
        await view.login(admin)
        assert.equal(card().command, null)
        replies.push(Response.json({
            error: 'test_assignment_revision_conflict', field: 'revision',
            message: 'Состояние назначения изменилось'
        }, { status: 409 }))
        assert.equal(await call('retry'), false)
        assert.equal(calls[2].body, calls[1].body)
        assert.equal(calls[2].headers['Idempotency-Key'], calls[1].headers['Idempotency-Key'])
        assert.equal(card().pending, null)
        assert.equal(card().conflict, true)
        assert.equal(card().command.input.due_at, next)
        assert.ok(card().dirty && guarded())
    })

test('Возврат из вложенной карточки сохраняет исходную редакцию черновика',
    async t => {
        let refresh
        const { call, card, replies } = await openCard(t, id, Response.json(assignment()),
            props => useTestAssignment({ ...props, onOpenRelated: (...args) => {
                refresh = args[3]
            } }))
        await call('update', 'time_limit_seconds', '240')
        await call('openRelated', 'collaborators', employee)
        replies.push(Response.json(assignment({ revision: 8, time_limit_seconds: 180 })))
        await act(refresh)
        assert.equal(card().card.time_limit_seconds, '240')
        assert.equal(card().saved.revision, 7)
        assert.equal(card().conflict, true)
        assert.match(card().notice, /Назначение изменилось/)
        assert.ok(card().dirty && guarded())
    })

const recipient = { id: employee, label: selection.collaborator_fullname }
const bulkSelection = { ...selection, collaborator_ids: [recipient] }
const candidate = {
    collaborator_id: employee,
    collaborator_fullname: recipient.label,
    matched_by: ['collaborator', 'position_common'],
    position_name: 'Инженер',
    subdivision_name: null,
    org_name: 'ЛМС',
    decision: 'first',
    exclusion_reason: null,
    can_login: false
}
const calculated = {
    preview_revision: 'a'.repeat(64),
    total: 1,
    counts: {
        matches: 2, unique: 1, duplicates: 1, dismissed: 0, unfinished: 0,
        previous: 0, first: 1, reassignments: 0, recipients: 1
    },
    items: [candidate]
}
const bulkResult = { operation_id: operation, created_count: 1, excluded_count: 0 }

async function openBulk(t) {
    const model = await openCard(t, null, null, useBulkAssignment)
    await model.call('change', bulkSelection)
    return model
}

test('Массовый расчёт отделяет пять групп UUID от подписей и настроек формы', () => {
    const card = newBulkAssignment()
    assert.throws(() => getPreviewBody(card), { field: 'test_id' })
    Object.assign(card, selection)
    assert.throws(() => getPreviewBody(card), { field: 'collaborator_ids' })
    const groups = getRecipientGroups()
    assert.deepEqual(groups.map(group => group.path), [
        'collaborators?status=active', 'orgs', 'subdivisions', 'positions', 'position_commons'
    ])
    for (const group of groups) {
        card[group.field] = [recipient, { id: other }]
    }
    const ids = [employee, other]
    assert.deepEqual(getPreviewBody(card), {
        test_id: testId, ...period, ...publication,
        collaborator_ids: ids, org_ids: ids, subdivision_ids: ids,
        position_ids: ids, position_common_ids: ids,
        excluded_collaborator_ids: [], include_descendants: true,
        include_reassignments: false
    })
    card.position_ids = [{ id: 'invalid' }]
    assert.throws(() => getPreviewBody(card), { field: 'position_ids' })
    const control = { dataset: { field: 'position_ids' } }
    const form = { querySelectorAll: () => [control] }
    assert.equal(findBulkField(form, 'position_ids[0]'), control)
    assert.equal(findBulkField(form, 'preview_revision'), null)
    assert.equal(assignLabel(21), 'Назначить 21 сотруднику')
    assert.equal(assignLabel(111), 'Назначить 111 сотрудникам')
})

test('Выбор по UUID и представление оснований, предупреждений и исключений', () => {
    const option = recipientOption({ id: employee, fullname: 'Иван', login: 'ivan' })
    assert.equal(option.label, 'Иван — ivan')
    const group = recipientOption({ id: other, name: 'Склад' })
    const both = toggleRecipient([option], group)
    assert.deepEqual(toggleRecipient(both, recipient), [group])
    assert.equal(getDecisionFilters().all, 'Все кандидаты')
    assert.deepEqual(getCandidateDetails(candidate), {
        matched: 'Сотрудник, Типовая должность', decision: 'Впервые',
        reason: null, warning: 'Вход в Portal недоступен'
    })
    const excluded = getCandidateDetails({
        ...candidate, can_login: true, decision: 'excluded',
        exclusion_reason: 'test_assignment_already_exists'
    })
    assert.equal(excluded.reason, 'Есть незавершённое назначение')
    assert.equal(excluded.warning, '')
})

test('Поиск сохраняет выбор получателей, отмена возвращает фокус и состав',
    async t => {
        const [group] = getRecipientGroups()
        const extra = { id: other, label: 'Иванов' }
        const selected = [recipient]
        const events = []
        const applied = []
        const props = {
            group, selected,
            origin: { focus: options => events.push(options) },
            choose: items => applied.push(items),
            close: () => events.push('cancel')
        }
        const dialog = {
            showModal: () => events.push('open'),
            close: () => events.push('close')
        }
        const search = { focus: () => events.push('search') }
        function usePicker() {
            const picker = useRecipientPicker(props)
            picker.dialog.current = dialog
            picker.search.current = search
            return picker
        }
        const view = await openCard(t, null, null, usePicker)
        const { card, call } = view
        assert.deepEqual(events, ['open', 'search'])
        await call('toggle', extra)
        await call('change', { target: { value: 'Иван' } })
        const filtered = card()
        assert.equal(filtered.q, 'Иван')
        assert.deepEqual([...filtered.checked], [employee, other])
        const cancel = new Event('cancel', { cancelable: true })
        await call('cancel', cancel)
        assert.equal(cancel.defaultPrevented, true)
        assert.equal(cancel.cancelBubble, true)
        assert.deepEqual(applied, [])
        await view.expire()
        assert.deepEqual(events, [
            'open', 'search', 'cancel', 'close', { preventScroll: true }
        ])
        await view.login(admin)
        const reopened = card()
        assert.equal(reopened.q, '')
        assert.deepEqual([...reopened.checked], [employee])
        await call('toggle', extra)
        await call('apply')
        assert.deepEqual(applied, [[recipient, extra]])
        assert.deepEqual(selected, [recipient])
    })

test('Фильтры сохраняют расчёт, изменение состава и сроков снимает подтверждение',
    async t => {
        const { call, card, replies, calls } = await openBulk(t)
        const body = getPreviewBody(card().card)
        replies.push(Response.json(calculated), Response.json({
            ...calculated, items: [], total: 0
        }), Response.json(calculated))
        await call('calculate')
        assert.equal(card().page, 'preview')
        assert.equal(calls[0].headers['Idempotency-Key'], undefined)
        assert.equal(calls[0].path, base + '/bulk-preview?limit=50&offset=0&decision=all')
        await call('showPage', 'excluded', 0)
        assert.equal(card().preview.total, 0)
        assert.deepEqual(card().preview.counts, calculated.counts)
        await call('showPage', 'recipients', 0)
        assert.ok(calls[2].path.endsWith('decision=recipients&preview_revision=' +
            calculated.preview_revision))
        for (const request of calls) {
            assert.deepEqual(JSON.parse(request.body), body)
        }
        await call('confirm', {})
        const stale = card().prompt
        await call('exclude', candidate)
        assert.equal(card().prompt, null)
        assert.equal(card().preview, undefined)
        assert.deepEqual(card().card.excluded_collaborator_ids, [recipient])
        await act(() => stale.answer(true))
        assert.equal(calls.length, 3)
        await call('exclude', candidate)
        assert.deepEqual(card().card.excluded_collaborator_ids, [])
        replies.push(Response.json(calculated))
        await call('calculate')
        await call('update', 'due_at', '2027-03-01T12:30')
        assert.equal(card().preview, undefined)
    })

test('Неверные счётчики, подмена редакции и повтор UUID блокируют запись',
    async t => {
        const { call, card, replies } = await openBulk(t)
        const counts = { ...calculated.counts }
        for (const invalid of [
            { preview_revision: 'a' },
            { counts: { ...counts, recipients: 0 } },
            { counts: { ...counts, previous: -1 } },
            { items: [{ ...candidate, decision: 'unknown' }] },
            { items: [] },
            { items: [candidate, candidate], total: 2, counts: {
                ...counts, unique: 2, duplicates: 0, first: 2, recipients: 2
            } }
        ]) {
            replies.push(Response.json({ ...calculated, ...invalid }))
            await call('calculate')
            assert.match(card().error, /Повторите расчёт/)
            assert.equal(card().preview, undefined)
        }
        replies.push(Response.json(calculated), Response.json({
            ...calculated, preview_revision: 'b'.repeat(64)
        }))
        await call('calculate')
        await call('showPage', 'recipients', 0)
        assert.equal(card().preview, undefined)
        assert.match(card().error, /Повторите расчёт/)
    })

test('Пустой состав нельзя подтвердить, предыдущая публикация требует согласия',
    async t => {
        const { call, card, replies, calls } = await openBulk(t)
        const record = publishedTest({ ...savedTest(), id: testId }, 4)
        const row = history(record, 4)[2]
        replies.push(Response.json(calculated), Response.json(versionDetails(record, row)))
        await call('calculate')
        await call('chooseVersion', row, record)
        assert.equal(card().preview, undefined)
        replies.push(Response.json({
            ...calculated, counts: {
                ...calculated.counts, first: 0, recipients: 0, dismissed: 1
            }, items: [{
                ...candidate, decision: 'excluded',
                exclusion_reason: 'test_assignment_employee_dismissed'
            }]
        }))
        await call('calculate')
        await call('confirm', {})
        assert.equal(card().prompt, null)
        replies.push(Response.json(calculated))
        await call('calculate')
        await call('confirm', {})
        assert.match(card().prompt.message, /предыдущая версия 2/)
        assert.match(card().prompt.message, /Впервые — 1\nПовторно — 0/)
        const { answer } = card().prompt
        await act(() => answer(false))
        await act(() => answer(true))
        await call('chooseVersion', null)
        assert.equal(card().preview, undefined)
        assert.equal(calls.length, 4)
    })

test('Конфликт подтверждения сохраняет критерии и требует новый расчёт и ключ',
    async t => {
        const { call, card, replies, calls, log } = await openBulk(t)
        replies.push(Response.json(calculated), Response.json({
            error: 'test_assignment_preview_changed', field: 'preview_revision',
            message: 'Повторите расчёт'
        }, { status: 409 }))
        await call('calculate')
        await call('confirm', {})
        await act(() => card().prompt.answer(true))
        assert.equal(card().preview, undefined)
        assert.equal(card().pending, undefined)
        assert.equal(card().error, 'Повторите расчёт')
        assert.deepEqual(card().card.collaborator_ids, [recipient])
        const changed = { ...calculated, preview_revision: 'c'.repeat(64) }
        replies.push(Response.json(changed), Response.json(bulkResult))
        await call('calculate')
        await call('confirm', {})
        const { answer } = card().prompt
        await act(async () => {
            await Promise.all([answer(true), answer(true)])
            await answer(true)
        })
        assert.equal(calls.length, 4)
        const body = getPreviewBody({ ...newBulkAssignment(), ...bulkSelection })
        const key = verifyWrite(calls[3], 'POST', base + '/bulk', {
            ...body, preview_revision: changed.preview_revision, expected_count: 1
        })
        assert.notEqual(calls[1].headers['Idempotency-Key'], key)
        assert.deepEqual(card().result, bulkResult)
        assert.equal(log.saved, 1)
        assert.equal(guarded(), false)
    })

test('Массовая запись после обрыва, входа и неверной квитанции сохраняет ключ',
    async t => {
        const { call, card, replies, calls, log, expire, login } = await openBulk(t)
        replies.push(Response.json(calculated), new TypeError('offline'))
        await call('calculate')
        await call('confirm', {})
        await act(() => card().prompt.answer(true))
        const pending = card().pending
        assert.ok(pending)
        assert.equal(guarded(), true)
        await call('change', { test_id: newer })
        await call('calculate')
        await call('chooseVersion', null)
        assert.equal(calls.length, 2)
        await expire()
        await login(admin)
        assert.deepEqual(card().pending, pending)
        assert.equal(card().card.test_id, testId)
        replies.push(Response.json({ ...bulkResult, created_count: 0 }),
            Response.json(bulkResult))
        await call('retry')
        assert.match(card().error, /подтвердить массовое/)
        assert.ok(card().pending)
        assert.equal(log.saved, 0)
        const close = { confirming: true, cancel() {}, finish() {} }
        assert.match(discardPrompt(close, pending).message, /мог создать/)
        await call('retry')
        assert.equal(log.saved, 1)
        assert.equal(calls.length, 4)
        for (const request of calls.slice(1)) {
            const key = verifyWrite(request, 'POST', base + '/bulk', pending.body)
            assert.equal(key, pending.key)
        }
    })

test('Контекст теста заполняет обе формы и не считается ручной правкой', async t => {
    const { collaborator_id, collaborator_fullname, ...initialAssignment } = selection
    const view = await openCard(t, null, null, props => {
        const fields = { ...props, initialAssignment }
        const individual = useTestAssignment(fields)
        const bulk = useBulkAssignment(fields)
        return { individual, bulk, change: individual.change }
    })
    const { individual, bulk } = view.card()
    assert.equal(individual.dirty, false)
    assert.equal(guarded(), false)
    for (const { card } of [individual, bulk]) {
        assert.equal(card.test_id, testId)
        assert.equal(card.test_version_id, versionId)
        assert.equal(card.expected_published_version, 4)
        assert.equal(card.test_name, 'Основы')
    }
    assert.deepEqual(bulk.card.collaborator_ids, [])
    await view.call('change', { collaborator_id, collaborator_fullname })
    assert.equal(view.card().individual.dirty, true)
    assert.equal(view.calls.length, 0)
})

test('Вложенная карточка обновляет только свою выборку после сохранения', async t => {
    const opened = []
    const onOpenRelated = (...args) => opened.push(args)
    const scope = { test_id: testId }
    const view = await openCard(t, null, null, props => {
        const links = useAssignmentLinks({ ...props, onOpenRelated }, scope)
        const list = useRelatedAssignments(links)
        return { ...list, ...links }
    })
    const origin = {}
    const { card, call } = view
    await call('changeQuery', { target: { value: 'Петров' } })
    await call('update', 'status', 'assigned')
    await call('changeFilters', { test_version_id: versionId, version: 4 })
    await act(() => card().table.open(id, { currentTarget: origin }))
    assert.equal(card().revision, 0)
    const [[entity, target, button, refresh]] = opened
    assert.equal(entity, 'test-assignments')
    assert.equal(target, id)
    assert.equal(button, origin)
    await act(refresh)
    assert.equal(card().revision, 1)
    assert.equal(card().table.state.q, 'Петров')
    assert.deepEqual(card().table.state.filters, {
        status: 'assigned', test_version_id: versionId, version: 4
    })
    const context = { initialAssignment: selection, bulk: true }
    await call('open', null, origin, context)
    assert.equal(opened[1][1], null)
    assert.equal(opened[1][4], context)
    assert.equal(view.log.saved, 0)
    assert.equal(guarded(), false)
})

const openTest = {
    test_id: testId, name: 'Охрана труда', published_version: 4, published_at: now
}
const openPage = () => Response.json({ items: [openTest], total: 1 })

function portalAssignment(t) {
    const calls = [], replies = []
    t.mock.method(globalThis, 'fetch', async (path, options) => {
        calls.push({ path, ...options })
        const reply = replies.shift()
        if (reply instanceof Error) throw reply
        return reply
    })
    let state, expired = 0
    const self = createSelfAssignment(next => { state = next }, () => expired++)
    self.setEmployee(employee)
    return { self, calls, replies, view: () => state, expired: () => expired }
}

test('Portal ищет по названию и игнорирует устаревшие ответы поиска', async t => {
    const { self, calls, replies, view, expired } = portalAssignment(t)
    const late = Promise.withResolvers()
    replies.push(late.promise, openPage())
    const previous = self.open()
    await self.search('  %_ & Труд  ')
    assert.equal(calls[0].signal.aborted, true)
    const url = new URL(calls[1].path, 'http://localhost')
    assert.equal(url.pathname, '/api/portal/tests/self-options')
    assert.deepEqual(Object.fromEntries(url.searchParams), {
        q: '%_ & Труд', limit: '5', offset: '0'
    })
    assert.equal(calls[1].credentials, 'same-origin')
    assert.equal(calls[1].cache, 'no-store')
    late.resolve(new Response(null, { status: 401 }))
    await previous
    assert.equal(expired(), 0)
    assert.deepEqual(view().items, [openTest])
    self.choose(openTest)
    self.confirm()
    assert.equal(calls.length, 2, 'Можно выбрать только строку текущей выдачи')
    for (const item of [{ test_id: '../x' }, { published_version: 0 },
        { published_at: null }, { name: '' }]) {
        replies.push(Response.json({ items: [{ ...openTest, ...item }], total: 1 }))
        await self.search()
        assert.match(view().error, /Повторите поиск/)
        assert.equal(view().items, undefined)
    }
})

test('Portal повторяет исходный POST после обрыва и неполного подтверждения', async t => {
    const { self, calls, replies, view } = portalAssignment(t)
    replies.push(openPage(), new TypeError('offline'), new Response('{', { status: 201 }),
        Response.json(confirmation(0), { status: 201 }), new Response(null, { status: 503 }),
        Response.json(confirmation(1), { status: 201 }))
    await self.open()
    self.choose(view().items[0])
    assert.equal(view().step, 'confirm')
    const first = self.confirm()
    self.confirm()
    self.close()
    assert.equal(view().step, 'saving')
    await first
    self.close()
    self.setEmployee(employee)
    self.open()
    for (let i = 0; i < 4; i++) {
        assert.equal(view().step, 'retry')
        self.search('Другой тест')
        await self.confirm()
    }
    assert.equal(view().step, 'done')
    assert.equal(calls.length, 6)
    for (const request of calls.slice(1)) {
        const key = verifyWrite(request, 'POST', '/api/portal/tests/' + testId + '/self-assign',
            { expected_published_version: 4 })
        assert.equal(key, calls[1].headers['Idempotency-Key'])
    }
})

test('Portal возвращается к первой странице, если последняя стала пустой', async t => {
    const { self, calls, replies, view } = portalAssignment(t)
    replies.push(Response.json({ items: [], total: 1 }), openPage())
    await self.search('Труд', 5)
    assert.deepEqual(calls.map(({ path }) => path.split('offset=')[1]), ['5', '0'])
    assert.equal(view().query, 'Труд')
    assert.deepEqual(view().items, [openTest])
    assert.equal(view().next, null)
    assert.equal(view().previous, null)
})

test('Portal требует новый выбор после отказа, а после 401 сбрасывает запрос', async t => {
    const { self, calls, replies, view, expired } = portalAssignment(t)
    const keys = new Set()
    for (const [status, error, message] of [
        [409, 'test_assignment_version_conflict', /Публикация изменилась/],
        [409, 'test_assignment_self_unavailable', /уже назначен/],
        [409, 'test_assignment_request_conflict', /другого назначения/],
        [403, '', /Нет доступа/], [404, '', /Обновите список/]
    ]) {
        replies.push(openPage(), Response.json({ error }, { status }))
        await self.search('Охрана')
        self.choose(view().items[0])
        await self.confirm()
        assert.equal(view().query, 'Охрана')
        assert.match(view().error, message)
        self.confirm()
        keys.add(calls.at(-1).headers['Idempotency-Key'])
    }
    assert.equal(keys.size, 5)
    replies.push(openPage(), new Response(null, { status: 401 }))
    await self.search()
    self.choose(view().items[0])
    await self.confirm()
    assert.equal(expired(), 1)
    assert.deepEqual(view(), { step: 'closed' })
    self.open()
    assert.equal(calls.length, 12)
    self.setEmployee(employee)
    replies.push(openPage())
    await self.open()
    assert.equal(view().step, 'search')
})

test('Portal сбрасывает отложенный поиск, повтор и запоздалую запись при смене сотрудника', async t => {
    const { self, calls, replies, view } = portalAssignment(t)
    const late = Promise.withResolvers()
    replies.push(openPage(), new TypeError('offline'), late.promise, openPage())
    self.search('Труд', 0, true)
    self.close()
    await self.open()
    self.choose(view().items[0])
    await self.confirm()
    const retry = self.confirm()
    self.setEmployee(other)
    assert.equal(calls[2].signal.aborted, true)
    assert.deepEqual(view(), { step: 'closed' })
    await self.open()
    late.resolve(Response.json(confirmation(1), { status: 201 }))
    await retry
    assert.equal(view().step, 'search')
    assert.equal(calls.length, 4)
    assert.equal(view().query, '')
})
