import React from 'react'
import Button from '../../Button'

import styles from './Pagination.module.css'
export default function Pagination({ model }) {
    const { state, busy, setStates, entity, result } = model
    return (
        <footer className={styles.root}>
            <Button
                disabled={!state.offset || busy}
                onClick={() =>
                    setStates((s) => ({
                        ...s,
                        [entity]: { ...state, offset: state.offset - state.limit }
                    }))
                }>
                Предыдущая страница
            </Button>
            <span>
                Страница {Math.floor(state.offset / state.limit) + 1} из{' '}
                {Math.max(1, Math.ceil(result.total / state.limit))}
            </span>
            <Button
                disabled={state.offset + state.limit >= result.total || busy}
                onClick={() =>
                    setStates((s) => ({
                        ...s,
                        [entity]: { ...state, offset: state.offset + state.limit }
                    }))
                }>
                Следующая страница
            </Button>
        </footer>
    )
}
