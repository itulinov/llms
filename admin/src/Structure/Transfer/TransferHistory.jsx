import React from 'react'
import { useInfiniteList } from '../../useInfiniteList'
import ListEnd from '../../ListEnd'
import styles from './Transfer.module.css'

const date = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'short', timeStyle: 'short' })

export default function TransferHistory({ card, onUnauthorized }) {
    const list = useInfiniteList('subdivisions/' + card.id + '/transfer-history', {
        revision: card.updated_at, onUnauthorized
    })
    return (
        <>
            <div className={styles.scroll}>
                <table aria-label="История переносов">
                    <thead>
                        <tr>
                            <th>Дата</th>
                            <th>Прежняя организация</th>
                            <th>Новая организация</th>
                            <th>Прежний родитель</th>
                            <th>Новый родитель</th>
                            <th>Администратор</th>
                        </tr>
                    </thead>
                    <tbody>
                        {list.items.map(item => (
                            <tr key={item.id}>
                                <td>{date.format(new Date(item.transferred_at)).replace(',', '')}</td>
                                <td title={item.old_org_name}>{item.old_org_name}</td>
                                <td title={item.new_org_name}>{item.new_org_name}</td>
                                <td title={item.old_parent_name}>{item.old_parent_name || '—'}</td>
                                <td title={item.new_parent_name}>{item.new_parent_name || '—'}</td>
                                <td title={item.actor_login}>{item.actor_login}</td>
                            </tr>
                        ))}
                        {!list.items.length && !list.error && !list.busy &&
                            <tr><td colSpan={6}>Переносов пока нет.</td></tr>}
                    </tbody>
                </table>
            </div>
            <ListEnd list={list} inCard />
        </>
    )
}
