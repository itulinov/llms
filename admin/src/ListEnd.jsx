import React from 'react'
import Button from './Button'
import CardMessage from './RecordCard/CardMessage'

export default function ListEnd({ list, inCard = false }) {
    return (
        <div ref={list.marker} style={{ minHeight: 1 }}>
            <CardMessage inline={!inCard} error={list.error} status={list.busy && 'Загрузка…'} />
            {list.error && <Button type="button" onClick={list.retry}>Повторить</Button>}
        </div>
    )
}
