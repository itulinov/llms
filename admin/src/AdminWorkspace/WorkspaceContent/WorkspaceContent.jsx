import React from 'react'
import Button from '../../Button'
import RecordList from './RecordList'
import styles from './WorkspaceContent.module.css'

export default function WorkspaceContent({ model, authError, onUnauthorized }) {
    const { entity, section, sections } = model
    const employees = section === 'structure' && entity === 'collaborators'
    const className = employees ? styles.employees : styles.root
    const title = sections.find(([id]) => id === section)?.[2]
    const content =
        section === 'structure' ? (
            <RecordList model={model} />
        ) : (
            <section>
                <h1 className={styles.title}>{title}</h1>
                <p>
                    Раздел находится в разработке. Функциональность появится в
                    следующих версиях LMS.
                </p>
            </section>
        )
    const notice = authError ? (
        <p role="alert">
            {authError}
            <Button onClick={onUnauthorized}>Повторить проверку</Button>
        </p>
    ) : null

    return (
        <main className={className}>
            {notice}
            {content}
        </main>
    )
}
