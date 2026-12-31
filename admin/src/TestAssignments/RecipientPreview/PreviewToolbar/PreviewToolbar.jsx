import React from "react"
import Button from '../../../Button'
import { getDecisionFilters } from '../helpers'
import styles from './PreviewToolbar.module.css'

export default function PreviewToolbar({ model }) {
    const { preview, showPage } = model
    const { decision, offset, limit, total, items } = preview
    const filters = getDecisionFilters()
    const keys = Object.keys(filters)
    const choices = keys.map(key => {
        const pressed = key === decision
        const filter = () => showPage(key, 0)
        return (
            <Button key={key} type="button" aria-pressed={pressed}
                onClick={filter}>{filters[key]}</Button>
        )
    })
    const previous = () => showPage(decision, offset - limit)
    const next = () => showPage(decision, offset + limit)
    const start = total ? offset + 1 : 0
    const end = offset + items.length
    const first = !offset
    const last = end === total
    return (
        <div className={styles.toolbar}>
            <div role="group" aria-label="Решение">{choices}</div>
            <div>
                <span role="status">{start}–{end} из {total}</span>
                <Button type="button" onClick={previous} disabled={first}>
                    Назад
                </Button>
                <Button type="button" onClick={next} disabled={last}>
                    Далее
                </Button>
            </div>
        </div>
    )
}
