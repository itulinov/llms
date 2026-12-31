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
        tests: ['questions', 'tests', 'test-assignments', 'test-results']
    }
}

export function getListPath(entity, state) {
    if (!entity) {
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
        return [...structure, 'test-assignments']
    }

    if (entity === 'tests' || entity === 'test-results') {
        return [entity, 'test-assignments']
    }

    return structure.includes(entity) ? structure : [entity]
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

// После обновления списка исходная строка может исчезнуть. Не перехватываем
// фокус, если до получения ответа пользователь уже перешёл на другое поле.
export function focusAfterRemoval(origin, fallback) {
    const lostFocus = document.activeElement === document.body
    if (origin && !origin.isConnected && lostFocus) {
        fallback?.focus({ preventScroll: true })
    }
}
