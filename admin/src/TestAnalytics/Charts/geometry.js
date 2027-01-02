import { formatAmount } from '../Metric/helpers.js'

function percent(value) {
    return value + '%'
}

function shorten(label, limit) {
    const letters = Array.from(label)
    if (letters.length <= limit) {
        return label
    }
    const first = letters.slice(0, limit - 1)
    return first.join('') + '…'
}

function caption(text, x, y, textAnchor = 'start') {
    const left = percent(x)
    return { text, x: left, y, textAnchor }
}

function frame(height, minWidth, guides = []) {
    return { height, minWidth, marks: [], labels: [], lines: [], guides }
}

function maximum(rows) {
    if (rows[0]?.metric.unit === 'percent') {
        return 100
    }

    const values = rows.map(row => row.number ?? 0)
    return Math.max(1, ...values)
}

function horizontal(rows, stack) {
    const step = stack ? 32 : 54
    const top = stack ? 32 : 0
    const amounts = rows.map(row => row.value.length)
    const samples = rows.map(row => row.ratio ? row.sample.length : 0)
    const maxLength = Math.max(...amounts) + Math.max(...samples)
    const plot = frame(top + rows.length * step, 190 + maxLength * 8)
    // Нормализация нужна только для координат сегментов, не для подписей.
    const scale = stack ? rows.reduce((sum, row) => sum + row.number, 0)
        : maximum(rows)
    let x = 0
    for (const [i, row] of rows.entries()) {
        const y = top + i * step
        const left = percent(x)
        const size = scale ? 100 * row.number / scale : 0
        const width = percent(size)
        const shape = { x: left, y: stack ? 2 : y + 32, width, height: 12 }
        const hit = { x: 0, y, width: '100%', height: step }
        const sample = row.metric.unit === 'percent'
        const title = shorten(row.label, sample ? 16 : 22)
        const flag = row.point.small_sample || row.point.incomplete ? ' ⚠' : ''
        const note = sample ? ' · n = ' + row.sample + flag : flag
        const name = caption(title + note, stack ? 6 : 0, y + 20)
        const value = caption(row.value, 100, y + 20, 'end')
        const swatch = stack ? { x: 1, y: y + 10, width: 10, height: 10 } : null
        plot.marks.push({ row, shape, hit, name, value, swatch })
        if (stack) {
            x += size
        }
    }
    return plot
}

function columns(rows) {
    const scale = maximum(rows)
    const lengths = rows.map(row => row.value.length)
    const maxLength = Math.max(...lengths)
    const columnWidth = Math.max(122, 8 * maxLength)
    const widthLimit = Math.max(240, columnWidth * rows.length)
    const plot = frame(204, widthLimit, [164])
    const width = 100 / rows.length
    for (const [i, row] of rows.entries()) {
        const center = (i + 0.5) * width
        const height = 138 * row.number / scale
        const y = 164 - height
        const x = percent(i * width)
        const slot = percent(width)
        const left = percent(i * width + width * 0.06)
        const size = percent(width * 0.88)
        const shape = { x: left, y, width: size, height }
        const hit = { x, width: slot, y: 0, height: 200 }
        const title = shorten(row.label, 16)
        const name = caption(title, center, 187, 'middle')
        const value = caption(row.value, center, y - 7, 'middle')
        plot.marks.push({ row, shape, hit, name, value })
    }
    return plot
}

