import { structureApi } from '../structure-api.js'
import { readQuestion } from '../Questions/questionSave.js'
import { getTestBody, getTestQuestions } from './helpers.js'
import { parseTestJSON } from './numbers.js'
import { getChangedQuestions } from './structure.js'
import {
    checkTestResponse,
    checkTestWrite,
    isTestUUID
} from './testResponse.js'

export async function readTest(id, signal, previous) {
    signal.throwIfAborted()
    if (!isTestUUID(id)) {
        throw new Error('Некорректный идентификатор теста.')
    }
    const path = 'tests/' + id
    const options = { parse: parseTestJSON }
    const record = await structureApi(path, 'GET', undefined, signal, options)
    signal.throwIfAborted()
    checkTestResponse(record, id, previous)
    return record
}

export async function readRelatedQuestions(saved, item, signal) {
    const id = item.question_id
    // При обмене вопрос остаётся в тесте под другим UUID размещения.
    const items = saved.sections.flatMap(section => section.items)
    const placed = items.some(row => row.id === item.id) &&
        items.some(row => row.question_id === id)
    if (saved.id && placed) {
        const record = await readTest(saved.id, signal, saved)
        const questions = getTestQuestions(record)
        if (questions[id]) {
            return { record, questions }
        }
    }

    // Новый вопрос ещё не входит в сохранённый состав либо его уже удалили.
    // Из карточки банка берём только открытые для конструктора поля.
    const record = await readQuestion(id, signal)
    const { code, title, type, status, revision, default_points } = record
    const default_max_answer_attempts = record.data.settings.max_attempts ?? 1
    const question = {
        id, code, title, type, status, revision, default_points,
        default_max_answer_attempts
    }
    return { questions: { [id]: question } }
}

export function getReloadPrompt() {
    return {
        title: 'Тест был изменён другим пользователем',
        message: 'Загрузка актуальной версии заменит содержимое карточки ' +
            'данными с сервера.',
        cancel: 'Вернуться к редактированию',
        confirm: 'Загрузить актуальную версию'
    }
}

export async function resolveConflict(saved, minimum, ask, signal) {
    const prompt = getReloadPrompt()
    const reload = await ask(prompt)
    if (!reload) {
        return {}
    }

    const record = await readTest(saved.id, signal, saved)
    if (record.revision < minimum) {
        throw new Error('Получена устаревшая редакция теста.')
    }
    return { record, written: false }
}

async function recoverCreation(problem, ask, signal) {
    const id = problem.details?.id
    if (problem.code !== 'test_creation_conflict' || !isTestUUID(id)) {
        throw problem
    }

    const record = await readTest(id, signal)
    // Вставки дочерних строк повышают редакцию даже в первом POST.
    // Более позднее добавление строк отличаем по времени транзакции.
    const first = 1 + record.sections_count + record.questions_count
    if (record.revision !== first || record.created_at !== record.updated_at) {
        return resolveConflict(record, record.revision, ask, signal)
    }
    return { record, written: false, keepDraft: true }
}

async function writeTest({ saved, card, ask }, signal) {
    const body = getTestBody(card, saved)
    const method = saved.id ? 'PUT' : 'POST'
    const path = saved.id ? 'tests/' + saved.id : 'tests'
    const headers = saved.id ? undefined : { 'Idempotency-Key': saved.createKey }
    try {
        const options = { headers, parse: parseTestJSON }
        const record = await structureApi(path, method, body, signal, options)
        signal.throwIfAborted()
        checkTestWrite(record, saved.id, body)
        return { record, written: true }
    } catch (problem) {
        signal.throwIfAborted()
        if (problem.status !== 409) {
            throw problem
        }
        if (!saved.id) {
            return recoverCreation(problem, ask, signal)
        }
        if (problem.code === 'test_revision_conflict') {
            return resolveConflict(saved, saved.revision + 1, ask, signal)
        }
        throw problem
    }
}

// Только подтверждённая запись даёт редакцию для следующего действия.
// Восстановление после POST и перезагрузка обновляют лишь саму карточку.
export async function saveTest(params, signal) {
    const result = await writeTest(params, signal)
    if (signal.aborted || !result.record) {
        return null
    }
    const changed = result.written
        ? getChangedQuestions(result.record, params.questions)
        : []
    params.onSaved(result, changed)
    if (!result.written) {
        return null
    }
    return { record: result.record, changed }
}

async function saveCard(params, signal) {
    const result = await saveTest(params, signal)
    if (!result || signal.aborted) {
        return false
    }
    if (params.closing && result.changed.length) {
        const names = result.changed.join('\n')
        const close = await params.ask({
            title: 'Изменились связанные вопросы',
            message: 'Тест сохранён. Проверьте обновлённые вопросы.\n\n' + names,
            cancel: 'Остаться в карточке',
            confirm: 'Закрыть карточку'
        })
        return close && !signal.aborted
    }
    return true
}

// Один сигнал и одна блокировка на всю цепочку действий карточки,
// включая диалоги между записью и отправкой следующего запроса.
export function createTestRequests() {
    const controller = new AbortController()
    const { signal } = controller
    let running = false

    async function run(params, operation) {
        if (running || signal.aborted || !params.saved) {
            return false
        }
        running = true
        params.onBusy(true)
        try {
            return await operation(params, signal)
        } catch (problem) {
            if (!signal.aborted) {
                params.onError(problem)
            }
            return false
        } finally {
            running = false
            if (!signal.aborted) {
                params.onBusy(false)
            }
        }
    }

    const save = params => run(params, saveCard)
    return { signal, run, save, abort: () => controller.abort() }
}
