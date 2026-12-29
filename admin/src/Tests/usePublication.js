import { useLayoutEffect, useRef, useState } from 'react'
import {
    createPublisher,
    createRestorer,
    getTestActions,
    runRestore,
    runTestAction
} from './publication.js'

export function usePublication({ requests, getSaveParams, busy, prompt }) {
    const [preview, setPreview] = useState(null)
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

    // Пока открыт проигрыватель, карточка удерживает общую блокировку.
    // Ошибки запуска обрабатываются так же, как при публикации.
    async function showPreview(options) {
        const { signal } = options
        const { promise, resolve, reject } = Promise.withResolvers()
        const abort = () => resolve()
        signal.addEventListener('abort', abort)
        setPreview({ ...options, done: resolve, fail: reject })
        try {
            await promise
        } finally {
            signal.removeEventListener('abort', abort)
            if (!signal.aborted) {
                setPreview(null)
            }
        }
    }

    function run(action, button) {
        const params = getSaveParams(button)
        origin.current = button
        const options = { ...params, action, publish, onPreview: showPreview }
        return requests.current.run(options, runTestAction)
    }

    function onRestore(source, button) {
        const params = getSaveParams(button)
        origin.current = button
        return requests.current.run({ ...params, source, restore }, runRestore)
    }

    const onPreview = event => run(actions.preview, event.currentTarget)
    const onPublish = event => run(actions.publish, event.currentTarget)
    return { preview, onPreview, onPublish, onRestore }
}
