import { useEffect, useEffectEvent, useMemo, useRef, useState } from 'react'
import { useCardSnapshot, useRestoredCard } from '../App/useCardSession.js'
import { useResultLinks } from '../TestResults/RelatedResults/useResultLinks.js'
import {
    useAssignmentLinks
} from '../TestAssignments/RelatedAssignments/useAssignmentLinks.js'
import {
    latestPublication
} from '../TestAssignments/AssignmentCard/publications.js'
import { useCardError } from '../RecordCard/useCardError.js'
import {
    getSectionDraft,
    getTestQuestions,
    getTestState,
    isTestChanged,
    newTest,
    newTestSection,
    restoreTestState
} from './helpers.js'
import {
    changeSection,
    getSectionRemoval,
    moveSection,
    removeSection
} from './sections.js'
import { getTestSummary } from './summary.js'
import {
    mergeTestQuestions,
    placeQuestions,
    refreshTestQuestions
} from './structure.js'
import {
    findTestField,
    getAssignmentRestriction,
    getMissingNameError,
    getTestPages
} from './TestCard/helpers.js'
import { createTestRequests, readRelatedQuestions, readTest } from './testSave.js'
import { usePublication } from './usePublication.js'

function initialState(id, restored) {
    if (restored) {
        return restoreTestState(restored)
    }
    if (id) {
        return {}
    }
    const record = newTest()
    return getTestState({ record })
}