function linePlot(rows) {
    const count = rows.at(-1).index + 1
    const scale = maximum(rows)
    const width = Math.max(260, 14 * count)
    const plot = frame(210, width, [25, 97.5, 170])
    const paths = new Map()
    const unit = rows[0].metric.unit
    const upper = formatAmount(scale, unit)
    const first = caption(upper, 0, 13)
    const last = caption('0', 0, 175)
    plot.labels.push(first, last)
    const ticks = Math.floor(width / 104)
    const step = Math.ceil((count - 1) / ticks) || 1
    for (const row of rows) {
        const { line, index, number, color, label, point } = row
        const center = count === 1 ? 50 : 14 + 72 * index / (count - 1)
        const tickAt = index % step === 0 && index + step <= count - 1
        if (line === rows[0].line && (tickAt || index === count - 1)) {
            const tick = caption(label, center, 200, 'middle')
            plot.labels.push(tick)
        }
        if (!paths.has(line)) {
            paths.set(line, { line, color, d: '', start: true })
        }
        const path = paths.get(line)
        if (number === null) {
            path.start = true
            continue
        }
        const y = 170 - 145 * number / scale
        path.d += (path.start ? 'M' : 'L') + center * 10 + ' ' + y
        path.start = false
        const x = percent(center)
        const rx = line === 1 ? 0 : 4
        const shape = {
            x, y: y - 4, width: 8, height: 8, rx,
            transform: 'translate(-4)', strokeDasharray: point.partial ? '2' : ''
        }
        const hit = {
            x, y: y - 8, width: 16, height: 16, transform: 'translate(-8)'
        }
        plot.marks.push({ row, shape, hit })
    }
    for (const path of paths.values()) {
        if (path.d) {
            plot.lines.push(path)
        }
    }
    return plot
}

// На странице матрицы может быть часть строки. Не заполняем пропуски нулями.
// Ключи осей определяет API, одинаковые подписи не объединяют ячейки.
function matrix(rows) {
    const across = new Map()
    const down = new Map()
    for (const { point } of rows) {
        const { left_id, right_id, id, number } = point.selection
        down.set(left_id ?? id, point.label)
        const column = point.right_label ?? '№ ' + number
        across.set(right_id ?? number, column)
    }
    const top = 34
    const height = top + down.size * 42
    const lengths = rows.map(row => row.value.length)
    const maxLength = Math.max(...lengths)
    const spanWidth = Math.max(104, 8 * maxLength)
    const width = Math.max(260, 160 + spanWidth * across.size)
    const plot = frame(height, width)
    const left = 16000 / width
    const step = (100 - left) / across.size
    const columns = [...across.keys()]
    const keys = [...down.keys()]
    for (const [i, key] of columns.entries()) {
        const label = across.get(key)
        const text = shorten(label, 12)
        const tick = caption(text, left + (i + 0.5) * step, 20, 'middle')
        plot.labels.push(tick)
    }
    for (const [i, key] of keys.entries()) {
        const label = down.get(key)
        const text = shorten(label, 18)
        const tick = caption(text, 0, top + 25 + i * 42)
        plot.labels.push(tick)
    }
    const scale = maximum(rows)
    for (const row of rows) {
        const { left_id, right_id, id, number } = row.point.selection
        const col = columns.indexOf(right_id ?? number)
        const y = top + keys.indexOf(left_id ?? id) * 42
        const start = left + step * col
        const x = percent(start)
        const span = percent(step)
        const hit = { x, y, width: span, height: 42 }
        const fillOpacity = 0.06 + 0.38 * row.number / scale
        const shape = { ...hit, fillOpacity }
        const value = caption(row.value, start + step / 2, y + 25, 'middle')
        plot.marks.push({ row, shape, hit, value })
    }
    return plot
}

export function getPlot(chart, line) {
    const { kind, rows } = chart
    if (!rows.length) {
        return null
    }

    if (kind === 'matrix') {
        return matrix(rows)
    }

    if (kind === 'line') {
        const visible = rows.filter(row => line == null || row.line === line)
        return visible.length ? linePlot(visible) : null
    }

    if (kind === 'columns') {
        return columns(rows)
    }

    return horizontal(rows, kind === 'stack')
}

// Подсказка остаётся в окне при прокрутке широкой диаграммы.
export function getHintPosition(event, viewport) {
    const rect = event.currentTarget.getBoundingClientRect()
    const x = event.clientX ?? rect.left + rect.width / 2
    const y = event.clientY ?? rect.top + rect.height / 2
    const width = Math.min(310, viewport.innerWidth - 24)
    const right = viewport.innerWidth - width - 12
    const center = Math.min(right, x - width / 2)
    const left = Math.max(12, center)
    const below = y < viewport.innerHeight / 2
    const top = below ? y + 14 : undefined
    const bottom = below ? undefined : viewport.innerHeight - y + 14
    return { width, left, top, bottom }
}
