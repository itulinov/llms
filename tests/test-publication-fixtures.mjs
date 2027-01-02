import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { parseTestJSON } from '../admin/src/Tests/numbers.js'

const path = new URL('../README.md', import.meta.url)
const readme = readFileSync(path, 'utf8')
const card = /^```json test-builder card\r?\n(.+?)^```\r?$/ms.exec(readme)
const now = '2026-12-29T10:00:00Z'

export function questionExamples() {
    const examples = readme.matchAll(/^```json question\r?\n(.+?)^```\r?$/gms)
    return Array.from(examples, ([, json]) => JSON.parse(json))
}

// Сохраняем UUID прежних эталонов при переводе примеров README на версию 2.
export function extendedQuestionData({ type, title, data }, seconds = 90) {
    const settings = {
        ...data.settings, max_attempts: type === 'gap_fill' ? 3 : 2,
        time_limit_seconds: seconds
    }
    let answers = data.answers
    if (type === 'gap_fill') {
        answers = answers.map((a, i) => ({ ...a, operator: i ? 'eq' : 'contains' }))
    }
    if (type === 'numerical_fill_in_blank') {
        answers = [
            { ...answers[0], operator: 'tolerance' },
            { id: crypto.randomUUID(), operator: 'range', value: -2.000001, upper_bound: -1 },
            { id: crypto.randomUUID(), operator: 'eq', value: 0 },
            { id: crypto.randomUUID(), operator: 'gt', value: 100 },
            { id: crypto.randomUUID(), operator: 'lt', value: -100 },
            { id: crypto.randomUUID(), operator: 'gte', value: 20 },
            { id: crypto.randomUUID(), operator: 'lte', value: -20 }
        ]
    }
    return {
        ...data, schema_version: 2, settings, answers,
        hint: 'Вспомните урок\n«' + title + '»',
        feedback: {
            correct: 'Верный ответ', incorrect: 'Повторите урок',
            explanation: 'Разбор решения\n«' + title + '»'
        },
        comment: 'Служебное примечание для методиста'
    }
}

export function savedTest() {
    return JSON.parse(card[1])
}

export function readmeExamples() {
    const blocks = /^```json test-([a-z-]+) ([a-z-]+)\r?\n(.+?)^```\r?$/gms
    const examples = {
        builder: {}, publication: {}, preview: {}, assignment: {},
        player: {}, result: {}, attempt: {}, analytics: {}
    }
    for (const [, group, name, raw] of readme.matchAll(blocks)) {
        if (!Object.hasOwn(examples, group)) {
            continue
        }
        const duplicate = Object.hasOwn(examples[group], name)
        assert.equal(duplicate, false, 'Повтор примера ' + name)
        examples[group][name] = parseTestJSON(raw)
    }
    return examples
}

// К полям POST добавляем сведения банка на момент выпуска «Мер длины».
export function readmeExtendedTest({ builder, publication }) {
    const version = publication['extended-version']
    const input = structuredClone(builder.extended)
    const [item] = input.sections[0].items
    const [published] = version.sections[0].items
    assert.equal(published.id, item.id)
    assert.equal(published.question_id, item.question_id)
    const { question_content, effective_max_answer_attempts, ...row } = published
    input.sections[0].items = [{ ...row, ...item }]
    return {
        ...savedTest(), ...input, id: version.test_id,
        revision: version.source_revision, sections_count: 1,
        questions_count: 1, selected_questions_count: 1
    }
}

