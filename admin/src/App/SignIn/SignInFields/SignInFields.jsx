import React from 'react'
import styles from './SignInFields.module.css'
import LoginForm from '../LoginForm'

export default function SignInFields({ auth, client, login, setLogin, locked }) {
    if (auth.user?.role === 'employee') {
        return <p className={styles.root}>Нет доступа к администрированию.</p>
    }
    if (auth.unavailable) {
        return null
    }
    return (
        <LoginForm
            client={client}
            login={login}
            setLogin={setLogin}
            locked={locked}
        />
    )
}
