import React from "react"
import Select from '../../../../../Select'
import Position from './Position'
import styles from './Positions.module.css'

export default function Positions({ nav, player }) {
    const { showMap, positions } = nav
    const { move, disabled } = player
    if (!positions.length || !showMap && positions.length === 1) {
        return null
    }

    if (!showMap) {
        const options = positions.filter(row => !row.disabled)
        const blocked = disabled || !options.length
        function select(event) {
            const number = Number(event.target.value)
            if (options.some(row => row.number === number)) {
                move(number)
            }
        }

        return (
            <Select className={styles.select} aria-label="Перейти к вопросу"
                value="" disabled={blocked} onChange={select}>
                <option value="" disabled>Перейти к вопросу</option>
                {options.map(row => (
                    <Position key={row.number} row={row} compact />
                ))}
            </Select>
        )
    }

    return (
        <div className={styles.map} role="group" aria-label="Карта вопросов">
            {positions.map(row => (
                <Position key={row.number} row={row} move={move}
                    disabled={disabled} />
            ))}
        </div>
    )
}
