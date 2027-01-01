import React from "react"
import styles from './Mark.module.css'

function Mark({ mark, select, show, hide }) {
    const { row, shape, hit, swatch, name, value } = mark
    const { color, query, hint } = row
    const title = name ? <text {...name}>{name.text}</text> : null
    const amount = value ? <text {...value}>{value.text}</text> : null
    const glyph = swatch ?? shape
    const disabled = !query
    const reveal = event => show(event, hint)
    const segment = swatch ? (
        <rect {...shape} fill={color} className={styles.segment}
            onPointerEnter={reveal} onPointerLeave={hide} onClick={choose} />
    ) : null

    function choose() {
        hide()
        if (query) {
            select(row)
        }
    }

    function keyDown(event) {
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault()
            choose()
        }
        if (event.key === 'Escape') {
            hide()
        }
    }

    const button = (
        <g tabIndex="0" role="button" className={styles.mark}
            aria-label={hint} aria-disabled={disabled}
            onPointerEnter={reveal} onPointerLeave={hide}
            onFocus={reveal} onBlur={hide}
            onKeyDown={keyDown} onClick={choose}>
            <rect className={styles.hit} {...hit} />
            <rect {...glyph} fill={color} stroke="white" />
            {title}
            {amount}
        </g>
    )
    return <>{segment}{button}</>
}

export default React.memo(Mark)
