import React, { useState } from 'react'
import Button from '../../../Button'
import ObjectPicker from '../../../EntityLookup/ObjectPicker'
import RelationField from '../../../RecordCard/RelationField'
import { statusLabels } from '../../helpers'
import styles from './PositionCommonField.module.css'

export default function PositionCommonField({ value, onChange, onOpen }) {
    const [picking, setPicking] = useState(false)
    function choose(item) {
        const id = item.id
        if (id !== (value.position_common_id || null)) {
            onChange({ position_common_id: id, position_common_name: item.name })
        }
        setPicking(false)
    }

    return (
        <div className={styles.root}>
            <dl className={styles.relation}>
                <RelationField
                    label="Типовая должность"
                    entity="position_commons"
                    id={value.position_common_id}
                    value={value.position_common_name}
                    empty="Не выбрано"
                    onOpen={onOpen}
                />
            </dl>
            <Button
                type="button"
                aria-label="Выбрать типовую должность"
                title="Выбрать типовую должность"
                aria-haspopup="dialog"
                onClick={() => setPicking(true)}>…</Button>
            {picking && (
                <ObjectPicker
                    label="Типовая должность"
                    path="position_commons"
                    value={value.position_common_id}
                    statusLabels={statusLabels}
                    onChoose={choose}
                    onClose={() => setPicking(false)}
                />
            )}
        </div>
    )
}
