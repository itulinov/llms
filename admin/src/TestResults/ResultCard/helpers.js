import { displayTime } from '../../TestAssignments/AssignmentCard/helpers.js'
import { getTestNumberText } from '../../Tests/numbers.js'
import { getResultPages, getResultValueByField } from '../helpers.js'

export function getCardSections() {
    return {
        attempts: 'Попытки прохождения',
        sections: 'Результаты разделов',
        protocol: 'Протокол ответов',
        history: 'История изменений'
    }
}

export function getRequestByPage(model) {
    const { page, attempts, selected, questions } = model
    const pages = getResultPages()
    const loading = model.busy && !model.refreshing
    if (!model.saved || !model.confirming && (loading || model.error)) {
        return {
            error: model.error, retry: model.reload,
            status: 'Загрузка результата…'
        }
    }

    if (page === pages.attempts) {
        return { ...attempts, status: 'Загрузка истории попыток…' }
    }

    if (page === pages.protocol && selected.data) {
        return { ...questions, keepPanel: true, status: 'Загрузка протокола…' }
    }

    if (page === pages.sections || page === pages.protocol) {
        return { ...selected, status: 'Загрузка результатов разделов…' }
    }

    return { data: model.saved }
}

export function getAttemptTitle(row) {
    const mark = row.is_credited ? ' · Засчитана' : ''
    return 'Попытка №' + row.attempt_number + mark
}

export function getResultStatus(saved) {
    const number = saved.credited_attempt_number
    const count = saved.attempts_started
    const credit = 'Засчитана попытка №' + number + ' из ' + count
    const validity = getResultValueByField('validity', saved)
    return 'Версия ' + saved.version + ' · ' + credit + ' · ' + validity
}

function formatDuration(value) {
    const text = getTestNumberText(value)
    // Считаем часы и минуты только по целой части, без округления микросекунд.
    const [whole, fraction] = text.split('.')
    const seconds = Number(whole)
    const hours = Math.floor(seconds / 3600)
    const minutes = Math.floor(seconds % 3600 / 60)
    const h = hours ? hours + ' ч ' : ''
    const m = minutes ? minutes + ' мин ' : ''
    const suffix = fraction ? ',' + fraction : ''
    return h + m + seconds % 60 + suffix + ' с'
}

export function getTimeFields(row) {
    if (!row.started_at) {
        return [['Прохождение', 'Раздел не открыт']]
    }

    const reasons = {
        submitted: 'Завершено сотрудником',
        timeout: 'Истекло время прохождения',
        deadline: 'Истёк срок назначения'
    }
    const start = displayTime(row.started_at)
    const finish = displayTime(row.finished_at)
    const duration = formatDuration(row.duration_seconds)
    return [
        ['Начало', start],
        ['Завершение', finish],
        ['Продолжительность', duration],
        ['Причина завершения', reasons[row.finish_reason]]
    ]
}

export function getScoreFields(row) {
    const score = getResultValueByField('score', row)
    const percent = getResultValueByField('score_percent', row)
    return [['Баллы', score], ['Процент', percent]]
}

export function getTotalFields(row) {
    const score = getScoreFields(row)
    const outcome = getResultValueByField('is_passed', row)
    return [...score, ['Оценка', row.grade], ['Результат прохождения', outcome]]
}
