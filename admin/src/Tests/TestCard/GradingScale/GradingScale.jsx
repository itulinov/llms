import React from "react"
import Button from '../../../Button'
import Flag from '../Flag'
import PassingRule from './PassingRule'
import BoundaryRow from './BoundaryRow'
import { useBoundaries } from './useBoundaries'
import styles from './GradingScale.module.css'

export default function GradingScale({ model }) {
    const { updateData } = model
    const { data } = model.card
    const scale = data.grading_scale
    const { editor, add, edit, remove } = useBoundaries(scale, updateData)
    const hidden = !scale.enabled && !scale.boundaries.length
    const hint = scale.enabled
        ? 'Начните с 0%. Вводите границы по возрастанию с точностью до сотых.'
        : 'Шкала отключена. Границы сохранятся для следующего включения.'

    return (
        <div className={styles.scale} ref={editor}>
            <PassingRule model={model} />
            <Flag group="grading_scale" name="enabled" data={data}
                label="Использовать шкалу оценок" updateData={updateData} />
            <p>Оценка по шкале не влияет на проходной балл теста и разделов.</p>
            <div hidden={hidden}>
                <p>{hint}</p>
                <table aria-label="Границы шкалы оценок">
                    <thead>
                        <tr>
                            <th>Процент от</th>
                            <th>Оценка</th>
                            <th aria-label="Действия" />
                        </tr>
                    </thead>
                    <tbody>
                        {scale.boundaries.map((row, index) => (
                            <BoundaryRow key={index} row={row} index={index}
                                edit={edit} remove={remove} />
                        ))}
                    </tbody>
                </table>
                <Button type="button" className={styles.add} onClick={add}
                    data-field="boundaries">+ Добавить границу</Button>
            </div>
        </div>
    )
}
