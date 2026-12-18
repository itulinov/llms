import React, { useEffect, useEffectEvent, useState } from 'react'
import RecordCard from '../RecordCard'
import RelationField from '../RecordCard/RelationField'
import { structureApi } from '../structure-api'
import styles from './AccountCard.module.css'

export default function AccountCard({ login, onClose, onOpenRelated, onUnauthorized }) {
    const [account, setAccount] = useState(null)
    const [error, setError] = useState('')
    const [revision, setRevision] = useState(0)
    const checkSession = useEffectEvent(() => onUnauthorized?.())

    useEffect(() => {
        const controller = new AbortController()
        const { signal } = controller
        const query = new URLSearchParams({ login })
        structureApi('accounts/by-login?' + query, 'GET', undefined, signal)
            .then(result => {
                if (!signal.aborted) setAccount(result)
            })
            .catch(e => {
                if (signal.aborted) return
                if (e.status === 401 || e.status === 403) checkSession()
                setError(e.status === 404 ? 'Пользователь не найден' : 'Не удалось загрузить пользователя.')
            })
        return () => controller.abort()
    }, [login, revision])

    function openEmployee(entity, id, origin) {
        onOpenRelated(entity, id, origin, () => setRevision(n => n + 1))
    }

    return (
        <RecordCard record={account || {}} title={(account?.login || login) + ' — Пользователь'}
            onClose={onClose} page="general" onChange={() => {}}>
            {error ? <p role="alert">{error}</p> : !account ? <p role="status">Загрузка…</p> : (
                <dl className={styles.fields}>
                    <RelationField label="Логин" value={account.login} />
                    <RelationField label="Роль" value={account.role === 'admin' ? 'Администратор' : 'Сотрудник'} />
                    <RelationField label="Статус" value={account.is_active ? 'Активен' : 'Заблокирован'} />
                    <RelationField label="Сотрудник" entity="collaborators" empty=""
                        id={account.collaborator_id} value={account.fullname} onOpen={openEmployee} />
                </dl>
            )}
        </RecordCard>
    )
}
