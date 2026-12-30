import { structureApi } from '../structure-api.js'
import { parseTestJSON } from './numbers.js'
import { checkPreviewOutcome, checkPreviewStart } from './testResponse.js'

export function getPreviewActions() {
    return {
        attempt: 'attempt',
        move: 'move',
        finish: 'finish',
        nextAttempt: 'next_attempt',
        advanceWait: 'advance_wait',
        finalize: 'finalize',
        state: 'state'
    }
}

export function getAssignmentRequest(response, action) {
    const { assignment, result, preview_id, state_version } = response
    const actions = getPreviewActions()
    const allowed = action === actions.finalize ||
        action === actions.nextAttempt && assignment?.can_start_next ||
        action === actions.advanceWait && assignment?.next_attempt_at
    if (!assignment || !result || assignment.is_final || !allowed) {
        throw new Error('Действие с назначением недоступно.')
    }
    return { action, preview_id, state_version }
}

// Прокси может убрать Server-Timing или добавить собственные метрики.
export function parsePreviewStart(text, headers) {
    const data = parseTestJSON(text)
    const timing = headers.get('Server-Timing') ?? ''
    const metric = /(?:^|,)\s*preview;dur=(\d+)\s*(?:,|$)/.exec(timing)
    const preparationMs = Number(metric?.[1])
    if (!Number.isSafeInteger(preparationMs)) {
        return data
    }

    return { ...data, preparationMs }
}

export function isSameAttempt(previous, response) {
    const number = previous?.assignment?.attempt_number
    return previous?.preview_id === response.preview_id &&
        number === response.assignment?.attempt_number
}

function hasProgress(previous, data) {
    const before = previous.assignment
    const current = data.assignment
    if (!before || !current) {
        return !before && !current
    }
    const changed = data.state_version > previous.state_version
    if (before.is_final) {
        return current.is_final && !changed &&
            current.attempt_number === before.attempt_number
    }
    if (current.attempt_number !== before.attempt_number) {
        return changed && current.attempt_number > before.attempt_number
    }
    // Естественное окончание ожидания не меняет версию на сервере.
    if (previous.result && data.state ||
        before.can_start_next && current.next_attempt_at) {
        return false
    }
    const samePhase = Boolean(previous.state) === Boolean(data.state)
    return changed || samePhase && !current.is_final
}

// Проверяем состояние до замены локального ответа. После истечения времени
// сервер может вернуть другой раздел или сразу результат.
function checkResponse(data, previous, session) {
    const version = data?.state_version
    const time = Date.parse(data?.server_time)
    if (data?.preview_id !== previous.preview_id ||
        !Number.isSafeInteger(version) || version < previous.state_version ||
        typeof data.server_time !== 'string' || !Number.isFinite(time) ||
        !hasProgress(previous, data)) {
        throw new Error('Получено неверное состояние предпросмотра.')
    }
    if ('state' in data) {
        checkPreviewStart(data, session.record, session.questions)
        return
    }
    checkPreviewOutcome(data, session.record)
}

export async function readPreview(session, previous) {
    const { path, signal } = session
    const actions = getPreviewActions()
    const body = { action: actions.state, preview_id: previous.preview_id }
    const options = { parse: parseTestJSON }
    const data = await structureApi(path, 'POST', body, signal, options)
    signal.throwIfAborted()
    checkResponse(data, previous, session)
    return data
}

function getAcceptedByAction(previous, body, data) {
    const actions = getPreviewActions()
    if (body.action === actions.nextAttempt) {
        const next = previous.assignment.attempt_number + 1
        return data.state && data.state.answered_count === 0 &&
            data.assignment.attempt_number === next
    }

    if (!isSameAttempt(previous, data)) {
        return false
    }

    if (body.action === actions.advanceWait) {
        return data.assignment.can_start_next
    }

    if (body.action === actions.finalize) {
        return data.assignment.is_final
    }

    if (body.action === actions.attempt) {
        return data.state?.question.item_id === body.item_id &&
            data.state.attempts_used === previous.state.attempts_used + 1
    }

    return body.action !== actions.finish || Boolean(data.result)
}

