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
        tests: [
            'questions', 'tests', 'test-assignments',
            'test-results', 'test-analytics'
        ]
    }
}

export function getListPath(entity, state) {
    if (!entity || entity === 'test-analytics') {
        return null
    }
    const query = new URLSearchParams(state.filters)
    if (state.q) {
        query.set('q', state.q)
    }
    return query.size ? entity + '?' + query : entity
}

function getAffectedByEntity(entity) {
    const { structure } = getSectionEntities()
    // До первого запуска в списке видны актуальные кадровые сведения.
    if (entity === 'collaborators' || entity === 'accounts') {
        return [...structure, 'test-assignments', 'test-analytics']
    }

    if (entity === 'tests' || entity === 'test-results') {
        return [entity, 'test-assignments', 'test-analytics']
    }

    if (entity === 'test-assignments') {
        return [entity, 'test-analytics']
    }

    if (structure.includes(entity)) {
        return [...structure, 'test-analytics']
    }

    return [entity]
}

export function getStatesAfterSave(states, entity) {
    const affected = getAffectedByEntity(entity)
    const next = { ...states }
    for (const id of affected) {
        const state = states[id]
        if (state) {
            next[id] = { ...state, revision: state.revision + 1 }
        }
    }
    return next
}

// При исчезновении строки сенсорная кнопка открытия остаётся в DOM,
// но становится недоступной. Не отбираем фокус у другого поля.
export function focusAfterRemoval(origin, fallback) {
    const active = document.activeElement
    const unavailable = origin && (!origin.isConnected || origin.disabled)
    if (unavailable && (active === document.body || active === origin)) {
        fallback?.focus({ preventScroll: true })
    }
}
