import { useLayoutEffect, useRef, useState } from 'react'
import { focusAfterRemoval } from '../AdminWorkspace/helpers.js'
import { useInfiniteList } from '../useInfiniteList.js'

export function useQuestionUsage(props) {
    const { record, onOpenRelated, onCount, onUnauthorized } = props
    const [changes, setChanges] = useState(0)
    const origin = useRef(null)
    const summary = useRef(null)
    const { id, tests_count } = record
    const path = id ? 'questions/' + id + '/tests' : null
    // Правка размещений изменяет тест, но сохраняет редакцию вопроса.
    const revision = record.revision + '-' + changes
    const list = useInfiniteList(path, { revision, onUnauthorized })

    function open(testId, button) {
        function refresh() {
            origin.current = button
            setChanges(value => value + 1)
        }
        onOpenRelated('tests', testId, button, refresh)
    }

    useLayoutEffect(() => {
        if (!id || list.busy || list.error) {
            return
        }
        focusAfterRemoval(origin.current, summary.current)
        origin.current = null
        if (list.total !== tests_count) {
            onCount(list.total)
        }
    }, [id, tests_count, list.busy, list.error, list.total, onCount])

    return { list, open, summary }
}
