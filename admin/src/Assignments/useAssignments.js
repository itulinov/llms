import { useState, useEffect } from 'react'
import { structureApi } from '../structure-api'

export function useAssignments(props) {
    const { id, onUnauthorized } = props
    const [state, setState] = useState(null),
        [history, setHistory] = useState({ items: [], total: 0 }),
        [offset, setOffset] = useState(0),
        [error, setError] = useState(''),
        [busy, setBusy] = useState(false)
    async function load() {
        setBusy(true)
        try {
            setState(await structureApi(`collaborators/${id}/positions`))
            setHistory(
                await structureApi(
                    `collaborators/${id}/position-history?offset=${offset}`
                )
            )
            setError('')
        } catch (e) {
            setError(e.message)
            if (e.status === 401 || e.status === 403) onUnauthorized()
        } finally {
            setBusy(false)
        }
    }
    useEffect(() => {
        load()
    }, [id, offset])
    async function main(position_id) {
        setBusy(true)
        try {
            setState(
                await structureApi(`collaborators/${id}/main-position`, 'PUT', {
                    position_id,
                    updated_at: state.collaborator.updated_at
                })
            )
            setHistory(
                await structureApi(
                    `collaborators/${id}/position-history?offset=${offset}`
                )
            )
            setError('')
        } catch (e) {
            setError(e.message)
        } finally {
            setBusy(false)
        }
    }

    return { error, busy, load, state, main, history, offset, setOffset }
}
