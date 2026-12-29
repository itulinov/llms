import { structureApi } from '../structure-api.js'
import { checkQuestionResponse, getQuestionBody } from './helpers.js'

export async function readQuestion(id, signal) {
    const record = await structureApi('questions/' + id, 'GET', undefined, signal)
    signal.throwIfAborted()
    checkQuestionResponse(record, id)
    return record
}

function getStatusDialog(status, count) {
    const archive = status === 'archive'
    const title = archive ? 'Архивирование вопроса' : 'Перевод вопроса в черновик'
    const confirm = archive ? 'Архивировать' : 'Перевести в черновик'
    const singular = count % 10 === 1 && count % 100 !== 11
    const tests = singular ? ' тесте' : ' тестах'
    const warning = archive
        ? 'После архивирования публикация новых версий этих тестов будет ' +
            'недоступна до замены или восстановления вопроса.'
        : 'После перевода в черновик публикация новых версий этих тестов ' +
            'будет недоступна до активации или замены вопроса.'
    const message = 'Вопрос используется в ' + count + tests + '.\n\n' +
        warning + '\n\nСуществующие публикации и назначения сохранятся.'
    return { title, message, confirm }
}

async function resolveRevisionConflict(id, ask, signal) {
    const reload = await ask({
        title: 'Вопрос был изменён другим пользователем',
        message: 'Ваши изменения не сохранены.\n\nЗагрузите актуальную версию ' +
            'вопроса или вернитесь к редактированию.',
        cancel: 'Вернуться к редактированию',
        confirm: 'Загрузить актуальную версию'
    })
    if (!reload) {
        return {}
    }

    const record = await readQuestion(id, signal)
    return { record, written: false }
}

async function recoverCreation(problem, signal, ask) {
    const id = problem.details?.id
    const uuid = /^[a-f\d]{8}-[a-f\d]{4}-[a-f\d]{4}-[a-f\d]{4}-[a-f\d]{12}$/i
    if (problem.code !== 'question_creation_conflict' ||
        typeof id !== 'string' || !uuid.test(id)) {
        throw problem
    }

    // Ответ первого POST потерян. Не подменяем правки, сделанные после него.
    const record = await readQuestion(id, signal)
    if (record.revision !== 1) {
        return resolveRevisionConflict(id, ask, signal)
    }
    return { record, written: false, keepDraft: true }
}

// Один вызов save ждёт всех решений. RecordCard закроется только после записи.
export async function saveQuestion({ saved, card, signal, ask }) {
    const body = getQuestionBody(card, saved)
    const path = saved.id ? 'questions/' + saved.id : 'questions'
    const method = saved.id ? 'PUT' : 'POST'
    const headers = saved.id ? undefined : { 'Idempotency-Key': saved.createKey }
    const leavingActive = saved.id && saved.status === 'active' &&
        (card.status === 'archive' || card.status === 'draft')
    let count = leavingActive ? saved.tests_count : 0

    while (true) {
        if (count > 0) {
            const dialog = getStatusDialog(card.status, count)
            const confirmed = await ask(dialog)
            if (!confirmed) {
                return { restoreStatus: true }
            }
            body.confirmation = { tests_count: count }
        }

        signal.throwIfAborted()
        try {
            const options = { headers }
            const record = await structureApi(path, method, body, signal, options)
            signal.throwIfAborted()
            checkQuestionResponse(record, saved.id)
            if (record.type !== body.type ||
                record.data.schema_version !== body.data.schema_version) {
                throw new Error('Сервер вернул другой тип или версию вопроса.')
            }
            return { record, written: true }
        } catch (problem) {
            signal.throwIfAborted()
            if (problem.status !== 409) {
                throw problem
            }
            if (!saved.id) {
                return recoverCreation(problem, signal, ask)
            }
            if (problem.code === 'question_revision_conflict') {
                return resolveRevisionConflict(saved.id, ask, signal)
            }

            const current = problem.details?.tests_count
            const validCount = Number.isSafeInteger(current) && current > 0
            if (problem.code !== 'question_status_confirmation_required' ||
                !leavingActive || !validCount) {
                throw problem
            }
            count = current
        }
    }
}
