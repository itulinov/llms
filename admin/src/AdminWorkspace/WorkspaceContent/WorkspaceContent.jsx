import React from "react"
import Button from '../../Button'
import RecordList from './RecordList'
import TestAnalytics from '../../TestAnalytics/TestAnalytics'
import styles from './WorkspaceContent.module.css'

export default function WorkspaceContent({ model, authError, onUnauthorized }) {
    const { entity, sectionTitle } = model
    const className = entity ? styles.structure : styles.root
    const content = model.isAnalytics ? (
        <TestAnalytics model={model} />
    ) : entity ? (
        <RecordList model={model} />
    ) : (
        <section>
            <h1 className={styles.title}>{sectionTitle}</h1>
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
