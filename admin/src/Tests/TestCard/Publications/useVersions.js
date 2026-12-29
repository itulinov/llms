import { useEffectEvent, useLayoutEffect, useState } from 'react'
import { useInfiniteList } from '../../../useInfiniteList.js'
import { getVersionPageInfo } from '../../publication.js'

export function useVersions(model) {
    const { saved, historyRevision, onUnauthorized, onRestore } = model
    const [selection, select] = useState(null)
    const path = saved.id ? 'tests/' + saved.id + '/versions' : null
    const list = useInfiniteList(path, {
        revision: historyRevision, onUnauthorized, getPageInfo: getVersionPageInfo
    })
    const sync = useEffectEvent(model.onHistory)
    const outdated = list.info?.published_version < saved.published_version

    useLayoutEffect(() => {
        if (list.info && !outdated) {
            sync(list.info)
        }
    }, [list.info, outdated])

    function view(row, origin) {
        select({ row, origin, onUnauthorized })
    }

    const close = () => select(null)
    const actions = { view, onRestore, outdated }
    return { list, selection, close, actions }
}
