import React from 'react'
import styles from './Select.module.css'

export default function Select({ className, ...props }) {
    const classes = className ? styles.root + ' ' + className : styles.root
    return <select {...props} className={classes} />
}
