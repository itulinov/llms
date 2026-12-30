export function getCountLabels() {
    return {
        matches: 'Найдено совпадений',
        unique: 'Уникальных сотрудников',
        duplicates: 'Повторных совпадений',
        dismissed: 'Уволены',
        unfinished: 'С незавершённым назначением',
        previous: 'С закрытыми назначениями',
        first: 'Первичных назначений',
        reassignments: 'Повторных назначений',
        recipients: 'Итого получателей'
    }
}

export function getDecisionFilters() {
    return {
        all: 'Все кандидаты', recipients: 'Получатели', excluded: 'Исключённые'
    }
}

export function getDecisionLabels() {
    return { first: 'Впервые', reassign: 'Повторно', excluded: 'Исключён' }
}

export function getGrounds() {
    return {
        collaborator: 'Сотрудник',
        org: 'Организация',
        subdivision: 'Подразделение',
        position: 'Должность',
        position_common: 'Типовая должность'
    }
}

export function getCandidateDetails(row) {
    const reasons = {
        excluded_by_admin: 'Исключён администратором',
        test_assignment_employee_dismissed: 'Сотрудник уволен',
        test_assignment_already_exists: 'Есть незавершённое назначение',
        test_assignment_reassignment_required: 'Нужна повторная выдача'
    }
    const labels = getDecisionLabels()
    const grounds = getGrounds()
    const groups = row.matched_by.map(key => grounds[key])
    const matched = groups.join(', ')
    const decision = labels[row.decision]
    const reason = reasons[row.exclusion_reason] ?? row.exclusion_reason
    const warning = row.can_login ? '' : 'Вход в Portal недоступен'
    return { matched, decision, reason, warning }
}

export function getTotalByDecision(counts, decision) {
    const { unique, recipients } = counts
    if (decision === 'recipients') {
        return recipients
    }

    if (decision === 'excluded') {
        return unique - recipients
    }

    return unique
}
