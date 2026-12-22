export function getOverrideByValue(value) {
    if (value === '') {
        return null
    }

    if (value === 'true' || value === 'false') {
        return value === 'true'
    }

    return value
}

function getTransitionLabels() {
    return { free: 'свободный', sequential: 'по порядку' }
}

export function getNavigationTextBySettings(navigation) {
    const labels = getTransitionLabels()
    const transition = labels[navigation.mode]
    const back = navigation.allow_back ? 'разрешён' : 'запрещён'
    const skip = navigation.allow_skip ? 'разрешён' : 'запрещён'
    return 'Переход ' + transition + '. Возврат ' + back + '. Пропуск ' +
        skip + '.'
}
