import { readFileSync } from 'node:fs'

const path = new URL('../README.md', import.meta.url)
const readme = readFileSync(path, 'utf8')
const card = /^```json test-builder card\r?\n(.+?)^```\r?$/ms.exec(readme)
const now = '2026-12-29T10:00:00Z'

export function savedTest() {
    return JSON.parse(card[1])
}

export function publication(record, version = 1) {
    return {
        id: crypto.randomUUID(),
        test_id: record.id,
        version,
        source_revision: record.revision,
        published_at: now,
        published_by: crypto.randomUUID(),
        published_by_login: 'admin',
        restored_from_version_id: null
    }
}

export function publishedTest(record, version = 1) {
    return {
        ...record, published_version: version, published_at: now,
        has_unpublished_changes: false, has_changed_questions: false,
        changed_questions_count: 0
    }
}

export function preview(record) {
    const item = record.sections[0].items[0]
    return {
        preview_id: 'temporary-preview',
        state_version: 1,
        server_time: now,
        state: {
            name: record.name,
            question: {
                item_id: item.id, type: item.question_type,
                content: 'Сколько будет два плюс два?'
            }
        }
    }
}
