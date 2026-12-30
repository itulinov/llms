import React from "react"
import Button from '../../../../Button'
import { getNavigation } from '../../../preview'
import { hasInput } from '../Question/helpers'
import Positions from './Positions'
import styles from './Navigation.module.css'

export default function Navigation({ player }) {
    const { state, draft, move, disabled } = player
    const input = hasInput(draft)
    const nav = getNavigation(state, input, player.assignment)
    const { back, next, label } = nav
    const blocked = disabled || nav.blocked
    const hideSkip = !nav.canSkip
    const hideBack = !back
    const hideNext = !next
    const hideFinish = !nav.canFinish
    const noAnswer = disabled || !nav.canAdvance
    const finishStyle = next ? styles.secondary : styles.primary
    const previous = () => move(back)
    const forward = () => move(next)
    const skip = () => move(next, true)
    const finish = () => move(null)

    return (
        <nav className={styles.nav} aria-label="Навигация по тесту">
            <Positions nav={nav} player={player} />
            <div className={styles.buttons}>
                <Button type="button" className={styles.secondary}
                    hidden={hideBack} disabled={blocked} onClick={previous}>
                    Назад
                </Button>
                <Button type="button" className={styles.secondary}
                    hidden={hideSkip} disabled={disabled} onClick={skip}>
                    Пропустить
                </Button>
                <Button type="button" className={finishStyle}
                    hidden={hideFinish} disabled={blocked} onClick={finish}>
                    {label}
                </Button>
                <Button type="button" className={styles.primary}
                    hidden={hideNext} disabled={noAnswer} onClick={forward}>
                    Далее
                </Button>
            </div>
        </nav>
    )
}
