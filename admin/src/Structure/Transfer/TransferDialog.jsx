import React, { useEffect, useLayoutEffect, useRef, useState } from 'react'
import RelationPicker from '../../EntityLookup/RelationPicker'
import { ParentPicker } from '../StructureForm/StructureRelations/StructureRelations'
import { structureApi } from '../../structure-api'
import styles from './Transfer.module.css'

const columns = [['Название', item => item.name], ['Код', item => item.code]]

export default function TransferDialog({ card, onClose, onTransferred, onUnauthorized }) {
    const dialog = useRef(null)
    const [target, setTarget] = useState({})
    const [preview, setPreview] = useState(null)
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    const [notice, setNotice] = useState('')
    const [retry, setRetry] = useState(0)
    const path = 'subdivisions/' + card.id + '/transfer'
    const { org_id, parent_id } = target

    useLayoutEffect(() => {
        const node = dialog.current
        node.showModal()
        return () => node.close()
    }, [])

    function update(changes) {
        setTarget(previous => ({ ...previous, ...changes }))
        setNotice('')
        setError('')
        setPreview(null)
    }

    useEffect(() => {
        if (!org_id) return
        const controller = new AbortController()
        structureApi(path + '-preview', 'POST', { org_id, parent_id, updated_at: card.updated_at }, controller.signal)
            .then(result => {
                if (!controller.signal.aborted) setPreview(result)
            })
            .catch(e => {
                if (controller.signal.aborted) return
                if ([401,403].includes(e.status)) onUnauthorized()
                setError(e.status === 409 ? 'Подразделение изменено. Откройте карточку заново.' : e.message)
            })
        return () => controller.abort()
    }, [path, org_id, parent_id, card.updated_at, retry])

    function close(event) {
        event.preventDefault()
        event.stopPropagation()
        if (!busy) onClose()
    }

    async function transfer() {
        if (busy || !preview) return
        const destination = [preview.org_name, preview.parent_name].filter(Boolean).join(' / ')
        if (!window.confirm(`Перенести «${card.name}» и все вложенные подразделения в «${destination}»?`)) return
        setBusy(true)
        setNotice('')
        try {
            const saved = await structureApi(path, 'POST', {
                org_id, parent_id, updated_at: card.updated_at, revision: preview.revision
            })
            onTransferred(saved)
        } catch (e) {
            setBusy(false)
            setPreview(null)
            if ([401,403].includes(e.status)) onUnauthorized()
            if (e.code === 'transfer_changed') {
                setNotice('Структура изменилась. Проверьте обновлённые данные и подтвердите перенос ещё раз.')
                setRetry(n => n + 1)
            } else setError(e.status === 409 ? 'Подразделение изменено. Откройте карточку заново.' : e.message)
        }
    }

    return (
        <dialog ref={dialog} className={styles.dialog} aria-label="Перенос подразделения" onCancel={close}>
            <header>
                <strong>Перенос подразделения</strong>
                <button type="button" aria-label="Закрыть окно переноса" disabled={busy} onClick={close}>×</button>
            </header>
            <fieldset disabled={busy}>
                <label>Текущая организация<input readOnly value={card.org_name} /></label>
                <RelationPicker label="Новая организация" objectName="новую организацию" entity="orgs"
                    path={'orgs?exclude_id=' + card.org_id} columns={columns}
                    id={org_id} name={target.org_name}
                    onChange={org => update({org_id: org?.id, org_name: org?.name, parent_id: null, parent_name: null})} />
                <ParentPicker value={target} disabled={!org_id} onChange={update} />
                {notice && <div role="status">{notice}</div>}
                {error ? <div role="alert">{error}</div> : preview ? (
                    <div>
                        Будут затронуты
                        <dl className={styles.counts}>
                            <dt>Подразделений</dt><dd>{preview.subdivisions}</dd>
                            <dt>Должностей</dt><dd>{preview.positions}</dd>
                            <dt>Сотрудников</dt><dd>{preview.employees}</dd>
                        </dl>
                    </div>
                ) : org_id && <div role="status">Расчёт…</div>}
                <footer><button type="button" disabled={!preview || busy} onClick={transfer}>Перенести</button></footer>
            </fieldset>
        </dialog>
    )
}
