import React from "react"
import Choice from '../../Filters/Choice'
import styles from './Settings.module.css'

export default function Settings({ dialog, view }) {
    const { busy, update, confirmed, query } = dialog
    const { report, file, range, settings, description, limit } = view
    const { personal, warning, consent, required } = view
    const hidden = !personal
    const confirm = event => update('confirmed', event.target.checked)

    return (
        <fieldset className={styles.fields} disabled={busy}>
            <div className={styles.choices}>
                <Choice field={report} update={update} />
                <Choice field={file} update={update} />
            </div>
            <p>
                <strong>{description}</strong><br />
                {range} · {query.timezone}<br />
                {settings}
            </p>
            <p className={styles.note}>
                Учитываются применённые фильтры и все страницы выборки.
                Данные обновляются при формировании файла.
                Предел — {limit}, размер до 32 МиБ.
            </p>
            <div hidden={hidden} className={styles.warning}>
                {warning} Отозвать скачанный файл невозможно.
                <label>
                    <input type="checkbox" name="include_personal_data"
                        required={required} checked={confirmed}
                        onChange={confirm} />
                    {consent}
                </label>
            </div>
        </fieldset>
    )
}
