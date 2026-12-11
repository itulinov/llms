import { useEffect, useState } from 'react'
import { structureApi as api, allStructure } from '../structure-api'
import { configs } from './helpers'
export function useStructure(props) {
    const {
        onUnauthorized,
        embedded = false,
        initialType,
        initialId = null,
        onDirty = () => {},
        onSaved = () => {},
        onBusy = () => {}
    } = props

    const [orgs, setOrgs] = useState([]),
        [org, setOrg] = useState(null),
        [subs, setSubs] = useState([]),
        [sub, setSub] = useState(null),
        [positions, setPositions] = useState({ items: [], total: 0 }),
        [offset, setOffset] = useState(0),
        [occupancy, setOccupancy] = useState('all'),
        [status, setStatus] = useState(''),
        [editor, setEditor] = useState(null),
        [dirty, setDirty] = useState(false),
        [busy, setBusy] = useState(false),
        [error, setError] = useState(''),
        [version, setVersion] = useState(0),
        [employeeQuery, setEmployeeQuery] = useState(''),
        [employees, setEmployees] = useState([]),
        [employee, setEmployee] = useState(''),
        [date, setDate] = useState('')
    useEffect(() => {
        onDirty(dirty)
    }, [dirty])
    useEffect(() => {
        onBusy(busy)
    }, [busy])
    useEffect(() => {
        if (!embedded) return
        let live = true
        setBusy(true)
        ;(initialId
            ? api(initialType + '/' + initialId)
            : Promise.resolve({
                  name: '',
                  code: '',
                  status: 'active',
                  is_boss: false,
                  is_disbanded: false,
                  org_id: null,
                  parent_id: null,
                  subdivision_id: null
              })
        )
            .then((value) => {
                if (live)
                    setEditor({
                        type: initialType,
                        value,
                        originalStatus: value.status
                    })
            })
            .catch(report)
            .finally(() => {
                if (live) setBusy(false)
            })
        return () => {
            live = false
        }
    }, [])
    const report = (e) => {
        setError(e.message)
        if (e.status === 401 || e.status === 403) onUnauthorized()
    }
    useEffect(() => {
        if (embedded) return
        let live = true
        allStructure('orgs')
            .then((d) => {
                if (live) setOrgs(d)
            })
            .catch(report)
        return () => {
            live = false
        }
    }, [version])
    useEffect(() => {
        if (embedded) return
        let live = true
        if (org)
            allStructure('subdivisions?org_id=' + org.id)
                .then((d) => {
                    if (live) setSubs(d)
                })
                .catch(report)
        else setSubs([])
        return () => {
            live = false
        }
    }, [org, version])
    useEffect(() => {
        if (embedded) return
        let live = true
        if (sub)
            api(
                `positions?subdivision_id=${sub.id}&limit=25&offset=${offset}&occupancy=${occupancy}&status=${status}`
            )
                .then((d) => {
                    if (live) setPositions(d)
                })
                .catch(report)
        else setPositions({ items: [], total: 0 })
        return () => {
            live = false
        }
    }, [sub, version, offset, occupancy, status])
    useEffect(() => {
        const f = (e) => {
            if (dirty) {
                e.preventDefault()
                e.returnValue = ''
            }
        }
        window.addEventListener('beforeunload', f)
        return () => window.removeEventListener('beforeunload', f)
    }, [dirty])
    const leave = () =>
        !dirty || window.confirm('Отменить несохранённые изменения?')
    function edit(type, value = {}) {
        if (!leave()) return
        setEditor({
            type,
            value: {
                name: '',
                code: '',
                ...(type === 'subdivisions'
                    ? {
                          org_id: org.id,
                          parent_id: null,
                          status: 'active',
                          is_disbanded: false
                      }
                    : {}),
                ...(type === 'positions'
                    ? { subdivision_id: sub.id, status: 'active', is_boss: false }
                    : {}),
                ...value
            },
            originalStatus: value.status
        })
        setDirty(false)
        setError('')
        setDate('')
        setEmployees([])
        setEmployee('')
    }
    async function save(e) {
        e.preventDefault()
        const { type, value, originalStatus } = editor
        if (
            value.status === 'close' &&
            originalStatus !== 'close' &&
            !window.confirm(
                type === 'subdivisions'
                    ? 'Закрытие подразделения не изменит состояние вложенных подразделений, штатных единиц и назначенных сотрудников. Продолжить?'
                    : 'Закрытие должности не открепит сотрудника автоматически. Продолжить?'
            )
        )
            return
        setBusy(true)
        try {
            const body = {}
            for (const k of Object.keys(configs[type].fields))
                body[k] = value[k] ?? null
            if (type === 'subdivisions') {
                body.org_id = value.org_id
                body.parent_id = value.parent_id || null
            }
            if (type === 'positions') body.subdivision_id = value.subdivision_id
            if (value.id) body.updated_at = value.updated_at
            const saved = await api(
                type + (value.id ? '/' + value.id : ''),
                value.id ? 'PUT' : 'POST',
                body
            )
            setEditor({ type, value: saved, originalStatus: saved.status })
            setDirty(false)
            setVersion((v) => v + 1)
            onSaved()
            setError('')
        } catch (e) {
            report(e)
        } finally {
            setBusy(false)
        }
    }
    async function assign(action) {
        setBusy(true)
        try {
            const v = editor.value
            const result = await api(`positions/${v.id}/${action}`, 'POST', {
                updated_at: v.updated_at,
                ...(action === 'assign' ? { collaborator_id: employee } : {}),
                date: date || null
            })
            setEditor({ ...editor, value: result.position })
            setVersion((v) => v + 1)
            onSaved()
            setError('')
        } catch (e) {
            report(e)
        } finally {
            setBusy(false)
        }
    }
    async function search() {
        setBusy(true)
        try {
            setEmployees(
                (
                    await api(
                        'collaborators?q=' +
                            encodeURIComponent(employeeQuery) +
                            '&status=active&limit=100'
                    )
                ).items
            )
        } catch (e) {
            report(e)
        } finally {
            setBusy(false)
        }
    }
    async function reload() {
        if (!leave()) {
            return
        }
        try {
            const { type, value } = editor
            const current = await api(type + '/' + value.id)
            edit(type, current)
        } catch (error) {
            report(error)
        }
    }

    function selectSubdivision(subdivision) {
        if (leave()) {
            setSub(subdivision)
            setOffset(0)
            setEditor(null)
            setDirty(false)
        }
    }

    return {
        error,
        busy,
        editor,
        save,
        setEditor,
        setDirty,
        leave,
        edit,
        date,
        setDate,
        dirty,
        assign,
        employeeQuery,
        setEmployeeQuery,
        search,
        employee,
        setEmployee,
        employees,
        sub,
        org,
        orgs,
        setOrg,
        setSub,
        selectSubdivision,
        reload,
        subs,
        occupancy,
        setOccupancy,
        setOffset,
        status,
        setStatus,
        positions,
        offset
    }
}
