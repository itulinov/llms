import { structureApi } from '../structure-api.js'
import { getTestBody } from './helpers.js'
import {
    checkTestResponse,
    checkTestWrite,
    isTestUUID
} from './testResponse.js'

export async function readTest(id, signal) {
    signal.throwIfAborted()
    if (!isTestUUID(id)) {
        throw new Error('Некорректный идентификатор теста.')
    }
    const record = await structureApi('tests/' + id, 'GET', undefined, signal)
    signal.throwIfAborted()
    checkTestResponse(record, id)
    return record
}

async function resolveConflict(id, minimum, ask, signal) {
    const reload = await ask({
        title: 'Тест был изменён другим пользователем',
        message: 'Ваши изменения не сохранены. Загрузка актуальной версии ' +
            'заменит их данными с сервера.',
        cancel: 'Вернуться к редактированию',
        confirm: 'Загрузить актуальную версию'
    })
    if (!reload) {
        return {}
    }

    const record = await readTest(id, signal)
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
        return resolveConflict(id, record.revision, ask, signal)
    }
    return { record, written: false, keepDraft: true }
}

async function writeTest({ saved, card, ask }, signal) {
    const body = getTestBody(card, saved)
    const method = saved.id ? 'PUT' : 'POST'
    const path = saved.id ? 'tests/' + saved.id : 'tests'
    const headers = saved.id ? undefined : { 'Idempotency-Key': saved.createKey }
    try {
        const record = await structureApi(path, method, body, signal, headers)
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
            return resolveConflict(saved.id, saved.revision + 1, ask, signal)
        }
        throw problem
    }
}

// У каждого экземпляра карточки свой сигнал. Блокируем повторный submit
// синхронно, в том числе пока пользователь принимает решение о перезагрузке.
export function createTestRequests() {
    const controller = new AbortController()
    const { signal } = controller
    let saving = false

    async function save(params) {
        if (saving || signal.aborted || !params.saved) {
            return false
        }
        saving = true
        params.onBusy(true)
        try {
            const result = await writeTest(params, signal)
            if (signal.aborted || !result.record) {
                return false
            }
            params.onSaved(result)
            return result.written
        } catch (problem) {
            if (!signal.aborted) {
                params.onError(problem)
            }
            return false
        } finally {
            saving = false
            if (!signal.aborted) {
                params.onBusy(false)
            }
        }
    }

    return { signal, save, abort: () => controller.abort() }
}
