import assert from 'node:assert/strict'
import { test } from 'node:test'
import { createElement } from '../admin/node_modules/react/index.js'
import { renderToStaticMarkup } from '../admin/node_modules/react-dom/server.js'
import { CardSession } from '../admin/src/App/useCardSession.js'
import {
    useAdminWorkspace
} from '../admin/src/AdminWorkspace/useAdminWorkspace.js'
import {
    getCellValue
} from '../admin/src/AdminWorkspace/RecordTable/RecordRow/helpers.js'
import { newQuestion } from '../admin/src/Questions/helpers.js'
import { useQuestionUsage } from '../admin/src/Questions/useQuestionUsage.js'
import { getSavedMessages, getTestSummary } from '../admin/src/Tests/summary.js'
import { getPassingRule } from '../admin/src/Tests/gradingScale.js'
import {
    getSummaryFields
} from '../admin/src/Tests/TestCard/TestStructure/Summary/helpers.js'
import { useTest } from '../admin/src/Tests/useTest.js'
import { usePublication } from '../admin/src/Tests/usePublication.js'
import { closePreview, runTestAction } from '../admin/src/Tests/publication.js'
import {
    useVersions
} from '../admin/src/Tests/TestCard/Publications/useVersions.js'
import {
    history,
    preview,
    publication,
    publishedTest,
    readmeExamples,
    readmeExtendedTest,
    restoredVersion
} from './test-publication-fixtures.mjs'
import {
    useStructure
} from '../admin/src/Tests/TestCard/TestStructure/useStructure.js'
import {
    useQuestionPicker
} from '../admin/src/Tests/TestCard/TestStructure/QuestionPicker/useQuestionPicker.js'
import {
    useBoundaries
} from '../admin/src/Tests/TestCard/GradingScale/useBoundaries.js'
import {
    findTestField,
    getAssignmentRestriction,
    getMissingNameError,
    getTestPageByField,
    getTestPages
} from '../admin/src/Tests/TestCard/helpers.js'
import {
    getNavigationTextBySettings,
    getOverrideByValue
} from '../admin/src/Tests/TestCard/SectionSettings/Navigation/helpers.js'
import {
    changeSection,
    getEffectiveNavigation,
    getSectionRemoval,
    getSectionSummary,
    moveSection,
    removeSection
} from '../admin/src/Tests/sections.js'
import {
    canSelectQuestion,
    editPlacement,
    getChangedQuestions,
    getPlacedQuestions,
    getPlacementAttempts,
    getPlacementPoints,
    movePlacement,
    placeQuestions,
    refreshTestQuestions,
    toggleQuestion
} from '../admin/src/Tests/structure.js'
import {
    formatTestPublication,
    getSectionDraft,
    getTestBody,
    getTestDraft,
    getTestState,
    isTestChanged,
    newTest,
    newTestSection
} from '../admin/src/Tests/helpers.js'
import {
    formatTestMinutes,
    parseTestJSON,
    parseTestInteger,
    parseTestMinutes,
    parseTestPercent,
    parseTestPoints
} from '../admin/src/Tests/numbers.js'
import {
    checkTestResponse,
    checkTestWrite,
    isTestUUID
} from '../admin/src/Tests/testResponse.js'
import {
    createTestRequests,
    readRelatedQuestions,
    readTest
} from '../admin/src/Tests/testSave.js'

function getBuilderExamples() {
    return readmeExamples().builder
}

test('README согласует настройки, состав и баллы с формой Admin', () => {
    const examples = getBuilderExamples()
    const initial = newTest(1)
    assert.deepEqual(examples.minimal, { schema_version: 1 })
    assert.deepEqual(examples.settings, initial.data)

    const record = examples.card
    checkTestResponse(record)
    const { original, questions } = getTestState({ record })
    const body = getTestBody(original, record)
    checkTestWrite(record, record.id, body)
    assert.equal(body.revision, record.revision)
    assert.deepEqual(body.data, record.data)
    assert.deepEqual(body.data.grading_scale, examples.scale)
    assert.equal(original.time_limit_minutes, '1.5')
    const [main, practice] = body.sections
    assert.deepEqual({ ...main, items: [] }, examples['section-inherited'])
    assert.deepEqual({ ...practice, items: [] }, examples['section-overrides'])
    assert.deepEqual(main.items, [examples['item-inherited']])
    assert.deepEqual(practice.items[0], examples['item-custom'])
    assert.equal(main.items[0].points, null)
    assert.equal(practice.items[0].points, 2.5001)

    const parent = body.data.navigation
    const inherited = getEffectiveNavigation(parent, main.data.navigation)
    const overrides = getEffectiveNavigation(parent, practice.data.navigation)
    assert.deepEqual(inherited, { ...parent, show_question_map: false })
    assert.deepEqual(overrides, {
        mode: 'free', allow_back: true, allow_skip: false, show_question_map: true
    })
    const summary = getTestSummary(original, questions)
    assert.equal(summary.test.ready, record.can_publish)
    assert.equal(summary.test.selected, 2)
    assert.equal(summary.test.minimum, 45001n)
    assert.equal(summary.test.maximum, 50000n)
})

test('README сохраняет все настройки теста версии 2 одним POST', () => {
    const examples = readmeExamples()
    const record = readmeExtendedTest(examples)
    checkTestResponse(record)
    const { original, questions } = getTestState({ record })
    const body = getTestBody(original, newTest())
    assert.deepEqual(body, examples.builder.extended)
    checkTestWrite(record, null, body)
    const summary = getTestSummary(original, questions)
    assert.equal(summary.test.ready, true)
    assert.equal(summary.test.minimum, 12500n)
    const [section] = original.sections
    const [item] = section.items
    const answer = getPlacementAttempts(item, questions[item.question_id])
    assert.equal(answer.limit, 3)
    assert.equal(answer.value, '1')
    const nav = getEffectiveNavigation(original.data.navigation, section.data.navigation)
    assert.equal(nav.show_question_map, true)
})

function placement(points = null) {
    const id = crypto.randomUUID()
    const question_id = crypto.randomUUID()
    return {
        id,
        question_id,
        sort_order: points === null ? 10 : 20,
        points,
        is_required: false,
        data: { schema_version: 1, extra: { values: [0, false, 'строка'] } },
        question_code: null,
        question_type: 'multiple_choice',
        question_title: 'Первый вопрос',
        question_status: 'active',
        question_revision: 23,
        default_max_answer_attempts: 1,
        default_points: 3.1212,
        effective_points: points ?? 3.1212,
        points_source: points === null ? 'question' : 'test'
    }
}

function savedTest() {
    const { createKey, ...fields } = newTest()
    const id = crypto.randomUUID()
    const timestamp = '2026-12-22T11:00:00Z'
    const main = fields.sections[0]
    main.sort_order = 10
    main.time_limit_seconds = 61
    main.items = [placement(), placement(0.0001)]
    main.data.navigation.allow_back = false
    main.data.navigation.allow_skip = true
    fields.data.grading_scale = {
        enabled: true,
        boundaries: [
            { percent: 0, grade: 'Низкая' },
            { percent: 85.25, grade: 'Высокая' }
        ]
    }
    return {
        ...fields,
        id,
        name: 'Проверка знаний',
        passing_percent: 0,
        time_limit_seconds: 1,
        completion_period_days: 1,
        result_validity_days: 2147483647,
        revision: 4,
        sections_count: 1,
        questions_count: 2,
        selected_questions_count: 2,
        published_version: null,
        published_at: null,
        has_unpublished_changes: true,
        has_changed_questions: false,
        changed_questions_count: 0,
        has_archived_questions: false,
        can_publish: true,
        created_at: timestamp,
        updated_at: timestamp,
        created_by: 'admin',
        updated_by: 'admin'
    }
}

test('Справочник тестов использует одну колонку для всех режимов порога', () => {
    function Workspace() {
        const { entity, columns } = useAdminWorkspace({})
        assert.equal(entity, 'tests')
        const isThreshold = ([key]) => key.startsWith('passing_')
        const thresholds = columns[entity].filter(isThreshold)
        assert.deepEqual(thresholds, [['passing_mode', 'Проходной балл']])
        return null
    }
    const value = { restored: { entity: 'tests' } }
    const child = createElement(Workspace)
    const provider = createElement(CardSession.Provider, { value }, child)
    renderToStaticMarkup(provider)
})

test('Справочник различает режимы, нулевой и незаданный пороги', () => {
    for (const [mode, percent, points, expected] of [
        ['none', null, null, 'Без общего порога'],
        ['percent', null, null, 'Не задан'],
        ['points', null, null, 'Не задан'],
        [undefined, null, null, 'Не задан'],
        [undefined, 75, null, '75 %'],
        ['percent', 0, null, '0 %'],
        ['percent', 80.01, null, '80,01 %'],
        ['points', null, 0, '0 баллов'],
        ['points', null, 1, '1 балл'],
        ['points', null, 12.5, '12,5 балла'],
        ['points', null, 22, '22 балла']
    ]) {
        const row = {
            passing_mode: mode, passing_percent: percent, passing_points: points
        }
        assert.equal(getCellValue('tests', 'passing_mode', row), expected)
    }
    const page = parseTestJSON(`{"items":[{"passing_mode":"points",
        "passing_percent":null,"passing_points":99999999999999.9999}]}`)
    const value = getCellValue('tests', 'passing_mode', page.items[0])
    assert.equal(value, '99999999999999,9999 балла')
})

test('Назначение использует статус и публикацию сохранённого теста', () => {
    assert.match(getAssignmentRestriction(newTest()), /Сохраните/)
    const test = { ...savedTest(), status: 'active', published_version: null }
    assert.match(getAssignmentRestriction(test), /опубликуйте/)
    const published = {
        ...test, published_version: 3, can_publish: false,
        has_unpublished_changes: true, has_changed_questions: true
    }
    assert.equal(getAssignmentRestriction(published), '')
    for (const status of ['draft', 'closed', 'archive']) {
        assert.match(getAssignmentRestriction({ ...published, status }), /активный/)
    }
})

test('useTest создаёт только новую карточку до первого запроса', () => {
    function InitialCard(props) {
        const { saved, card, dirty, busy } = useTest(props)
        assert.equal(dirty, false)
        assert.equal(busy, false)
        if (props.initialId) {
            assert.equal(saved, undefined)
            assert.equal(card, undefined)
            return null
        }
        assert.equal(card.sections[0].id, saved.sections[0].id)
        return card.sections[0].name
    }

    const initialId = crypto.randomUUID()
    const existing = createElement(InitialCard, { initialId })
    const empty = createElement(InitialCard)
    assert.equal(renderToStaticMarkup(existing), '')
    assert.equal(renderToStaticMarkup(empty), 'Основной')
})

test('Карточка теста принимает только свой снимок с исходной редакцией', () => {
    const saved = savedTest()
    const state = getTestState({ record: saved })
    const { questions } = state
    const draft = getTestDraft(saved)
    draft.name = 'Локальные правки'
    draft.data.passing_mode = 'points'
    draft.passing_points = '0003,'
    draft.data.attempts.limit = '+'
    draft.data.attempts.interval_seconds = '0,00'
    draft.sections[0].items[0].max_answer_attempts = '00'
    const page = draft.sections[0].id
    const restored = { entity: 'tests', saved, draft, questions, page }

    function RestoredCard({ expected }) {
        const model = useTest({})
        assert.equal(model.dirty, expected)
        if (expected) {
            assert.equal(model.saved.revision, saved.revision)
            assert.equal(model.questions, questions)
            assert.equal(model.card, draft)
            assert.equal(model.page, page)
            return null
        }
        assert.equal(model.saved.id, undefined)
        assert.equal(model.card.name, '')
        assert.equal(model.page, 'general')
        return null
    }

    for (const entity of ['tests', 'questions']) {
        const value = { restored: { ...restored, entity } }
        const card = createElement(RestoredCard, { expected: entity === 'tests' })
        const provider = createElement(CardSession.Provider, { value }, card)
        renderToStaticMarkup(provider)
    }
})

test('Меню и переход к ошибке учитывают текущий порядок разделов', () => {
    const record = newTest()
    const extra = newTestSection('Дополнение')
    const [main] = record.sections
    record.sections.unshift(extra)
    const card = getTestDraft(record)
    const pages = getTestPages(card)
    assert.deepEqual(Object.keys(pages), [
        'attempts', 'display', 'navigation', 'sections', extra.id, main.id,
        'structure', 'scale', 'feedback', 'description', 'publications', 'assignments'
    ])
    assert.equal(pages[main.id].nested, true)
    assert.equal(pages[extra.id].label, extra.name)
    for (const [field, page] of [
        ['name', 'general'],
        ['time_limit_seconds', 'attempts'],
        ['completion_period_days', 'attempts'],
        ['result_validity_days', 'attempts'],
        ['data.attempts', 'attempts'],
        ['data.attempts.limit', 'attempts'],
        ['data.attempts.interval_seconds', 'attempts'],
        ['data.attempts.result_policy', 'attempts'],
        ['sections', 'sections'],
        ['sections[0].name', extra.id],
        ['sections[1].data.navigation.mode', main.id],
        ['sections[0].data.navigation.show_question_map', extra.id],
        ['sections[1].time_limit_seconds', main.id],
        ['sections[2].name', 'sections'],
        ['sections[1].items[0].points', 'structure'],
        ['sections[1].items[2].max_answer_attempts', 'structure'],
        ['sections[1].data.passing_mode', main.id],
        ['sections[0].passing_points', extra.id],
        ['sections[1].passing_percent', main.id],
        ['data.passing_mode', 'scale'],
        ['passing_percent', 'scale'],
        ['passing_points', 'scale'],
        ['data.deadline_policy', 'attempts'],
        ['data.navigation.mode', 'navigation'],
        ['data.navigation.show_question_map', 'navigation'],
        ['data.display.show_timer', 'display'],
        ['data.results.show_feedback', 'feedback'],
        ['data.grading_scale.boundaries[1].percent', 'scale'],
        ['data.require_all_sections', 'scale'],
        ['data.description', 'description'],
        ['data.instructions', 'description'],
        ['data.completion_message', 'feedback']
    ]) {
        assert.equal(getTestPageByField(card, field), page, field)
    }
})

