import React from "react"
import AdminWorkspace from '../AdminWorkspace'
import { QuestionSession } from '../Questions/useQuestionSession'
import SignIn from './SignIn'
import { useApp } from './useApp'
import styles from './App.module.css'

export default function App() {
    const model = useApp()
    const { auth, client, login, setLogin, locked, questionSession } = model
    const { user, error } = auth
    const hasAdminAccess = user?.role === 'admin'

    function checkSession() {
        return client.current.check()
    }

    function logout() {
        return client.current.logout()
    }

    const screen = hasAdminAccess ? (
        <QuestionSession.Provider value={questionSession}>
            <AdminWorkspace
                key={user.id}
                user={user}
                onLogout={logout}
                onUnauthorized={checkSession}
                authError={error}
            />
        </QuestionSession.Provider>
    ) : (
        <SignIn
            auth={auth}
            client={client}
            login={login}
            setLogin={setLogin}
            locked={locked}
        />
    )

    return <div className={styles.root}>{screen}</div>
}
