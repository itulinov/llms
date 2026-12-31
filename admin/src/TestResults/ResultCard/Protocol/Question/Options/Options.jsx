import React from "react"
import { getOptionsByType } from './helpers'
import Option from './Option'
import styles from './Options.module.css'

export default function Options({ row }) {
    const group = getOptionsByType(row)
    if (!group) {
        return null
    }

    if (!group.items) {
        return (
            <p className={styles.note}>
                Порядок вариантов не сохранился. В ответах указаны UUID.
            </p>
        )
    }

    const { title, items, right = [] } = group
    const single = !right.length

    return (
        <div className={styles.options}>
            <div>
                <h4>{title}</h4>
                <ol>
                    {items.map(item => (
                        <Option key={item.id} item={item} />
                    ))}
                </ol>
            </div>
            <div hidden={single}>
                <h4>Справа</h4>
                <ol>
                    {right.map(item => (
                        <Option key={item.id} item={item} />
                    ))}
                </ol>
            </div>
            <p hidden={single} className={styles.note}>
                Значения справа, совпадающие без учёта регистра и различий
                в пробелах, взаимозаменяемы.
            </p>
        </div>
    )
}
