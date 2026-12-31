import {
    createContext,
    useCallback,
    useContext,
    useEffect,
    useLayoutEffect,
    useRef,
    useState
} from 'react'

export const CardSession = createContext({})

export function useCardSession(user) {
    const active = useRef([])
    const [pending, setPending] = useState(null)
    const userId = user?.id
    const restored = pending?.userId === userId ? pending : null
    const cardSession = { active, userId, restored }
    useCardGuard(pending !== null && !user)

    const onAuthChange = useCallback(next => {
        if (next.action === 'logout') {
            setPending(null)
        }
        const latest = active.current.at(-1)?.current
        if (next.action === 'check' && !next.user && latest) {
            setPending(latest)
        }
    }, [])

    // При входе карточка уже приняла свои данные или вошёл другой пользователь.
    useEffect(() => {
        if (user && pending) {
            setPending(null)
        }
    }, [user, pending])

    return { cardSession, onAuthChange }
}

function useCardGuard(dirty) {
    useEffect(() => {
        if (!dirty) {
            return
        }
        function protect(event) {
            event.preventDefault()
            event.returnValue = ''
        }
        window.addEventListener('beforeunload', protect)
        return () => window.removeEventListener('beforeunload', protect)
    }, [dirty])
}

export function useRestoredCard(entity) {
    const { restored } = useContext(CardSession)
    return restored?.entity === entity ? restored : null
}

export function useCardSnapshot(params) {
    const { entity, saved, draft, page, questions } = params
    const { pending, conflict, command, bulk } = params
    const { active, userId } = useContext(CardSession)
    const snapshot = useRef(null)
    // Продление и отмена могут ожидать подтверждения без правок формы.
    const dirty = Boolean(draft || pending || command)
    useCardGuard(dirty)

    // Фоновое обновление родителя сохраняет порядок открытых черновиков.
    useLayoutEffect(() => {
        const data = { userId, entity, saved, draft, page, questions, bulk }
        snapshot.current = dirty ? { ...data, pending, conflict, command } : null
    }, [userId, entity, saved, draft, page, questions, pending, conflict,
        command, dirty, bulk])

    useLayoutEffect(() => {
        if (!dirty || !userId) {
            return
        }
        active.current.push(snapshot)
        return () => {
            active.current = active.current.filter(entry => entry !== snapshot)
        }
    }, [active, userId, dirty])
}
