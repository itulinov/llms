import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { getTypeChange, getTypeWarningByLoss } from './conversion'
import { getQuestionDraft, isQuestionChanged, newQuestion } from './helpers'
import { readQuestion, saveQuestion } from './questionSave'
import { useQuestionError } from './useQuestionError'

function useDirtyGuard(dirty, onDirty) {
    useEffect(() => {
        onDirty(dirty)
    }, [dirty, onDirty])

    useEffect(() => {
        if (!dirty) {
            return
        }
        function protect(event) {
            event.preventDefault()
            event.returnValue = ''
        }
        window.addEventListener('beforeunload', protect)
        return () => window.removeEventListener('beforeunload', protect)
    }, [dirty])
}

export function useQuestion(props) {
    const { initialId, onDirty, onBusy, onSaved, onUnauthorized } = props
    const [saved, setSaved] = useState(() => initialId ? null : newQuestion())
    const [draft, setDraft] = useState(null)
    const [prompt, setPrompt] = useState(null)
    const [page, setPage] = useState('general')
    const [busy, setBusy] = useState(false)
    const [notice, setNotice] = useState('')
    const validation = useQuestionError(setPage, onUnauthorized)
    const { reportError, clearError, form, error, errorId } = validation
    const lifetime = useRef(null)
    const saving = useRef(false)
    const original = useMemo(() => saved && getQuestionDraft(saved), [saved])
    const card = draft ?? original
    const dirty = Boolean(draft)
    useDirtyGuard(dirty, onDirty)

    const loadFailed = useEffectEvent(reportError)
    useEffect(() => {
        const controller = new AbortController()
        const { signal } = controller
        lifetime.current = signal

        async function load() {
            try {
                const record = await readQuestion(initialId, signal)
                if (!signal.aborted) {
                    setSaved(record)
                }
            } catch (problem) {
                if (!signal.aborted) {
                    loadFailed(problem)
                }
            }
        }

        if (initialId) {
            load()
        }
        return () => controller.abort()
    }, [initialId])

    function ask(options, origin = document.activeElement) {
        return new Promise(resolve => {
            function answer(confirmed) {
                // При отмене кнопка должна оставаться доступной для фокуса.
                setBusy(saving.current && confirmed)
                setPrompt(null)
                resolve(confirmed)
            }
            setBusy(false)
            setPrompt({ ...options, origin, answer })
        })
    }

    function applyDraft(next) {
        const changed = isQuestionChanged(original, next)
        setDraft(changed ? next : null)
        clearError()
        setNotice('')
    }

    async function update(name, value) {
        if (name === 'type') {
            const change = getTypeChange(card, value)
            if (change.loss) {
                const message = getTypeWarningByLoss(change)
                const confirmed = await ask({
                    title: 'Изменение типа вопроса',
                    message,
                    confirm: 'Изменить тип'
                })
                if (!confirmed) {
                    return
                }
            }
            applyDraft(change.card)
            return
        }
        applyDraft({ ...card, [name]: value })
    }

    function updateData(changes) {
        update('data', { ...card.data, ...changes })
    }

    function showInvalidField(event) {
        event.preventDefault()
        const first = form.current.querySelector(':invalid')
        if (event.target !== first) {
            return
        }
        const field = first.dataset.field || first.name
        const message = field === 'title'
            ? 'Заполните заголовок вопроса'
            : 'Укажите баллы за вопрос'
        reportError({ field, message })
    }

    async function save(event) {
        event?.preventDefault()
        const signal = lifetime.current
        if (!saved || prompt || saving.current || signal.aborted) {
            return false
        }
        const origin = document.activeElement
        saving.current = true
        setBusy(true)
        onBusy(true)
        clearError()
        setNotice('')
        try {
            const result = await saveQuestion({
                saved, card, signal, ask: options => ask(options, origin)
            })
            if (signal.aborted) {
                return false
            }
            if (result.restoreStatus) {
                applyDraft({ ...card, status: saved.status })
            }
            if (!result.record) {
                return false
            }
            setSaved(result.record)
            setDraft(result.keepDraft ? card : null)
            // Обновляем таблицу и после явной загрузки чужой редакции.
            onSaved()
            if (result.keepDraft) {
                setNotice('Вопрос уже создан. Проверьте и сохраните правки.')
                return false
            }
            if (!result.written) {
                return false
            }
            setNotice('Вопрос сохранён')
            return true
        } catch (problem) {
            if (!signal.aborted) {
                reportError(problem)
            }
            return false
        } finally {
            if (!signal.aborted) {
                saving.current = false
                setBusy(false)
                onBusy(false)
            }
        }
    }

    return {
        saved, card, update, updateData, save, busy, dirty,
        error, errorId, form, notice, page, setPage, showInvalidField, prompt
    }
}
