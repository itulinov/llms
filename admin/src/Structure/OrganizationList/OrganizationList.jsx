import React from 'react'
import Button from '../../Button'
import styles from './OrganizationList.module.css'

export default function OrganizationList({ model }) {
    const { busy, edit, orgs, leave, setOrg, setSub, setEditor, setDirty, org } =
        model
    return (
        <section className={styles.root}>
            <h2 className={styles.heading}>Организации</h2>
            <Button disabled={busy} onClick={() => edit('orgs')}>
                Создать организацию
            </Button>
            <ul>
                {orgs.map((o) => (
                    <li key={o.id}>
                        <Button
                            onClick={() => {
                                if (leave()) {
                                    setOrg(o)
                                    setSub(null)
                                    setEditor(null)
                                    setDirty(false)
                                }
                            }}>
                            {o.name}
                        </Button>
                    </li>
                ))}
            </ul>
            {org && (
                <Button
                    onClick={() =>
                        edit('orgs', orgs.find((o) => o.id === org.id) || org)
                    }>
                    Редактировать организацию
                </Button>
            )}
        </section>
    )
}
