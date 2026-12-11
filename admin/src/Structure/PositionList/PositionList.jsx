import React from 'react'
import PositionFilters from './PositionFilters'
import Button from '../../Button'
import styles from './PositionList.module.css'

export default function PositionList({ model }) {
    const {
        sub,
        leave,
        setSub,
        setEditor,
        setDirty,
        edit,
        subs,
        setOffset,
        positions,
        offset
    } = model

    function back() {
        if (leave()) {
            setSub(null)
            setEditor(null)
            setDirty(false)
        }
    }

    function editSubdivision() {
        const selected = subs.find((item) => item.id === sub.id) || sub
        edit('subdivisions', selected)
    }

    return (
        <div className={styles.root}>
            <h2 className={styles.heading}>{sub.name}</h2>
            <Button onClick={back}>Назад к подразделениям</Button>
            <Button onClick={editSubdivision}>Редактировать подразделение</Button>
            <Button onClick={() => edit('positions')}>
                Создать штатную единицу
            </Button>
            <PositionFilters model={model} />
            <ul>
                {positions.items.map((p) => (
                    <li key={p.id}>
                        <Button onClick={() => edit('positions', p)}>
                            {p.name} · {p.collaborator_id ? 'Занята' : 'Вакантна'}
                        </Button>
                    </li>
                ))}
            </ul>
            <Button disabled={!offset} onClick={() => setOffset(offset - 25)}>
                Назад
            </Button>
            <Button
                disabled={offset + 25 >= positions.total}
                onClick={() => setOffset(offset + 25)}>
                Далее
            </Button>
        </div>
    )
}
