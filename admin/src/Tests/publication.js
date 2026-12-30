import { newAnswerId as newUUID } from '../Questions/answers.js'
import { structureApi } from '../structure-api.js'
import { parseTestJSON } from './numbers.js'
import { getMissingNameError } from './TestCard/helpers.js'
import { getPlacementField, getQuestionRevisions } from './structure.js'
import {
    checkPreviewStart,
    checkPublication,
    checkVersionDetails,
    checkVersionPage
} from './testResponse.js'
import {
    getReloadPrompt,
    readTest,
    resolveConflict,
    saveTest
} from './testSave.js'

export function getTestActions() {
    return { publish: 'publish', preview: 'preview' }
}

function getSavePromptByAction(action) {
    const actions = getTestActions()
    const title = action === actions.publish
        ? 'Сохранить изменения перед публикацией?'
        : 'Сохранить изменения перед предпросмотром?'
    return {
        title,
        message: 'Будут сохранены изменения на всех вкладках теста.',
        confirm: 'Сохранить и продолжить'
    }
}

function getPublicationPrompt(record, questions) {
    const version = (record.published_version ?? 0) + 1
    const title = 'Опубликовать версию ' + version + '?'
    const sameTest = record.published_version && !record.has_unpublished_changes
    const current = getQuestionRevisions(record)
    const unchanged = sameTest && !record.has_changed_questions &&
        current.every((row, i) => row.revision === questions[i].revision)
    const hint = unchanged
        ? '\nИзменений с последней публикации нет.'
        : ''
    const message = 'Тест «' + record.name + '». Сохранённая редакция ' +
        record.revision + '. Вопросов — ' + questions.length + '.' + hint
    return { title, message, confirm: 'Опубликовать' }
}

async function prepareAction(params, signal) {
    const { saved, dirty, action, ask, questions } = params
    if (saved.id && !dirty) {
        const revisions = getQuestionRevisions(saved, questions)
        return { record: saved, revisions }
    }

    const prompt = getSavePromptByAction(action)
    const accepted = await ask(prompt)
    if (!accepted || signal.aborted) {
        return null
    }
    const issue = getMissingNameError(params.card)
    if (issue) {
        throw issue
    }
    const result = await saveTest(params, signal)
    if (!result || signal.aborted || result.changed.length) {
        return null
    }
    // Не читаем saved и questions из рендера до записи.
    const { record } = result
    const revisions = getQuestionRevisions(record)
    return { record, revisions }
}

// После обрыва или нечитаемого ответа повтор с теми же параметрами должен
// получить результат прежней операции, даже если на сервере уже есть версия.
function createVersionRequest() {
    let pending

    return async function send({ path, body, record, source }, signal) {
        const signature = path + JSON.stringify(body)
        if (pending?.signature !== signature) {
            const key = newUUID()
            pending = { signature, key }
        }
        const headers = { 'Idempotency-Key': pending.key }
        try {
            const options = { headers }
            const result = await structureApi(path, 'POST', body, signal, options)
            signal.throwIfAborted()
            checkPublication(result, record, source)
            pending = null
            return result
        } catch (problem) {
            if (problem.status >= 400 && problem.status < 500) {
                pending = null
            }
            throw problem
        }
    }
}

export function createPublisher() {
    const send = createVersionRequest()
    return function publish(record, revisions, signal) {
        const path = 'tests/' + record.id + '/publish'
        const body = {
            revision: record.revision,
            question_revisions: revisions,
            expected_published_version: record.published_version
        }
        return send({ path, body, record }, signal)
    }
}

export function createRestorer() {
    const send = createVersionRequest()
    return function restore(record, source, signal) {
        const path = 'tests/' + record.id + '/versions/' + source.version +
            '/restore'
        const body = { expected_published_version: record.published_version }
        return send({ path, body, record, source }, signal)
    }
}

function publicationState(record) {
    return {
        published_version: record.published_version,
        published_at: record.published_at,
        has_unpublished_changes: record.has_unpublished_changes,
        has_changed_questions: record.has_changed_questions,
        changed_questions_count: record.changed_questions_count,
        has_archived_questions: record.has_archived_questions,
        can_publish: record.can_publish
    }
}

