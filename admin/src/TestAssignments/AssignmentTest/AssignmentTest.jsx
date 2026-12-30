import React from "react"
import RelationPicker from '../../EntityLookup/RelationPicker'
import { getAssignmentTest } from '../helpers'
import { getTestColumns, parseTestOptions } from '../AssignmentCard/publications'
import styles from './AssignmentTest.module.css'

export default function AssignmentTest({ card, change, onUnauthorized }) {
    const columns = getTestColumns()
    const lookup = {
        skipSelected: true, reselect: true, field: 'test_id',
        parse: parseTestOptions, onUnauthorized
    }

    function choose(row) {
        const test = getAssignmentTest(row)
        change(test)
    }

    return (
        <div className={styles.test}>
            <RelationPicker label="Тест" objectName="тест" lookup={lookup}
                path="test-assignments/test-options" columns={columns}
                id={card.test_id} name={card.test_name} onChange={choose} />
        </div>
    )
}
