import React from "react"
import Button from '../Button'
import ObjectPicker from './ObjectPicker'
import RelationField from '../RecordCard/RelationField'
import { useRelationPicker } from './useRelationPicker'
import styles from './RelationPicker.module.css'

export default function RelationPicker(props) {
    const { label, objectName, entity, path = entity, lookup } = props
    const { id, name, onOpen, disabled, hint, columns, isAvailable } = props
    const picker = useRelationPicker(props)
    const { trigger, menu, clear, choose, open, close, context } = picker
    const chooseLabel = 'Выбрать ' + objectName
    const clearLabel = 'Очистить ' + objectName
    const field = lookup?.field
    const prefix = id && (
        <Button type="button" className={styles.clear} title="Очистить"
            aria-label={clearLabel} onClick={clear}>
            <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
                <path d="M2 2L10 10M10 2L2 10" stroke="currentColor"
                    strokeWidth="1.6" />
            </svg>
        </Button>
    )
    const popup = id && (
        <div ref={menu} popover="auto" role="menu" className={styles.menu}>
            <Button type="button" role="menuitem" onClick={clear}>
                Очистить
            </Button>
        </div>
    )
    const dialog = picker.picking && (
        <ObjectPicker label={label} path={path} value={id} lookup={lookup}
            columns={columns} isAvailable={isAvailable}
            onChoose={choose} onClose={close} />
    )

    return (
        <div className={styles.root}>
            <dl className={styles.relation}>
                <RelationField label={label} entity={entity} id={id}
                    value={name} empty="" hint={hint} hintId={picker.hintId}
                    prefix={prefix} onOpen={onOpen} {...context} />
            </dl>
            {popup}
            <Button ref={trigger} disabled={disabled} data-field={field}
                aria-describedby={picker.description}
                type="button" aria-label={chooseLabel} title={chooseLabel}
                aria-haspopup="dialog" onClick={open}>…</Button>
            {dialog}
        </div>
    )
}