export async function submitPreview(session, previous, body, onRead) {
    const { path, signal } = session
    const actions = getPreviewActions()
    const parse = body.action === actions.nextAttempt
        ? parsePreviewStart
        : parseTestJSON
    try {
        const options = { parse }
        const data = await structureApi(path, 'POST', body, signal, options)
        signal.throwIfAborted()
        checkResponse(data, previous, session)
        const accepted = getAcceptedByAction(previous, body, data)
        if (accepted && data.state_version > previous.state_version) {
            return data
        }
    } catch (problem) {
        signal.throwIfAborted()
        // Интервал мог закончиться по пути запроса advance_wait к серверу.
        const waiting = body.action === actions.advanceWait
        const elapsed = problem.status === 400 && waiting
        if (problem.status < 500 && problem.status !== 409 && !elapsed) {
            throw problem
        }
    }
    // После обрыва или конфликта сверяем состояние без повторной отправки.
    onRead?.()
    return readPreview(session, previous)
}

function currentItem(response) {
    const { preview_id, state_version, state } = response
    const item_id = state.question.item_id
    return { preview_id, state_version, item_id }
}

export function getAttempt(response, answer) {
    const { state } = response
    const limit = state.question.max_attempts ?? 1
    if (limit <= 1 || state.answer_locked) {
        throw new Error('Отправка попытки недоступна.')
    }
    if (!answer) {
        throw new Error('Сначала укажите ответ.')
    }
    const actions = getPreviewActions()
    const current = currentItem(response)
    return { ...current, action: actions.attempt, answer }
}

export function savesOnMove(state) {
    return !state.answer_locked && (state.question?.max_attempts ?? 1) === 1
}

function missingAnswers(state, answer, last) {
    const flags = state.section_answered
    const empty = flags.filter(value => !value)
    const missing = last
        ? state.questions_count - state.answered_count
        : empty.length
    // При отдельной отправке null оставляет последний принятый ответ.
    if (!savesOnMove(state)) {
        return missing
    }
    const before = flags[state.position - 1] ? 1 : 0
    return missing + before - (answer ? 1 : 0)
}

function getFinishLabel(state, assignment) {
    if (state.section_number !== state.sections_count) {
        return 'Завершить раздел'
    }

    return assignment?.attempt_limit > 1 ? 'Завершить попытку' : 'Завершить тест'
}

export function getTransition(response, input, position, discard = false) {
    const { state } = response
    const actions = getPreviewActions()
    const current = currentItem(response)
    const answer = savesOnMove(state) ? input : null
    const last = state.section_number === state.sections_count
    const end = last
        ? { action: actions.finish }
        : { action: actions.move, next_section: true }
    const target = position ? { action: actions.move, position } : end
    const body = { ...current, ...target, answer }
    const count = position ? 0 : missingAnswers(state, answer, last)
    if (!count && !discard) {
        return { body }
    }

    const finish = getFinishLabel(state, response.assignment)
    const confirm = position ? 'Перейти' : finish
    const title = position ? 'Перейти без отправки ответа?' : finish + '?'
    const warning = discard
        ? 'Неотправленные изменения ответа будут потеряны.'
        : ''
    const skipped = count
        ? 'Вопросов без ответа — ' + count + '. Вернуться к ним будет нельзя.'
        : ''
    const message = warning && skipped
        ? warning + ' ' + skipped
        : warning || skipped
    return { body, prompt: { title, message, confirm } }
}

function getModes() {
    return { free: 'free', sequential: 'sequential' }
}

