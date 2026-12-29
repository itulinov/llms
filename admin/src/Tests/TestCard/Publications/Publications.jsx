import React from "react"
import ListEnd from '../../../ListEnd'
import SavedState from '../TestPanels/SavedState'
import VersionDetails from './VersionDetails'
import VersionRow from './VersionRow'
import { useVersions } from './useVersions'
import styles from './Publications.module.css'

export default function Publications({ model }) {
    const { list, actions, selection, close } = useVersions(model)
    if (!model.saved.id) {
        const message = 'Сохраните тест, чтобы увидеть историю публикаций.'
        return <p className={styles.message}>{message}</p>
    }

    const empty = !list.items.length
    const hideEmpty = !empty || list.busy || Boolean(list.error)
    const latest = actions.outdated ? null : list.items[0]
    const summary = latest && <SavedState saved={model.saved} latest={latest} />
    const details = selection && (
        <VersionDetails selection={selection} close={close} />
    )

    return (
        <div className={styles.history}>
            {summary}
            <p className={styles.message} hidden={hideEmpty}>
                Тест ещё не публиковался
            </p>
            <div className={styles.scroll} data-list-scroll>
                <table aria-label="История публикаций" hidden={empty}>
                    <thead>
                        <tr>
                            <th>Версия</th>
                            <th>Дата публикации</th>
                            <th>Автор</th>
                            <th>Редакция теста</th>
                            <th>Восстановлена из версии</th>
                            <th>Действия</th>
                        </tr>
                    </thead>
                    <tbody>
                        {list.items.map(row => (
                            <VersionRow key={row.id}
                                row={row} actions={actions} />
                        ))}
                    </tbody>
                </table>
                <ListEnd list={list} />
            </div>
            {details}
        </div>
    )
}
