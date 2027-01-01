import React from "react"
import Input from '../../../../Input'
import styles from './Multiple.module.css'

export default function Multiple({ field, update }) {
    const { name, label, labels, value } = field
    const selected = value || []
    const names = selected.map(code => labels[code])
    const summary = names.join(', ') || 'Все'

    function toggle(event) {
        const { value: code, checked } = event.target
        const next = checked ? [...selected, code] :
            selected.filter(item => item !== code)
        update(name, next)
    }

    const entries = Object.entries(labels)
    const options = entries.map(([code, title]) => {
        const checked = selected.includes(code)
        return (
            <label key={code}>
                <Input type="checkbox" name={name} value={code}
                    checked={checked} onChange={toggle} />
                {title}
            </label>
        )
    })

    return (
        <details className={styles.root}>
            <summary>
                {label}
                <span title={summary}>{summary}</span>
            </summary>
            <div role="group" aria-label={label}>{options}</div>
        </details>
    )
}
