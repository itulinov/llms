import React from "react"
import Button from '../../../../Button'
import RelatedAssignments from '../../../RelatedAssignments'
import {
    useAssignmentLinks
} from '../../../RelatedAssignments/useAssignmentLinks'
import styles from './BulkResult.module.css'

export default function BulkResult({ model, action, onOpen }) {
    const { result } = model
    const { operation_id } = result
    const links = useAssignmentLinks(model, { operation_id })
    const [visible, setVisible] = React.useState(false)
    const assignments = visible && <RelatedAssignments links={links} />

    function open() {
        if (onOpen) {
            onOpen(operation_id)
            return
        }
        // Вложенная выдача оставляет открытым конструктор с его правками.
        setVisible(true)
    }

    return (
        <div className={styles.result}>
            <div role="status">
                <h2>Назначения созданы</h2>
                <p>Создано — {result.created_count}</p>
                <p>Исключено — {result.excluded_count}</p>
                <p>UUID операции — {operation_id}</p>
            </div>
            <Button ref={action} type="button" onClick={open} hidden={visible}>
                Открыть назначения
            </Button>
            {assignments}
        </div>
    )
}
