import React from "react"
import Button from '../../Button'
import Settings from './Settings'
import { getExportSettings } from './helpers'
import { useExportDialog } from './useAnalyticsExport'
import styles from './Export.module.css'

export default function Export({ dialog }) {
    const ref = useExportDialog(dialog)
    if (!dialog) {
        return null
    }
    const { close, submit, cancel, status, error, busy, confirmed } = dialog
    const view = getExportSettings(dialog)
    const blocked = busy || view.required && !confirmed
    const ready = !busy
    const action = status || error ? 'Сформировать заново' : 'Скачать'
    const role = error ? 'alert' : 'status'
    const message = error || status

    return (
        <dialog ref={ref} className={styles.dialog} aria-label="Экспорт отчёта"
            onCancel={close}>
            <form onSubmit={submit}>
                <h2>Экспорт отчёта</h2>
                <Settings dialog={dialog} view={view} />
                <p role={role}>{message}</p>
                <footer>
                    <Button type="submit" hidden={busy} disabled={blocked}>
                        {action}
                    </Button>
                    <Button type="button" hidden={ready} onClick={cancel}>
                        Отменить выгрузку
                    </Button>
                    <Button type="button" onClick={close}>Закрыть</Button>
                </footer>
            </form>
        </dialog>
    )
}
