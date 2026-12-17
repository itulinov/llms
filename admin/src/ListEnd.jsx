import React from 'react'
import Button from './Button'

export default function ListEnd({ list }) {
    return (
        <div ref={list.marker} style={{ minHeight: 1 }}>
            {list.busy && <span role="status">Загрузка…</span>}
            {list.error && (
                <div role="alert">
                    {list.error}
                    <Button type="button" onClick={list.retry}>Повторить</Button>
                </div>
            )}
        </div>
    )
}