test('Ошибка указывает точное размещение и переводит секунды в поле минут', () => {
    const card = savedTest()
    const [main] = card.sections
    const first = { name: 'sections[0].items[0].points', dataset: {} }
    const second = { name: 'sections[0].items[1].points', dataset: {} }
    const link = { name: 'sections[0].items[1].question_id', dataset: {} }
    const minutes = { name: 'time_limit_minutes', dataset: {} }
    const pages = new Map([
        ['structure', [first, second, link]],
        [main.id, [minutes]]
    ])
    const form = {
        querySelector(selector) {
            const controls = pages.get(selector.match(/"([^"]+)"/)[1])
            if (!controls) {
                return null
            }
            return { querySelectorAll: () => controls, hasAttribute: () => false }
        }
    }
    assert.equal(findTestField(form, second.name, card), second)
    const question = 'sections[0].items[1].question.data.answers[0].text'
    assert.equal(findTestField(form, question, card), link)
    assert.equal(findTestField(form, 'sections[0].time_limit_seconds', card), minutes)
    assert.equal(findTestField(form, 'sections[0].items[3].points', card), null)
    assert.equal(findTestField(form, 'name', card), null)
})

test('Для отключённой настройки фокус переходит на управляющее поле', () => {
    const card = savedTest()
    for (const [path, name, selector] of [
        ['data.attempts.result_policy', 'result_policy', '[data-field="limit"]'],
        ['data.results.show_points', 'show_points', '[name="show_result"]']
    ]) {
        const parent = {}
        const input = {
            name, dataset: {}, disabled: true,
            matches: state => state === ':disabled' && input.disabled
        }
        const page = {
            querySelectorAll: () => [input],
            querySelector: key => key === selector ? parent : null
        }
        const form = { querySelector: () => page }
        assert.equal(findTestField(form, path, card), parent)
        input.disabled = false
        assert.equal(findTestField(form, path, card), input)
    }
})

test('Для ошибки неактивного порога выбирается список режимов', () => {
    const card = getTestDraft(newTest())
    const mode = { name: 'passing_mode', dataset: {} }
    const page = {
        querySelectorAll: () => [mode],
        querySelector(selector) {
            return selector === '[name="passing_mode"]' ? mode : null
        }
    }
    const form = { querySelector: () => page }
    for (const path of ['data.passing_mode', 'sections[0].passing_points']) {
        assert.equal(findTestField(form, path, card), mode)
    }
})

test('Разделы меняют порядок и название без потери UUID и размещений', () => {
    const saved = savedTest()
    const original = getTestDraft(saved)
    const [main] = original.sections
    const extra = getSectionDraft(newTestSection('Новый раздел'))
    const sections = [...original.sections, extra]
    const renamed = changeSection(sections, extra.id, { name: 'Практика' })
    const sorted = moveSection(renamed, extra.id, -1)
    assert.equal(moveSection(sorted, extra.id, -1), sorted)
    assert.equal(moveSection(sorted, main.id, 1), sorted)
    assert.equal(moveSection(sorted, 'нет', 1), sorted)
    assert.deepEqual(moveSection(sorted, extra.id, 1), renamed)
    assert.equal(extra.name, 'Новый раздел')
    assert.equal(sorted[1], main)
    const card = { ...original, sections: sorted }
    const pages = getTestPages(card)
    assert.equal(pages[extra.id].label, 'Практика')
    const [first, second] = getTestBody(card, saved).sections
    assert.deepEqual(first, { ...newTestSection('Практика'), id: extra.id })
    assert.equal(second.id, main.id)
    assert.equal(second.sort_order, 2)
    assert.deepEqual(second.items, getTestBody(original, saved).sections[0].items)
    assert.match(getSectionRemoval(main).message, /\(2\).*в банке/)
    assert.match(getSectionRemoval(extra).message, /не содержит вопросов/)
    assert.deepEqual(removeSection(sorted, main.id), [sorted[0]])
    card.sections = removeSection(sorted, extra.id)
    assert.equal(removeSection(card.sections, main.id), card.sections)
    assert.equal(isTestChanged(original, card), false)
    assert.deepEqual(original, getTestDraft(saved))
})

test('Пустое название остаётся доступным в меню и указывает на поле', () => {
    const card = getTestDraft(newTest())
    const extra = getSectionDraft(newTestSection('  '))
    card.sections.push(extra)
    assert.equal(getMissingNameError(card).field, 'name')
    card.name = 'Курс'
    assert.equal(getTestPages(card)[extra.id].label, 'Без названия')
    assert.equal(getMissingNameError(card).field, 'sections[1].name')
    card.sections = moveSection(card.sections, extra.id, -1)
    assert.equal(getMissingNameError(card).field, 'sections[0].name')
    card.sections = changeSection(card.sections, extra.id, { name: 'Первый' })
    assert.equal(getMissingNameError(card), null)
})

test('Режим выборки управляет размером независимо от порядка выдачи', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const [main] = card.sections
    const field = 'sections[0].selection_count'
    const set = fields => {
        card.sections = changeSection(card.sections, main.id, fields)
    }
    set({ order_mode: 'random', selection_count: '1' })
    assert.throws(() => getTestBody(card, saved), { field })
    set({ selection_mode: 'random' })
    for (const value of ['', ' ', '-1', '0', '1.2', '2147483648']) {
        set({ selection_count: value })
        assert.throws(() => getTestBody(card, saved), { field })
        const stats = getSectionSummary(card.sections[0])
        assert.equal(stats.selected, null)
        assert.equal(stats.warnings.length, 1)
    }
    set({ selection_count: '2147483647' })
    const [random] = getTestBody(card, saved).sections
    assert.equal(random.selection_count, 2147483647)
    assert.equal(random.order_mode, 'random')
    set({ selection_mode: 'all' })
    const [all] = getTestBody(card, saved).sections
    assert.equal(all.selection_count, null)
    assert.equal(all.order_mode, 'random')
    assert.deepEqual(getSectionSummary(card.sections[0]), {
        total: 2, required: 0, selected: 2, warnings: []
    })
    assert.deepEqual(getSectionSummary(getSectionDraft(newTestSection())), {
        total: 0, required: 0, selected: 0, warnings: ['В разделе нет вопросов']
    })
})

function selectionFixture() {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const [section] = card.sections
    section.items = Array.from({ length: 5 }, (_, i) => ({
        ...section.items[0], id: crypto.randomUUID(),
        question_id: crypto.randomUUID(), is_required: i === 1 || i === 4
    }))
    section.selection_mode = 'random'
    return { saved, card, section }
}

test('Размер вне границ состава даёт предупреждение и допускает запись', () => {
    const { saved, card, section } = selectionFixture()
    for (const [size, message] of [
        [1, 'Обязательных вопросов больше размера выборки'],
        [6, 'Размер выборки превышает число вопросов']
    ]) {
        section.selection_count = String(size)
        assert.deepEqual(getSectionSummary(section), {
            total: 5, required: 2, selected: size, warnings: [message]
        })
        assert.equal(getTestBody(card, saved).sections[0].selection_count, size)
    }
})

test('Контракт выдачи на фиксированных наборах с обязательными 2 и 5', () => {
    const { saved, card, section } = selectionFixture()
    // Заранее задаём выбор из необязательных и перестановку всего набора.
    // Ни генератор случайных чисел, ни проигрыватель здесь не нужны.
    for (const [size, optional, permutation, sequential, shuffled] of [
        [2, [], [1, 0], [2, 5], [5, 2]],
        [3, [3], [2, 1, 0], [2, 3, 5], [3, 5, 2]],
        [5, [3, 4, 1], [1, 3, 2, 4, 0], [1, 2, 3, 4, 5], [5, 3, 1, 4, 2]]
    ]) {
        section.selection_count = String(size)
        const stats = getSectionSummary(section)
        assert.deepEqual(stats, {
            total: 5, required: 2, selected: size, warnings: []
        })
        for (const order of ['sequential', 'random']) {
            section.order_mode = order
            const [body] = getTestBody(card, saved).sections
            assert.equal(body.selection_count, stats.selected)
            assert.equal(body.order_mode, order)
            const required = body.items.filter(item => item.is_required)
            const rest = body.items.filter(item => !item.is_required)
            assert.equal(optional.length, body.selection_count - required.length)
            const chosen = rest.filter(item => optional.includes(item.sort_order))
            const pool = [...required, ...chosen]
            const issued = body.order_mode === 'sequential'
                ? pool.toSorted((a, b) => a.sort_order - b.sort_order)
                : permutation.map(index => pool[index])
            const ids = issued.map(item => item.question_id)
            assert.equal(new Set(ids).size, size)
            const positions = issued.map(item => item.sort_order)
            const expected = order === 'random' ? shuffled : sequential
            assert.deepEqual(positions, expected)
        }
    }
})

test('Выбор в списках навигации определяет действующие настройки', () => {
    const parent = newTest().data.navigation
    const overrides = {
        mode: getOverrideByValue('free'),
        allow_back: getOverrideByValue('false'),
        allow_skip: getOverrideByValue('')
    }
    assert.deepEqual(overrides, {
        mode: 'free', allow_back: false, allow_skip: null
    })
    const first = getEffectiveNavigation(parent, overrides)
    assert.equal(getNavigationTextBySettings(first),
        'Переход свободный. Возврат запрещён. Пропуск разрешён.')
    overrides.mode = getOverrideByValue('')
    overrides.allow_back = getOverrideByValue('true')
    parent.allow_skip = false
    const second = getEffectiveNavigation(parent, overrides)
    assert.equal(getNavigationTextBySettings(second),
        'Переход по порядку. Возврат разрешён. Пропуск запрещён.')
})

test('Смена настроек теста влияет только на значения null в разделе', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const [section] = card.sections
    const changed = { mode: 'free', allow_back: false, allow_skip: false }
    for (const mode of [null, 'sequential', 'free']) {
        for (const allow_back of [null, false, true]) {
            for (const allow_skip of [null, false, true]) {
                const overrides = { mode, allow_back, allow_skip }
                section.data.navigation = overrides
                for (const parent of [saved.data.navigation, changed]) {
                    card.data.navigation = parent
                    const effective = getEffectiveNavigation(parent, overrides)
                    for (const key of Object.keys(overrides)) {
                        const value = overrides[key]
                        const expected = value === null ? parent[key] : value
                        assert.equal(effective[key], expected)
                    }
                    const json = JSON.stringify(getTestBody(card, saved))
                    const [body] = JSON.parse(json).sections
                    assert.deepEqual(body.data.navigation, {
                        ...overrides, show_question_map: null
                    })
                }
            }
        }
    }
})

test('Сведения о публикации не зависят от статуса и готовности', () => {
    const record = savedTest()
    assert.equal(formatTestPublication(record), 'Не публиковался')
    record.published_at = '2026-12-22T11:00:00'
    record.published_version = 3
    record.can_publish = false
    assert.equal(formatTestPublication(record), 'Версия 3 от 22.12.2026')
})

test('Новая карточка получает независимые настройки, UUID и ключ POST', () => {
    const first = newTest()
    const second = newTest()
    const keys = new Set()
    for (const record of [first, second]) {
        const main = record.sections[0]
        assert.equal(record.sections.length, 1)
        assert.equal(isTestUUID(record.createKey), true)
        assert.equal(isTestUUID(main.id), true)
        keys.add(record.createKey)
        keys.add(main.id)
        assert.equal(record.status, 'draft')
        assert.equal(record.access_mode, 'assigned')
        assert.equal(record.data.schema_version, 2)
        assert.equal(record.data.passing_mode, 'percent')
        assert.equal(record.passing_percent, null)
        assert.equal(record.passing_points, null)
        assert.deepEqual(record.data.attempts, {
            limit: 1, allow_after_pass: false, interval_seconds: 0,
            result_policy: 'best', reselect_questions: true
        })
        assert.equal(main.data.schema_version, 2)
        assert.equal(main.data.passing_mode, 'none')
        assert.equal(main.name, 'Основной')
        assert.equal(main.selection_mode, 'all')
        assert.equal(main.selection_count, null)
        assert.equal(main.order_mode, 'sequential')
        assert.deepEqual(main.items, [])
        assert.deepEqual(main.data.navigation, {
            mode: null, allow_back: null, allow_skip: null,
            show_question_map: null
        })
        const draft = getTestDraft(record)
        const { createKey, ...body } = record
        assert.deepEqual(getTestBody(draft, record), body)
        draft.name = 'Другой заголовок'
        assert.equal(getTestBody(draft, record).sections[0].id, main.id)
    }
    assert.equal(keys.size, 4)
    first.data.navigation.allow_back = false
    first.sections[0].data.navigation.mode = 'free'
    assert.equal(second.data.navigation.allow_back, true)
    assert.equal(second.sections[0].data.navigation.mode, null)
})

test('Начальные настройки отображения и пустые тексты попадают в POST', () => {
    const saved = newTest()
    const card = getTestDraft(saved)
    const { data } = getTestBody(card, saved)
    assert.deepEqual(data.navigation, {
        mode: 'sequential', allow_back: true, allow_skip: true,
        show_question_map: null
    })
    assert.deepEqual(data.display, {
        show_section_name: true, show_question_number: true,
        show_progress: true, show_timer: true
    })
    assert.deepEqual(data.results, {
        show_result: true, show_points: true, show_percent: true,
        show_grade: true, show_correct_answers: false, show_feedback: false
    })
    assert.equal(data.deadline_policy, 'hard')
    assert.equal(data.description, '')
    assert.equal(data.instructions, '')
    assert.equal(data.completion_message, '')
})