// Восстанавливаем поля карточки до выпуска первой версии из примеров README.
export function readmeTest({ snapshot, version }) {
    const sections = version.sections.map(({ settings, items, ...row }) => {
        const placements = items.map(item => ({
            ...item, data: { schema_version: 1 }
        }))
        return { ...row, data: settings, items: placements }
    })
    const base = savedTest()
    return {
        ...base, ...snapshot.test, sections, sections_count: 1,
        questions_count: 2, selected_questions_count: 2
    }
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
    const response = {
        preview_id: 'temporary-preview',
        state_version: 1,
        server_time: now,
        state: {
            name: record.name,
            display: record.data.display,
            navigation: record.data.navigation,
            section_name: record.sections[0].name,
            section_instructions: record.sections[0].data.instructions,
            section_number: 1,
            sections_count: record.sections.length,
            position: 1,
            section_answered: [false],
            question_number: 1,
            questions_count: record.selected_questions_count,
            answered_count: 0,
            answer: null,
            question: {
                item_id: item.id, type: item.question_type,
                options: [
                    { id: 'one', text: 'Четыре' }, { id: 'two', text: 'Два' }
                ],
                content: 'Сколько будет два плюс два?'
            }
        }
    }
    if (record.data.schema_version === 2) {
        const { limit } = record.data.attempts
        response.assignment = {
            attempt_number: 1, attempt_limit: limit,
            attempts_remaining: limit - 1, can_start_next: false, is_final: false
        }
        const nav = record.data.navigation
        const show_question_map = nav.show_question_map ?? nav.mode === 'free'
        response.state.navigation = { ...nav, show_question_map }
    }
    return response
}

export function history(record, count = 3) {
    return Array.from({ length: count }, (_, index) => {
        const version = count - index
        return {
            ...publication(record, version),
            source_revision: version + 1,
            restored_from_version: null,
            is_latest: index === 0
        }
    })
}

export function versionPage(record, rows, offset = 0, limit = 50) {
    const latest = rows[0]
    return {
        items: rows.slice(offset, offset + limit),
        total: rows.length,
        published_version: latest?.version ?? null,
        published_at: latest?.published_at ?? null,
        has_unpublished_changes: record.has_unpublished_changes,
        has_changed_questions: record.has_changed_questions,
        changed_questions_count: record.changed_questions_count,
        has_archived_questions: record.has_archived_questions,
        can_publish: record.can_publish
    }
}

export function versionDetails(record, row) {
    const { data, sections, name, status, code, access_mode } = record
    return {
        ...row, name, status, code, access_mode,
        completion_period_days: record.completion_period_days,
        result_validity_days: record.result_validity_days,
        time_limit_seconds: record.time_limit_seconds,
        passing_percent: record.passing_percent,
        settings: data,
        sections: sections.map(({ data, items, ...section }) => ({
            ...section, settings: data,
            items: items.map(({ data, ...item }) => ({
                ...item, question_content: 'Задание — ' + item.question_title
            }))
        }))
    }
}

export function repeatSettings() {
    return {
        limit: 4, allow_after_pass: true, interval_seconds: 90,
        result_policy: 'last', reselect_questions: false
    }
}

// В выдаче 2/2 и 3/3 лимиты есть у всех размещений, даже у вопроса
// первой версии. Документы вопросов в административный ответ не входят.
export function mixedVersionDetails(row, extended = false) {
    const details = versionDetails(savedTest(), row)
    const [main, practice] = details.sections
    const [first] = main.items
    const [numeric, order] = practice.items
    for (const item of [first, numeric, order]) {
        item.default_max_answer_attempts = item === numeric ? 7 : 1
        item.effective_max_answer_attempts = item.default_max_answer_attempts
    }
    if (!extended) {
        return details
    }

    details.passing_percent = null
    details.passing_points = 4.5001
    const { settings } = details
    settings.schema_version = 2
    settings.passing_mode = 'points'
    settings.attempts = repeatSettings()
    settings.navigation.show_question_map = true
    practice.settings.schema_version = 2
    practice.settings.passing_mode = 'points'
    practice.passing_points = 0
    practice.settings.navigation.show_question_map = false
    numeric.max_answer_attempts = 2
    numeric.effective_max_answer_attempts = 2
    return details
}

export function restoredVersion(record, source, number = 4) {
    return {
        ...publication(record, number),
        source_revision: source.source_revision,
        restored_from_version_id: source.id
    }
}
