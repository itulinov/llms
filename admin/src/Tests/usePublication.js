import { useLayoutEffect, useRef, useState } from 'react'
import {
    closePreview,
    createPublisher,
    createRestorer,
    getTestActions,
    runRestore,
    runTestAction
} from './publication.js'

// Показываем только формулировку первого выданного вопроса.
async function showPreview(result, path, signal, ask) {
    const { state } = result
    const title = 'Предпросмотр «' + state.name + '»'
    const message = state.question.content
    await ask({ title, message, cancel: null, confirm: 'Закрыть' })
    await closePreview(result, path, signal)
}

export function usePublication({ requests, getSaveParams, busy, prompt }) {
    const [publish] = useState(createPublisher)
    const [restore] = useState(createRestorer)
    const origin = useRef(null)
    const actions = getTestActions()

    useLayoutEffect(() => {
        if (busy || prompt || !origin.current) {
            return
        }
        // useCardError уже мог перевести фокус на проблемное поле.
        if (!document.activeElement?.matches('[aria-invalid="true"]')) {
            origin.current.focus({ preventScroll: true })
        }
        origin.current = null
    }, [busy, prompt])

    function run(action, button) {
        const params = getSaveParams(button)
        function onPreview(result, path, signal) {
            return showPreview(result, path, signal, params.ask)
        }
        origin.current = button
        const options = { ...params, action, publish, onPreview }
        return requests.current.run(options, runTestAction)
    }

    function onRestore(source, button) {
        const params = getSaveParams(button)
        origin.current = button
        return requests.current.run({ ...params, source, restore }, runRestore)
    }

    const onPreview = event => run(actions.preview, event.currentTarget)
    const onPublish = event => run(actions.publish, event.currentTarget)
    return { onPreview, onPublish, onRestore }
}
