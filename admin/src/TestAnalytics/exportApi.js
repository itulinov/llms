import { structureApi } from '../structure-api.js'
import { invalid } from '../TestAssignments/validation.js'
import { prepareAnalytics } from './analyticsApi.js'

export function getExportFormats() {
    return { csv: 'CSV', xlsx: 'Excel (XLSX)', pdf: 'PDF' }
}

export function requiresPersonalData(query) {
    return query.report === 'employees' || Boolean(query.detail_part)
}

function prepareExport({ query, format, confirmed }) {
    const formats = getExportFormats()
    if (!Object.hasOwn(formats, format)) {
        invalid('format', 'Выберите формат документа.')
    }
    const personal = confirmed === true
    if (requiresPersonalData(query) && !personal) {
        const message = 'Подтвердите выгрузку персональных данных.'
        invalid('include_personal_data', message)
    }
    const mode = query.detail_part ? 'details' : 'report'
    const { limit, offset, ...body } = prepareAnalytics(query, mode)
    return { ...body, format, include_personal_data: personal }
}

function matchesType(format, type) {
    const types = {
        csv: 'text/csv',
        xlsx: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
        pdf: 'application/pdf'
    }
    const [mime, ...params] = type.split(';')
    if (mime.trim() !== types[format]) {
        return false
    }
    return params.every(value => /^\s*charset\s*=\s*"?utf-8"?\s*$/.test(value))
}

function getFileName(headers, body) {
    const disposition = headers.get('Content-Disposition') ?? ''
    const match = /^attachment;\s*filename="([^"]+)"$/i.exec(disposition)
    const stamp = '_[0-9]{8}T[0-9]{6}Z'
    const name = '^' + body.report + '(' + stamp + '){3}\\.' + body.format + '$'
    const safe = new RegExp(name)
    if (match && safe.test(match[1])) {
        return match[1]
    }

    return body.report + '.' + body.format
}

export async function readExport(settings, signal) {
    signal?.throwIfAborted()
    const body = prepareExport(settings)
    const path = 'test-analytics/export'
    const maxBytes = 32 * 1024 * 1024
    const options = { binary: true, timeout: 120000, maxBytes }
    const result = await structureApi(path, 'POST', body, signal, options)
    signal?.throwIfAborted()
    const { blob, headers } = result
    const length = headers.get('Content-Length')
    const encoded = headers.has('Content-Encoding')
    const incomplete = !encoded && length !== null && blob.size !== Number(length)
    if (!matchesType(body.format, blob.type) || !blob.size ||
        incomplete || blob.size > maxBytes) {
        throw new Error('Получен неполный файл или неверный формат ответа.')
    }
    const name = getFileName(headers, body)
    return { name, blob }
}

export function downloadExport({ name, blob }) {
    const link = document.createElement('a')
    const url = URL.createObjectURL(blob)
    try {
        link.href = url
        link.download = name
        link.click()
    } finally {
        // Даём браузеру начать загрузку до освобождения ссылки.
        setTimeout(() => URL.revokeObjectURL(url), 0)
    }
}
