import React from "react"
import Button from '../../../Button'
import styles from './TestActions.module.css'

export default function TestActions({ model }) {
    const { busy, addSection, onPreview, onPublish } = model
    const props = { type: 'button', className: styles.action, disabled: busy }

    return (
        <>
            <Button {...props} onClick={addSection}>+ Новый раздел</Button>
            <Button {...props} onClick={onPreview}>Предпросмотр</Button>
            <Button {...props} onClick={onPublish}>Опубликовать</Button>
        </>
    )
}