export function getVersionPageInfo(page, path, offset) {
    checkVersionPage(page, path, offset)
    return publicationState(page)
}

export async function readVersion(row, signal) {
    const path = 'tests/' + row.test_id + '/versions/' + row.version
    const options = { parse: parseTestJSON }
    const record = await structureApi(path, 'GET', undefined, signal, options)
    signal.throwIfAborted()
    checkVersionDetails(record, row)
    return record
}

function refreshVersion(params, record, latest, message) {
    if (latest.revision === record.revision) {
        params.onRefresh(latest, message)
        return
    }

    // У черновика остаётся исходная редакция для проверки при следующем PUT.
    const state = publicationState(latest)
    const warning = 'Конструктор изменён другим администратором. ' +
        'В карточке осталась редакция ' + record.revision +
        '. Обновите сведения о тесте.'
    const notice = message ? message + '. ' + warning : warning
    params.onRefresh({ ...record, ...state }, notice)
}

async function updatePublication(params, record, publication, signal) {
    const source = params.source
    const message = source
        ? 'Создана версия ' + publication.version + ' на основе версии ' +
            source.version
        : 'Опубликована версия ' + publication.version
    const published = {
        ...record,
        published_version: publication.version,
        published_at: publication.published_at
    }
    if (!source) {
        published.has_unpublished_changes = false
        published.has_changed_questions = false
        published.changed_questions_count = 0
    }
    // При повторе запроса опубликованная версия может быть уже не последней.
    // Ошибка дополнительного чтения не отменяет подтверждённую публикацию.
    try {
        const latest = await readTest(record.id, signal, record)
        if (latest.revision >= record.revision &&
            latest.published_version >= publication.version) {
            refreshVersion(params, record, latest, message)
            return
        }
    } catch (problem) {
        signal.throwIfAborted()
        if (problem.status === 401 || problem.status === 403) {
            params.onRefresh(published, message)
            throw problem
        }
    }
    params.onRefresh(published, message + '. Обновите сведения о тесте.')
}

export async function runRestore(params, signal) {
    const { saved, source, ask, restore } = params
    if (source.test_id !== saved.id || source.is_latest ||
        !(source.version < saved.published_version)) {
        throw new Error('Выберите предыдущую версию этого теста.')
    }
    const number = saved.published_version + 1
    const title = 'Восстановить версию ' + source.version + '?'
    const message = 'Будет создана версия ' + number + ' на основе версии ' +
        source.version + '. Текущий конструктор и ранее назначенные тесты ' +
        'останутся без изменений.'
    const accepted = await ask({ title, message, confirm: 'Восстановить' })
    if (!accepted || signal.aborted) {
        return false
    }
    try {
        const result = await restore(saved, source, signal)
        await updatePublication(params, saved, result, signal)
        return true
    } catch (problem) {
        signal.throwIfAborted()
        const conflicts = getConflicts()
        if (problem.status !== 409 || (problem.code !== conflicts.version &&
            problem.code !== conflicts.operation)) {
            throw problem
        }
        const latest = await readTest(saved.id, signal, saved)
        if (latest.revision < saved.revision ||
            latest.published_version < saved.published_version) {
            throw new Error('Получена устаревшая редакция теста.')
        }
        const warning = latest.revision > saved.revision
            ? ' Конструктор изменён другим администратором.'
            : ''
        refreshVersion(params, saved, latest, '')
        throw new Error(problem.message + warning)
    }
}

// Прокси может убрать Server-Timing или добавить собственные метрики.
function parsePreviewStart(text, headers) {
    const data = JSON.parse(text)
    const timing = headers.get('Server-Timing') ?? ''
    const metric = /(?:^|,)\s*preview;dur=(\d+)\s*(?:,|$)/.exec(timing)
    const preparationMs = Number(metric?.[1])
    if (!Number.isSafeInteger(preparationMs)) {
        return data
    }

    return { ...data, preparationMs }
}

