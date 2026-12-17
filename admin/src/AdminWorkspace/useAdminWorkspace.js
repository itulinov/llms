import { useInfiniteList } from '../useInfiniteList'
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
        ['email', 'Почта'],
        ['position_name', 'Основная должность'],
        ['subdivision_name', 'Основное подразделение'],
        ['org_name', 'Основная организация']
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
        Object.keys(entities).map((k) => [k, { q: '' }])
    )
export function useAdminWorkspace(props) {
    const { onUnauthorized } = props

    const [section, setSection] = useState('structure'),
        [entity, setEntity] = useState('collaborators'),
        [states, setStates] = useState(initial),
        [revision, setRevision] = useState(0),
        [editor, setEditor] = useState(null),
        [service, setService] = useState(''),
        [selected, setSelected] = useState(null)
    const scroll = useRef({})
    const dialog = useRef(null),
        origin = useRef(null),
        createButton = useRef(null),
        dirty = useRef(false),
        saving = useRef(false)
    const state = states[entity]
    const path = entity + (state.q ? '?' + new URLSearchParams({ q: state.q }) : '')
    const result = useInfiniteList(section === 'structure' ? path : null, {
        slot: entity, revision, delay: state.q ? 300 : 0, onUnauthorized
    })
    useEffect(() => {
        if (editor) {
            dirty.current = false
            saving.current = false
            if (!dialog.current.open) dialog.current.showModal()
        }
    }, [editor])
    useEffect(() => {
        if (!editor && origin.current?.id && origin.current.entity === entity && !result.busy &&
            document.activeElement === document.body &&
            !result.items.some(row => row.id === origin.current.id)) {
            createButton.current?.focus({ preventScroll: true })
        }
    }, [editor, entity, result.items, result.busy])
    function params(values) {
        scroll.current[entity] = 0
        setSelected(null)
        setStates((s) => ({
            ...s,
            [entity]: { ...s[entity], ...values }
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
            target?.focus({ preventScroll: true })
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
        scroll,
        setEntity,
        createButton,
        open,
        result,
        state,
        params,
        columns,
        selected,
        setSelected,
        dialog,
        close,
        editor,
        service,
        dirty,
        saving,
        setRevision
    }
}
