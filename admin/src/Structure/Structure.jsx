import React from 'react'
import StructureEditor from './StructureEditor'
import StructureColumns from './StructureColumns'
import { useStructure } from './useStructure'
import styles from './Structure.module.css'

export default function Structure(props) {
    const { embedded = false } = props
    const model = useStructure(props)
    const { error, busy } = model
    const busyMessage = embedded ? 'Загрузка…' : 'Сохранение…'
    const title = embedded ? null : <h1 className={styles.title}>Оргструктура</h1>
    const notice = error ? (
        <p role="alert" className={styles.error}>
            {error}
        </p>
    ) : null
    const loading = busy ? <p role="status">{busyMessage}</p> : null
    const content = embedded ? (
        <StructureEditor model={model} />
    ) : (
        <StructureColumns model={model} />
    )

    return (
        <section className={styles.root}>
            {title}
            {notice}
            {loading}
            {content}
        </section>
    )
}
