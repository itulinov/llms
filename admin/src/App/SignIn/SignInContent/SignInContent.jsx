import React from 'react'
import Button from '../../../Button'
import styles from './SignInContent.module.css'
import SignInFields from '../SignInFields'

export default function SignInContent({ auth, client, login, setLogin, locked }) {
    if (auth.busy) {
        return <p role="status">Проверяем доступ…</p>
    }

    const error = auth.error ? (
        <p role="alert" className={styles.error}>
            {auth.error}
        </p>
    ) : null
    const retryButton =
        auth.unavailable || auth.user ? (
            <Button onClick={retry}>Повторить проверку</Button>
        ) : null
    const logoutButton =
        auth.user || auth.logoutPending ? (
            <Button onClick={logout}>Выйти</Button>
        ) : null

    function logout() {
        return client.current.logout()
    }

    function retry() {
        if (auth.logoutPending) {
            return logout()
        }
        return client.current.check()
    }

    return (
        <div className={styles.root}>
            {error}
            <SignInFields
                auth={auth}
                client={client}
                login={login}
                setLogin={setLogin}
                locked={locked}
            />
            {retryButton}
            {logoutButton}
        </div>
    )
}
