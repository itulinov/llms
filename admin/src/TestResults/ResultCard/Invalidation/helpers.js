export function getInvalidationPrompt(model, origin) {
    if (!model.confirming) {
        return null
    }
    const { saved, busy, invalidate, setReason } = model
    const employee = 'Сотрудник — ' + saved.collaborator_fullname
    const publication = 'Тест «' + saved.test_name + '», версия ' + saved.version
    const warning = 'Аннулирование необратимо. Восстановить результат нельзя.'
    const message = employee + '\n' + publication + '\n\n' + warning
    const answer = accepted => accepted ? invalidate() : setReason(null)
    return {
        title: 'Аннулирование результата', confirm: 'Аннулировать результат',
        message, answer, origin, busy
    }
}

export function getRecoveryByState(model) {
    if (model.pending?.confirmation) {
        return {
            title: 'Результат аннулирован',
            message: 'Загрузите обновлённую карточку результата.',
            label: 'Повторить запрос',
            resume: model.retry,
            warning: 'Результат уже аннулирован. Закрытие не отменит операцию.'
        }
    }

    if (model.pending) {
        return {
            title: 'Подтверждение не получено',
            message: 'Повторите исходный запрос, чтобы узнать итог операции.',
            label: 'Повторить запрос',
            resume: model.retry,
            warning: 'Сервер мог аннулировать результат. После закрытия ' +
                'повторить исходный запрос будет нельзя.'
        }
    }

    return {
        title: 'Конфликт при аннулировании',
        message: 'При обновлении карточки введённая причина будет удалена.',
        label: 'Загрузить актуальную карточку',
        resume: model.reload,
        warning: 'Введённая причина аннулирования будет удалена.'
    }
}

export function getClosePrompt(closePrompt, warning, origin) {
    if (!closePrompt?.confirming) {
        return null
    }
    const answer = ok => ok ? closePrompt.finish() : closePrompt.cancel()
    return {
        title: 'Закрыть карточку результата?', message: warning,
        confirm: 'Закрыть', origin, answer
    }
}
