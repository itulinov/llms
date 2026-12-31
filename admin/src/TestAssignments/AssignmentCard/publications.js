import { structureApi } from '../../structure-api.js'
import { getVersionPageInfo, readVersion } from '../../Tests/publication.js'
import { isTestUUID } from '../../Tests/testResponse.js'
import { isTestInteger } from '../../Tests/numbers.js'
import { isAssignmentTime } from '../dates.js'
import { displayTime } from './helpers.js'

export function parseTestOptions(text) {
    const page = JSON.parse(text)
    const items = page.items.map(row => {
        if (!isTestUUID(row.test_id) || !isTestUUID(row.test_version_id) ||
            !isTestInteger(row.published_version) ||
            !isAssignmentTime(row.published_at) ||
            typeof row.name !== 'string' ||
            typeof row.published_by_login !== 'string') {
            throw new Error('Не удалось прочитать опубликованный тест.')
        }
        return { ...row, id: row.test_id }
    })
    return { items, total: page.total }
}

export function getTestColumns() {
    return [
        ['Тест', row => row.name],
        ['Код', row => row.code],
        ['Версия', row => row.published_version],
        ['Опубликована', row => displayTime(row.published_at)],
        ['Автор', row => row.published_by_login]
    ]
}

export function getPublicationColumns() {
    return [
        ['Версия', row => row.version],
        ['Опубликована', row => displayTime(row.published_at)],
        ['Автор', row => row.published_by_login]
    ]
}

export function publicationText(card) {
    if (!card.version) {
        return ''
    }
    const date = displayTime(card.published_at)
    return 'Версия ' + card.version + ' · ' + date + ' · ' +
        card.published_by_login + ' · ' + card.test_name
}

export function previousWarning(card) {
    if (!card.version || card.version === card.expected_published_version) {
        return ''
    }
    return 'Выбрана предыдущая версия ' + card.version +
        '. Последняя публикация — версия ' + card.expected_published_version + '.'
}

export async function selectPublication(row, latest, signal) {
    const details = await readVersion(row, signal)
    return {
        test_id: row.test_id,
        test_name: details.name,
        test_version_id: row.id,
        version: row.version,
        expected_published_version: latest,
        published_at: row.published_at,
        published_by_login: row.published_by_login
    }
}

export async function latestPublication(testId, signal) {
    const path = 'tests/' + testId + '/versions'
    const url = path + '?limit=1&offset=0'
    const page = await structureApi(url, 'GET', undefined, signal)
    signal.throwIfAborted()
    const info = getVersionPageInfo(page, path, 0)
    if (!page.items.length) {
        throw new Error('У теста нет опубликованных версий.')
    }
    return selectPublication(page.items[0], info.published_version, signal)
}
