import { useEffect, useRef, useState } from 'react'
import { structureApi } from '../structure-api'
const entities = {
    collaborators: 'Сотрудники',
    orgs: 'Организации',
    subdivisions: 'Подразделения',
    positions: 'Должности'
}
const sections = [
    ['structure', '⌘', 'Сотрудники'],
    ['courses', '▤', 'Курсы'],
    ['tests', '✓', 'Тесты'],
    ['surveys', '☷', 'Опросы']
]
const columns = {
    collaborators: [
        ['fullname', 'ФИО'],
        ['email', 'Email'],
        ['position_name', 'Основная должность'],
        ['subdivision_name', 'Подразделение'],
        ['org_name', 'Организация'],
        ['is_dismiss', 'Кадровый статус']
    ],
    orgs: [
        ['name', 'Название'],
        ['code', 'Код'],
        ['disp_name', 'Отображаемое название']
    ],
    subdivisions: [
        ['name', 'Название'],
        ['code', 'Код'],
        ['org_name', 'Организация'],
        ['parent_name', 'Родитель'],
        ['status', 'Статус']
    ],
    positions: [
        ['name', 'Название'],
        ['code', 'Код'],
        ['subdivision_name', 'Подразделение'],
        ['org_name', 'Организация'],
        ['collaborator_fullname', 'Сотрудник'],
        ['status', 'Статус']
    ]
}
const initial = () =>
    Object.fromEntries(
        Object.keys(entities).map((k) => [k, { q: '', offset: 0, limit: 25 }])
    )
export function useAdminWorkspace(props) {
    const { onUnauthorized } = props

    const [section, setSection] = useState('structure'),
        [entity, setEntity] = useState('collaborators'),
        [states, setStates] = useState(initial),
        [result, setResult] = useState({ items: [], total: 0 }),
        [busy, setBusy] = useState(false),
        [error, setError] = useState(''),
        [revision, setRevision] = useState(0),
        [editor, setEditor] = useState(null),
        [service, setService] = useState(''),
        [selected, setSelected] = useState(null),
        [debounced, setDebounced] = useState({ entity: 'collaborators', q: '' })
    const dialog = useRef(null),
        origin = useRef(null),
        createButton = useRef(null),
        dirty = useRef(false),
        saving = useRef(false)
    const state = states[entity]
    useEffect(() => {
        const timer = setTimeout(() => setDebounced({ entity, q: state.q }), 300)
        return () => clearTimeout(timer)
    }, [entity, state.q])
    const query = new URLSearchParams(
        Object.entries({
            ...state,
            q: debounced.entity === entity ? debounced.q : state.q
        }).filter(([, v]) => v !== '' && v !== null)
    ).toString()
    useEffect(() => {
        if (
            section !== 'structure' ||
            debounced.entity !== entity ||
            debounced.q !== state.q
        )
            return
        let live = true
        setBusy(true)
        setError('')
        structureApi(entity + '?' + query)
            .then((data) => {
                if (!live) return
                const last =
                    Math.max(0, Math.ceil(data.total / state.limit) - 1) *
                    state.limit
                if (state.offset > last) {
                    setStates((s) => ({
                        ...s,
                        [entity]: { ...s[entity], offset: last }
                    }))
                    return
                }
                setResult(data)
            })
            .catch((e) => {
                if (live) {
                    setError(e.message)
                    if (e.status === 401 || e.status === 403) onUnauthorized()
                }
            })
            .finally(() => {
                if (live) setBusy(false)
            })
        return () => {
            live = false
        }
    }, [section, entity, query, revision, state.q, debounced])
    useEffect(() => {
        if (editor) {
            dirty.current = false
            saving.current = false
            if (!dialog.current.open) dialog.current.showModal()
        }
    }, [editor])
    function params(values) {
        setStates((s) => ({
            ...s,
            [entity]: { ...s[entity], ...values, offset: 0 }
        }))
    }
    function open(id, event) {
        origin.current = { element: event.currentTarget, id, entity }
        setEditor({ entity, id })
    }
    function close() {
        if (saving.current) return
        if (dirty.current && !window.confirm('Отменить несохранённые изменения?'))
            return
        dialog.current.close()
        setEditor(null)
        requestAnimationFrame(() => {
            const sameRow = origin.current?.id
                ? document.querySelector(
                      '[data-record-id="' + origin.current.id + '"]'
                  )
                : null
            const target = origin.current?.element?.isConnected
                ? origin.current.element
                : sameRow || createButton.current
            target?.focus()
        })
    }
    function showService(event) {
        origin.current = { element: event.currentTarget }
        setService('Проверяем соединение…')
        setEditor({ entity: 'service' })
        structureApi('health')
            .then((d) =>
                setService(
                    d.status === 'ok'
                        ? 'API работает · PostgreSQL подключён'
                        : 'Ошибка проверки API'
                )
            )
            .catch((e) => setService(e.message))
    }

    return {
        sections,
        section,
        setSection,
        showService,
        entities,
        entity,
        setResult,
        setEntity,
        createButton,
        open,
        result,
        error,
        busy,
        state,
        params,
        columns,
        selected,
        setSelected,
        setStates,
        dialog,
        close,
        editor,
        service,
        dirty,
        saving,
        setRevision
    }
}