test('PUT сохраняет настройки скрытого результата и точный текст', () => {
    const saved = savedTest()
    const original = getTestDraft(saved)
    const card = getTestDraft(saved)
    const results = {
        show_result: false, show_points: false, show_percent: true,
        show_grade: false, show_correct_answers: true, show_feedback: true
    }
    const changes = {
        results,
        navigation: {
            mode: 'free', allow_back: false, allow_skip: true,
            show_question_map: null
        },
        display: { ...card.data.display, show_question_number: false },
        deadline_policy: 'require_full_time',
        description: '  <Текст> & описание\n\n',
        instructions: '\tНачало\r\n\r\nКонец  ',
        completion_message: '\nГотово!\n'
    }
    Object.assign(card.data, changes)
    assert.equal(isTestChanged(original, card), true)
    const body = getTestBody(card, saved)
    assert.deepEqual(body.data, { ...saved.data, ...changes })
    assert.deepEqual(getTestDraft(saved), original)
    const reopened = getTestDraft({ ...saved, ...body })
    assert.deepEqual(reopened, card)
    reopened.data.results.show_result = true
    const next = getTestBody(reopened, saved)
    assert.deepEqual(next.data.results, { ...results, show_result: true })
    assert.equal(body.data.results.show_result, false)
})

test('Срок и политика времени определяют обязательность таймера теста', () => {
    const saved = newTest()
    const card = getTestDraft(saved)
    card.sections[0].time_limit_minutes = '5'
    card.result_validity_days = '30'
    for (const policy of ['hard', 'soft', 'require_full_time']) {
        card.data.deadline_policy = policy
        for (const period of ['', '7']) {
            card.completion_period_days = period
            card.time_limit_minutes = '  '
            if (period && policy !== 'hard') {
                assert.throws(() => getTestBody(card, saved), {
                    field: 'time_limit_seconds', message: /длительность теста/
                })
            } else {
                const body = getTestBody(card, saved)
                assert.equal(body.time_limit_seconds, null)
                assert.equal(body.data.deadline_policy, policy)
            }
            card.time_limit_minutes = '0,05'
            const body = getTestBody(card, saved)
            assert.equal(body.time_limit_seconds, 3)
            assert.equal(body.data.deadline_policy, policy)
        }
    }
})

test('Правки строк шкалы сохраняют исходный черновик и порядок', () => {
    const saved = newTest()
    const card = getTestDraft(saved)
    const initial = card.data.grading_scale
    assert.deepEqual(initial, { enabled: false, boundaries: [] })
    assert.equal(card.data.require_all_sections, false)
    let scale = { ...initial, enabled: true }
    let actions
    function Editor() {
        actions = useBoundaries(scale, changes => {
            scale = changes.grading_scale
        })
        return null
    }

    function change(action) {
        const element = createElement(Editor)
        renderToStaticMarkup(element)
        action(actions)
    }

    change(editor => editor.add())
    assert.deepEqual(scale.boundaries, [{ percent: '0', grade: '' }])
    change(editor => editor.edit(0, 'grade', 'Первый уровень'))
    change(editor => editor.add())
    const previous = scale.boundaries
    change(editor => editor.edit(1, 'percent', '75,25'))
    change(editor => editor.edit(1, 'grade', ' Второй уровень '))
    change(editor => editor.add())
    change(editor => editor.remove(2))
    assert.deepEqual(previous[1], { percent: '', grade: '' })
    assert.deepEqual(initial.boundaries, [])
    card.data.grading_scale = scale
    const body = getTestBody(card, saved)
    assert.deepEqual(body.data.grading_scale, {
        enabled: true,
        boundaries: [
            { percent: 0, grade: 'Первый уровень' },
            { percent: 75.25, grade: ' Второй уровень ' }
        ]
    })
    change(editor => editor.remove(0))
    assert.deepEqual(scale.boundaries, [
        { percent: '75,25', grade: ' Второй уровень ' }
    ])
})

test('Шкала и требование разделов не изменяют проходные баллы', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const boundaries = saved.data.grading_scale.boundaries
    const thresholds = [['', '0'], ['75,25', ''], ['0', '100']]
    for (const enabled of [false, true]) {
        const expected = { enabled, boundaries }
        for (const require of [true, false]) {
            card.data.grading_scale.enabled = enabled
            card.data.require_all_sections = require
            for (const [percent, section] of thresholds) {
                card.passing_percent = percent
                card.sections[0].data.passing_mode = section ? 'percent' : 'none'
                card.sections[0].passing_percent = section
                const body = getTestBody(card, saved)
                const testLimit = parseTestPercent(percent)
                const sectionLimit = parseTestPercent(section)
                assert.equal(body.passing_percent, testLimit)
                const [main] = body.sections
                assert.equal(main.passing_percent, sectionLimit)
                assert.equal(body.data.require_all_sections, require)
                assert.deepEqual(body.data.grading_scale, expected)
                const reopened = getTestDraft({ ...saved, ...body })
                assert.deepEqual(reopened.data, card.data)
            }
        }
    }
})

test('Границы проверяются до записи, ошибка указывает строку и колонку', () => {
    const saved = newTest()
    const card = getTestDraft(saved)
    const scale = card.data.grading_scale
    scale.enabled = true
    const field = 'data.grading_scale.boundaries'
    assert.throws(() => getTestBody(card, saved), { field })
    const first = { percent: '0,00', grade: 'А' }
    const middle = { percent: '0.01', grade: 'Б' }
    const last = { percent: '100,00', grade: 'В' }
    scale.boundaries = [first, middle, last]
    const accepted = getTestBody(card, saved)
    const values = accepted.data.grading_scale.boundaries.map(row => row.percent)
    assert.deepEqual(values, [0, 0.01, 100])
    for (const [index, key, value] of [
        [0, 'percent', '0.01'], [0, 'percent', '-0.01'],
        [1, 'percent', '0'], [1, 'percent', '0,001'],
        [1, 'percent', '75.000'], [1, 'percent', '74.9999999999999999'],
        [1, 'percent', ''], [2, 'percent', '100.01'],
        [2, 'percent', '0,01'], [2, 'percent', '0'],
        [0, 'grade', ''], [2, 'grade', ' \t\n\u00a0\u0085']
    ]) {
        const original = scale.boundaries[index]
        scale.boundaries[index] = { ...original, [key]: value }
        const path = field + '[' + index + '].' + key
        assert.throws(() => getTestBody(card, saved), { field: path })
        scale.boundaries[index] = original
    }
    scale.enabled = false
    scale.boundaries = [{ percent: '75', grade: '' }]
    const disabled = getTestBody(card, saved)
    const expected = [{ percent: 75, grade: '' }]
    assert.deepEqual(disabled.data.grading_scale.boundaries, expected)
    scale.boundaries[0].grade = 'А\0'
    const grade = field + '[0].grade'
    assert.throws(() => getTestBody(card, saved), { field: grade })
    scale.boundaries[0].grade = ''
    scale.boundaries[0].percent = '75.000'
    const percent = field + '[0].percent'
    assert.throws(() => getTestBody(card, saved), { field: percent })
})

test('Контракт успешности использует пороги до округления процента', () => {
    const { card: saved } = getBuilderExamples()
    const card = getTestDraft(saved)
    // В примерах максимум теста 100000, у первого раздела 50000.
    // Второй раздел не имеет порога и не добавляет условия успешности.
    for (const [score, sectionScore, require, passed, grade, display] of [
        [74985, 30005, true, false, 'Удовлетворительно', 7499],
        [74995, 30005, true, false, 'Удовлетворительно', 7500],
        [74999, 30005, false, false, 'Удовлетворительно', 7500],
        [75000, 30004, true, false, 'Хорошо', 7500],
        [75000, 30004, false, true, 'Хорошо', 7500],
        [75000, 30005, true, true, 'Хорошо', 7500],
        [89999, 45000, true, true, 'Хорошо', 9000],
        [90000, 45000, true, true, 'Отлично', 9000]
    ]) {
        card.data.require_all_sections = require
        const body = getTestBody(card, saved)
        const { boundaries } = body.data.grading_scale
        const meets = percent => score * 100 >= percent * 100000
        const reached = boundaries.findLast(row => meets(row.percent))
        assert.equal(reached.grade, grade)
        const [main, optional] = body.sections
        assert.equal(optional.passing_percent, null)
        const sectionOK = sectionScore * 100 >= main.passing_percent * 50000
        const sectionsOK = !body.data.require_all_sections || sectionOK
        const testOK = meets(body.passing_percent)
        assert.equal(testOK && sectionsOK, passed)
        const hundredths = Math.floor((score + 5) / 10)
        assert.equal(hundredths, display)
    }
})

test('Черновик, сведения вопросов и версия сервера разделены', () => {
    const record = savedTest()
    record.published_at = record.created_at
    record.published_version = 1
    const before = structuredClone(record)
    const { saved, original, draft, questions } = getTestState({ record })
    assert.equal(draft, null)
    const card = getTestDraft(record)
    const [item, custom] = card.sections[0].items
    const question = questions[item.question_id]
    assert.equal(question.revision, 23)
    question.title = 'Новое название'
    question.default_points = 15
    assert.equal(isTestChanged(original, card), false)
    assert.equal(isTestChanged(original, { ...card, code: 'A' }), true)
    assert.equal(item.points, '')
    assert.equal(custom.points, '0.0001')
    assert.equal(card.passing_percent, '0')
    assert.equal(card.data.grading_scale.boundaries[1].percent, '85.25')
    assert.equal('question_title' in item, false)
    assert.equal('revision' in card, false)
    assert.equal('published_at' in card, false)
    card.data.navigation.mode = 'free'
    card.sections[0].data.instructions = ' Новая строка\n'
    item.data.extra.values[0] = 9
    assert.equal(isTestChanged(original, card), true)
    assert.deepEqual(saved, before)
    assert.deepEqual(getTestDraft(saved), original)
})

test('PUT содержит только редактируемые поля и исходную revision', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const main = card.sections[0]
    card.revision = 100
    card.published_version = 5
    main.total = 200
    main.items[0].default_points = 100
    main.items[0].question_title = 'Не отправлять'
    const body = getTestBody(card, saved)
    const expected = {
        name: saved.name,
        code: null,
        status: 'draft',
        access_mode: 'assigned',
        passing_percent: 0,
        passing_points: null,
        time_limit_seconds: 1,
        completion_period_days: 1,
        result_validity_days: 2147483647,
        data: saved.data,
        revision: 4,
        sections: [{
            ...saved.sections[0],
            items: saved.sections[0].items.map(item => ({
                id: item.id,
                question_id: item.question_id,
                sort_order: item.sort_order,
                points: item.points,
                max_answer_attempts: null,
                is_required: item.is_required,
                data: item.data
            }))
        }]
    }
    assert.deepEqual(body, expected)
    assert.equal(typeof card.data.grading_scale.boundaries[0].percent, 'string')
})

test('Позиции следуют за порядком, UUID и секунды остаются у строки', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const main = card.sections[0]
    const section = newTestSection('Дополнительный')
    card.sections.unshift(getSectionDraft(section))
    main.items.reverse()
    main.selection_mode = 'random'
    main.selection_count = '1'
    const { sections } = getTestBody(card, saved)
    assert.equal(sections[0].sort_order, 1)
    assert.equal(sections[0].id, section.id)
    assert.equal(sections[0].time_limit_seconds, null)
    assert.equal(sections[1].sort_order, 2)
    assert.equal(sections[1].time_limit_seconds, 61)
    assert.equal(sections[1].selection_count, 1)
    assert.equal(sections[1].items[0].sort_order, 1)
    assert.equal(sections[1].items[0].id, saved.sections[0].items[1].id)
})

test('Выбор вопроса отличает обмен между размещениями от обычной замены', () => {
    const { original, questions } = getTestState({ record: savedTest() })
    const [current, placed] = Object.values(questions)
    const external = { ...placed, id: crypto.randomUUID() }
    const events = []
    let picker
    function Picker({ option }) {
        picker = useQuestionPicker({
            sections: original.sections,
            current,
            choose: selected => events.push(selected),
            close: () => events.push('close')
        })
        if (!picker.choices.selected.length) {
            picker.choices.toggle(option)
        }
        return null
    }
    for (const option of [placed, external]) {
        renderToStaticMarkup(createElement(Picker, { option }))
        assert.equal(picker.exchange, option === placed)
        picker.apply()
    }
    picker.cancel({
        preventDefault: () => events.push('prevent'),
        stopPropagation: () => events.push('stop')
    })
    assert.deepEqual(events, [[placed], [external], 'prevent', 'stop', 'close'])
})

test('Список использования открывает тест с исходной кнопкой и обратным вызовом', () => {
    const record = { id: crypto.randomUUID(), revision: 1, tests_count: 1 }
    const testId = crypto.randomUUID()
    const button = {}
    let related
    function Usage() {
        const view = useQuestionUsage({
            record,
            onOpenRelated: (...args) => { related = args }
        })
        view.open(testId, button)
        return null
    }
    renderToStaticMarkup(createElement(Usage))
    assert.deepEqual(related.slice(0, 3), ['tests', testId, button])
    related[3]()
    assert.equal(record.revision, 1)
})

test('Выбор из банка хранит порядок кликов и сравнивает вопросы по UUID', () => {
    const { questions } = getTestState({ record: savedTest() })
    const [a, b] = Object.values(questions)
    const first = toggleQuestion([], b, false)
    const both = toggleQuestion(first, a, false)
    assert.deepEqual(both, [b, a])
    assert.deepEqual(toggleQuestion(both, { ...b }, false), [a])
    assert.deepEqual(toggleQuestion(first, a, true), [a])
    assert.deepEqual(first, [b])
})

