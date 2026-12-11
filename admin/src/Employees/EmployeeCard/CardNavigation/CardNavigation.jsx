import React from 'react'
import Button from '../../../Button'
import styles from './CardNavigation.module.css'

export default function CardNavigation({ page, onChange, persisted }) {
    const general = page === 'general' ? 'page' : undefined
    const positions = page === 'positions' ? 'page' : undefined
    const access = page === 'access' ? 'page' : undefined

    function showGeneral() {
        onChange('general')
    }
    function showPositions() {
        onChange('positions')
    }
    function showAccess() {
        onChange('access')
    }

    return (
        <nav className={styles.root} aria-label="Разделы карточки">
            <Button onClick={showGeneral} aria-current={general}>
                Общие сведения
            </Button>
            {persisted && (
                <>
                    <Button onClick={showPositions} aria-current={positions}>
                        Должности и история
                    </Button>
                    <Button onClick={showAccess} aria-current={access}>
                        Доступ в LMS
                    </Button>
                </>
            )}
        </nav>
    )
}
