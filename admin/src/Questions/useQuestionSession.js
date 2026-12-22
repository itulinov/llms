import {
    createContext,
    useCallback,
    useContext,
    useEffect,
    useLayoutEffect,
    useRef,
    useState
} from 'react'

export const QuestionSession = createContext(null)

export function useQuestionSession(user) {
    const active = useRef(null)
    const [pending, setPending] = useState(null)
    const userId = user?.id
    const restored = pending?.userId === userId ? pending : null
    const questionSession = { active, userId, restored }
    useQuestionGuard(pending !== null && !user)

    const onAuthChange = useCallback(next => {
        if (next.action === 'logout') {
            setPending(null)
        }
        if (next.action === 'check' && !next.user && active.current) {
            setPending(active.current)
        }
    }, [])

    // При входе карточка уже приняла свои данные или вошёл другой пользователь.
    useEffect(() => {
        if (user && pending) {
            setPending(null)
        }
    }, [user, pending])

    return { questionSession, onAuthChange }
}

export function useQuestionGuard(dirty) {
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

export function useQuestionSnapshot(saved, draft, page) {
    const { active, userId } = useContext(QuestionSession)
    // В App нужна последняя правка до размонтирования карточки при HTTP 401.
    useLayoutEffect(() => {
        if (!draft || !userId) {
            return
        }
        active.current = { userId, saved, draft, page }
        return () => {
            active.current = null
        }
    }, [active, userId, saved, draft, page])
}
