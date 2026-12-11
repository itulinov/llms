import React from 'react'
import Button from '../../Button'
import StructureField from './StructureField'
import StructureRelations from './StructureRelations'
import { configs } from '../helpers'
import styles from './StructureForm.module.css'

export default function StructureForm({
    save,
    editor,
    setEditor,
    setDirty,
    busy
}) {
    const { type, value } = editor
    const fields = Object.entries(configs[type].fields)

    function updateFields(changes) {
        setEditor({ ...editor, value: { ...value, ...changes } })
        setDirty(true)
    }

    return (
        <form className={styles.root} onSubmit={save}>
            {fields.map(([name, label]) => (
                <StructureField
                    key={name}
                    name={name}
                    label={label}
                    value={value[name]}
                    onChange={updateFields}
                />
            ))}
            <StructureRelations
                type={type}
                value={value}
                onChange={updateFields}
            />
            <Button disabled={busy}>Сохранить</Button>
        </form>
    )
}