test('Добавление учитывает весь черновик, неактивные вопросы и повторы', () => {
    const saved = newTest()
    saved.sections.push(newTestSection('Практика'))
    const card = getTestDraft(saved)
    const { questions } = getTestState({ record: savedTest() })
    const [a, b] = Object.values(questions)
    const first = { sectionId: card.sections[0].id }
    const second = { sectionId: card.sections[1].id }
    const initial = card.sections
    for (const options of [[], [a, { ...a }], [a, { ...b, status: 'draft' }]]) {
        assert.equal(placeQuestions(initial, first, options), initial)
    }
    assert.equal(placeQuestions(initial, {}, [b]), initial)
    const sections = placeQuestions(initial, first, [b, a])
    assert.equal(initial[0].items.length, 0)
    const placed = getPlacedQuestions(sections)
    assert.deepEqual(placed, new Set([a.id, b.id]))
    assert.equal(canSelectQuestion(placed, null, a), false)
    assert.equal(placeQuestions(sections, second, [a]), sections)

    const body = getTestBody({ ...card, sections }, saved)
    const [one, two] = body.sections[0].items
    assert.ok(isTestUUID(one.id) && isTestUUID(two.id))
    assert.notEqual(one.id, two.id)
    assert.notEqual(one.id, b.id)
    assert.equal(two.sort_order, 2)
    assert.deepEqual(one, {
        id: sections[0].items[0].id,
        question_id: b.id,
        is_required: false,
        sort_order: 1,
        points: null,
        max_answer_attempts: null,
        data: { schema_version: 1 }
    })
    const items = editPlacement(sections[0], one.id, null)
    const removed = changeSection(sections, first.sectionId, { items })
    const added = placeQuestions(removed, second, [b])
    assert.equal(added[1].items[0].question_id, b.id)
    assert.notEqual(added[1].items[0].id, one.id)
    assert.equal(added[0].items[0].id, two.id)
    assert.equal(sections[0].items.length, 2)
})

test('Перенос и перестановка сохраняют вопрос, UUID, баллы и данные', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const [section] = card.sections
    const [a, b] = section.items
    const extra = getSectionDraft(newTestSection('Новый'))
    const sections = [...card.sections, extra]
    for (const params of [
        { id: a.id, offset: -1 }, { id: b.id, offset: 1 },
        { id: 'нет', offset: 1 }, { id: a.id, targetId: 'нет' },
        { id: b.id, targetId: section.id }
    ]) {
        assert.equal(movePlacement(sections, { section, ...params }), sections)
    }
    const up = movePlacement(sections, { section, id: b.id, offset: -1 })
    assert.deepEqual(up[0].items, [b, a])
    const down = movePlacement(up, { section: up[0], id: b.id, offset: 1 })
    assert.deepEqual(down, sections)
    let next = up
    for (const item of [b, a]) {
        next = movePlacement(next, {
            section: next[0], id: item.id, targetId: extra.id
        })
    }
    assert.deepEqual(next[0].items, [])
    assert.deepEqual(next[1].items, [b, a])
    const final = removeSection(next, section.id)
    const body = getTestBody({ ...card, sections: final }, saved)
    assert.equal(body.sections.length, 1)
    assert.equal(body.sections[0].id, extra.id)
    assert.deepEqual(body.sections[0].items, [
        { ...b, points: 0.0001, max_answer_attempts: null, sort_order: 1 },
        { ...a, points: null, max_answer_attempts: null, sort_order: 2 }
    ])
    assert.deepEqual(card, getTestDraft(saved))
})

test('Замена одного вопроса и обмены меняют только question_id', () => {
    const saved = savedTest()
    const second = newTestSection('Другой')
    second.sort_order = 20
    second.items = [placement(8)]
    saved.sections.push(second)
    saved.sections[0].items[1].is_required = true
    const { original, questions } = getTestState({ record: saved })
    const { sections } = original
    const [a, b, c] = Object.values(questions)
    const d = { ...a, id: crypto.randomUUID() }
    const target = { sectionId: sections[0].id, current: b }
    const inactive = { ...b, status: 'archive' }
    const archived = { ...target, current: inactive }
    for (const options of [[b], [a, c], [{ ...c, status: 'archive' }]]) {
        assert.equal(placeQuestions(sections, target, options), sections)
    }
    assert.equal(placeQuestions(sections, archived, [a]), sections)
    const absent = { ...target, current: d }
    assert.equal(placeQuestions(sections, absent, [a]), sections)
    const changed = placeQuestions(sections, archived, [d])
    assert.deepEqual(changed[0].items[1], {
        ...sections[0].items[1], question_id: d.id
    })

    const swap = placeQuestions(sections, target, [c])
    assert.deepEqual(swap[0].items[1], {
        ...sections[0].items[1], question_id: c.id
    })
    assert.deepEqual(swap[1].items[0], {
        ...sections[1].items[0], question_id: b.id
    })
    const cycle = placeQuestions(swap, { ...target, current: a }, [b])
    const before = getTestBody(original, saved)
    const after = getTestBody({ ...original, sections: cycle }, saved)
    const expected = before.sections.flatMap(section => section.items)
    const actual = after.sections.flatMap(section => section.items)
    assert.deepEqual(actual, [
        { ...expected[0], question_id: b.id },
        { ...expected[1], question_id: c.id },
        { ...expected[2], question_id: a.id }
    ])
    assert.equal(getPlacedQuestions(cycle).size, 3)
    assert.deepEqual(original, getTestDraft(saved))
})

test('Действия различают одноимённые разделы по порядку и UUID', () => {
    const card = getTestDraft(savedTest())
    const [main] = card.sections
    const other = getSectionDraft(newTestSection(main.name))
    card.sections.push(other)
    let actions
    function Editor() {
        const view = useStructure({
            card,
            update(name, value) {
                card[name] = value
            },
            editSection(id, fields) {
                card.sections = changeSection(card.sections, id, fields)
            }
        })
        actions = view.actions
        return null
    }

    const element = createElement(Editor)
    renderToStaticMarkup(element)
    assert.deepEqual(actions.destinations, [
        { id: main.id, label: '1. Основной' },
        { id: other.id, label: '2. Основной' }
    ])
    const [a, b] = main.items
    actions.move({ section: main, id: b.id, targetId: other.id })
    assert.deepEqual(card.sections[0].items, [a])
    assert.deepEqual(card.sections[1].items, [b])
    renderToStaticMarkup(element)
    actions.edit(card.sections[1], b.id, { is_required: true })
    assert.equal(card.sections[1].items[0].is_required, true)
    actions.edit(card.sections[0], a.id, null)
    assert.deepEqual(card.sections[0].items, [])
    assert.equal(card.sections[1].items[0].id, b.id)
})

test('Баллы теста независимы от банка до возврата к наследованию', () => {
    const saved = savedTest()
    const { original, questions } = getTestState({ record: saved })
    const [section] = original.sections
    const [item] = section.items
    const question = questions[item.question_id]
    const changes = { points: '2,5001', is_required: true }
    const items = editPlacement(section, item.id, changes)
    const updated = { ...section, items }
    const card = { ...original, sections: [updated] }
    question.default_points = 9.5
    assert.deepEqual(getPlacementPoints(items[0], question), {
        value: '2,5001', inherited: false, source: 'Из теста'
    })
    const [custom] = getTestBody(card, saved).sections[0].items
    assert.equal(custom.points, 2.5001)
    assert.equal(custom.is_required, true)
    const reset = editPlacement(updated, item.id, { points: '' })
    assert.deepEqual(getPlacementPoints(reset[0], question), {
        value: '9.5', inherited: true, source: 'Из вопроса'
    })
    assert.deepEqual(reset[0], { ...item, is_required: true })
    assert.equal(item.is_required, false)
})

test('Длительность задаётся точным целым числом секунд без округления', () => {
    const cases = [
        ['', null], ['  ', null], ['1', 60], ['1,5', 90],
        ['0,05', 3], ['.0500000', 3], [' 1.15 ', 69],
        ['+002,300', 138], ['35791394.1', 2147483646]
    ]
    for (const [input, expected] of cases) {
        assert.equal(parseTestMinutes(input), expected, input)
    }
    const invalid = [
        '0', '-1', '0,01', '0.001', '1e1', '35791394.15', '1.2.3', '1 мин 1 с',
        '1.05000000000000001', '0.049999999999999999999', '9007199254740993'
    ]
    for (const input of invalid) {
        assert.throws(() => parseTestMinutes(input), RangeError, input)
    }
    for (const seconds of [null, 1, 2, 3, 5, 59, 60, 61, 90, 2147483647]) {
        const minutes = formatTestMinutes(seconds)
        assert.equal(parseTestMinutes(minutes, 'field', seconds), seconds)
    }
})

test('Неизменённые секунды сохраняются вплоть до явной правки минут', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    card.name = 'Переименован'
    assert.equal(card.time_limit_minutes, '0 мин 1 с')
    assert.equal(card.sections[0].time_limit_minutes, '1 мин 1 с')
    const before = getTestBody(card, saved)
    assert.equal(before.time_limit_seconds, 1)
    assert.equal(before.sections[0].time_limit_seconds, 61)
    card.time_limit_minutes = '1,5'
    card.sections[0].time_limit_minutes = ''
    const after = getTestBody(card, saved)
    assert.equal(after.time_limit_seconds, 90)
    assert.equal(after.sections[0].time_limit_seconds, null)
})

test('Проценты, баллы и целые сроки проверяются по исходной записи', () => {
    assert.equal(parseTestPercent('0'), 0)
    assert.equal(parseTestPercent(' 99,99 '), 99.99)
    assert.equal(parseTestPercent('100.00'), 100)
    assert.equal(parseTestPoints(',0001'), 0.0001)
    assert.equal(parseTestPoints('99999999,9999'), 99999999.9999)
    assert.equal(parseTestInteger('0001'), 1)
    assert.equal(parseTestInteger('2147483647'), 2147483647)
    for (const parse of [parseTestPercent, parseTestPoints, parseTestInteger]) {
        assert.equal(parse('  '), null)
        for (const invalid of ['-', '-0.01', '1e0', '.', '1.0000000000000001']) {
            assert.throws(() => parse(invalid), RangeError, invalid)
        }
    }
    for (const value of ['100.01', '0.000', '0.001', '99.9999999999999999']) {
        assert.throws(() => parseTestPercent(value), RangeError, value)
    }
    for (const value of ['0', '0.00001', '0.12345', '100000000', '1.00000']) {
        assert.throws(() => parseTestPoints(value), RangeError, value)
    }
    for (const value of ['0', '1.0', '2147483648', '0x10', '1,5']) {
        assert.throws(() => parseTestInteger(value), RangeError, value)
    }
})

test('Ошибки преобразования указывают точный путь поля в API', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const main = card.sections[0]
    main.data.passing_mode = 'percent'
    const cases = [
        [card, 'completion_period_days', '0', 'completion_period_days'],
        [card, 'result_validity_days', '-1', 'result_validity_days'],
        [main, 'selection_count', '0', 'sections[0].selection_count'],
        [main, 'passing_percent', '101', 'sections[0].passing_percent'],
        [main, 'time_limit_minutes', '.01', 'sections[0].time_limit_seconds'],
        [main.items[1], 'points', '0', 'sections[0].items[1].points'],
        [card.data.grading_scale.boundaries[0], 'percent', '',
            'data.grading_scale.boundaries[0].percent']
    ]
    for (const [row, key, value, field] of cases) {
        const previous = row[key]
        row[key] = value
        assert.throws(() => getTestBody(card, saved), { field })
        row[key] = previous
    }
})

test('Проверка полной карточки отклоняет повреждённые и чужие данные', () => {
    const record = savedTest()
    record.published_at = record.created_at
    record.published_version = 1
    record.sections[0].selection_mode = 'random'
    record.sections[0].selection_count = 3
    record.selected_questions_count = 3
    record.warnings = [{ field: 'sections[0]', message: 'Не хватает вопросов' }]
    checkTestResponse(record, record.id)
    const invalid = /прочитать карточку теста/
    const id = crypto.randomUUID()
    assert.throws(() => checkTestResponse(record, id), invalid)
    assert.throws(() => checkTestResponse(null), invalid)
    for (const change of [
        { revision: 0 }, { revision: 2 ** 53 }, { id: 'не UUID' },
        { status: 'invalid' }, { access_mode: 'invalid' },
        { sections: null }, { created_at: 'вчера' }, { updated_by: {} },
        { published_at: null }, { can_publish: 'true' }, { warnings: [{}] },
        { sections_count: 2 }, { questions_count: 0 },
        { selected_questions_count: 2 }, { changed_questions_count: -1 },
        { passing_percent: 100.001 }, { completion_period_days: 2147483648 },
        { time_limit_seconds: 1.01 }, { result_validity_days: -1 }
    ]) {
        const damaged = { ...record, ...change }
        assert.throws(() => checkTestResponse(damaged), invalid)
    }
    const cases = [
        [record.data, 'schema_version', 3],
        [record.data, 'display', {}],
        [record.data, 'results', null],
        [record.data, 'navigation', null],
        [record.data, 'deadline_policy', 'other'],
        [record.data, 'deadline_policy', ['soft']],
        [record.data.results, 'show_grade', 'false'],
        [record.data, 'completion_message', null],
        [record.data, 'require_all_sections', null],
        [record.data.grading_scale, 'enabled', 1],
        [record.data.grading_scale, 'boundaries', []],
        [record.data.grading_scale.boundaries[0], 'percent', 1],
        [record.data.grading_scale.boundaries[1], 'percent', 0],
        [record.data.grading_scale.boundaries[1], 'percent', 85.251],
        [record.data.grading_scale.boundaries[1], 'grade', ' '],
        [record.data.grading_scale.boundaries[1], 'percent', '50'],
        [record.sections[0].data.navigation, 'allow_skip', 0],
        [record.sections[0], 'selection_count', null],
        [record.sections[0], 'items', null]
    ]
    const [first, second] = record.sections[0].items
    for (const [field, value] of [
        ['id', first.id], ['sort_order', 1], ['question_id', first.question_id],
        ['data', { schema_version: 0 }], ['question_revision', -1],
        ['is_required', 'false'], ['question_type', 'other'],
        ['question_status', 'unknown'], ['points_source', 'question'],
        ['default_points', 0], ['effective_points', 5], ['points', 0.00001]
    ]) {
        cases.push([second, field, value])
    }
    for (const [row, key, value] of cases) {
        const previous = row[key]
        row[key] = value
        assert.throws(() => checkTestResponse(record), invalid, key)
        row[key] = previous
    }
})

