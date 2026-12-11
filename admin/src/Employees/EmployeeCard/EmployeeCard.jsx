import React from 'react'
import { useState } from 'react'
import CardHeader from './CardHeader'
import CardNavigation from './CardNavigation'
import CardPanel from './CardPanel'
import styles from './EmployeeCard.module.css'

export default function EmployeeCard({ model, onClose, onUnauthorized }) {
    const { card, busy, mayLeave, setCard, setDirty } = model
    const [page, setPage] = useState('general')
    const title = card.fullname
        ? card.fullname + ' — Сотрудник'
        : 'Новый сотрудник'
    const saveVisible = page === 'general'

    function back() {
        if (mayLeave()) {
            setCard(null)
            setDirty(false)
        }
    }

    return (
        <section className={styles.root}>
            <CardHeader
                title={title}
                onClose={onClose || back}
                saveVisible={saveVisible}
                busy={busy}
            />
            <div className={styles.layout}>
                <CardNavigation
                    page={page}
                    onChange={setPage}
                    persisted={Boolean(card.id)}
                />
                <CardPanel
                    page={page}
                    model={model}
                    onUnauthorized={onUnauthorized}
                />
            </div>
        </section>
    )
}
