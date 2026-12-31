import { useState } from 'react'

// Обновляем только загруженный диапазон списка. У родительской формы
// остаются собственные черновик и исходная редакция.
export function useRelatedLinks(entity, props, scope) {
    const { onOpenRelated, onUnauthorized } = props
    const [revision, setRevision] = useState(0)

    function refresh() {
        setRevision(value => value + 1)
    }

    function open(id, origin, context) {
        onOpenRelated(entity, id, origin, refresh, context)
    }

    return { entity, scope, revision, open, onUnauthorized }
}
