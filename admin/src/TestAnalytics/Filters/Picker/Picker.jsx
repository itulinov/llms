import React from "react"
import Button from '../../../Button'
import Input from '../../../Input'
import { changeSelection } from '../helpers'
import { getLookups } from '../fields'
import Matches from './Matches'
import styles from './Picker.module.css'

export default function Picker({ name, analytics }) {
    const { draft, edit, options, searchOptions } = analytics
    const dialog = React.useRef(null)
    const [rows, setRows] = React.useState(draft.choices?.[name] ?? [])
    const lookups = getLookups()
    const title = lookups[name].label
    const cancel = () => searchOptions(null)
    const clear = () => setRows([])
    const empty = !rows.length
    React.useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        return () => node.close()
    }, [])

    function search(event) {
        event.preventDefault()
        const q = event.currentTarget.elements.q.value
        searchOptions({ ...options.query, q, offset: 0 })
    }

    function accept() {
        const fields = changeSelection(draft, name, rows)
        edit(fields)
    }

    return (
        <dialog ref={dialog} aria-label={title} className={styles.dialog}
            onCancel={cancel}>
            <h2>{title}</h2>
            <form onSubmit={search}>
                <Input type="search" name="q" aria-label="Поиск по истории"
                    placeholder="Название, код или UUID" maxLength={200} />
                <Button type="submit">Найти</Button>
            </form>
            <Matches rows={rows} setRows={setRows} analytics={analytics} />
            <footer>
                <span>Выбрано {rows.length} из 100</span>
                <Button type="button" onClick={clear} disabled={empty}>
                    Очистить
                </Button>
                <Button onClick={accept}>Выбрать</Button>
                <Button type="button" onClick={cancel}>Отмена</Button>
            </footer>
        </dialog>
    )
}
