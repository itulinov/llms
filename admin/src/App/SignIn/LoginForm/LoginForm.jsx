import React from 'react'
import Button from '../../../Button'
import Input from '../../../Input'
import styles from './LoginForm.module.css'

export default function LoginForm({ client, login, setLogin, locked }) {
    function changeLogin(event) {
        setLogin(event.target.value)
    }

    async function submit(event) {
        event.preventDefault()
        const { elements } = event.currentTarget
        const username = elements.login.value
        const password = elements.password.value
        try {
            await client.current.login(username, password)
        } finally {
            elements.password.value = ''
        }
    }

    return (
        <form className={styles.root} onSubmit={submit}>
            <label className={styles.label}>
                Логин
                <Input
                    name="login"
                    value={login}
                    onChange={changeLogin}
                    autoComplete="username"
                    required
                />
            </label>
            <label className={styles.label}>
                Пароль
                <Input
                    name="password"
                    type="password"
                    autoComplete="current-password"
                    required
                />
            </label>
            <Button disabled={locked}>Войти</Button>
        </form>
    )
}