function setup(t, saved = savedTest()) {
    const calls = []
    const replies = []
    const prompts = []
    const errors = []
    const busy = []
    const results = []
    const changes = []
    const requests = createTestRequests()
    const state = getTestState({ record: saved })
    const card = getTestDraft(saved)
    card.name = 'Местные изменения'
    const params = {
        saved,
        card,
        questions: state.questions,
        ask(options) {
            prompts.push(options)
            return true
        },
        onError: problem => errors.push(problem),
        onBusy: value => busy.push(value),
        onSaved(result, changed) {
            changes.push(changed)
            results.push(result)
            const next = getTestState(result, params)
            params.saved = next.saved
            params.questions = next.questions
            params.card = next.draft ?? next.original
        }
    }

    t.mock.method(globalThis, 'fetch', async (url, options) => {
        const { method, headers, signal } = options
        const body = options.body && parseTestJSON(options.body)
        calls.push({ url, method, headers, signal, body })
        const reply = replies.shift()
        assert.ok(reply, 'Лишний запрос')
        if (reply instanceof Error) {
            throw reply
        }
        return reply
    })
    t.after(requests.abort)
    const save = () => requests.save(params)
    return {
        saved, card, calls, replies, prompts, errors, busy, results,
        params, requests, save, changes
    }
}

function revisionConflict() {
    return Response.json({ error: 'test_revision_conflict' }, { status: 409 })
}

function creationConflict(id) {
    return Response.json({ error: 'test_creation_conflict', id }, { status: 409 })
}

test('GET проверяет UUID, содержимое и отмену при смене карточки', async t => {
    const { saved, calls, replies, requests } = setup(t)
    const { signal } = requests
    await assert.rejects(readTest('../questions', signal), /идентификатор/)
    assert.equal(calls.length, 0)
    replies.push(Response.json(saved))
    const record = await readTest(saved.id, signal)
    assert.deepEqual(record, saved)
    assert.equal(calls[0].method, 'GET')
    assert.equal(calls[0].url, '/api/admin/tests/' + saved.id)

    const delayed = Promise.withResolvers()
    replies.push(delayed.promise)
    const pending = readTest(saved.id, signal)
    requests.abort()
    delayed.resolve(Response.json(saved))
    await assert.rejects(pending, { name: 'AbortError' })
    assert.equal(calls[1].signal.aborted, true)
})

test('GET и повторные PUT сохраняют точные числа параметров размещения', async t => {
    const saved = savedTest()
    const extra = '{"n":9007199254740993,"parts":[0.1234567890123456789]}'
    saved.sections[0].items[0].data.extra = 'ЗАМЕНИТЬ'
    const json = JSON.stringify(saved).replace('"ЗАМЕНИТЬ"', extra)
    const requests = createTestRequests()
    t.after(requests.abort)
    const bodies = []
    t.mock.method(globalThis, 'fetch', async (url, options) => {
        if (options.method === 'PUT') {
            bodies.push(options.body)
        }
        return new Response(json)
    })
    let record = await readTest(saved.id, requests.signal)
    for (let i = 0; i < 2; i++) {
        const { original, questions } = getTestState({ record })
        const written = await requests.save({
            saved: record, card: original, questions,
            onBusy() {},
            onSaved(result) { record = result.record },
            onError: assert.fail
        })
        assert.ok(written)
        assert.ok(bodies[i].includes(extra), bodies[i])
    }
})

test('PUT обновляет карточку и вопросы без отправки метаданных', async t => {
    const context = setup(t)
    const { saved, params, card, save, calls, replies, results } = context
    const updated = structuredClone(saved)
    updated.revision = 9
    updated.name = card.name
    const question = updated.sections[0].items[0]
    question.question_revision += 1
    question.default_points = 5
    question.effective_points = 5
    replies.push(Response.json(updated))
    assert.equal(await save(), true)
    assert.deepEqual(results, [{ record: updated, written: true }])
    assert.deepEqual(context.changes, [['«Первый вопрос»']])
    assert.equal(calls[0].url, '/api/admin/tests/' + saved.id)
    assert.equal(calls[0].method, 'PUT')
    assert.equal(calls[0].headers['Idempotency-Key'], undefined)
    assert.deepEqual(calls[0].body, getTestBody(card, saved))
    assert.equal(params.saved.revision, 9)
    assert.equal(params.questions[question.question_id].revision, 24)
    assert.equal(params.questions[question.question_id].default_points, 5)
    replies.push(Response.json(updated))
    assert.equal(await save(), true)
    assert.equal(calls[1].body.revision, 9)
    assert.deepEqual(context.changes[1], [])
})

test('Сетевые ошибки, чужая и неполная карточки не стирают правки', async t => {
    const { saved, params, card, save, replies, errors, results } = setup(t)
    const original = structuredClone(card)
    const conflict = {
        error: 'test_question_not_active',
        field: 'sections[0].items[0].question_id',
        message: 'Вопрос неактивен'
    }
    replies.push(
        new TypeError('Нет сети'),
        new Response('сломанный JSON'),
        Response.json(savedTest()),
        Response.json({ ...saved, revision: 3 }),
        Response.json({ ...saved, sections: [] }),
        Response.json(conflict, { status: 409 })
    )
    while (replies.length) {
        assert.equal(await save(), false)
        assert.equal(params.saved, saved)
        assert.deepEqual(params.card, original)
    }
    assert.equal(results.length, 0)
    assert.equal(errors.length, 6)
    assert.equal(errors[5].field, conflict.field)
    assert.equal(errors[5].message, conflict.message)
})

test('Отмена и неудачный GET сохраняют прежнюю revision', async t => {
    const context = setup(t)
    const { saved, card, params, save, calls, replies, results, errors } = context
    card.data.attempts.limit = '3'
    card.data.attempts.result_policy = 'last'
    card.sections[0].items[0].max_answer_attempts = '2'
    card.data.passing_mode = 'points'
    card.passing_points = '99999999999999,9999'
    const original = structuredClone(card)
    const ask = params.ask
    params.ask = () => false
    replies.push(revisionConflict())
    assert.equal(await save(), false)
    assert.equal(calls.length, 1)
    params.ask = ask
    const damaged = structuredClone(saved)
    damaged.revision = 8
    damaged.sections[0].items[1].data = {}
    const invalid = structuredClone(saved)
    invalid.revision = 9
    invalid.data.attempts.limit = 0
    const older = structuredClone(saved)
    older.revision = 10
    older.sections[0].data = newTestSection('Основной', 1).data
    for (const reply of [
        Response.json(damaged), Response.json(saved), Response.json(savedTest()),
        new Error('Обрыв'), Response.json(invalid), Response.json(older)
    ]) {
        replies.push(revisionConflict(), reply)
        assert.equal(await save(), false)
        assert.equal(calls.at(-2).body.revision, 4)
        assert.equal(calls.at(-1).method, 'GET')
        assert.equal(calls.at(-1).url, '/api/admin/tests/' + saved.id)
        assert.deepEqual(params.card, original)
        assert.equal(params.saved, saved)
    }
    assert.equal(errors.length, 6)
    assert.equal(results.length, 0)
})

test('Перезагрузка обновляет список и оставляет карточку открытой', async t => {
    const { saved, params, save, prompts, replies, results, busy } = setup(t)
    const latest = { ...saved, revision: 7, name: 'Другая редакция' }
    replies.push(revisionConflict(), Response.json(latest))
    assert.equal(await save(), false)
    assert.deepEqual(busy, [true, false])
    assert.equal(prompts[0].cancel, 'Вернуться к редактированию')
    assert.equal(prompts[0].confirm, 'Загрузить актуальную версию')
    assert.deepEqual(results, [{ record: latest, written: false }])
    assert.equal(params.saved.revision, 7)
    assert.deepEqual(params.card, getTestDraft(latest))
})

test('Повтор POST после обрыва использует тот же ключ и раздел', async t => {
    const saved = newTest()
    const { card, params, save, calls, replies, errors } = setup(t, saved)
    card.data.attempts.limit = '2'
    card.data.attempts.interval_seconds = '1,5'
    card.data.attempts.interval_unit = 'minutes'
    card.data.passing_mode = 'points'
    card.passing_points = '99999999999999,9999'
    const body = getTestBody(card, saved)
    const created = {
        ...savedTest(), ...body, revision: 2, questions_count: 0,
        selected_questions_count: 0, can_publish: false
    }
    replies.push(new Error('Обрыв'), Response.json(created, { status: 201 }))
    assert.equal(await save(), false)
    assert.equal(params.saved.createKey, saved.createKey)
    assert.equal(await save(), true)
    assert.equal(errors.length, 1)
    assert.equal(calls.length, 2)
    for (const call of calls) {
        assert.equal(call.method, 'POST')
        assert.equal(call.url, '/api/admin/tests')
        assert.equal(call.headers['Idempotency-Key'], saved.createKey)
        assert.deepEqual(call.body, body)
    }
    assert.equal(params.saved.id, created.id)
    assert.equal(params.saved.createKey, undefined)
    assert.equal(params.card.passing_points, '99999999999999.9999')
    assert.equal(params.card.data.attempts.interval_seconds, '90')
})

test('После потери ответа POST правки хранятся до явного PUT', async t => {
    const created = savedTest()
    created.time_limit_seconds = 3
    created.sections[0].time_limit_seconds = 90
    const { id, ...initial } = created
    initial.createKey = crypto.randomUUID()
    const context = setup(t, initial)
    const { params, card, save, calls, replies, prompts, results } = context
    replies.push(new Error('Обрыв'))
    assert.equal(await save(), false)
    card.name = 'Правка после создания'
    card.sections[0].items[1].points = '2,45'
    card.sections[0].items[1].max_answer_attempts = '7'
    card.data.attempts.allow_after_pass = true
    const idQuestion = card.sections[0].items[1].question_id
    params.questions[idQuestion].revision++
    params.questions[idQuestion].default_max_answer_attempts = 4
    card.sections[0].items.reverse()
    const extra = newTestSection('Ещё один раздел')
    card.sections.push(getSectionDraft(extra))
    const local = structuredClone(card)
    replies.push(creationConflict(id), Response.json(created))
    assert.equal(await save(), false)
    assert.equal(calls.length, 3)
    assert.equal(calls[2].method, 'GET')
    assert.equal(calls[2].url, '/api/admin/tests/' + id)
    assert.equal(prompts.length, 0)
    assert.equal(results[0].keepDraft, true)
    assert.deepEqual(params.card, local)
    assert.deepEqual(params.saved, created)
    assert.equal(params.questions[idQuestion].default_max_answer_attempts, 4)
    replies.push(revisionConflict())
    params.ask = () => false
    assert.equal(await save(), false)
    assert.equal(calls[3].method, 'PUT')
    assert.equal(calls[3].body.revision, 4)
    assert.equal(calls[3].body.name, local.name)
    assert.equal(calls[3].body.sections[0].items[0].points, 2.45)
    assert.equal(calls[3].body.sections[0].items[0].max_answer_attempts, 7)
    assert.equal(calls[3].body.data.attempts.allow_after_pass, true)
    assert.equal(calls[3].body.sections[1].id, extra.id)
})

test('Изменение созданного теста требует явного выбора версии', async t => {
    const initial = newTest()
    const context = setup(t, initial)
    const { save, params, card, calls, replies, errors, results } = context
    const existing = savedTest()
    const conflict = () => creationConflict(existing.id)
    replies.push(creationConflict('../questions'))
    assert.equal(await save(), false)
    assert.equal(calls.length, 1)
    assert.equal(errors[0].code, 'test_creation_conflict')
    existing.updated_at = '2026-12-22T11:00:00.000001Z'
    const ask = params.ask
    params.ask = () => false
    replies.push(conflict(), Response.json(existing))
    assert.equal(await save(), false)
    assert.equal(results.length, 0)
    assert.equal(params.saved, initial)
    assert.equal(params.card, card)
    params.ask = ask
    const latest = { ...existing, revision: 8 }
    replies.push(conflict(), Response.json(existing), Response.json(latest))
    assert.equal(await save(), false)
    assert.deepEqual(results, [{ record: latest, written: false }])
    assert.equal(params.saved.revision, 8)
})

test('Повторный запрос блокируется до решения по конфликту', async t => {
    const { save, params, calls, replies, busy } = setup(t)
    const dialog = Promise.withResolvers()
    const opened = Promise.withResolvers()
    params.ask = () => {
        opened.resolve()
        return dialog.promise
    }
    replies.push(revisionConflict())
    const first = save()
    assert.equal(await save(), false)
    await opened.promise
    assert.equal(await save(), false)
    assert.deepEqual(busy, [true])
    dialog.resolve(false)
    assert.equal(await first, false)
    assert.deepEqual(busy, [true, false])
    assert.equal(calls.length, 1)
})

