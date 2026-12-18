import React from 'react'
import styles from './CardMetadata.module.css'

const localDate = new Intl.DateTimeFormat('ru-RU', {
    day: '2-digit', month: '2-digit', year: 'numeric'
})
const localTime = new Intl.DateTimeFormat('ru-RU', {
    hour: '2-digit', minute: '2-digit'
})

function Entry({ label, timestamp, login, onOpenRelated }) {
    const date = timestamp && new Date(timestamp)
    return (
        <div>
            <dt>{label}</dt>
            <dd>
                {date ? (
                    <time dateTime={timestamp}>
                        {localDate.format(date)} {localTime.format(date)}
                    </time>
                ) : '—'}
                {login && (onOpenRelated ? (
                    <button type="button" aria-haspopup="dialog"
                        onClick={event => onOpenRelated('accounts', login, event.currentTarget)}>
                        {login}
                    </button>
                ) : <span>{login}</span>)}
            </dd>
        </div>
    )
}

export default function CardMetadata({ record, onOpenRelated }) {
    return (
        <dl className={styles.root} aria-label="Сведения о карточке">
            <Entry onOpenRelated={onOpenRelated} label="Создана" timestamp={record.created_at} login={record.created_by} />
            <Entry onOpenRelated={onOpenRelated} label="Изменена" timestamp={record.updated_at} login={record.updated_by} />
        </dl>
    )
}
