import {
    displayTime,
    getSourceLabels
} from '../../../TestAssignments/AssignmentCard/helpers.js'
import { getResultPolicies } from '../../../Tests/helpers.js'
import { getResultValueByField } from '../../helpers.js'
import { getTimeFields, getTotalFields } from '../helpers.js'

export function getAssignmentFields(saved) {
    const sources = getSourceLabels()
    const policies = getResultPolicies()
    const policy = saved.result_policy === policies.last
        ? 'Последняя попытка'
        : 'Лучшая попытка'
    const assigned = displayTime(saved.assigned_at)
    const started = displayTime(saved.started_at)
    const finished = displayTime(saved.finished_at)
    return [
        ['Название теста', saved.test_name],
        ['Код теста', saved.test_code],
        ['Номер публикации', saved.version],
        ['Источник назначения', sources[saved.source_type]],
        ['Дата назначения', assigned],
        ['Первый запуск', started],
        ['Окончательное завершение', finished],
        ['Использовано попыток', saved.attempts_started],
        ['Правило зачёта', policy],
        ['Засчитанная попытка', saved.credited_attempt_number]
    ]
}

export function getOutcomeFields(saved) {
    const times = getTimeFields({
        ...saved,
        started_at: saved.credited_started_at,
        finished_at: saved.credited_finished_at
    })
    const totals = getTotalFields(saved)
    const validity = getResultValueByField('validity', saved)
    const until = getResultValueByField('valid_until', saved)
    const fields = [
        ...totals, ...times,
        ['Срок действия', until],
        ['Состояние результата', validity]
    ]
    if (saved.invalidated_at) {
        const date = displayTime(saved.invalidated_at)
        const actor = saved.invalidated_by_login || saved.invalidated_by
        fields.push(
            ['Дата аннулирования', date],
            ['Автор аннулирования', actor],
            ['Причина аннулирования', saved.invalidation_reason]
        )
    }
    return fields
}

export function getRelatedFields(saved) {
    const person = saved.collaborator_id
    return [
        ['Сотрудник', 'Открыть сотрудника', 'collaborators', person],
        ['Тест', 'Открыть тест', 'tests', saved.test_id],
        ['Назначение', 'Открыть назначение', 'test-assignments', saved.id]
    ]
}
