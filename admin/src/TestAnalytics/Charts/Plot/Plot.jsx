import React from "react"
import Mark from './Mark'
import { getHintPosition, getPlot } from '../geometry'
import styles from './Plot.module.css'

export default function Plot({ chart, select, line }) {
    const [hint, setHint] = React.useState()
    const plot = React.useMemo(() => getPlot(chart, line), [chart, line])
    const hide = React.useCallback(() => setHint(), [])
    const show = React.useCallback((event, text) => {
        const style = getHintPosition(event, window)
        setHint({ style, text })
    }, [])
    if (!plot?.marks.length) {
        return <p className={styles.empty}>Нет данных для диаграммы</p>
    }

    const { height, minWidth, marks, labels, lines } = plot
    const size = { minWidth }
    const viewBox = '0 0 1000 ' + height
    const hidden = !hint
    const guides = plot.guides.map(y => (
        <line key={y} x2="100%" y1={y} y2={y} stroke="#d5deef" />
    ))
    const captions = labels.map(({ text, ...attrs }, i) => (
        <text key={i} {...attrs}>{text}</text>
    ))
    const curves = lines.map(({ line, color, d }) => (
        <path key={line} stroke={color} d={d} data-line={line}
            vectorEffect="non-scaling-stroke" />
    ))

    return (
        <div className={styles.plot}>
            <svg width="100%" height={height} style={size}
                role="group" aria-label={chart.title}>
                {guides}
                {captions}
                <svg viewBox={viewBox} preserveAspectRatio="none">
                    {curves}
                </svg>
                {marks.map(mark => (
                    <Mark key={mark.row.key} mark={mark} show={show}
                        hide={hide} select={select} />
                ))}
            </svg>
            <div role="tooltip" className={styles.hint}
                hidden={hidden} style={hint?.style}>{hint?.text}</div>
        </div>
    )
}
