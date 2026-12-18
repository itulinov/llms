import { useInfiniteList } from '../useInfiniteList'
import { useEffect, useRef, useState } from 'react'
import { structureApi } from '../structure-api'
const entities = {
    collaborators: 'Сотрудники',
    accounts: 'Администраторы',
    positions: 'Должности',
    position_commons: 'Типовые должности',
    subdivisions: 'Подразделения',
    orgs: 'Организации'
}
const sections = [
    ['structure', null, 'Персонал'],
    ['courses', '▤', 'Курсы'],
    ['tests', '✓', 'Тесты'],
    ['surveys', '☷', 'Опросы']
]
const columns = {
    accounts: [
        ['login', 'Логин'],
        ['fullname', 'ФИО сотрудника'],
        ['role', 'Роль'],
        ['is_active', 'Статус']
    ],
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
    position_commons: [
        ['name', 'Название'],
        ['code', 'Код'],
        ['status', 'Статус']
    ],
    positions: [
        ['name', 'Название'],
        ['code', 'Код'],
        ['position_common_name', 'Типовая должность'],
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
    const origin = useRef(null)
    const fallbackFocus = useRef(null)
    const state = states[entity]
    const path = entity + (state.q ? '?' + new URLSearchParams({ q: state.q }) : '')
    const result = useInfiniteList(section === 'structure' ? path : null, {
        slot: entity, revision, delay: state.q ? 300 : 0, onUnauthorized
    })
    useEffect(() => {
        if (!editor && origin.current?.id && origin.current.entity === entity && !result.busy &&
            document.activeElement === document.body &&
            !result.items.some(row => row.id === origin.current.id)) {
            fallbackFocus.current?.focus({ preventScroll: true })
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
        if (entity === 'accounts' && id !== null) {
            const account = result.items.find(row => row.id === id)
            if (account) setEditor({ entity, id: account.login })
            return
        }
        setEditor({ entity, id })
    }
    function close() {
        setEditor(null)
        requestAnimationFrame(() => {
            const sameRow = origin.current?.id
                ? document.querySelector(
                      '[data-record-id="' + origin.current.id + '"]'
                  )
                : null
            const target = origin.current?.element?.isConnected
                ? origin.current.element
                : sameRow || fallbackFocus.current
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
        fallbackFocus,
        open,
        result,
        state,
        params,
        columns,
        selected,
        setSelected,
        close,
        editor,
        service,
        setRevision
    }
}
