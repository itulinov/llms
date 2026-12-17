import React from 'react'
import StructureEditor from './StructureEditor'
import StructureColumns from './StructureColumns'
import { useStructure } from './useStructure'
import styles from './Structure.module.css'

export default function Structure(props) {
    const { embedded = false } = props
    const model = useStructure(props)
    const { error, busy } = model
    if (embedded) {
        return (
            <StructureEditor
                model={model}
                initialType={props.initialType}
                onClose={props.onClose}
                closePrompt={props.closePrompt}
            />
        )
    }

    return (
        <section className={styles.root}>
            <h1 className={styles.title}>Оргструктура</h1>
            {error && <p role="alert" className={styles.error}>{error}</p>}
            {busy && <p role="status">Сохранение…</p>}
            <StructureColumns model={model} />
        </section>
    )
}
