export function getRecipientGroups() {
    return [
        {
            field: 'collaborator_ids',
            path: 'collaborators?status=active',
            label: 'Сотрудники'
        },
        { field: 'org_ids', path: 'orgs', label: 'Организации' },
        {
            field: 'subdivision_ids',
            path: 'subdivisions',
            label: 'Подразделения'
        },
        { field: 'position_ids', path: 'positions', label: 'Должности' },
        {
            field: 'position_common_ids',
            path: 'position_commons',
            label: 'Типовые должности'
        }
    ]
}

export function recipientOption(row) {
    const name = row.fullname ?? row.name
    const details = [
        row.login ?? row.code, row.collaborator_fullname,
        row.position_name, row.subdivision_name,
        row.org_name, row.is_dismiss ? 'Уволен' : ''
    ]
    const parts = details.filter(Boolean)
    const detail = parts.join(' · ')
    const label = detail ? name + ' — ' + detail : name
    return { id: row.id, label }
}

export function toggleRecipient(selected, option) {
    if (selected.some(item => item.id === option.id)) {
        return selected.filter(item => item.id !== option.id)
    }
    return [...selected, option]
}
