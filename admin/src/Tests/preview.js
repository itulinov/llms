import { structureApi } from '../structure-api.js'
import { parseTestJSON } from './numbers.js'
import { checkPreviewStart } from './testResponse.js'

export function getPreviewActions() {
    return { move: 'move', finish: 'finish', state: 'state' }
}

// Проверяем состояние до замены локального ответа. После истечения времени
// сервер может вернуть другой раздел или сразу результат.
function checkResponse(data, previous, record) {
    const version = data?.state_version
    const time = Date.parse(data?.server_time)
    if (data?.preview_id !== previous.preview_id ||
        !Number.isSafeInteger(version) || version < previous.state_version ||
        !Number.isFinite(time)) {
        throw new Error('Получено неверное состояние предпросмотра.')
    }
    if (data.state) {
        checkPreviewStart(data, record)
        return
    }
    if (typeof data.result?.completion_message !== 'string') {
        throw new Error('Не удалось прочитать результат предпросмотра.')
    }
}

export async function readPreview(session, previous) {
    const { path, signal, record } = session
    const actions = getPreviewActions()
    const body = { action: actions.state, preview_id: previous.preview_id }
    const options = { parse: parseTestJSON }
    const data = await structureApi(path, 'POST', body, signal, options)
    signal.throwIfAborted()
    checkResponse(data, previous, record)
    return data
}

export async function submitPreview(session, previous, body) {
    const { path, signal, record } = session
    try {
        const options = { parse: parseTestJSON }
        const data = await structureApi(path, 'POST', body, signal, options)
        signal.throwIfAborted()
        checkResponse(data, previous, record)
        if (data.state_version > previous.state_version) {
            return data
        }
    } catch (problem) {
        signal.throwIfAborted()
        if (problem.status < 500 && problem.status !== 409) {
            throw problem
        }
    }
    // Не повторяем переход после обрыва связи или конфликта с таймером.
    return readPreview(session, previous)
}

export function getTransition(response, answer, position) {
    const { preview_id, state_version, state } = response
    const item_id = state.question.item_id
    const current = { preview_id, state_version, item_id, answer }
    const actions = getPreviewActions()
    if (position) {
        const body = { ...current, action: actions.move, position }
        return { body }
    }

    const last = state.section_number === state.sections_count
    const body = last
        ? { ...current, action: actions.finish }
        : { ...current, action: actions.move, next_section: true }
    const flags = state.section_answered
    const empty = flags.filter(value => !value)
    const missing = last
        ? state.questions_count - state.answered_count
        : empty.length
    const before = flags[state.position - 1] ? 1 : 0
    const count = missing + before - (answer ? 1 : 0)
    if (!count) {
        return { body }
    }

    const confirm = last ? 'Завершить тест' : 'Завершить раздел'
    const title = confirm + '?'
    const message = 'Вопросов без ответа — ' + count +
        '. Вернуться к ним будет нельзя.'
    return { body, prompt: { title, message, confirm } }
}

function getModes() {
    return { free: 'free', sequential: 'sequential' }
}

export function getNavigation(state, answered) {
    const { navigation, position, section_answered: flags } = state
    const { allow_skip, allow_back, mode } = navigation
    const modes = getModes()
    const last = state.section_number === state.sections_count
    const label = last ? 'Завершить тест' : 'Завершить раздел'
    const back = allow_back && position > 1 ? position - 1 : null
    const next = position < flags.length ? position + 1 : null
    const blocked = !allow_skip && !answered
    const firstGap = flags.findIndex((value, i) => !value && i + 1 !== position)
    const limit = allow_skip || firstGap < 0 ? flags.length : firstGap + 1
    const canFinish = allow_skip || firstGap < 0
    const positions = mode === modes.free ? flags.map((value, index) => {
        const number = index + 1
        const current = number === position
        const forbidden = number < position && !allow_back || number > limit
        const disabled = current || blocked || forbidden
        return { number, current, disabled, answered: value }
    }) : []
    return { back, next, blocked, allow_skip, canFinish, label, positions }
}

// Отсчитываем от серверного времени монотонным таймером браузера.
// Даже если показ таймера выключен, на границе запрашиваем state.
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
    const expired = test === 0 || section === 0
    return { test, section, expired }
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