function openPreview(params, record, revisions, signal) {
    const { questions } = params
    const path = 'tests/' + record.id + '/preview'
    const body = {
        action: 'start',
        revision: record.revision,
        question_revisions: revisions
    }
    // Время начинает идти только после чтения инструкции и нажатия «Начать».
    async function start() {
        const options = { parse: parsePreviewStart }
        const result = await structureApi(path, 'POST', body, signal, options)
        signal.throwIfAborted()
        checkPreviewStart(result, record, questions)
        return result
    }

    return params.onPreview({ record, questions, path, signal, start })
}

function getConflicts() {
    return {
        revision: 'test_revision_conflict',
        questions: 'test_question_revision_conflict',
        version: 'test_published_version_conflict',
        operation: 'test_publication_conflict',
        preview: 'test_preview_state_conflict'
    }
}

// Пока диалог открыт, таймер может изменить номер состояния на сервере.
// В этом случае повторяем закрытие только после получения новой версии.
export async function closePreview(result, path, signal) {
    signal.throwIfAborted()
    const { preview_id, state_version } = result
    const body = { action: 'close', preview_id, state_version }
    const conflicts = getConflicts()
    try {
        await structureApi(path, 'POST', body, signal)
    } catch (problem) {
        if (problem.status === 410) {
            return
        }
        if (problem.code !== conflicts.preview) {
            throw problem
        }
        const request = { action: 'state', preview_id }
        const latest = await structureApi(path, 'POST', request, signal)
        signal.throwIfAborted()
        if (latest?.preview_id !== preview_id ||
            !Number.isSafeInteger(latest.state_version) ||
            latest.state_version <= state_version) {
            throw problem
        }
        body.state_version = latest.state_version
        await structureApi(path, 'POST', body, signal)
    }
}

function getQuestionError(record, problem) {
    const details = problem.details
    const changes = details?.changed_questions
    const changed = Array.isArray(changes) && changes.length
    const id = details?.question_id ?? changes?.[0]?.question_id
    const field = id && getPlacementField(record, id)
    if (!field && !changed) {
        return problem
    }
    const names = changed ? changes.map(row => row.title || row.question_id) : []
    const list = names.join(', ')
    const message = changed
        ? 'Изменились вопросы — ' + list + '. Проверьте их и повторите действие.'
        : problem.message
    return { message, field: field || problem.field }
}

async function handleConflict(params, record, problem, signal) {
    const conflicts = getConflicts()
    const { code } = problem
    if (code === conflicts.revision) {
        const minimum = record.revision + 1
        const { ask } = params
        const result = await resolveConflict(record, minimum, ask, signal)
        if (result.record && !signal.aborted) {
            params.onSaved(result, [])
        }
        return
    }

    if (code === conflicts.questions || code === conflicts.version ||
        code === conflicts.operation) {
        const latest = await readTest(record.id, signal, record)
        if (latest.revision > record.revision) {
            const prompt = getReloadPrompt()
            const accepted = await params.ask(prompt)
            if (accepted && !signal.aborted) {
                params.onSaved({ record: latest, written: false }, [])
            }
            return
        }
        if (latest.revision < record.revision) {
            throw new Error('Получена устаревшая редакция теста.')
        }
        params.onRefresh(latest, '')
    }
    const issue = getQuestionError(record, problem)
    throw issue
}

export async function runTestAction(params, signal) {
    const prepared = await prepareAction(params, signal)
    if (!prepared || signal.aborted) {
        return false
    }
    const { record, revisions } = prepared
    const actions = getTestActions()
    try {
        if (params.action === actions.preview) {
            await openPreview(params, record, revisions, signal)
            return true
        }
        if (params.action !== actions.publish) {
            throw new Error('Неизвестное действие с тестом.')
        }

        const prompt = getPublicationPrompt(record, revisions)
        const accepted = await params.ask(prompt)
        if (!accepted || signal.aborted) {
            return false
        }
        const result = await params.publish(record, revisions, signal)
        await updatePublication(params, record, result, signal)
        return true
    } catch (problem) {
        signal.throwIfAborted()
        if (problem.status === 409) {
            await handleConflict(params, record, problem, signal)
            return false
        }
        if (problem.status === 400) {
            const issue = getQuestionError(record, problem)
            throw issue
        }
        throw problem
    }
}
