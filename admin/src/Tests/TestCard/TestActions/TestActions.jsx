import React from "react"
import Button from '../../../Button'
import ConfirmationDialog from '../../../RecordCard/ConfirmationDialog'
import styles from './TestActions.module.css'

export default function TestActions({ model }) {
    const { busy, addSection, onPreview, onPublish } = model
    const { assignmentRestriction, dirty, assign } = model
    const props = { type: 'button', className: styles.action, disabled: busy }
    const [origin, setOrigin] = React.useState(null)
    const [bulk, setBulk] = React.useState(false)
    const disabled = busy || Boolean(assignmentRestriction)
    const message = dirty
        ? 'Будет назначена опубликованная версия без несохранённых правок.'
        : 'Для назначения будет выбрана последняя опубликованная версия.'
    const prompt = origin && {
        title: 'Назначить тест', message, origin, confirm: 'Продолжить', answer
    }
    const individual = !bulk
    const selectOne = () => setBulk(false)
    const selectMany = () => setBulk(true)

    function choose(event) {
        setBulk(false)
        setOrigin(event.currentTarget)
    }

    function answer(accepted) {
        setOrigin(null)
        if (accepted) {
            assign(origin, bulk)
        }
    }

    return (
        <>
            <Button {...props} onClick={addSection}>+ Новый раздел</Button>
            <Button {...props} onClick={onPreview}>Предпросмотр</Button>
            <Button {...props} onClick={onPublish}>Опубликовать</Button>
            <Button {...props} onClick={choose} disabled={disabled}
                aria-haspopup="dialog" title={assignmentRestriction}>
                Назначить
            </Button>
            <ConfirmationDialog prompt={prompt}>
                <div className={styles.choice}>
                    <label>
                        <input type="radio" name="assignment" checked={individual}
                            onChange={selectOne} />
                        Индивидуальное назначение
                    </label>
                    <label>
                        <input type="radio" name="assignment" checked={bulk}
                            onChange={selectMany} />
                        Массовое назначение
                    </label>
                </div>
            </ConfirmationDialog>
        </>
    )
}
