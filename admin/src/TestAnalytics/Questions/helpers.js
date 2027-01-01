import { getQuestionTypeLabels } from '../../Questions/helpers.js'
import { getPointLabel } from '../Charts/helpers.js'
import { formatAmount } from '../Metric/helpers.js'

export function getQuestionTitle(point, group) {
    const label = getPointLabel(group, point)
    const types = getQuestionTypeLabels()
    const notes = [types[point.question_type]]
    if (point.selection.max_score != null) {
        const score = formatAmount(point.selection.max_score, 'points')
        notes.push('Максимум ' + score)
    }
    if (point.small_sample) {
        notes.push('Малая выборка · менее 10 оценённых ответов')
    }
    const parts = notes.filter(Boolean)
    const note = parts.join(' · ')
    return { label, note }
}

export function getQuestionActions(report, point) {
    const selection = point?.selection
    const id = selection?.question_id ?? point?.question_id
    const revision = selection?.question_revision ?? point?.question_revision
    const actions = []
    if (report === 'questions' && !point) {
        actions.push({ report: 'events', label: 'История отправок' })
    }
    if (report === 'events' || report === 'distribution') {
        actions.push({ report: 'questions', label: 'К вопросам' })
    }
    if (!id || !revision) {
        return actions
    }

    const filters = { question_ids: [id], question_revision: revision }
    const patch = { filters }
    actions.push({ report: 'distribution', label: 'Ответы по редакции', patch })
    if (report === 'questions') {
        actions.push({ report: 'events', label: 'Отправки по редакции', patch })
    }
    return actions
}
