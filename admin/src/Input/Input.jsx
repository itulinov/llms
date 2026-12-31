import React from "react"
import styles from './Input.module.css'

export default function Input({ className, ...props }) {
    const classes = className ? styles.root + ' ' + className : styles.root
    const step = props.type === 'datetime-local' ? 'any' : undefined
    return <input className={classes} step={step} {...props} />
}
