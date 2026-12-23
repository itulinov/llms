import { useEffect, useState, useRef } from 'react'
import { createAuth } from '../auth'
import { useCardSession } from './useCardSession'

export function useApp() {
    const [auth, setAuth] = useState({ busy: true, user: null })
    const client = useRef(null)
    const [login, setLogin] = useState('')
    const [locked, setLocked] = useState(false)
    const lockedUntil = useRef(0)
    const { cardSession, onAuthChange } = useCardSession(auth.user)
    useEffect(() => {
        const c = createAuth(next => {
            onAuthChange(next)
            setAuth(next)
        })
        client.current = c
        c.check()
        return () => c.dispose()
    }, [onAuthChange])
    useEffect(() => {
        if (auth.retry) lockedUntil.current = Date.now() + auth.retry * 1000
    }, [auth.retry])
    useEffect(() => {
        const t = setInterval(
            () => setLocked(Date.now() < lockedUntil.current),
            250
        )
        return () => clearInterval(t)
    }, [])

    return { auth, client, login, setLogin, locked, cardSession }
}
