import React from "react"
import Button from '../../../../Button'
import RecipientPicker from '../../../RecipientPicker'
import SelectedRecipients from '../../SelectedRecipients'
import styles from './RecipientGroup.module.css'

export default function RecipientGroup({ group, model }) {
    const [origin, setOrigin] = React.useState(null)
    const { card, update, onUnauthorized } = model
    const { field, label } = group
    const selected = card[field]
    const open = event => setOrigin(event.currentTarget)
    const close = () => setOrigin(null)
    const title = 'Выбрать — ' + label
    function choose(items) {
        close()
        update(field, items)
    }

    const props = { origin, group, selected, choose, close, onUnauthorized }
    const picker = origin && <RecipientPicker {...props} />
    return (
        <section className={styles.group} aria-label={label}>
            <div>
                <h3>{label} ({selected.length})</h3>
                <Button type="button" data-field={field} aria-label={title}
                    aria-haspopup="dialog" onClick={open}>Выбрать</Button>
            </div>
            <SelectedRecipients model={model} field={field} />
            {picker}
        </section>
    )
}
