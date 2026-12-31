import React from "react"
import Button from '../../../../Button'
import { getProtocolPage } from '../helpers'
import styles from './Pagination.module.css'

export default function Pagination({ request, show, label }) {
    const region = React.useRef(null)
    const page = getProtocolPage(request)
    const first = page?.previous == null
    const last = page?.next == null
    const status = page ? label + ' — ' + page.total : ''
    const range = page?.range
    function move(offset) {
        region.current.focus()
        show(offset)
    }
    const previous = () => move(page.previous)
    const next = () => move(page.next)

    return (
        <div ref={region} className={styles.pages} role="group"
            aria-label={label} tabIndex="-1">
            <span role="status"><span>{status}</span>{range}</span>
            <Button onClick={previous} hidden={first}>Назад</Button>
            <Button onClick={next} hidden={last}>Далее</Button>
        </div>
    )
}
