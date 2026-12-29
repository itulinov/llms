import React from "react"
import styles from './OperatorOption.module.css'

export default function OperatorOption({ code, label }) {
    return <option className={styles.option} value={code}>{label}</option>
}
