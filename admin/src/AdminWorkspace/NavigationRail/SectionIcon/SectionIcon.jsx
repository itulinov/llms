import React from "react"
import styles from './SectionIcon.module.css'

export default function SectionIcon({ id, icon }) {
    if (id === 'tests') {
        return (
            <svg className={styles.root} aria-hidden="true"
                width="22" height="22" viewBox="0 0 24 24" fill="none"
                stroke="currentColor" strokeWidth="1.25"
                strokeLinejoin="round" strokeLinecap="round">
                <path d="M8 4H6a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h12
                    a2 2 0 0 0 2-2V6a2 2 0 0 0-2-2h-2" />
                <rect x="8" y="2" width="8" height="4" rx="1.5" />
                <path d="M7.5 10h1m3 0h5M7.5 14h1m3 0h5M7.5 18h1" />
                <path d="m12 18 1.5 1.5 3.5-3.5" />
            </svg>
        )
    }

    if (id === 'structure') {
        return (
            <svg className={styles.root} aria-hidden="true"
                width="22" height="22" viewBox="0 0 24 24" fill="none"
                stroke="currentColor" strokeWidth="1.25" strokeLinejoin="round">
                <circle cx="12" cy="4.5" r="2.5" />
                <circle cx="4.5" cy="6" r="2" />
                <circle cx="19.5" cy="6" r="2" />
                <path d="M8 16V9h8v7h-1.5v6h-5v-6z" />
                <path d="M8 10H2v6h1.5v5H8m8-11h6v6h-1.5v5H16" />
            </svg>
        )
    }

    return <span aria-hidden="true">{icon}</span>
}
