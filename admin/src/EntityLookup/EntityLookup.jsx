import React from 'react'
import styles from './EntityLookup.module.css'
import LookupSearch from './LookupSearch'
import LookupOptions from './LookupOptions'
import { useEntityLookup } from './useEntityLookup'

export default function EntityLookup(props) {
    const { label, path, value, onChange, disabled = false } = props
    const { q, setQ, id, data, selected } = useEntityLookup(props)
    return (
        <fieldset className={styles.root} disabled={disabled}>
            <legend>{label}</legend>
            {!disabled && <LookupSearch hint={props.hint} label={label} q={q} setQ={setQ} />}
            <LookupOptions key={path + ':' + q} id={id} label={label}
                formatOption={props.formatOption}
                value={value} onChange={onChange} data={data} selected={selected} />
        </fieldset>
    )
}
