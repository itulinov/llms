import React from 'react'
import PositionCommonField from './PositionCommonField'
import StructureField from './StructureField'
import StructureRelations from './StructureRelations'
import { configs } from '../helpers'
import styles from './StructureForm.module.css'

export default function StructureForm({ model, formId }) {
    const { editor, save, setEditor, setDirty } = model
    const { type, value } = editor
    const { fields } = configs[type]

    function updateFields(changes) {
        setEditor({ ...editor, value: { ...value, ...changes } })
        setDirty(true)
    }

    function group(names) {
        return (
            <div className={styles.group}>
                {names.map(name => (
                    <StructureField
                        key={name}
                        name={name}
                        label={fields[name]}
                        statuses={configs[type].statuses}
                        card={value}
                        onChange={updateFields}
                    />
                ))}
            </div>
        )
    }

    return (
        <form className={styles.root} id={formId} onSubmit={save}>
            {group(['code', 'name', type === 'orgs' ? 'disp_name' : 'status'])}
            {type === 'positions' && (
                <div className={styles.group}>
                    <PositionCommonField value={value} onChange={updateFields} onOpen={model.openCommon} />
                </div>
            )}
            {type === 'subdivisions' && group(['formed_date', 'disbanded_date', 'is_disbanded'])}
            {type === 'positions' && group(['start_date', 'finish_date', 'is_boss'])}
            <StructureRelations
                type={type}
                value={value}
                onChange={updateFields}
                onOpenRelated={model.onOpenRelated}
            />
        </form>
    )
}
