import {
    useEffect,
    useEffectEvent,
    useRef,
    useState
} from 'react'
import { getTypeChange, getTypeWarningByLoss } from './conversion.js'
import { getQuestionState, isQuestionChanged, newQuestion } from './helpers.js'
import { readQuestion, saveQuestion } from './questionSave.js'
import { useQuestionError } from './useQuestionError.js'
import { useCardSnapshot, useRestoredCard } from '../App/useCardSession.js'

export function useQuestion(props) {
    const { initialId, onDirty, onBusy, onSaved, onUnauthorized } = props
    const restored = useRestoredCard('questions')
    const [state, setState] = useState(() => {
        if (restored) {
            return getQuestionState(restored.saved, restored.draft)
        }
        const record = initialId ? null : newQuestion()
        return getQuestionState(record)
    })
    const { saved, original, draft } = state
    const [prompt, setPrompt] = useState(null)
    const [page, setPage] = useState(restored?.page ?? 'general')
    const [busy, setBusy] = useState(false)
    const [notice, setNotice] = useState('')
    const validation = useQuestionError(setPage, onUnauthorized)
    const { reportError, clearError, form, error, errorId } = validation
    const lifetime = useRef(null)
    const saving = useRef(false)
    const card = draft ?? original
    const dirty = Boolean(draft)
    useCardSnapshot({ entity: 'questions', saved, draft, page })
    useEffect(() => {
        onDirty(dirty)
    }, [dirty, onDirty])

    const loadFailed = useEffectEvent(reportError)
    useEffect(() => {
        const controller = new AbortController()
        const { signal } = controller
        lifetime.current = signal

        async function load() {
            try {
                const record = await readQuestion(initialId, signal)
                if (!signal.aborted) {
                    const next = getQuestionState(record)
                    setState(next)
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
        const draft = changed ? next : null
        setState(previous => ({ ...previous, draft }))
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

    async function updateData(changes, confirmation, origin) {
        if (confirmation && !await ask(confirmation, origin)) {
            return
        }
        update('data', { ...card.data, ...changes })
    }

    function updateTestsCount(count) {
        setState(previous => {
            const saved = { ...previous.saved, tests_count: count }
            return { ...previous, saved }
        })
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
            const keep = result.keepDraft ? card : null
            const next = getQuestionState(result.record, keep)
            setState(next)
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
        saved, card, update, updateData, updateTestsCount, save, busy, dirty,
        error, errorId, form, notice, page, setPage, showInvalidField, prompt
    }
}