export function getNavigation(state, input, assignment) {
    const { navigation, position, section_answered: flags } = state
    const { allow_skip, allow_back, mode } = navigation
    const modes = getModes()
    const expired = state.section_expired ?? []
    const save = savesOnMove(state)
    const answered = save ? input : flags[position - 1]
    const canAdvance = answered || Boolean(state.time_expired)
    const canSkip = allow_skip && (save || !canAdvance)
    const label = getFinishLabel(state, assignment)
    const back = allow_back && position > 1 ? position - 1 : null
    const next = position < flags.length ? position + 1 : null
    const blocked = !allow_skip && !canAdvance
    const firstGap = flags.findIndex((value, i) => {
        return !value && !expired[i] && i + 1 !== position
    })
    const limit = allow_skip || firstGap < 0 ? flags.length : firstGap + 1
    const canFinish = allow_skip || firstGap < 0
    const free = mode === modes.free
    const showMap = navigation.show_question_map ?? free
    const positions = free || showMap ? flags.map((value, index) => {
        const number = index + 1
        const current = number === position
        const forbidden = number < position && !allow_back || number > limit
        const disabled = !free || current || blocked || forbidden
        const timedOut = expired[index]
        return { number, current, disabled, answered: value, timedOut }
    }) : []
    return {
        back, next, blocked, canSkip, canAdvance, canFinish, label,
        positions, showMap
    }
}

// API выдаёт срок только текущей позиции, но истечение любого срока
// в разделе меняет state_version. Первым держим ближайший из остальных.
export function getOtherDeadlines(previous, response) {
    const { state } = response
    if (!previous?.state || !state || !isSameAttempt(previous, response) ||
        previous.state.section_number !== state.section_number) {
        return []
    }

    const { position, time_expired } = previous.state
    const deadline = previous.question_deadline
    const known = previous.otherDeadlines ?? []
    const timers = deadline && !time_expired
        ? [...known, { position, deadline }]
        : known
    const active = timers.filter(timer => timer.position !== state.position &&
        !state.section_expired?.[timer.position - 1])
    return active.sort((a, b) => Date.parse(a.deadline) - Date.parse(b.deadline))
}

// server_time получен между отправкой запроса и чтением ответа. До
// первой сверки берём самое раннее возможное начало, чтобы задержка
// доставки start не продлила время ввода даже на часть лимита.
export function getTimerOrigin(previous, response, sentAt, receivedAt) {
    const { next_attempt_at, start_before } = response.assignment ?? {}
    if (!response.state && !next_attempt_at && !start_before) {
        return receivedAt
    }

    if (!isSameAttempt(previous, response) ||
        !Number.isFinite(previous.timerOrigin)) {
        const prepared = sentAt + (response.preparationMs ?? 0)
        return Math.min(receivedAt, prepared)
    }

    // Уточняем начало по каждому ответу, включая state той же версии.
    // Если подготовка снимка заняла часть интервала, новый server_time
    // не мог наступить раньше отправки текущего запроса.
    const before = Date.parse(previous.server_time)
    const elapsed = Date.parse(response.server_time) - before
    const earliest = Math.max(sentAt, previous.timerOrigin + elapsed)
    return Math.min(receivedAt, earliest)
}

export function getRemaining(response, elapsed) {
    const now = Date.parse(response.server_time) + elapsed
    function remaining(deadline) {
        if (!deadline) {
            return null
        }
        const difference = Date.parse(deadline) - now
        const seconds = Math.ceil(difference / 1000)
        return Math.max(0, seconds)
    }
    if (response.assignment?.next_attempt_at) {
        const wait = remaining(response.assignment.next_attempt_at)
        return { wait, expired: wait === 0 }
    }
    const test = remaining(response.test_deadline)
    const section = remaining(response.section_deadline)
    const question = remaining(response.question_deadline)
    // Сервер возвращает прежний срок и после блокировки вопроса.
    const due = question === 0 && !response.state?.time_expired
    const other = remaining(response.otherDeadlines?.[0]?.deadline)
    const expired = test === 0 || section === 0 || due || other === 0
    return { test, section, question, expired }
}

function digits(number) {
    const text = String(number)
    return text.padStart(2, '0')
}

export function formatTime(seconds) {
    if (seconds == null) {
        return ''
    }
    const hours = Math.floor(seconds / 3600)
    const minutes = Math.floor(seconds / 60)
    const prefix = hours ? hours + ':' : ''
    return prefix + digits(minutes % 60) + ':' + digits(seconds % 60)
}