test('Запоздалый результат не изменяет ранее закрытую карточку', async t => {
    const { saved, save, requests, calls, replies, errors, results } = setup(t)
    const delayed = Promise.withResolvers()
    replies.push(delayed.promise)
    const first = save()
    requests.abort()
    delayed.resolve(Response.json(saved))
    assert.equal(await first, false)
    assert.equal(await save(), false)
    assert.equal(calls.length, 1)
    assert.equal(calls[0].signal.aborted, true)
    assert.equal(results.length, 0)
    assert.equal(errors.length, 0)
})

test('Ответ PUT без отправленных правок не сбрасывает черновик', async t => {
    const { saved, params, card, save, replies, results, errors } = setup(t)
    const original = structuredClone(card)
    const missing = structuredClone(saved)
    missing.name = card.name
    missing.revision++
    missing.sections[0].items.pop()
    missing.questions_count--
    missing.selected_questions_count--
    replies.push(Response.json(saved), Response.json(missing))
    assert.equal(await save(), false)
    assert.equal(await save(), false)
    assert.equal(results.length, 0)
    assert.equal(errors.length, 2)
    assert.equal(params.saved, saved)
    assert.deepEqual(params.card, original)
})

function summaryFixture() {
    const { card, section } = selectionFixture()
    const questions = {}
    const prices = [0.1, 0.2, 1.2345, 0.0001, 9.7654]
    for (const [index, item] of section.items.entries()) {
        questions[item.question_id] = {
            title: 'Вопрос ' + (index + 1), status: 'active',
            default_points: prices[index]
        }
    }
    section.selection_count = '3'
    section.items[4].points = '0,3333'
    return { card, section, questions }
}

test('Диапазон учитывает обязательные вопросы и K − R остальных', () => {
    const { card, section, questions } = summaryFixture()
    const before = structuredClone(section.items)
    for (const [k, low, high] of [
        [2, 5333n, 5333n],
        [3, 5334n, 17678n],
        [4, 6334n, 18678n],
        [5, 18679n, 18679n]
    ]) {
        section.selection_count = String(k)
        const { test, sections } = getTestSummary(card, questions)
        assert.equal(test.ready, true)
        assert.equal(test.count, 1)
        assert.equal(test.empty, 0)
        assert.equal(test.passing, 0)
        for (const row of [test, sections[0]]) {
            assert.equal(row.total, 5)
            assert.equal(row.selected, k)
            assert.equal(row.required, 2)
            assert.equal(row.inactive, 0)
            assert.equal(row.points, 18679n)
            assert.equal(row.minimum, low)
            assert.equal(row.maximum, high)
            assert.deepEqual(row.warnings, [])
        }
    }
    assert.deepEqual(section.items, before)
})

test('Суммы разделов, точность, проценты и формат длительности', () => {
    const { card, section, questions } = summaryFixture()
    const other = getSectionDraft(newTestSection())
    const id = crypto.randomUUID()
    other.items = [{ ...section.items[0], id, question_id: id }]
    other.data.passing_mode = 'percent'
    other.passing_percent = '90,5'
    other.time_limit_minutes = '0,25'
    questions[id] = { default_points: 0.0001, status: 'active' }
    card.sections.push(other)
    const { test, sections } = getTestSummary(card, questions)
    assert.equal(test.count, 2)
    assert.equal(test.selected, 4)
    assert.equal(test.points, 18680n)
    assert.equal(test.minimum, 5335n)
    assert.equal(test.maximum, 17679n)
    assert.equal(sections[1].minimum, 1n)
    assert.equal(sections[1].maximum, 1n)
    const fields = Object.fromEntries(getSummaryFields(test))
    assert.equal(fields['Всего баллов'], '1,868')
    assert.equal(fields['Баллы к выдаче'], '0,5335–1,7679')
    assert.equal(fields['Проходной балл'], '0 %')
    assert.equal(fields['Предварительная готовность'], 'Готов')
    const first = Object.fromEntries(getSummaryFields(sections[0]))
    assert.equal(first['Длительность'], '1 мин 1 с')
    assert.equal(first['Проходной балл'], 'Без проходного балла')
    const second = Object.fromEntries(getSummaryFields(sections[1]))
    assert.equal(second['Длительность'], '0,25 мин')
    assert.equal(second['Проходной балл'], '90,5 %')
    assert.equal(second['Баллы к выдаче'], '0,0001')
})

test('Сводки различают отсутствие порога, пустое поле и точное число', () => {
    const { card, section, questions } = summaryFixture()
    for (const [mode, input, expected] of [
        ['none', '', 'Без проходного балла'],
        ['percent', '', 'Не задан (%)'],
        ['percent', '0', '0 %'],
        ['points', '', 'Не задан (баллы)'],
        ['points', '0', '0 баллов'],
        ['points', '1', '1 балл'],
        ['points', '2', '2 балла'],
        ['points', '11', '11 баллов'],
        ['points', '22', '22 балла'],
        ['points', '99999999999999.9999', '99999999999999,9999 балла']
    ]) {
        for (const row of [card, section]) {
            row.data.passing_mode = mode
            row.passing_percent = row.passing_points = input
        }
        const { test, sections } = getTestSummary(card, questions)
        for (const summary of [test, sections[0]]) {
            const fields = Object.fromEntries(getSummaryFields(summary))
            assert.equal(fields['Проходной балл'], expected)
            assert.equal(fields['Баллы к выдаче'], '0,5334–1,7678')
            assert.equal(summary.thresholdWarning, summary.warnings[0] ?? '')
        }
    }
})

test('Пояснение на вкладке шкал учитывает только применимые пороги', () => {
    const { card, section, questions } = summaryFixture()
    card.data.grading_scale.enabled = true
    section.passing_points = '0'
    section.passing_percent = '0'
    card.passing_points = '0'
    for (const global of ['none', 'percent', 'points']) {
        card.data.passing_mode = global
        for (const local of ['none', 'percent', 'points']) {
            section.data.passing_mode = local
            for (const required of [false, true]) {
                const summary = getTestSummary(card, questions)
                const rule = getPassingRule(summary, required)
                const overall = global !== 'none'
                const individual = local !== 'none'
                const combined = individual && required
                assert.equal(rule.includes('общего порога'), overall, rule)
                assert.equal(rule.includes('пройти все разделы'), combined, rule)
                assert.equal(rule.includes('отдельно'), individual && !required)
                const diagnostic = !overall && !combined
                assert.equal(rule.includes('Диагностический тест'), diagnostic)
                if (diagnostic) {
                    assert.match(rule, /«Пройден».*«Не пройден»/)
                }
            }
        }
    }
    card.passing_points = ''
    const missing = getTestSummary(card, questions)
    assert.doesNotMatch(getPassingRule(missing, false), /Диагностический/)
    card.data.passing_mode = 'none'
    section.passing_points = ''
    const incomplete = getTestSummary(card, questions)
    assert.match(getPassingRule(incomplete, true), /Проверьте.*раздел/)
})

test('Сумма десятитысячных точна и за пределами безопасного целого', () => {
    const { card, section, questions } = summaryFixture()
    const [item] = section.items
    section.items = Array.from({ length: 10001 }, (_, i) => {
        questions[i] = { default_points: 99999999.9999, status: 'active' }
        return { ...item, id: i, question_id: i }
    })
    section.selection_mode = 'all'
    section.selection_count = ''
    card.data.passing_mode = 'points'
    card.passing_points = '1000099999998,9999'
    const { test } = getTestSummary(card, questions)
    assert.equal(test.minimum, 10001n * 999999999999n)
    assert.equal(test.ready, true)
    card.passing_points = '1000099999999'
    assert.equal(getTestSummary(card, questions).test.ready, false)
    const fields = Object.fromEntries(getSummaryFields(test))
    assert.equal(fields['Баллы к выдаче'], '1000099999998,9999')
})

test('Невозможная выборка скрывает диапазон, ошибка баллов и сумму', () => {
    const { card, section, questions } = summaryFixture()
    const [item] = section.items
    for (const size of ['1', '6', '', '-1']) {
        section.selection_count = size
        const { test, sections } = getTestSummary(card, questions)
        assert.equal(test.ready, false)
        assert.equal(test.points, 18679n)
        assert.equal(test.minimum, null)
        assert.equal(test.maximum, null)
        assert.equal(sections[0].minimum, null)
        assert.equal(sections[0].warnings.length, 1)
    }
    section.selection_count = '3'
    item.points = '0,00001'
    const { test, sections } = getTestSummary(card, questions)
    assert.equal(test.ready, false)
    assert.equal(test.points, null)
    assert.match(sections[0].warnings[0], /баллы вопроса «Вопрос 1»/)
    const fields = Object.fromEntries(getSummaryFields(test))
    assert.equal(fields['Баллы к выдаче'], '—')
    assert.equal(fields['Всего баллов'], '—')
})

test('Локальные предупреждения пересчитываются независимо от публикации', () => {
    const record = savedTest()
    const { original, questions } = getTestState({ record })
    const [first, second] = Object.values(questions)
    first.status = 'archive'
    second.status = 'draft'
    original.passing_percent = ''
    original.sections.push(getSectionDraft(newTestSection()))
    const { test, sections } = getTestSummary(original, questions)
    assert.equal(test.ready, false)
    assert.equal(test.inactive, 2)
    assert.equal(test.empty, 1)
    assert.equal(sections[0].inactive, 2)
    assert.match(sections[0].warnings[0], /Неактивный вопрос/)
    assert.match(sections[1].warnings[0], /нет вопросов/)
    assert.match(test.warnings[0], /проходной балл теста/)
    const fields = Object.fromEntries(getSummaryFields(test))
    assert.equal(fields['Проходной балл'], 'Не задан (%)')
    assert.equal(fields['Предварительная готовность'], 'Не готов')
    original.passing_percent = '110'
    assert.match(getTestSummary(original, questions).test.warnings[0], /100/)
    original.passing_percent = '0'
    original.sections.pop()
    first.status = second.status = 'active'
    assert.equal(getTestSummary(original, questions).test.ready, true)
    original.sections = []
    assert.deepEqual(getTestSummary(original, questions).test.warnings,
        ['Нет разделов'])
    assert.equal(record.can_publish, true)
})

test('Актуальность публикации, архив и готовность берутся из v_tests', () => {
    const record = savedTest()
    assert.deepEqual(getSavedMessages(newTest()), [])
    assert.deepEqual(getSavedMessages(record), [
        'Сохранённая редакция предварительно готова к публикации.'
    ])
    record.published_version = 2
    record.published_at = record.created_at
    record.can_publish = false
    record.has_archived_questions = true
    record.has_changed_questions = true
    record.changed_questions_count = 2
    const messages = getSavedMessages(record)
    assert.match(messages[0], /неопубликованные изменения/)
    assert.match(messages[1], /изменившихся после публикации — 2/)
    assert.match(messages[2], /архивные вопросы/)
    assert.match(messages[3], /пока не готова/)
    record.has_unpublished_changes = false
    assert.match(getSavedMessages(record)[0], /соответствует последней/)
})

test('Сравнение редакций использует UUID вопроса и пропускает удалённые', () => {
    const record = savedTest()
    const { questions } = getTestState({ record })
    const [a, b] = record.sections[0].items
    questions[a.question_id].revision = 22
    a.question_code = 'К-1'
    record.sections[0].items = [b, a]
    assert.deepEqual(getChangedQuestions(record, questions),
        ['К-1 «Первый вопрос»'])
    record.sections[0].items = [b]
    assert.deepEqual(getChangedQuestions(record, questions), [])
})

test('После записи закрытие ждёт решения по изменившимся вопросам', async t => {
    const { params, saved, card, calls, replies, save } = setup(t)
    params.closing = true
    const response = { ...structuredClone(saved), name: card.name, revision: 5 }
    const [a, b] = response.sections[0].items
    a.question_revision++
    b.question_revision++
    b.question_title = 'Новая формулировка'
    replies.push(Response.json(response))
    const seen = Promise.withResolvers()
    const decision = Promise.withResolvers()
    params.ask = prompt => {
        seen.resolve(prompt)
        return decision.promise
    }
    const pending = save()
    const prompt = await seen.promise
    assert.match(prompt.title, /вопросы/)
    assert.match(prompt.message, /Первый вопрос/)
    assert.match(prompt.message, /Новая формулировка/)
    assert.equal(params.saved.revision, 5)
    assert.equal(params.questions[b.question_id].revision, b.question_revision)
    assert.equal(await save(), false)
    decision.resolve(false)
    assert.equal(await pending, false)
    assert.equal(calls.length, 1)
    a.question_revision++
    response.revision++
    replies.push(Response.json(response))
    params.ask = () => true
    assert.equal(await save(), true)
    assert.equal(calls[1].body.revision, 5)
})

