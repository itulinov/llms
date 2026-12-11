import React from 'react'
import SignInContent from './SignInContent'

import styles from './SignIn.module.css'

export default function SignIn({ auth, client, login, setLogin, locked }) {
    return (
        <main className={styles.root}>
            <h1 className={styles.title}>Вход в Admin</h1>
            <SignInContent
                auth={auth}
                client={client}
                login={login}
                setLogin={setLogin}
                locked={locked}
            />
        </main>
    )
}