export function useTest(props) {
    const { initialId, onBusy, onDirty, onSaved, onUnauthorized } = props
    const restored = useRestoredCard('tests')
    const [state, setState] = useState(() => initialState(initialId, restored))
    const [page, setPage] = useState(restored?.page ?? 'general')
    const [busy, setBusy] = useState(false)
    const [prompt, setPrompt] = useState(null)
    const [picker, setPicker] = useState(null)
    const [notice, setNotice] = useState('')
    const [historyRevision, refreshHistory] = useState(0)
    const requests = useRef(null)
    const { saved, original, draft, questions } = state
    const scope = { test_id: saved?.id }
    const assignments = useAssignmentLinks(props, scope)
    const results = useResultLinks(props, scope)
    const assignmentRestriction = getAssignmentRestriction(saved)
    const card = draft ?? original
    const summary = useMemo(() => {
        return card && getTestSummary(card, questions)
    }, [card, questions])
    const dirty = Boolean(draft)
    const locate = (form, field) => findTestField(form, field, card)
    const validation = useCardError(setPage, onUnauthorized, locate)
    const { reportError: onError, clearError, form, error, errorId } = validation
    const actions = usePublication({ requests, getSaveParams, busy, prompt })
    useCardSnapshot({ entity: 'tests', saved, draft, page, questions })

    useEffect(() => {
        onDirty(dirty)
    }, [dirty, onDirty])

    const loadFailed = useEffectEvent(onError)
    useEffect(() => {
        const current = createTestRequests()
        const { signal } = current
        requests.current = current
        async function load() {
            try {
                const record = await readTest(initialId, signal)
                if (!signal.aborted) {
                    const next = getTestState({ record })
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
        return current.abort
    }, [initialId])

    function update(name, value, selected) {
        setState(previous => {
            const before = previous.draft ?? previous.original
            const next = { ...before, [name]: value }
            const changed = isTestChanged(previous.original, next)
            const questions = selected
                ? mergeTestQuestions(previous.questions, selected)
                : previous.questions
            return { ...previous, draft: changed ? next : null, questions }
        })
        clearError()
        setNotice('')
    }

    function updateData(changes) {
        update('data', { ...card.data, ...changes })
    }

    function addSection() {
        const version = saved.data.schema_version
        const section = newTestSection('Новый раздел', version)
        const next = getSectionDraft(section)
        update('sections', [...card.sections, next])
        setPage(next.id)
    }

    function editSection(id, fields) {
        const next = changeSection(card.sections, id, fields)
        update('sections', next)
    }

    function reorderSection(id, offset) {
        const next = moveSection(card.sections, id, offset)
        update('sections', next)
    }

    function openPicker(sectionId, origin, current) {
        function close() {
            setPicker(null)
        }
        function choose(options) {
            const target = { sectionId, current }
            const next = placeQuestions(card.sections, target, options)
            if (next !== card.sections) {
                update('sections', next, options)
            }
            close()
        }
        setPicker({ current, origin, choose, close, onUnauthorized })
    }

    async function assign(origin, bulk) {
        if (assignmentRestriction || busy) {
            return
        }
        function load({ saved }, signal) {
            return latestPublication(saved.id, signal)
        }
        const current = requests.current
        const params = getSaveParams(origin)
        const initialAssignment = await current.run(params, load)
        if (initialAssignment && !current.signal.aborted) {
            assignments.open(null, origin, { initialAssignment, bulk })
        }
    }

    function openQuestion(item, origin) {
        const { signal } = requests.current
        async function refresh() {
            try {
                const incoming = await readRelatedQuestions(saved, item, signal)
                if (!signal.aborted) {
                    setState(previous => {
                        if (previous.saved.revision !== saved.revision) {
                            return previous
                        }
                        return refreshTestQuestions(previous, incoming)
                    })
                }
            } catch (problem) {
                if (!signal.aborted) {
                    onError(problem)
                }
            }
        }
        props.onOpenRelated('questions', item.question_id, origin, refresh)
    }

    function confirmRemoval(section) {
        if (card.sections.length <= 1) {
            return
        }
        const options = getSectionRemoval(section)
        const origin = document.activeElement
        function answer(confirmed) {
            setPrompt(null)
            if (confirmed) {
                const next = removeSection(card.sections, section.id)
                update('sections', next)
                setPage('sections')
            }
        }
        setPrompt({ ...options, origin, answer })
    }

    function showInvalidField(event) {
        event?.preventDefault()
        const issue = getMissingNameError(card)
        if (issue) {
            setNotice('')
            onError(issue)
        }
        return Boolean(issue)
    }

    function onHistory(info) {
        setState(previous => {
            if (info.published_version < previous.saved.published_version) {
                return previous
            }
            const saved = { ...previous.saved, ...info }
            return { ...previous, saved }
        })
    }

    function getSaveParams(origin) {
        function ask(options) {
            return new Promise(resolve => {
                function answer(confirmed) {
                    setBusy(confirmed)
                    setPrompt(null)
                    resolve(confirmed)
                }
                setBusy(false)
                setPrompt({ ...options, origin, answer })
            })
        }

        function onRefresh(record, message) {
            const questions = getTestQuestions(record)
            const incoming = { record, questions }
            setState(previous => refreshTestQuestions(previous, incoming))
            refreshHistory(value => value + 1)
            setNotice(message)
            onSaved()
        }

        function apply(result, changed) {
            const next = getTestState(result, { card, questions })
            setState(next)
            refreshHistory(value => value + 1)
            const pages = getTestPages(next.draft ?? next.original, next.saved.id)
            if (!Object.hasOwn(pages, page)) {
                setPage('general')
            }
            onSaved()
            if (result.keepDraft) {
                setNotice('Тест уже создан. Проверьте и сохраните правки.')
            }
            if (result.written) {
                const names = changed.join(', ')
                const warning = names ? '. Изменились вопросы — ' + names : ''
                setNotice('Тест сохранён' + warning)
            }
        }

        function changeBusy(value) {
            setBusy(value)
            onBusy(value)
            if (value) {
                clearError()
                setNotice('')
            }
        }
        return {
            saved, card, questions, dirty, ask,
            onBusy: changeBusy, onSaved: apply, onError, onRefresh
        }
    }

    function save(event) {
        event?.preventDefault()
        if (showInvalidField()) {
            return false
        }
        const params = getSaveParams(document.activeElement)
        const closing = !event
        return requests.current.save({ ...params, closing })
    }

    return {
        ...actions,
        assignments, assignmentRestriction, assign, results,
        historyRevision, onHistory, onUnauthorized,
        saved, card, draft, questions, update, updateData, save, busy, dirty,
        summary, picker, openPicker, openQuestion,
        prompt, error, errorId, form, notice, showInvalidField,
        page, setPage, addSection, editSection, reorderSection, confirmRemoval
    }
}
