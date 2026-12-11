import React from 'react'
import styles from './Input.module.css'

export default function Input({ className, ...props }) {
    const classes = className ? styles.root + ' ' + className : styles.root
    return <input {...props} className={classes} />
}
