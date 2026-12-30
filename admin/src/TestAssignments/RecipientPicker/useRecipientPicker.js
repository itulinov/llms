import { useLayoutEffect, useRef, useState } from 'react'
import { useEntityLookup } from '../../EntityLookup/useEntityLookup.js'
import { recipientOption, toggleRecipient } from './helpers.js'

export function useRecipientPicker(props) {
    const { group, selected, origin, close, choose, onUnauthorized } = props
    const dialog = useRef(null)
    const search = useRef(null)
    const [choices, setChoices] = useState(selected)
    const lookup = { path: group.path, lookup: { onUnauthorized } }
    const { q, setQ, data } = useEntityLookup(lookup)
    const options = data.items.map(recipientOption)
    const ids = choices.map(item => item.id)
    const checked = new Set(ids)

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        search.current.focus()
        return () => {
            node.close()
            origin.focus({ preventScroll: true })
        }
    }, [origin])

    function cancel(event) {
        event.preventDefault()
        event.stopPropagation()
        close()
    }

    const toggle = option => {
        setChoices(previous => toggleRecipient(previous, option))
    }
    const apply = () => choose(choices)
    const change = event => setQ(event.target.value)
    return {
        dialog, search, q, change, data, options, checked, toggle, apply, cancel
    }
}
