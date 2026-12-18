import React from 'react'
import RelationPicker from '../../../EntityLookup/RelationPicker'
import { statusLabels } from '../../helpers'

const columns = [
    ['Название', item => item.name],
    ['Статус', item => statusLabels[item.status]]
]

export default function PositionCommonField({ value, onChange, onOpen }) {
    return (
        <RelationPicker label="Типовая должность" objectName="типовую должность"
            entity="position_commons" columns={columns} onOpen={onOpen}
            id={value.position_common_id} name={value.position_common_name}
            onChange={item => onChange({
                position_common_id: item?.id ?? null,
                position_common_name: item?.name ?? null
            })} />
    )
}
