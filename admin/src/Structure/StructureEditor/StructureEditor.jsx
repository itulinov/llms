import React from 'react'
import Button from '../../Button'
import styles from './StructureEditor.module.css'
import StructureForm from '../StructureForm'
import PositionAssignment from '../PositionAssignment'
import { configs } from '../helpers'

export default function StructureEditor({ model }) {
    const { editor, busy, reload, save, setEditor, setDirty } = model
    if (!editor) {
        return null
    }
    const reloadDisabled = busy || !editor.value.id
    return (
        <div className={styles.root}>
            <h2 className={styles.heading}>{configs[editor.type].title}</h2>
            <StructureForm
                save={save}
                editor={editor}
                setEditor={setEditor}
                setDirty={setDirty}
                busy={busy}
            />
            <Button disabled={reloadDisabled} onClick={reload}>
                Загрузить актуальную карточку
            </Button>
            {editor.type === 'positions' && editor.value.id && (
                <PositionAssignment model={model} />
            )}
        </div>
    )
}
