import React, { createContext, useContext } from 'react'
import { createPortal } from 'react-dom'

export const CardMessageTarget = createContext(null)

export default function CardMessage({ error, status, id, inline = false }) {
    const target = useContext(CardMessageTarget)
    if (!error && !status) return null

    const message = <div role={error ? 'alert' : 'status'} id={id}>{error || status}</div>
    return target && !inline ? createPortal(message, target) : message
}
