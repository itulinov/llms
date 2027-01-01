import React from "react"
import Button from '../../../Button'
import styles from './Legend.module.css'

export default function Legend({ legend, line, setLine }) {
    if (!legend?.length) {
        return null
    }

    if (legend.length === 1) {
        return <span className={styles.legend}>{legend[0].name}</span>
    }

    const buttons = legend.map(entry => {
        const { color, index, name } = entry
        const active = line === index
        const style = { borderColor: color }
        const next = active ? null : index
        const toggle = () => setLine(next)
        return (
            <Button type="button" key={index} aria-pressed={active}
                onClick={toggle} style={style}>{name}</Button>
        )
    })

    return (
        <div className={styles.legend} aria-label="Выделить ряд" role="group">
            {buttons}
        </div>
    )
}
