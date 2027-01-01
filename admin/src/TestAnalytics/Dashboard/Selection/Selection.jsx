import React from "react"
import Button from '../../../Button'
import { getSelection } from '../helpers'
import styles from './Selection.module.css'

export default function Selection({ analytics, row }) {
    const dialog = React.useRef(null)
    React.useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        return () => node.close()
    }, [])

    const { details, closeDetails, openDetails, retryDetails } = analytics
    const info = getSelection(row, details)
    const { title, reading, comparison, distribution, options } = info
    const parts = options.length > 1 ? options.map(option => {
        const change = () => openDetails(option.params)
        return (
            <Button key={option.label} type="button" aria-pressed={option.active}
                onClick={change}>{option.label}</Button>
        )
    }) : null
    const compare = () => openDetails(comparison)
    const switchPeriod = comparison ? (
        <Button type="button" onClick={compare}>{info.caption}</Button>
    ) : null
    const show = () => analytics.selectReport('distribution', distribution)
    const answers = distribution ? (
        <Button type="button" onClick={show}>Ответы по редакции</Button>
    ) : null
    const success = !details.error
    const current = details.query.comparison_side !== 'previous'
    const period = current ? 'Текущий период' : 'Прошлый период'

    return (
        <dialog ref={dialog} className={styles.dialog} aria-label={title}
            onCancel={closeDetails}>
            <h2>{title}</h2>
            <p>{reading.basis} · {period}</p>
            <strong>{info.value} {info.ratio}</strong>
            <div>{parts}{switchPeriod}</div>
            <p role="status">{info.status}</p>
            <div>
                <Button type="button" onClick={retryDetails} hidden={success}>
                    Повторить
                </Button>
                {answers}
                <Button type="button" onClick={closeDetails}>Закрыть</Button>
            </div>
        </dialog>
    )
}
