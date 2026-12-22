import React from "react"
import Input from '../../Input'
import { getQuestionTypes } from '../answers'
import styles from './ChoiceLimit.module.css'

export default function ChoiceLimit({ card, updateData }) {
    const types = getQuestionTypes()
    if (card.type !== types.multiple) {
        return null
    }

    const { settings } = card.data
    const limit = settings.max_choices ?? ''

    function change(event) {
        const max_choices = event.target.value || null
        updateData({ settings: { ...settings, max_choices } })
    }

    return (
        <label className={styles.limit}>
            Максимальное количество выбираемых вариантов ответа
            <Input type="text" inputMode="numeric" name="max_choices"
                className={styles.input} value={limit} onChange={change} />
        </label>
    )
}
