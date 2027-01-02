import { getAssignmentColumns } from '../TestAssignments/helpers.js'
import { useTestAnalytics } from '../TestAnalytics/useTestAnalytics.js'
import { getResultColumns } from '../TestResults/helpers.js'
import { getResultPageInfo } from '../TestResults/resultResponse.js'
import { useInfiniteList } from '../useInfiniteList.js'
import { useContext, useEffect, useRef, useState } from 'react'
import { CardSession } from '../App/useCardSession.js'
import { parseTestJSON } from '../Tests/numbers.js'
import { structureApi } from '../structure-api.js'
import {
    focusAfterRemoval,
    getListPath,
    getSectionEntities,
    getStatesAfterSave
} from './helpers.js'

const entities = {
    collaborators: 'Сотрудники',
    accounts: 'Администраторы',
    positions: 'Должности',
    position_commons: 'Типовые должности',
    subdivisions: 'Подразделения',
    orgs: 'Организации',
    questions: 'База вопросов',
    tests: 'Тесты',
    'test-assignments': 'Назначения',
    'test-results': 'Результаты',
    'test-analytics': 'Аналитика'
}
const sections = [
    ['structure', null, 'Персонал'],
    ['courses', '▤', 'Курсы'],
    ['tests', null, 'Тестирование'],
    ['surveys', '☷', 'Опросы']
]
const columns = {
    'test-assignments': getAssignmentColumns(),
    'test-results': getResultColumns(),
    tests: [
        ['name', 'Название'],
        ['code', 'Код'],
        ['status', 'Статус'],
        ['sections_count', 'Разделов'],
        ['questions_count', 'Вопросов'],
        ['selected_questions_count', 'К выдаче'],
        ['passing_mode', 'Проходной балл'],
        ['published_version', 'Последняя публикация']
    ],
    questions: [
        ['title', 'Заголовок'],
        ['type', 'Тип вопроса']
    ],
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

function initialStates() {
    const states = {}
    const ids = Object.keys(entities)
    for (const id of ids) {
        states[id] = { q: '', selected: null, revision: 0 }
    }
    return states
}

export function useAdminWorkspace(props) {
    const { onUnauthorized } = props
    const { restored } = useContext(CardSession)
    const [section, setSection] = useState(restored ? 'tests' : 'structure')
    const [lastEntity, setLastEntity] = useState({ tests: restored?.entity })
    const [states, setStates] = useState(initialStates)
    const [editor, setEditor] = useState(() => {
        if (restored?.bulk) {
            return { entity: restored.entity, bulk: true }
        }
        // Карточка уже содержит исходную редакцию. Повторный GET не нужен.
        return restored ? { entity: restored.entity, id: null } : null
    })
    const [service, setService] = useState('')
    const scroll = useRef({})
    const origin = useRef(null)
    const fallbackFocus = useRef(null)
    const sectionEntities = getSectionEntities()
    const ids = sectionEntities[section] ?? []
    const currentEntities = {}
    for (const id of ids) {
        currentEntities[id] = entities[id]
    }
    const sectionTitle = sections.find(([id]) => id === section)[2]
    const last = lastEntity[section]
    const entity = ids.includes(last) ? last : ids[0]
    const state = states[entity]
    const selected = state?.selected
    const path = getListPath(entity, state)
    const isAnalytics = entity === 'test-analytics'
    const analytics = useTestAnalytics({
        enabled: isAnalytics,
        revision: states['test-analytics'].revision,
        onUnauthorized
    })
    const results = entity === 'test-results'
    const hasFilters = results || entity === 'test-assignments'
    const precise = results || entity === 'tests'
    const result = useInfiniteList(path, {
        slot: entity,
        parse: precise ? parseTestJSON : undefined,
        getPageInfo: results ? getResultPageInfo : undefined,
        revision: state?.revision,
        delay: state?.q ? 300 : 0,
        onUnauthorized
    })

    useEffect(() => {
        if (!path || result.busy || result.error) {
            return
        }
        const hasRow = id => result.items.some(row => row.id === id)
        if (selected && !hasRow(selected)) {
            setSelected(null)
        }
        const source = origin.current
        const sameList = source?.entity === entity
        if (!editor && sameList && source.id && !hasRow(source.id)) {
            focusAfterRemoval(source.element, fallbackFocus.current)
        }
    }, [editor, entity, path, selected, result.items, result.busy, result.error])

    function setEntity(id) {
        setLastEntity(previous => ({ ...previous, [section]: id }))
    }

    function updateState(values) {
        setStates((s) => ({
            ...s,
            [entity]: { ...s[entity], ...values }
        }))
    }

    function setSelected(id) {
        updateState({ selected: id })
    }

    function params(values) {
        delete scroll.current[entity]
        updateState({ ...values, selected: null })
    }

    function refreshLists(savedEntity) {
        setStates(previous => getStatesAfterSave(previous, savedEntity))
    }

    function openBulk(event) {
        if (entity !== 'test-assignments') {
            return
        }
        origin.current = { element: event.currentTarget, entity }
        setEditor({ entity, bulk: true })
    }

    function openAnalyticsRecord(target, id, event, initialResult) {
        const allowed = [
            'test-assignments', 'test-results', 'collaborators', 'tests'
        ]
        if (!isAnalytics || !allowed.includes(target) || !id || editor) {
            return
        }
        const next = { entity: target, id }
        if (initialResult) {
            if (target !== 'test-results' || initialResult.result_id !== id) {
                return
            }
            next.initialResult = initialResult
        }
        const element = event.currentTarget
        const dialog = element.closest?.('dialog')
        const fallback = dialog?.querySelector('[data-detail-close]')
        origin.current = { element, entity, fallback }
        setEditor(next)
    }

    function filterOperation(operation_id) {
        const filters = { operation_id }
        params({
            filters, filterValues: filters, filtersOpen: true,
            q: '', filterDraft: null, filterError: null
        })
    }

    function open(id, event) {
        if (!path || results && !id) {
            return
        }
        origin.current = { element: event.currentTarget, id, entity }
        if (entity === 'accounts' && id !== null) {
            const account = result.items.find(row => row.id === id)
            if (account) {
                setEditor({ entity, id: account.login })
            }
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
            const { element, fallback } = origin.current ?? {}
            const available = fallback?.isConnected ? fallback :
                fallbackFocus.current
            const target = element?.isConnected && !element.disabled
                ? element : sameRow || available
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
        sectionTitle,
        setSection,
        showService,
        entities: currentEntities,
        entity,
        hasFilters,
        readOnly: results || isAnalytics,
        isAnalytics,
        analytics,
        scroll,
        setEntity,
        fallbackFocus,
        open,
        openBulk,
        openAnalyticsRecord,
        filterOperation,
        updateState,
        onUnauthorized,
        result,
        state,
        params,
        columns,
        selected,
        setSelected,
        close,
        editor,
        service,
        refreshLists
    }
}
