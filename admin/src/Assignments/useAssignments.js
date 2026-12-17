import { useInfiniteList } from '../useInfiniteList'
import { useState, useEffect } from 'react'
import { structureApi } from '../structure-api'

export function useAssignments(props) {
    const { id, onUnauthorized } = props
    const [state, setState] = useState(null),
        [revision, setRevision] = useState(0),
        [error, setError] = useState(''),
        [busy, setBusy] = useState(false)
    const history = useInfiniteList(`collaborators/${id}/position-history`, {
        revision, onUnauthorized
    })
    async function load(refresh = true) {
        setBusy(true)
        try {
            setState(await structureApi(`collaborators/${id}/positions`))
            if (refresh) setRevision(v => v + 1)
            setError('')
        } catch (e) {
            setError(e.message)
            if (e.status === 401 || e.status === 403) onUnauthorized()
        } finally {
            setBusy(false)
        }
    }
    useEffect(() => {
        load(false)
    }, [id])
    async function main(position_id) {
        setBusy(true)
        try {
            const previous = state.collaborator.updated_at
            const result = await structureApi(`collaborators/${id}/main-position`, 'PUT', {
                position_id,
                updated_at: previous
            })
            setState(result)
            props.onMainChange(result.collaborator, previous)
            setRevision(v => v + 1)
            setError('')
        } catch (e) {
            setError(e.message)
        } finally {
            setBusy(false)
        }
    }

    return { error, busy, load, state, main, history }
}
