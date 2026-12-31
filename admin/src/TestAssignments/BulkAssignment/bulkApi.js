import { newAnswerId as newUUID } from '../../Questions/answers.js'
import { structureApi } from '../../structure-api.js'
import { isTestUUID } from '../../Tests/testResponse.js'
import {
    getCountLabels,
    getDecisionLabels,
    getGrounds,
    getTotalByDecision
} from '../RecipientPreview/helpers.js'

function validCounts(counts, previous) {
    const labels = getCountLabels()
    const keys = Object.keys(labels)
    for (const key of keys) {
        const value = counts?.[key]
        if (!Number.isSafeInteger(value) || value < 0 ||
            previous && value !== previous[key]) {
            return false
        }
    }
    return counts.unique + counts.duplicates === counts.matches &&
        counts.first + counts.reassignments === counts.recipients &&
        counts.recipients + counts.dismissed <= counts.unique &&
        counts.unfinished <= counts.unique && counts.previous <= counts.unique
}

function validCandidate(row, filter) {
    const decisions = getDecisionLabels()
    const grounds = getGrounds()
    const excluded = row?.decision === 'excluded'
    const reason = excluded
        ? typeof row.exclusion_reason === 'string'
        : row?.exclusion_reason === null
    const matches = filter === 'all' || excluded === (filter === 'excluded')
    const job = [row?.position_name, row?.subdivision_name, row?.org_name]
    return matches && reason && isTestUUID(row?.collaborator_id) &&
        typeof row.collaborator_fullname === 'string' &&
        job.every(value => value === null || typeof value === 'string') &&
        typeof row.can_login === 'boolean' &&
        Object.hasOwn(decisions, row.decision) &&
        Array.isArray(row.matched_by) && row.matched_by.length > 0 &&
        row.matched_by.every(key => Object.hasOwn(grounds, key))
}

export async function readPreview(params, signal) {
    const { body, previous, decision = 'all', offset = 0 } = params
    const limit = 50
    const query = new URLSearchParams({ limit, offset, decision })
    if (previous) {
        query.set('preview_revision', previous.preview_revision)
    }
    const path = 'test-assignments/bulk-preview?' + query
    const page = await structureApi(path, 'POST', body, signal)
    signal.throwIfAborted()
    const { counts, items, preview_revision, total } = page ?? {}
    const revision = typeof preview_revision === 'string' &&
        /^[0-9a-f]{64}$/.test(preview_revision)
    if (!revision || previous && previous.preview_revision !== preview_revision ||
        !validCounts(counts, previous?.counts) ||
        total !== getTotalByDecision(counts, decision) ||
        !Array.isArray(items) ||
        items.length !== Math.min(limit, total - offset) ||
        !items.every(row => validCandidate(row, decision))) {
        throw new Error('Проверьте состав получателей. Повторите расчёт.')
    }
    const ids = items.map(row => row.collaborator_id)
    const unique = new Set(ids)
    if (unique.size !== items.length) {
        throw new Error('В расчёте повторяются сотрудники. Повторите расчёт.')
    }
    return {
        body, counts, items, preview_revision, total, decision, offset, limit
    }
}

export function bulkRequest(preview) {
    const { counts, body, preview_revision } = preview
    const expected_count = counts.recipients
    const excluded = counts.unique - expected_count
    const key = newUUID()
    return { body: { ...body, preview_revision, expected_count }, key, excluded }
}

export async function writeBulk(request, signal) {
    const { body, key, excluded } = request
    const headers = { 'Idempotency-Key': key }
    const path = 'test-assignments/bulk'
    const result = await structureApi(path, 'POST', body, signal, { headers })
    signal.throwIfAborted()
    if (!isTestUUID(result?.operation_id) ||
        result.created_count !== body.expected_count ||
        result.excluded_count !== excluded) {
        throw new Error('Не удалось подтвердить массовое назначение.')
    }
    return result
}
