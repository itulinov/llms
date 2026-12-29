import { structureApi } from '../structure-api.js'
import { parseTestJSON } from './numbers.js'
import { checkPreviewResult, checkPreviewStart } from './testResponse.js'

export function getPreviewActions() {
    return {
        attempt: 'attempt',
        move: 'move',
        finish: 'finish',
        state: 'state'
    }
}

// Проверяем состояние до замены локального ответа. После истечения времени
// сервер может вернуть другой раздел или сразу результат.
function checkResponse(data, previous, session) {
    const version = data?.state_version
    const time = Date.parse(data?.server_time)
    if (data?.preview_id !== previous.preview_id ||
        !Number.isSafeInteger(version) || version < previous.state_version ||
        !Number.isFinite(time)) {
        throw new Error('Получено неверное состояние предпросмотра.')
    }
    if ('state' in data) {
        checkPreviewStart(data, session.record, session.questions)
        return
    }
    checkPreviewResult(data.result)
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

export async function submitPreview(session, previous, body) {
    const { path, signal } = session
    const actions = getPreviewActions()
    try {
        const options = { parse: parseTestJSON }
        const data = await structureApi(path, 'POST', body, signal, options)
        signal.throwIfAborted()
        checkResponse(data, previous, session)
        const accepted = body.action !== actions.attempt ||
            data.state?.question.item_id === body.item_id &&
            data.state.attempts_used === previous.state.attempts_used + 1
        if (accepted && data.state_version > previous.state_version) {
            return data
        }
    } catch (problem) {
        signal.throwIfAborted()
        if (problem.status < 500 && problem.status !== 409) {
            throw problem
        }
    }
    // После обрыва или конфликта сверяем состояние без повторной отправки.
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

    const finish = last ? 'Завершить тест' : 'Завершить раздел'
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

export function getNavigation(state, input) {
    const { navigation, position, section_answered: flags } = state
    const { allow_skip, allow_back, mode } = navigation
    const modes = getModes()
    const expired = state.section_expired ?? []
    const save = savesOnMove(state)
    const answered = save ? input : flags[position - 1]
    const canAdvance = answered || Boolean(state.time_expired)
    const canSkip = allow_skip && (save || !canAdvance)
    const last = state.section_number === state.sections_count
    const label = last ? 'Завершить тест' : 'Завершить раздел'
    const back = allow_back && position > 1 ? position - 1 : null
    const next = position < flags.length ? position + 1 : null
    const blocked = !allow_skip && !canAdvance
    const firstGap = flags.findIndex((value, i) => {
        return !value && !expired[i] && i + 1 !== position
    })
    const limit = allow_skip || firstGap < 0 ? flags.length : firstGap + 1
    const canFinish = allow_skip || firstGap < 0
    const positions = mode === modes.free ? flags.map((value, index) => {
        const number = index + 1
        const current = number === position
        const forbidden = number < position && !allow_back || number > limit
        const disabled = current || blocked || forbidden
        const timedOut = expired[index]
        return { number, current, disabled, answered: value, timedOut }
    }) : []
    return {
        back, next, blocked, canSkip, canAdvance, canFinish, label, positions
    }
}

// API выдаёт срок только текущей позиции, но истечение любого срока
// в разделе меняет state_version. Первым держим ближайший из остальных.
export function getOtherDeadlines(previous, response) {
    const { state } = response
    if (!previous?.state || !state ||
        previous.preview_id !== response.preview_id ||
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

// Запоздалый state после обрыва не продлевает срок даже при прежней версии.
// Сверяем часы заново, если сервер не подтвердил уже наступивший при
// отправке запроса тайм-аут. Иначе тот же срок запустит ещё один запрос.
export function getTimerOrigin(previous, response, sentAt, receivedAt) {
    if (!response.state) {
        return receivedAt
    }

    // Время подготовки снимка не входит в лимит. Используем самый ранний
    // возможный старт только для немедленной сверки state, если за время
    // запроса уже мог истечь срок вопроса, раздела или теста.
    if (!previous?.state) {
        const earliest = getRemaining(response, receivedAt - sentAt)
        return earliest.expired ? sentAt : receivedAt
    }

    const sameVersion = previous.state_version === response.state_version
    const beforeRequest = getRemaining(previous, sentAt - previous.timerOrigin)
    if (beforeRequest.expired && sameVersion) {
        return receivedAt
    }

    const before = Date.parse(previous.server_time)
    const elapsed = Date.parse(response.server_time) - before
    return Math.min(receivedAt, previous.timerOrigin + elapsed)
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
