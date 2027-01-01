import React from "react"
import Button from '../../../Button'
import Details from '../../Details'
import { useDetailsDialog } from '../../useAnalyticsDetails'
import { getSelection } from '../helpers'
import styles from './Selection.module.css'

export default function Selection({ analytics, row }) {
    const { dialog, close } = useDetailsDialog(analytics)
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
    const main = !details.participant
    const status = success ? 'status' : 'alert'
    const ready = Boolean(details.data && !details.busy)
    const noActions = !parts && !switchPeriod && !answers && main && success

    return (
        <dialog ref={dialog} className={styles.dialog} aria-label={title}
            onCancel={closeDetails}>
            <header className={styles.heading}>
                <h2>{title}</h2>
                <Button type="button" ref={close} data-detail-close
                    onClick={closeDetails}>Закрыть</Button>
            </header>
            <div>
                <strong>{info.value} {info.ratio}</strong>
                <span>{reading.basis}</span>
                <span>{info.side}</span>
            </div>
            <div hidden={noActions}>
                {parts}{switchPeriod}{answers}
                <Button type="button" hidden={main}
                    onClick={analytics.backToParticipants}>К участникам</Button>
                <Button type="button" onClick={retryDetails} hidden={success}>
                    Повторить
                </Button>
            </div>
            <p role={status} hidden={ready}>{info.status}</p>
            <Details analytics={analytics} />
        </dialog>
    )
}
