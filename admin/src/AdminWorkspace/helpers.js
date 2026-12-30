export function getSectionEntities() {
    return {
        structure: [
            'collaborators',
            'accounts',
            'positions',
            'position_commons',
            'subdivisions',
            'orgs'
        ],
        tests: ['questions', 'tests']
    }
}

export function getStatesAfterSave(states, entity) {
    // Связанные кадровые данные могут измениться сразу в нескольких списках.
    const { structure } = getSectionEntities()
    const affected = structure.includes(entity) ? structure : [entity]
    const next = { ...states }
    for (const id of affected) {
        const state = states[id]
        if (state) {
            next[id] = { ...state, revision: state.revision + 1 }
        }
    }
    return next
}

// После обновления списка исходная строка может исчезнуть. Не перехватываем
// фокус, если до получения ответа пользователь уже перешёл на другое поле.
export function focusAfterRemoval(origin, fallback) {
    const lostFocus = document.activeElement === document.body
    if (origin && !origin.isConnected && lostFocus) {
        fallback?.focus({ preventScroll: true })
    }
}
