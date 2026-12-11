import React from 'react'
import styles from './Button.module.css'

export default function Button({ className, ...props }) {
    const classes = className ? styles.root + ' ' + className : styles.root
    return <button {...props} className={classes} />
}
