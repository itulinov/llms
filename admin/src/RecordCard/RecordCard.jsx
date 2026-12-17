import React from 'react'
import CardHeader from './CardHeader'
import CardNavigation from './CardNavigation'
import styles from './RecordCard.module.css'

export default function RecordCard({
    title, onClose, formId, busy, sections, page, onChange, children
}) {
    return (
        <section className={styles.root}>
            <CardHeader
                title={title}
                onClose={onClose}
                formId={page === 'general' ? formId : undefined}
                busy={busy}
            />
            <div className={styles.layout}>
                <CardNavigation page={page} onChange={onChange} sections={sections} />
                <div className={styles.panel}>{children}</div>
            </div>
        </section>
    )
}
