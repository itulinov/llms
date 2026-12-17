import React, { useLayoutEffect, useRef, useState } from 'react'
import Button from '../../../Button'
import EntityLookup from '../../../EntityLookup'
import RelationField from '../../../RecordCard/RelationField'
import { statusLabels } from '../../helpers'
import styles from './PositionCommonField.module.css'

function formatOption({ name, code, status }) {
    return [name, code || 'Без кода', statusLabels[status]].join(' · ')
}

function Picker({ value, onChoose, onClose }) {
    const dialog = useRef(null)
    const [choice, setChoice] = useState({
        id: value.position_common_id || null,
        name: value.position_common_name || null
    })

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        return () => node.close()
    }, [])

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        onClose()
    }

    return (
        <dialog
            ref={dialog}
            className={styles.picker}
            aria-label="Выбор типовой должности"
            onCancel={cancel}
            onKeyDown={event => {
                if (event.key === 'Enter' && event.target.tagName === 'INPUT') {
                    event.preventDefault()
                }
            }}>
            <EntityLookup
                label="Типовая должность"
                path="position_commons"
                value={choice.id}
                formatOption={formatOption}
                onChange={(id, item) => setChoice({ id, name: item?.name || null })}
            />
            <footer>
                <Button type="button" onClick={() => onChoose(choice)}>Выбрать</Button>
                <Button type="button" onClick={cancel}>Отмена</Button>
            </footer>
        </dialog>
    )
}

export default function PositionCommonField({ value, onChange, onOpen }) {
    const [picking, setPicking] = useState(false)
    function choose({ id, name }) {
        if (id !== (value.position_common_id || null)) {
            onChange({ position_common_id: id, position_common_name: name })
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
            {picking && <Picker value={value} onChoose={choose} onClose={() => setPicking(false)} />}
        </div>
    )
}