test('Обновление банка сохраняет версию, параметры и правки', async t => {
    const { saved, requests, calls, replies, card } = setup(t)
    const { signal } = requests
    const state = getTestState({ record: saved })
    state.draft = card
    card.sections[0].items.reverse()
    card.sections[0].items[0].points = '3,5000'
    card.sections[0].items[0].is_required = true
    card.data.navigation.mode = 'free'
    const before = structuredClone(card)
    const latest = structuredClone(saved)
    const item = latest.sections[0].items[0]
    const id = item.question_id
    item.question_revision++
    item.question_status = 'archive'
    item.question_type = 'order'
    item.question_title = 'Обновлённый вопрос'
    item.default_max_answer_attempts = 42
    item.default_points = item.effective_points = 7.77
    latest.can_publish = false
    latest.has_archived_questions = true
    replies.push(Response.json(latest))
    const update = await readRelatedQuestions(saved, item, signal)
    assert.equal(calls[0].url, '/api/admin/tests/' + saved.id)
    const next = refreshTestQuestions(state, update)
    assert.equal(next.saved.has_archived_questions, true)
    assert.equal(next.saved.can_publish, false)
    assert.equal(next.original, state.original)
    assert.deepEqual(next.draft, before)
    assert.equal(next.questions[id].default_points, 7.77)
    assert.equal(next.questions[id].default_max_answer_attempts, 42)
    assert.equal(next.questions[id].type, 'order')
    assert.equal(next.questions[id].status, 'archive')
    assert.equal(state.questions[id].status, 'active')
    assert.equal(getTestSummary(card, next.questions).test.points, 112700n)

    const late = refreshTestQuestions(next, {
        record: saved, questions: state.questions
    })
    assert.equal(late.questions[id].status, 'archive')
    assert.equal(late.saved, next.saved)
    assert.equal(late.saved.can_publish, false)
    assert.equal(late.saved.has_archived_questions, true)

    latest.revision++
    latest.name = 'Правки другого администратора'
    latest.sections.reverse()
    item.question_revision++
    replies.push(Response.json(latest))
    const foreign = await readRelatedQuestions(saved, item, signal)
    const refreshed = refreshTestQuestions(state, foreign)
    assert.equal(refreshed.saved, saved)
    assert.deepEqual(refreshed.draft, before)
    assert.equal(refreshed.questions[id].revision, item.question_revision)
    assert.equal(getTestBody(card, refreshed.saved).revision, saved.revision)
    const stale = refreshTestQuestions(refreshed, update)
    assert.equal(stale.questions[id].revision, item.question_revision)
    assert.equal(stale.saved, refreshed.saved)
})

test('После обмена обновляются и сведения о сохранённом составе', async t => {
    const { saved, requests, calls, replies, card } = setup(t)
    const [a, b] = card.sections[0].items
    const state = getTestState({ record: saved })
    const current = state.questions[a.question_id]
    const option = state.questions[b.question_id]
    const target = { sectionId: card.sections[0].id, current }
    card.sections = placeQuestions(card.sections, target, [option])
    state.draft = card
    const swapped = card.sections[0].items[0]
    assert.equal(swapped.id, a.id)
    assert.equal(swapped.question_id, b.question_id)
    const latest = structuredClone(saved)
    const item = latest.sections[0].items[1]
    item.question_revision++
    item.question_status = 'archive'
    latest.has_archived_questions = true
    latest.can_publish = false
    replies.push(Response.json(latest))
    const incoming = await readRelatedQuestions(saved, swapped, requests.signal)
    assert.equal(calls[0].url, '/api/admin/tests/' + saved.id)
    const next = refreshTestQuestions(state, incoming)
    assert.equal(next.saved.has_archived_questions, true)
    assert.equal(next.saved.can_publish, false)
    assert.equal(next.questions[option.id].status, 'archive')
    assert.equal(next.draft, card)
})

test('Новые размещения читают из банка только сведения для теста', async t => {
    const { saved, requests, calls, replies } = setup(t)
    const { signal } = requests
    const id = crypto.randomUUID()
    const option = {
        id, code: 'НОВ', title: 'Вопрос', type: 'multiple_choice',
        status: 'active', revision: 4, default_points: 5,
        default_max_answer_attempts: 1
    }
    const record = {
        ...newQuestion(), ...option, answers_count: 0, tests_count: 0,
        created_at: saved.created_at, updated_at: saved.updated_at,
        created_by: 'admin', updated_by: 'admin'
    }
    const item = { id: crypto.randomUUID(), question_id: id }
    const replaced = structuredClone(saved)
    replaced.sections[0].items[0].question_id = id
    for (const original of [newTest(), saved, replaced]) {
        replies.push(Response.json(record))
        const data = await readRelatedQuestions(original, item, signal)
        assert.deepEqual(data, { questions: { [id]: option } })
        assert.equal(calls.at(-1).url, '/api/admin/questions/' + id)
        const state = getTestState({ record: original })
        state.questions[id] = { ...option, revision: 3, default_points: 3 }
        const next = refreshTestQuestions(state, data)
        assert.equal(next.saved, original)
        assert.deepEqual(next.questions[id], option)
    }
    const changed = structuredClone(saved)
    Object.assign(changed.sections[0].items[0], item)
    replies.push(Response.json(saved), Response.json(record))
    const data = await readRelatedQuestions(changed, item, signal)
    assert.deepEqual(data.questions[id], option)
    replies.push(Response.json({ ...record, id: crypto.randomUUID() }))
    await assert.rejects(readRelatedQuestions(saved, item, signal), /вопроса/)
})

test('Запоздалый GET вопроса не откатывает публикацию той же редакции', () => {
    const record = savedTest()
    const { questions } = getTestState({ record })
    const published = {
        ...record, published_version: 2, published_at: record.updated_at,
        has_unpublished_changes: false
    }
    const state = getTestState({ record: published })
    state.draft = { ...state.original, name: 'Локальные правки' }
    const next = refreshTestQuestions(state, { record, questions })
    assert.equal(next.saved, published)
    assert.equal(next.draft, state.draft)
    assert.equal(next.saved.has_unpublished_changes, false)
    const previous = { ...published, published_version: 1 }
    const late = refreshTestQuestions(next, { record: previous, questions })
    assert.equal(late.saved, published)
})

test('Действия конструктора используют общую запись и один состав', async t => {
    const context = setup(t)
    const { card, saved, params, requests, calls, replies, busy } = context
    const updated = { ...saved, name: card.name, revision: 5 }
    const published = publishedTest(updated)
    params.dirty = true
    params.onRefresh = record => {
        params.saved = record
        params.dirty = false
    }

    let actions
    function Toolbar() {
        actions = usePublication({
            requests: { current: requests },
            getSaveParams: () => params
        })
        return null
    }
    const toolbar = createElement(Toolbar)
    renderToStaticMarkup(toolbar)
    const version = publication(updated)
    const started = preview(published)
    replies.push(Response.json(updated), Response.json(version))
    replies.push(Response.json(published), Response.json(started))
    replies.push(new Response(null, { status: 204 }))
    const event = { currentTarget: {} }
    assert.equal(await actions.onPublish(event), true)
    assert.equal(params.saved.published_version, 1)
    async function onPreview({ start, signal, path }) {
        assert.equal(calls.length, 3)
        const data = await start()
        await closePreview(data, path, signal)
    }
    const options = { ...params, action: 'preview', onPreview }
    assert.equal(await requests.run(options, runTestAction), true)
    assert.deepEqual(busy, [true, false, true, false])
    assert.deepEqual(context.errors, [])
    const path = '/api/admin/tests/' + saved.id
    const paths = calls.map(call => call.method + ' ' + call.url)
    assert.deepEqual(paths, [
        'PUT ' + path, 'POST ' + path + '/publish', 'GET ' + path,
        'POST ' + path + '/preview', 'POST ' + path + '/preview'
    ])
    const publishedQuestions = calls[1].body.question_revisions
    assert.equal(publishedQuestions.length, 2)
    assert.deepEqual(calls[3].body.question_revisions, publishedQuestions)
    assert.equal(calls[3].body.revision, 5)
    assert.equal(calls[4].body.action, 'close')
    assert.equal(calls[4].body.preview_id, started.preview_id)
})

test('История восстанавливает версию без записи конструктора', async t => {
    const saved = publishedTest(savedTest(), 3)
    const context = setup(t, saved)
    const { card, calls, params, requests, replies, busy, results } = context
    params.dirty = true
    params.onRefresh = record => {
        params.saved = record
    }

    let panel
    function Publications() {
        const actions = usePublication({
            requests: { current: requests },
            getSaveParams: () => params
        })
        panel = useVersions({ ...actions, saved, historyRevision: 0 })
        return null
    }
    const view = createElement(Publications)
    renderToStaticMarkup(view)
    assert.ok(panel.list.busy)
    assert.equal(panel.selection, null)
    const [, , source] = history(saved)
    const restored = restoredVersion(saved, source)
    const latest = publishedTest(saved, 4)
    latest.revision++
    latest.name = 'Изменено в соседней карточке'
    replies.push(Response.json(restored), Response.json(latest))
    assert.ok(await panel.actions.onRestore(source, {}))
    assert.deepEqual(busy, [true, false])
    assert.deepEqual(results, [])
    assert.equal(params.card, card)
    assert.equal(params.saved.name, saved.name)
    assert.equal(params.saved.published_version, 4)
    assert.equal(getTestBody(card, params.saved).revision, saved.revision)
    assert.deepEqual(calls.map(call => call.method), ['POST', 'GET'])
    assert.deepEqual(calls[0].body, { expected_published_version: 3 })
})

test('Обычная правка старой карточки сохраняет оба документа версии 1', () => {
    const { card: saved } = getBuilderExamples()
    saved.passing_percent = null
    const { original, questions } = getTestState({ record: saved })
    const [main, practice] = original.sections
    assert.equal(original.data.passing_mode, 'percent')
    assert.equal(main.data.passing_mode, 'percent')
    assert.equal(practice.data.passing_mode, 'none')
    assert.equal(original.data.navigation.show_question_map, null)
    assert.equal(original.data.attempts.limit, '1')
    assert.equal(original.data.attempts.interval_seconds, '0')
    assert.equal(getTestSummary(original, questions).test.ready, false)
    original.name += ' № 2'
    main.passing_percent = '0'
    const body = getTestBody(original, saved)
    assert.deepEqual(body.data, saved.data)
    assert.equal(body.passing_percent, null)
    assert.equal(body.sections[0].passing_percent, 0)
    assert.deepEqual(body.sections[0].data, saved.sections[0].data)
    assert.deepEqual(body.sections[1].data, saved.sections[1].data)
    original.data.passing_mode = 'none'
    const diagnostic = getTestBody(original, saved)
    assert.equal(diagnostic.data.schema_version, 2)
    assert.equal(diagnostic.data.passing_mode, 'none')
    assert.equal(diagnostic.sections[0].data.schema_version, 1)
    assert.equal(getTestSummary(original, questions).test.ready, true)
})

test('Очистка процента старого раздела сохраняет явно выбранный режим', () => {
    const { card: saved } = getBuilderExamples()
    const card = getTestDraft(saved)
    const { id, data } = card.sections[1]
    const percent = { ...data, passing_mode: 'percent' }
    const edit = fields => {
        card.sections = changeSection(card.sections, id, fields)
        return getTestBody(card, saved)
    }
    const zero = edit({ data: percent, passing_percent: '0' })
    assert.equal(zero.data.schema_version, 1)
    assert.equal(zero.sections[1].passing_percent, 0)
    const missing = edit({ passing_percent: '' })
    assert.equal(missing.data.schema_version, 2)
    assert.equal(missing.sections[1].data.passing_mode, 'percent')
    assert.equal(missing.sections[1].passing_percent, null)
    const removed = edit({ data })
    assert.equal(removed.data.schema_version, 1)
    assert.equal(removed.sections[1].passing_percent, null)
    assert.equal(isTestChanged(getTestDraft(saved), card), false)
})

test('Каждая расширенная настройка переводит только нужные документы', () => {
    const { card: saved } = getBuilderExamples()
    const original = getTestDraft(saved)
    for (const change of [
        data => { data.attempts.limit = '2' },
        data => { data.attempts.allow_after_pass = true },
        data => { data.attempts.interval_seconds = '60' },
        data => { data.attempts.result_policy = 'last' },
        data => { data.attempts.reselect_questions = false },
        data => { data.navigation.show_question_map = false }
    ]) {
        const card = getTestDraft(saved)
        change(card.data)
        assert.equal(isTestChanged(original, card), true)
        const body = getTestBody(card, saved)
        assert.equal(body.data.schema_version, 2)
        assert.equal(body.sections[0].data.schema_version, 1)
        const next = getTestDraft({ ...saved, ...body })
        assert.deepEqual(next.data, { ...card.data, schema_version: 2 })
    }
    for (const change of [
        data => { data.navigation.show_question_map = true },
        data => { data.passing_mode = 'points' },
        data => { data.passing_mode = 'percent' }
    ]) {
        const card = getTestDraft(saved)
        change(card.sections[1].data)
        const body = getTestBody(card, saved)
        assert.equal(body.data.schema_version, 2)
        assert.equal(body.sections[0].data.schema_version, 1)
        assert.equal(body.sections[1].data.schema_version, 2)
        assert.equal(body.sections[1].passing_points, null)
        const reopened = getTestDraft(body)
        reopened.sections[1].data = original.sections[1].data
        reopened.data = original.data
        const next = getTestBody(reopened, body)
        assert.equal(next.data.schema_version, 2)
        assert.equal(next.sections[1].data.schema_version, 2)
    }
})

test('Порог записывается числом только для выбранного режима', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    for (const [row, read] of [
        [card, body => body],
        [card.sections[0], body => body.sections[0]]
    ]) {
        row.passing_percent = '73,14'
        row.passing_points = '0,0001'
        for (const [mode, percent, points] of [
            ['none', null, null], ['percent', 73.14, null],
            ['points', null, 0.0001], ['percent', 73.14, null]
        ]) {
            row.data.passing_mode = mode
            const result = read(getTestBody(card, saved))
            assert.equal(result.passing_percent, percent)
            assert.equal(result.passing_points, points)
        }
        row.data.passing_mode = 'points'
        row.passing_points = '0'
        assert.equal(read(getTestBody(card, saved)).passing_points, 0)
        row.passing_points = ''
        assert.equal(read(getTestBody(card, saved)).passing_points, null)
    }
})

