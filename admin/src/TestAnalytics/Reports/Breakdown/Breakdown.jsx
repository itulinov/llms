import React from "react"
import Button from '../../../Button'
import { getQuestionActions } from '../../Questions/helpers'
import { getIdentifiers } from '../groups'
import styles from './Breakdown.module.css'

export default function Breakdown({ row, analytics, close, select }) {
    const dialog = React.useRef(null)
    React.useLayoutEffect(() => {
        const element = dialog.current
        element.showModal()
        return () => element.close()
    }, [])

    const { point, label, note, readings } = row
    const identifiers = getIdentifiers(point)
    const ids = identifiers.map(id => <span key={id}>{id}</span>)
    const actions = getQuestionActions(analytics.applied.report, point)
    const links = actions.map(action => {
        const show = () => analytics.selectReport(action.report, action.patch)
        return (
            <Button key={action.report} type="button" onClick={show}>
                {action.label}
            </Button>
        )
    })
    const metrics = readings.map(reading => {
        const { metric, name, value, ratio, basis, sample, excluded } = reading
        const choose = () => select(reading)
        const disabled = !reading.query
        return (
            <div key={metric.id}>
                <Button type="button" disabled={disabled} onClick={choose}>
                    {name} · {value}
                </Button>
                <span>{ratio}</span>
                <span>{basis}</span>
                <span>В выборке {sample} · Исключено {excluded}</span>
            </div>
        )
    })

    return (
        <dialog ref={dialog} className={styles.dialog}
            aria-label={label} onCancel={close}>
            <header>
                {links}
                <Button type="button" onClick={close}>Закрыть</Button>
            </header>
            <h2>{label}</h2>
            <p>{note}</p>
            <p>{point.question_content}</p>
            <div className={styles.ids}>{ids}</div>
            <div className={styles.metrics}>{metrics}</div>
        </dialog>
    )
}
