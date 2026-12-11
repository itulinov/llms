import React from 'react'
import AdminWorkspace from '../AdminWorkspace'
import SignIn from './SignIn'
import { useApp } from './useApp'
import styles from './App.module.css'

export default function App() {
    const { auth, client, login, setLogin, locked } = useApp()
    const { user, error } = auth
    const hasAdminAccess = user?.role === 'admin'

    function checkSession() {
        return client.current.check()
    }

    function logout() {
        return client.current.logout()
    }

    const screen = hasAdminAccess ? (
        <AdminWorkspace
            user={user}
            onLogout={logout}
            onUnauthorized={checkSession}
            authError={error}
        />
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
