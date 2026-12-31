import {
    act,
    createElement,
    useState
} from '../admin/node_modules/react/index.js'
import { createRoot } from '../admin/node_modules/react-dom/client.js'
import {
    CardSession,
    useCardSession
} from '../admin/src/App/useCardSession.js'

// Подменяем только транспорт. Хуки карточки и сессии монтируются вместе,
// чтобы проверить регистрацию снимка, эффекты, размонтирование и новый вход.
export async function openAdminCard(t, params) {
    const { initialId, first, useModel, admin } = params
    const doc = new EventTarget()
    globalThis.document = doc
    globalThis.window = Object.assign(new EventTarget(), {
        document: doc, HTMLIFrameElement: class {}
    })
    globalThis.IS_REACT_ACT_ENVIRONMENT = true
    const root = createRoot({
        nodeType: 1, nodeName: 'DIV', tagName: 'DIV', ownerDocument: doc,
        addEventListener() {}
    })
    t.after(async () => {
        await act(() => root.unmount())
        delete globalThis.IS_REACT_ACT_ENVIRONMENT
        delete globalThis.window
        delete globalThis.document
    })
    const calls = []
    const replies = first ? [first] : []
    t.mock.method(globalThis, 'fetch', async (path, options) => {
        const { method, headers, body, signal } = options
        calls.push({ path, method, headers, body, signal })
        const reply = replies.shift()
        if (!reply) {
            throw new Error('Лишний запрос ' + method + ' ' + path)
        }
        if (reply instanceof Error) {
            throw reply
        }
        return reply
    })
    const log = { busy: [], dirty: [], saved: 0, unauthorized: 0 }
    const props = {
        onBusy: value => log.busy.push(value),
        onDirty: value => log.dirty.push(value),
        onSaved: () => log.saved++,
        onUnauthorized: () => log.unauthorized++
    }
    let model, auth
    function Screen({ target }) {
        model = useModel({ ...props, initialId: target })
        return null
    }
    function Shell({ target }) {
        const [user, setUser] = useState({ id: admin })
        const session = useCardSession(user)
        auth = (action, next) => {
            session.onAuthChange({ action, user: next })
            setUser(next)
        }
        if (!user) {
            return null
        }
        const value = session.cardSession
        const child = createElement(Screen, { key: user.id, target })
        return createElement(CardSession.Provider, { value }, child)
    }
    function show(target) {
        const shell = createElement(Shell, { target })
        return act(() => root.render(shell))
    }
    await show(initialId)
    const login = account => act(() => auth('login', { id: account }))
    const expire = () => act(() => auth('check', null))
    const logout = () => act(() => auth('logout', null))
    const call = async (method, ...args) => {
        let result
        await act(async () => {
            result = await model[method](...args)
        })
        return result
    }
    return {
        card: () => model, call, calls, replies, show, expire, login, logout, log
    }
}
