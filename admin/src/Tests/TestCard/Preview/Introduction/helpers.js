import {
    defaultAttempts,
    getDeadlinePolicies,
    getResultPolicies
} from '../../../helpers.js'
import { formatTime } from '../../../preview.js'
import { getPassingModes } from '../../../sections.js'
import { getSavedThresholdByMode } from '../../../summary.js'

function getPassingByMode(record, required) {
    const modes = getPassingModes()
    if (record.data.passing_mode === modes.none) {
        return required
            ? 'Нужно пройти все разделы с проходным баллом.'
            : 'Диагностический тест. Успешность прохождения не оценивается.'
    }

    const row = { ...record, settings: record.data }
    const value = getSavedThresholdByMode(row)
    const overall = 'Общий проходной балл — ' + value + '.'
    return required
        ? overall + ' Также нужно пройти все разделы с проходным баллом.'
        : overall
}

function getCreditByPolicy(attempts, diagnostic) {
    if (attempts.limit === 1) {
        return 'Засчитывается единственная попытка.'
    }

    const policies = getResultPolicies()
    if (attempts.result_policy === policies.last) {
        return 'Засчитывается последняя попытка. ' +
            'Новая попытка может ухудшить результат.'
    }

    const priority = diagnostic
        ? 'Сравнивается доля набранных баллов.'
        : 'Сначала учитывается успех, затем доля набранных баллов.'
    return 'Засчитывается лучшая попытка. ' + priority +
        ' При равенстве остаётся более ранняя.'
}

function getRepeatRules(attempts, diagnostic) {
    if (attempts.limit === 1) {
        return ''
    }

    const rules = []
    if (!diagnostic) {
        const improvement = attempts.allow_after_pass
            ? 'Можно пройти тест ещё раз даже после успеха.'
            : 'После успеха повторное прохождение недоступно.'
        rules.push(improvement)
    }
    if (attempts.interval_seconds) {
        const time = formatTime(attempts.interval_seconds)
        rules.push('Интервал между попытками — ' + time + '.')
    }
    const selection = attempts.reselect_questions
        ? 'Случайные вопросы выбираются заново.'
        : 'Состав вопросов сохраняется.'
    rules.push(selection)
    return rules.join(' ')
}

function getDeadlineByPolicy(record) {
    const days = record.completion_period_days
    if (!days || record.data.schema_version === 1) {
        return ''
    }

    const period = 'Срок назначения в днях — ' + days + '. '
    const policy = record.data.deadline_policy
    const policies = getDeadlinePolicies()
    if (policy === policies.soft) {
        return period + 'Начатую попытку можно закончить после этого срока.'
    }

    if (policy === policies.require_full_time) {
        return period + 'Для запуска должно хватать времени на всю попытку.'
    }

    return period + 'По истечении срока попытка завершится автоматически.'
}

export function getPreviewRules(record) {
    const { data, sections } = record
    const attempts = data.attempts ?? defaultAttempts()
    const required = data.require_all_sections && sections.some(section =>
        section.passing_percent != null || section.passing_points != null)
    const modes = getPassingModes()
    const diagnostic = data.passing_mode === modes.none && !required
    const passing = getPassingByMode(record, required)
    const credit = getCreditByPolicy(attempts, diagnostic)
    const repeat = getRepeatRules(attempts, diagnostic)
    const deadline = getDeadlineByPolicy(record)
    return { limit: attempts.limit, passing, credit, repeat, deadline }
}
