import { useState } from 'react'

// Обновляем только список назначений. Редакция и черновик родителя
// остаются прежними даже после записи на нескольких уровнях вложенности.
export function useAssignmentLinks({ onOpenRelated, onUnauthorized }, scope) {
    const [revision, setRevision] = useState(0)

    function open(id, origin, context) {
        function refresh() {
            setRevision(value => value + 1)
        }
        onOpenRelated('test-assignments', id, origin, refresh, context)
    }

    return { scope, revision, open, onUnauthorized }
}