test('Интервал и лимиты проверяются до записи без округления', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const { attempts } = card.data
    const [main] = card.sections
    const [item] = main.items
    for (const [unit, text, seconds] of [
        ['seconds', '0', 0], ['seconds', '2147483647', 2147483647],
        ['minutes', ',05', 3], ['hours', '1.0025', 3609],
        ['days', '0,0078125', 675]
    ]) {
        attempts.interval_seconds = text
        attempts.interval_unit = unit
        const { data } = getTestBody(card, saved)
        assert.equal(data.attempts.interval_seconds, seconds)
        assert.equal('interval_unit' in data.attempts, false)
    }
    attempts.interval_unit = 'minutes'
    attempts.interval_seconds = '1,5'
    attempts.limit = item.max_answer_attempts = '2147483647'
    const body = getTestBody(card, saved)
    assert.equal(body.data.attempts.limit, 2147483647)
    assert.equal(body.sections[0].items[0].max_answer_attempts, 2147483647)
    const limits = ['-1', '0', '1,5', '1e1', '2147483648']
    const intervals = ['', '0.01', '0,05000000000000001', '35791395', '1e2']
    const points = ['-', '1e3', '0,00001', '100000000000000', '1.00000']
    main.data.passing_mode = card.data.passing_mode = 'points'
    for (const [row, key, values, prefix] of [
        [attempts, 'limit', [...limits, ''], 'data.attempts.'],
        [attempts, 'interval_seconds', intervals, 'data.attempts.'],
        [item, 'max_answer_attempts', limits, 'sections[0].items[0].'],
        [card, 'passing_points', points, ''],
        [main, 'passing_points', points, 'sections[0].']
    ]) {
        const previous = row[key]
        for (const value of values) {
            row[key] = value
            const field = prefix + key
            assert.throws(() => getTestBody(card, saved), { field })
            assert.equal(row[key], value)
        }
        row[key] = previous
    }
})

test('Лимит размещения сохраняется при обмене и сбрасывается в null', () => {
    const { card: saved } = getBuilderExamples()
    const [source, target] = saved.sections
    source.items[0].default_max_answer_attempts = 2
    target.items[0].default_max_answer_attempts = 5
    const { original, questions } = getTestState({ record: saved })
    const [item] = original.sections[0].items
    const current = questions[item.question_id]
    const other = questions[target.items[0].question_id]
    assert.equal(getPlacementAttempts(item, current).value, '2')
    item.max_answer_attempts = '3'
    const picker = { sectionId: source.id, current }
    const sections = placeQuestions(original.sections, picker, [other])
    const [swapped] = sections[0].items
    assert.equal(getPlacementAttempts(swapped, other).inherited, false)
    assert.equal(getPlacementAttempts(swapped, other).value, '3')
    const card = { ...original, sections }
    const body = getTestBody(card, saved)
    assert.equal(body.data.schema_version, 2)
    assert.equal(body.sections[0].data.schema_version, 1)
    assert.equal(body.sections[0].items[0].max_answer_attempts, 3)
    const draft = getTestDraft(body)
    const [updated] = draft.sections[0].items
    updated.max_answer_attempts = ''
    assert.equal(getPlacementAttempts(updated, other).value, '5')
    const next = getTestBody(draft, body)
    assert.equal(next.data.schema_version, 2)
    assert.equal(next.sections[0].items[0].max_answer_attempts, null)
})

test('Неверный лимит ответа снимает готовность без потери диапазона', () => {
    const { card, section, questions } = summaryFixture()
    const [item] = section.items
    item.max_answer_attempts = '2,5'
    const summary = getTestSummary(card, questions)
    assert.equal(summary.test.ready, false)
    assert.equal(summary.test.minimum, 5334n)
    assert.match(summary.sections[0].warnings[0], /попыток.*Вопрос 1/)
    item.max_answer_attempts = ''
    assert.equal(getTestSummary(card, questions).test.ready, true)
})

test('Перенос и замена сохраняют лимит до возврата к актуальному банку', () => {
    const saved = savedTest()
    const card = getTestDraft(saved)
    const [section] = card.sections
    const [item] = section.items
    const current = { id: item.question_id, status: 'active' }
    const other = { id: crypto.randomUUID(), status: 'active' }
    const unknown = getPlacementAttempts(item, current)
    assert.equal(unknown.value, '—')
    assert.equal(unknown.source, 'Лимит банка неизвестен')
    assert.equal(unknown.limit, undefined)
    current.default_max_answer_attempts = 1
    assert.equal(getPlacementAttempts(item, current).value, '1')
    item.max_answer_attempts = '6'
    const target = getSectionDraft(newTestSection('Практика'))
    card.sections.push(target)
    const move = { section, id: item.id, targetId: target.id }
    const moved = movePlacement(card.sections, move)
    const picker = { sectionId: target.id, current }
    card.sections = placeQuestions(moved, picker, [other])
    const [updated] = card.sections[1].items
    assert.equal(updated.id, item.id)
    assert.equal(updated.question_id, other.id)
    other.default_max_answer_attempts = 9
    assert.equal(getPlacementAttempts(updated, other).value, '6')
    const body = getTestBody(card, saved)
    assert.equal(body.sections[1].items[0].max_answer_attempts, 6)
    updated.max_answer_attempts = ''
    assert.equal(getPlacementAttempts(updated, other).value, '9')
    const next = getTestBody(card, saved)
    assert.equal(next.sections[1].items[0].max_answer_attempts, null)
})

test('Серверные настройки проверяются вместе с версией и режимом', () => {
    const saved = savedTest()
    const { data } = saved
    const { attempts } = data
    const [main] = saved.sections
    const [item] = main.items
    delete saved.passing_points
    delete data.navigation.show_question_map
    delete main.passing_points
    delete main.data.navigation.show_question_map
    checkTestResponse(saved)
    const draft = getTestDraft(saved)
    const body = getTestBody(draft, saved)
    checkTestWrite(saved, saved.id, body)
    const invalid = /прочитать карточку теста/
    for (const [row, key, value] of [
        [data, 'passing_mode', 'none'], [data, 'passing_mode', undefined],
        [data, 'attempts', null], [attempts, 'limit', 0],
        [attempts, 'allow_after_pass', null],
        [attempts, 'interval_seconds', 2147483648],
        [attempts, 'interval_seconds', -1], [attempts, 'interval_seconds', 0.1],
        [attempts, 'result_policy', 'average'],
        [attempts, 'reselect_questions', 'false'],
        [saved, 'passing_points', 0], [main, 'passing_percent', 0],
        [main.data, 'passing_mode', 'other'], [main.data, 'attempts', attempts],
        [main.data.navigation, 'show_question_map', 1],
        [data.navigation, 'show_question_map', 'false'],
        [item, 'default_max_answer_attempts', 0],
        [item, 'max_answer_attempts', '1'], [item, 'max_answer_attempts', -1],
        [item.data, 'schema_version', 2]
    ]) {
        const previous = row[key]
        row[key] = value
        assert.throws(() => checkTestResponse(saved), invalid, key)
        row[key] = previous
    }
    main.data.passing_mode = 'points'
    for (const value of [0, null, 3.1213]) {
        main.passing_points = value
        checkTestResponse(saved)
    }
    for (const value of ['1', -1, 0.00001, 1e14, {}, false]) {
        main.passing_points = value
        assert.throws(() => checkTestResponse(saved), invalid)
    }
    const { card } = getBuilderExamples()
    const [legacy] = card.sections
    for (const [row, key, value] of [
        [card.data, 'attempts', attempts],
        [card.data.navigation, 'show_question_map', false],
        [card.data, 'passing_mode', 'percent'],
        [legacy.items[0], 'max_answer_attempts', 1],
        [legacy, 'data', { ...main.data, passing_mode: 'percent' }]
    ]) {
        const previous = row[key]
        row[key] = value
        assert.throws(() => checkTestResponse(card), invalid, key)
        row[key] = previous
    }
})

test('Большие пороги и данные размещений проходят GET и PUT точно', async t => {
    const saved = savedTest()
    const { replies, requests, calls, params, save } = setup(t, saved)
    const [main] = saved.sections
    main.data.passing_mode = saved.data.passing_mode = 'points'
    saved.passing_percent = null
    saved.passing_points = JSON.rawJSON('99999999999999.9999')
    main.passing_points = JSON.rawJSON('99999999999999.0010')
    const [item] = main.items
    item.data.extra.amount = JSON.rawJSON('9007199254740993')
    item.data.extra.passing_points = null
    delete saved.data.navigation.show_question_map
    delete main.data.navigation.show_question_map
    replies.push(Response.json(saved))
    params.saved = await readTest(saved.id, requests.signal)
    params.card = getTestDraft(params.saved)
    assert.equal(params.card.passing_points, '99999999999999.9999')
    params.card.sections[0].passing_points = '+099999999999999,001'
    const missing = parseTestJSON(JSON.stringify(saved))
    delete missing.sections[0].items[0].data.extra.passing_points
    const changed = JSON.rawJSON('99999999999999.9998')
    const rounded = { ...saved, passing_points: changed }
    replies.push(Response.json(rounded), Response.json(missing))
    assert.equal(await save(), false)
    assert.equal(await save(), false)
    assert.equal(params.card.sections[0].passing_points, '+099999999999999,001')
    replies.push(Response.json(saved), Response.json(saved))
    assert.equal(await save(), true)
    assert.equal(await save(), true)
    for (const { body } of calls.slice(1)) {
        const raw = JSON.stringify(body)
        assert.match(raw, /"passing_points":99999999999999\.9999[,}]/)
        assert.match(raw, /"passing_points":99999999999999\.0010?[,}]/)
        assert.match(raw, /"amount":9007199254740993/)
    }
})

test('Потеря явного false, нуля и лимита не подтверждает запись', () => {
    const saved = savedTest()
    const draft = getTestDraft(saved)
    draft.data.navigation.show_question_map = false
    draft.sections[0].data.passing_mode = 'points'
    draft.sections[0].passing_points = '0'
    draft.sections[0].items[0].max_answer_attempts = '2'
    const body = getTestBody(draft, saved)
    saved.data.navigation.show_question_map = false
    const [main] = saved.sections
    main.data.passing_mode = 'points'
    main.passing_points = 0
    main.items[0].max_answer_attempts = 2
    checkTestWrite(saved, saved.id, body)
    for (const [row, key] of [
        [saved.data.navigation, 'show_question_map'],
        [main, 'passing_points'], [main.items[0], 'max_answer_attempts']
    ]) {
        const previous = row[key]
        delete row[key]
        assert.throws(() => checkTestWrite(saved, saved.id, body), /изменения/)
        row[key] = previous
    }
})

test('Оба порога сравниваются с минимумом только допустимых вариантов', () => {
    const { card, section, questions } = summaryFixture()
    section.data.passing_mode = card.data.passing_mode = 'points'
    card.passing_points = section.passing_points = '0,5334'
    assert.equal(getTestSummary(card, questions).test.ready, true)
    card.passing_points = '0.5335'
    const high = getTestSummary(card, questions)
    assert.equal(high.test.ready, false)
    assert.match(high.test.warnings[0], /минимальную сумму/)
    card.data.passing_mode = 'none'
    section.passing_points = '0.5335'
    for (const required of [true, false]) {
        card.data.require_all_sections = required
        const { test, sections } = getTestSummary(card, questions)
        assert.equal(test.ready, false)
        assert.match(sections[0].warnings[0], /минимальную сумму/)
    }
    section.passing_points = ''
    const empty = getTestSummary(card, questions)
    assert.match(empty.sections[0].warnings[0], /Не задан проходной балл раздела/)
    section.passing_points = '0'
    assert.equal(getTestSummary(card, questions).test.ready, true)
    section.passing_points = ','
    assert.equal(getTestSummary(card, questions).test.ready, false)
    section.passing_points = '0.5334'
    questions[section.items[1].question_id].default_points = 0.1
    assert.equal(getTestSummary(card, questions).test.ready, false)
    section.selection_count = '1'
    card.data.passing_mode = 'points'
    const invalid = getTestSummary(card, questions)
    assert.equal(invalid.sections[0].warnings.length, 1)
    assert.match(invalid.sections[0].warnings[0], /Обязательных/)
    assert.equal(invalid.test.warnings.length, 1)
})

test('Восстановление новой карточки сохраняет ключ и строки до POST', () => {
    const saved = newTest()
    const { original, questions } = getTestState({ record: saved })
    const draft = getTestDraft(saved)
    const entries = Object.entries(draft.data)
    entries.reverse()
    draft.data = Object.fromEntries(entries)
    assert.equal(isTestChanged(original, draft), false)
    draft.data.attempts.interval_unit = 'hours'
    draft.data.attempts.interval_seconds = ','
    draft.data.passing_mode = 'points'
    draft.passing_points = '12345678912345,'
    const snapshot = { entity: 'tests', saved, draft, questions, page: 'scale' }

    function Card({ dirty }) {
        const model = useTest({})
        assert.equal(model.saved.createKey, saved.createKey)
        assert.equal(model.dirty, dirty)
        assert.equal(model.page, 'scale')
        if (dirty) {
            assert.equal(model.card.data.attempts.interval_seconds, ',')
            assert.equal(model.card.data.attempts.interval_unit, 'hours')
            assert.equal(model.card.passing_points, '12345678912345,')
        }
        return null
    }

    for (const current of [draft, original]) {
        const restored = { ...snapshot, draft: current }
        const card = createElement(Card, { dirty: current === draft })
        const value = { restored }
        const host = createElement(CardSession.Provider, { value }, card)
        renderToStaticMarkup(host)
    }
})

test('Навигация учитывает режим раздела и явные настройки карты', () => {
    const { data, sections } = newTest()
    const parent = data.navigation
    const local = sections[0].data.navigation
    local.mode = 'free'
    for (const [base, override, visible] of [
        [null, null, true], [false, null, false], [true, false, false],
        [false, true, true], [true, null, true]
    ]) {
        parent.show_question_map = base
        local.show_question_map = override
        const resolved = getEffectiveNavigation(parent, local)
        assert.equal(resolved.show_question_map, visible)
        assert.equal(resolved.mode, 'free')
    }
    assert.equal(parent.mode, 'sequential')
    assert.equal(local.show_question_map, null)
})
