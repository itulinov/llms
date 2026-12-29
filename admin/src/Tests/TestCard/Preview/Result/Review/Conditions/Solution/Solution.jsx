import React from "react"
import styles from './Solution.module.css'

export default function Solution({ text }) {
    return <dd className={styles.solution}>{text}</dd>
}
