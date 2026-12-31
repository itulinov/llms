import { useEffect } from 'react'
import { flushSync } from 'react-dom'

export function useEmployeeValidation(hidden, loginError, onChange) {
    useEffect(() => {
        if (loginError) {
            onChange('general')
        }
    }, [loginError, onChange])

    return function showInvalid() {
        if (hidden) {
            flushSync(() => onChange('general'))
        }
    }
}
