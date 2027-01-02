import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { newTest } from '../admin/src/Tests/helpers.js'
import { overview } from './test-analytics-fixtures.mjs'
import { server } from './admin-browser-server.mjs'

const questionTypes = [
    ['multiple_choice', 'Единственный выбор'],
    ['multiple_response', 'Множественный выбор'],
    ['gap_fill', 'Текстовый ввод'],
    ['numerical_fill_in_blank', 'Цифровой ввод'],
    ['match_item', 'Соответствие'],
    ['order', 'Ранжирование']
]
const statuses = [
    ['active', 'Активный', 'rgb(36, 152, 84)'],
    ['draft', 'Черновик', 'rgb(234, 179, 8)'],
    ['archive', 'Архивный', 'rgb(135, 146, 162)']
]
const longTitle = 'Укажите столицу государства ' +
    'с длинным названием '.repeat(9) + '№ 1'
const questions = Array.from({ length: 106 }, (_, i) => ({
    id: 'q' + i,
    title: i ? 'Задание ' + i : longTitle,
    type: questionTypes[i % questionTypes.length][0],
    status: statuses[i % statuses.length][0]
}))
const newId = '41fb819c-57dd-4f2c-8102-c5ffadb51592'
const created = '2026-12-22T10:00:00Z'
const updated = '2026-12-22T12:15:00Z'

function getRecord(row) {
    const settings = {}
    const grading = {}
    if (row.type === 'multiple_choice' || row.type === 'multiple_response') {
        settings.shuffle_answers = false
    }
    if (row.type === 'multiple_response') {
        settings.max_choices = null
    }
    if (row.type === 'gap_fill') {
        grading.case_sensitive = false
        grading.trim_spaces = true
    }
    return {
        ...row, code: null, content: null, default_points: 1,
        revision: 1, tests_count: 0, answers_count: 0,
        created_at: created, updated_at: created,
        created_by: 'author', updated_by: 'author',
        data: {
            schema_version: 1, answers: [],
            settings, grading, feedback: { correct: '', incorrect: '' }, comment: ''
        }
    }
}

function getPlacement(record, index) {
    const override = index % 2 === 1
    const statuses = ['active', 'closed', 'archive', 'draft']
    return {
        id: 'test-' + index,
        code: override ? null : '001',
        name: 'Тест ' + (index + 1),
        section_name: 'Основной',
        points: override ? 3 : record.default_points,
        points_source: override ? 'test' : 'question',
        status: statuses[index % statuses.length]
    }
}

async function openAdmin(browser, options, init) {
    const page = await browser.newPage(options)
    page.setDefaultTimeout(10000)
    if (init) {
        await page.addInitScript(init)
    }
    const requests = []
    const errors = []
    const rows = [...questions]
    const reads = []
    const usageReads = []
    const writes = []
    const records = new Map()
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', route => {
        const request = route.request()
        const { pathname, searchParams } = new URL(request.url())
        if (pathname === '/api/auth/me') {
            const user = { id: 'a', login: 'admin', role: 'admin' }
            return route.fulfill({ json: user })
        }
        if (pathname === '/api/admin/collaborators') {
            return route.fulfill({ json: { items: [], total: 0 } })
        }
        if (pathname === '/api/admin/accounts/by-login') {
            const login = searchParams.get('login')
            const json = { id: 'b', login, role: 'admin', is_active: true }
            return route.fulfill({ json })
        }
        const method = request.method()
        if (pathname === '/api/admin/questions' && method === 'GET') {
            assert.equal(searchParams.get('limit'), '50')
            const offset = Number(searchParams.get('offset'))
            const q = searchParams.get('q') || ''
            requests.push([q, offset])
            const matches = rows.filter(row => row.title.includes(q))
            const items = matches.slice(offset, offset + 50)
            return route.fulfill({ json: { items, total: matches.length } })
        }
        const usage = /^\/api\/admin\/questions\/([^/]+)\/tests$/.exec(pathname)
        if (usage && method === 'GET') {
            assert.equal(searchParams.get('limit'), '50')
            const offset = Number(searchParams.get('offset'))
            const record = records.get(usage[1])
            usageReads.push([usage[1], offset])
            const total = record.tests_count
            const length = Math.min(50, total - offset)
            const items = Array.from({ length }, (_, i) =>
                getPlacement(record, i + offset)
            )
            return route.fulfill({ json: { items, total } })
        }
        const post = pathname === '/api/admin/questions' && method === 'POST'
        const id = post ? newId : pathname.split('/').pop()
        if (pathname.startsWith('/api/admin/questions/') && method === 'GET') {
            reads.push(id)
            const row = rows.find(item => item.id === id)
            const json = records.get(id) ?? getRecord(row)
            records.set(id, json)
            return route.fulfill({ json })
        }
        const put = method === 'PUT' && records.has(id) &&
            pathname === '/api/admin/questions/' + id
        if (post || put) {
            const body = request.postDataJSON()
            writes.push({ method, body })
            const previous = records.get(id)
            const row = {
                id, title: body.title, type: body.type, status: body.status
            }
            const record = { ...getRecord(row), ...body }
            record.answers_count = body.data.answers.length
            delete record.confirmation
            if (post) {
                assert.equal(previous, undefined)
                rows.unshift(row)
            } else {
                if (body.revision !== previous.revision) {
                    const json = { error: 'question_revision_conflict' }
                    return route.fulfill({ status: 409, json })
                }
                const count = previous.tests_count
                const leaving = previous.status === 'active' &&
                    body.status !== 'active'
                const confirmed = body.confirmation?.tests_count === count
                if (leaving && count && !confirmed) {
                    const json = {
                        error: 'question_status_confirmation_required',
                        tests_count: count
                    }
                    return route.fulfill({ status: 409, json })
                }
                record.revision = previous.revision + 1
                record.updated_by = 'editor'
                record.updated_at = updated
                record.tests_count = count
                const index = rows.findIndex(item => item.id === id)
                rows[index] = row
            }
            records.set(id, record)
            return route.fulfill({ status: post ? 201 : 200, json: record })
        }
        errors.push('Неожиданный запрос ' + pathname)
        return route.fulfill({ status: 404, json: {} })
    })
    await page.goto('http://127.0.0.1:' + server.address().port)
    const rail = page.getByRole('navigation', { name: 'Разделы LMS' })
    const testing = rail.getByRole('button', {
        name: 'Тестирование', exact: true
    })
    await testing.waitFor()
    return {
        page, rail, testing, requests, errors, reads, usageReads, writes, records,
        rows
    }
}

async function checkNavigation(rail, testing) {
    const names = await rail.getByRole('button').evaluateAll(buttons =>
        buttons.slice(0, 4).map(button => button.getAttribute('aria-label'))
    )
    assert.deepEqual(names, ['Персонал', 'Курсы', 'Тестирование', 'Опросы'])
    assert.equal(await testing.getAttribute('title'), 'Тестирование')
    const icon = testing.locator('svg')
    const { width, height } = await icon.boundingBox()
    assert.deepEqual([width, height], [22, 22])
    assert.equal(await icon.getAttribute('fill'), 'none')
    assert.equal(await icon.getAttribute('stroke'), 'currentColor')
    assert.equal(await icon.getAttribute('stroke-width'), '1.25')
    await testing.press('Enter')
    assert.equal(await testing.getAttribute('aria-current'), 'page')
}

async function checkColumns(page) {
    const table = page.getByRole('table')
    const headers = table.getByRole('columnheader')
    const labels = await headers.allTextContents()
    assert.deepEqual(labels, ['Заголовок', 'Тип вопроса'])
    const [title, type] = await headers.evaluateAll(nodes =>
        nodes.map(node => node.getBoundingClientRect().width)
    )
    assert.equal(type, 200)
    const box = await table.boundingBox()
    assert.ok(Math.abs(title + type - box.width) <= 1)
    assert.ok(await table.evaluate(node => {
        const list = node.closest('[data-list-scroll]')
        return list.scrollWidth <= list.clientWidth
    }))
    const first = table.getByRole('row', { name: longTitle, exact: true })
    const cell = first.getByRole('cell').first()
    assert.equal(await cell.getAttribute('title'), longTitle)
    assert.ok(await cell.evaluate(node =>
        node.scrollWidth > node.clientWidth &&
        getComputedStyle(node).textOverflow === 'ellipsis'
    ))
}

async function checkRows(page) {
    const rows = page.locator('tbody tr')
    assert.equal(await rows.count(), 50)
    for (const [i, [, type]] of questionTypes.entries()) {
        const row = rows.nth(i)
        const [, status, color] = statuses[i % statuses.length]
        const title = questions[i].title
        assert.equal(await row.getAttribute('aria-label'), title)
        assert.equal(await row.getAttribute('aria-description'), status)
        const cells = await row.getByRole('cell').allTextContents()
        assert.deepEqual(cells, [title, type])
        const icon = row.getByRole('img', { name: status, exact: true })
        const circle = icon.locator('circle')
        const { width, height } = await circle.boundingBox()
        assert.deepEqual([width, height], [8, 8])
        const fill = await circle.evaluate(node => getComputedStyle(node).fill)
        const hint = await icon.evaluate(node => node.closest('[title]').title)
        assert.equal(fill, color)
        assert.equal(hint, status)
    }
}

async function checkDesktop(browser) {
    const { page, rail, testing, requests, errors } = await openAdmin(browser)
    const staff = page.getByRole('navigation', { name: 'Меню персонала' })
    assert.equal(await staff.getByText('База вопросов').count(), 0)
    await checkNavigation(rail, testing)
    const heading = page.getByRole('heading', { name: 'Тестирование' })
    await heading.waitFor()
    const menu = page.getByRole('navigation', { name: 'Меню тестирования' })
    const bank = button(menu, 'База вопросов')
    const entries = await menu.getByRole('button').allTextContents()
    assert.deepEqual(entries, [
        'База вопросов', 'Тесты', 'Назначения', 'Результаты', 'Аналитика'
    ])
    assert.equal(await bank.getAttribute('aria-current'), 'page')
    await page.getByRole('button', { name: 'Новая запись' }).waitFor()
    const row = name => page.getByRole('row', { name, exact: true })
    await row('Задание 49').waitFor()
    await checkColumns(page)
    await checkRows(page)

    const question = row('Задание 3')
    const dialog = page.getByRole('dialog')
    const background = () => question.evaluate(node =>
        getComputedStyle(node).backgroundColor
    )
    const normal = await background()
    await question.hover()
    const hover = await background()
    assert.notEqual(hover, normal)
    await question.click()
    const selected = await background()
    assert.notEqual(selected, normal)
    assert.notEqual(selected, hover)
    assert.equal(await question.getAttribute('aria-selected'), 'true')
    assert.equal(await dialog.count(), 0)
    await question.press('Enter')
    await dialog.waitFor()
    await page.keyboard.press('Escape')
    await page.locator('tbody tr:focus').waitFor()
    assert.ok(await question.evaluate(node => node === document.activeElement))
    await question.getByRole('cell').last().dblclick()
    await dialog.waitFor()
    await page.getByRole('button', { name: 'Закрыть карточку' }).click()
    await dialog.waitFor({ state: 'hidden' })

    const search = page.getByRole('textbox', { name: 'Поиск' })
    await search.fill('Зад')
    await search.fill('Задание')
    await row('Задание 50').waitFor()
    assert.equal(await page.locator('tr[aria-selected="true"]').count(), 0)
    const list = page.locator('[data-list-scroll]')
    await list.evaluate(node => { node.scrollTop = node.scrollHeight })
    await row('Задание 100').waitFor()
    await row('Задание 55').click()
    const position = await list.evaluate(node => node.scrollTop)
    assert.ok(position > 0)
    const analytics = button(menu, 'Аналитика')
    const summary = '**/api/admin/test-analytics/summary'
    const summaries = []
    await page.route(summary, route => {
        const request = route.request()
        summaries.push(request.method())
        const query = request.postDataJSON()
        const json = overview(query)
        return route.fulfill({ json })
    })
    await analytics.press('Enter')
    await page.getByText(/Сформировано/).waitFor()
    assert.equal(await page.getByRole('table').count(), 0)
    await bank.press('Enter')
    await row('Задание 100').waitFor()
    assert.deepEqual(summaries, ['POST'])
    await rail.getByRole('button', { name: 'Персонал' }).click()
    await staff.waitFor()
    await testing.click()
    await row('Задание 100').waitFor()
    assert.equal(await list.evaluate(node => node.scrollTop), position)
    assert.equal(await search.inputValue(), 'Задание')
    assert.equal(await row('Задание 55').getAttribute('aria-selected'), 'true')
    assert.equal(await page.locator('tbody tr').count(), 100)
    assert.deepEqual(requests, [['', 0], ['Задание', 0], ['Задание', 50]])

    // Обновление второй страницы сохраняет диапазон и возвращает фокус по id.
    const renamed = row('Задание после правки')
    const save = button(dialog, 'Сохранить и закрыть')
    await row('Задание 55').press('Enter')
    await textField(dialog, 'Заголовок').fill('Задание после правки')
    await save.click()
    await renamed.waitFor()
    await page.locator('tbody tr:focus').waitFor()
    await checkFocus(renamed)
    assert.equal(await renamed.getAttribute('aria-selected'), 'true')
    assert.equal(await search.inputValue(), 'Задание')
    assert.equal(await list.evaluate(node => node.scrollTop), position)
    assert.equal(await page.locator('tbody tr').count(), 100)
    assert.deepEqual(requests.slice(3), [['Задание', 0], ['Задание', 50]])

    await renamed.press('Enter')
    await textField(dialog, 'Заголовок').fill('Вне текущего поиска')
    await save.click()
    await renamed.waitFor({ state: 'detached' })
    await page.locator('main button:focus').waitFor()
    await checkFocus(button(page, 'Новая запись'))
    assert.equal(await page.locator('tr[aria-selected="true"]').count(), 0)
    assert.equal(await page.locator('tbody tr').count(), 100)
    assert.equal(await list.evaluate(node => node.scrollTop), position)
    await search.fill('Несуществующий вопрос')
    await page.getByText('Записей не найдено.').waitFor()
    assert.equal(await list.evaluate(node => node.scrollTop), 0)
    assert.deepEqual(errors, [])
    await page.close()
}

function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

async function checkGuard(page, dirty) {
    const prevented = await page.evaluate(() => {
        const event = new Event('beforeunload', { cancelable: true })
        window.dispatchEvent(event)
        return event.defaultPrevented
    })
    assert.equal(prevented, dirty)
}

async function checkNewQuestion(page) {
    await button(page, 'Новая запись').click()
    const card = page.getByRole('dialog', { name: 'Новый вопрос' })
    const field = name => {
        const role = ['Тип', 'Статус'].includes(name) ? 'combobox' : 'textbox'
        return card.getByRole(role, { name, exact: true })
    }
    await card.waitFor()
    const nav = card.getByRole('navigation', { name: 'Разделы карточки' })
    const sections = await nav.getByRole('button').allTextContents()
    assert.deepEqual(sections, [
        'Общие сведения', 'Дополнительно', 'Используется в тестах'
    ])
    await checkGuard(page, false)
    for (const [label, value] of [
        ['Код', ''], ['Заголовок', ''], ['Тип', 'multiple_choice'],
        ['Статус', 'draft'], ['Баллы', '1'], ['Вопрос', '']
    ]) {
        assert.equal(await field(label).inputValue(), value, label)
    }
    const options = await field('Тип').locator('option').allTextContents()
    assert.deepEqual(options, questionTypes.map(([, label]) => label))
    await button(card, 'Используется в тестах').click()
    await card.getByText('Сохраните вопрос для просмотра связанных тестов')
        .waitFor()
    assert.ok(await button(card, 'Сохранить').isVisible())
    assert.ok(await button(card, 'Сохранить и закрыть').isVisible())
    await button(card, 'Дополнительно').click()
    assert.equal(await field('Комментарий').inputValue(), '')
    await button(card, 'Сохранить').click()
    await field('Заголовок').waitFor()
    assert.ok(await field('Заголовок').evaluate(node => node.matches(':invalid')))
    await card.getByRole('alert').filter({ hasText: /Заполните заголовок/ }).waitFor()
    await checkFocus(field('Заголовок'))
    assert.equal(await field('Заголовок').getAttribute('aria-invalid'), 'true')
    await field('Код').fill('0012')
    await field('Баллы').fill('')
    await button(card, 'Дополнительно').click()
    await button(card, 'Сохранить и закрыть').click()
    await checkFocus(field('Заголовок'))
    assert.equal(await card.locator('[aria-invalid="true"]').count(), 1)
    await field('Заголовок').fill('Пробный вопрос')
    await button(card, 'Дополнительно').click()
    await button(card, 'Сохранить и закрыть').click()
    await card.getByText('Укажите баллы за вопрос').waitFor()
    await checkFocus(field('Баллы'))
    assert.equal(await field('Баллы').getAttribute('aria-invalid'), 'true')
    assert.equal(await field('Вопрос').inputValue(), '')
    await field('Баллы').fill('01,2500')
    await checkGuard(page, true)

    const gate = Promise.withResolvers()
    await page.route('**/api/admin/questions', async route => {
        await gate.promise
        await route.fallback()
    }, { times: 1 })
    const sent = page.waitForRequest(req => req.method() === 'POST')
    await button(card, 'Сохранить').click()
    await sent
    try {
        assert.ok(await button(card, 'Сохранить').isDisabled())
        assert.ok(await button(card, 'Сохранить и закрыть').isDisabled())
        await card.locator('form').evaluate(form => form.requestSubmit())
        await page.keyboard.press('Escape')
        await button(card, 'Закрыть карточку').click()
        assert.ok(await card.isVisible())
        assert.equal(await page.getByText('Сохранить изменения?').count(), 0)
    } finally {
        gate.resolve()
    }
    await page.getByText('Вопрос сохранён').waitFor()
    await checkGuard(page, false)
}

async function checkAuthor(page, card) {
    const author = button(card, 'author')
    await author.click()
    const nested = page.getByRole('dialog', { name: 'author — Администратор' })
    await nested.locator('form').waitFor()
    const ids = await page.locator('dialog[open] form').evaluateAll(forms =>
        forms.map(form => form.id)
    )
    assert.equal(ids.length, 2)
    assert.ok(ids[0] && ids[1] && ids[0] !== ids[1])
    await page.keyboard.press('Escape')
    await nested.waitFor({ state: 'hidden' })
    await page.locator('dialog[open] dl button:focus').waitFor()
    assert.ok(await author.evaluate(node => node === document.activeElement))
    await checkGuard(page, true)
}

async function checkSavePrompt(page, card) {
    const prompt = page.getByRole('dialog', { name: 'Внимание' })
    await button(card, 'Закрыть карточку').click()
    await prompt.getByText('Сохранить изменения?').waitFor()
    await button(prompt, 'Отмена').click()
    await page.keyboard.press('Escape')
    await prompt.waitFor()
    await page.keyboard.press('Escape')
    await prompt.waitFor({ state: 'hidden' })
    assert.ok(await card.isVisible())
    await page.keyboard.press('Escape')
    await button(prompt, 'Да').click()
    await card.waitFor({ state: 'hidden' })
    await checkGuard(page, false)
}

async function checkQuestionCard(browser) {
    const admin = await openAdmin(browser)
    const { page, testing, requests, errors, reads, writes } = admin
    await testing.click()
    await page.getByRole('row', { name: 'Задание 49' }).waitFor()
    const list = page.locator('[data-list-scroll]')
    await list.evaluate(node => { node.scrollTop = node.scrollHeight })
    await page.getByRole('row', { name: 'Задание 99' }).waitFor()
    await checkNewQuestion(page)

    const card = page.getByRole('dialog', { name: 'Пробный вопрос — Вопрос' })
    const field = name => card.getByRole('textbox', { name, exact: true })
    assert.equal(await field('Баллы').inputValue(), '1.25')
    const metadata = card.locator('dl[aria-label="Сведения о карточке"]')
    assert.equal(await metadata.locator('time').count(), 2)
    assert.equal(await button(metadata, 'author').count(), 2)
    const row = page.locator('[data-record-id="' + newId + '"]')
    await row.waitFor({ state: 'attached' })
    assert.equal(await page.locator('tbody tr').count(), 100)
    assert.deepEqual(requests, [['', 0], ['', 50], ['', 0], ['', 50]])
    const body = {
        code: '0012', title: 'Пробный вопрос', type: 'multiple_choice',
        status: 'draft', content: null, default_points: 1.25,
        data: {
            schema_version: 1, answers: [],
            settings: { shuffle_answers: false }, grading: {},
            feedback: { correct: '', incorrect: '' }, comment: ''
        }
    }
    assert.deepEqual(writes, [{ method: 'POST', body }])
    await button(card, 'Используется в тестах').click()
    await card.getByText('Вопрос не используется в тестах').waitFor()
    assert.deepEqual(admin.usageReads, [[newId, 0]])
    admin.records.get(newId).tests_count = 3
    await button(card, 'Дополнительно').click()
    const comment = 'Первая строка\nВторая строка'
    await field('Комментарий').fill(comment)
    await button(card, 'Сохранить').click()
    await button(metadata, 'editor').waitFor()
    assert.equal(await field('Комментарий').inputValue(), comment)
    const dates = await metadata.locator('time').evaluateAll(nodes =>
        nodes.map(node => node.dateTime)
    )
    assert.deepEqual(dates, [created, updated])
    assert.deepEqual(writes[1], {
        method: 'PUT',
        body: { ...body, revision: 1, data: { ...body.data, comment } }
    })
    await checkGuard(page, false)
    await field('Комментарий').fill('')
    await checkGuard(page, true)
    await field('Комментарий').fill(comment)
    await checkGuard(page, false)
    await button(card, 'Используется в тестах').click()
    await card.getByText('Количество связанных тестов — 3').waitFor()

    await button(card, 'Общие сведения').click()
    await field('Заголовок').fill('Новое название')
    await field('Вопрос').fill('Текст вопроса')
    await checkAuthor(page, card)
    assert.equal(await field('Заголовок').inputValue(), 'Новое название')
    await button(card, 'Дополнительно').click()
    const path = '**/api/admin/questions/' + newId
    await page.route(path, route => route.fulfill({
        status: 413, json: { error: 'Request Entity Too Large' }
    }), { times: 1 })
    await button(card, 'Сохранить и закрыть').click()
    const alert = card.getByRole('alert')
    await alert.filter({ hasText: /Размер запроса/ }).waitFor()
    assert.equal(await field('Комментарий').inputValue(), comment)
    await checkGuard(page, true)
    assert.equal(writes.length, 2)
    await checkSavePrompt(page, card)
    assert.equal(writes.length, 3)
    assert.equal(writes[2].body.revision, 2)
    assert.equal(writes[2].body.content, 'Текст вопроса')
    assert.deepEqual(reads, [])
    await page.locator('button:focus').waitFor()
    const create = button(page, 'Новая запись')
    assert.ok(await create.evaluate(node => node === document.activeElement))
    const renamed = page.getByRole('row', { name: 'Новое название' })
    await renamed.dblclick()
    const reopened = page.getByRole('dialog', { name: 'Новое название — Вопрос' })
    const title = reopened.getByLabel('Заголовок', { exact: true })
    assert.equal(await title.inputValue(), 'Новое название')
    assert.deepEqual(reads, [newId])
    await button(reopened, 'Дополнительно').click()
    const savedComment = reopened.getByLabel('Комментарий')
    assert.equal(await savedComment.inputValue(), comment)
    await savedComment.fill('Не сохранять')
    await page.keyboard.press('Escape')
    await button(page.getByRole('dialog', { name: 'Внимание' }), 'Нет').click()
    await page.locator('tbody tr:focus').waitFor()
    assert.ok(await renamed.evaluate(node => node === document.activeElement))
    assert.equal(writes.length, 3)
    await checkGuard(page, false)

    await renamed.press('Enter')
    await button(reopened, 'Дополнительно').click()
    assert.equal(await savedComment.inputValue(), comment)
    await savedComment.fill('Уточнение')
    await button(reopened, 'Сохранить и закрыть').click()
    await reopened.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 4)
    assert.equal(writes[3].body.revision, 3)
    assert.equal(writes[3].body.data.comment, 'Уточнение')
    assert.deepEqual(reads, [newId, newId])
    assert.deepEqual(errors, [])
    await page.close()
}

const answerLabels = {
    multiple_choice: ['Добавить ответ', 'Ответ'],
    multiple_response: ['Добавить ответ', 'Ответ'],
    gap_fill: ['Добавить допустимый ответ', 'Допустимый ответ'],
    numerical_fill_in_blank: ['Добавить значение', 'Значение'],
    match_item: ['Добавить пару', 'Левый элемент'],
    order: ['Добавить элемент', 'Элемент']
}
const rawText = '  <b>Москва</b>\n**столица**  '
const limitLabel = 'Максимальное количество выбираемых вариантов ответа'
const deviation = 'Допустимое отклонение'
const shuffleLabel = 'Перемешивать варианты'
const caseLabel = 'Учитывать регистр'
const trimLabel = 'Удалять пробелы по краям'
const feedback = {
    correct: 'Верно!\n<b>Отлично</b>',
    incorrect: '  Повторите\n**материал**  '
}
const adminComment = 'Для автора\nВторая строка'
const attemptsLabel = 'Количество попыток ответа'
const timeLabel = 'Ограничение времени ответа в секундах'
const explanationLabel = 'Объяснение правильного ответа'
const hint = '  Вспомните\n\nназвание города.  '
const explanation = '  Разбор решения\nПервый шаг\n\nВторой шаг  '

function textField(scope, name) {
    return scope.getByRole('textbox', { name, exact: true })
}

async function checkFocus(field) {
    assert.ok(await field.evaluate(node => node === document.activeElement))
}

async function checkCommonFields(card, edit = false) {
    for (const [label, initial, value] of [
        [attemptsLabel, '1', '3'],
        [timeLabel, '', '90'],
        ['Подсказка', '', hint],
        [explanationLabel, '', explanation]
    ]) {
        const field = textField(card, label)
        if (edit) {
            assert.equal(await field.inputValue(), initial, label)
            await field.fill(value)
        }
        assert.equal(await field.inputValue(), value, label)
    }
}

async function checkSettings(card, type, edit) {
    await button(card, 'Дополнительно').click()
    const choice = type === 'multiple_choice' || type === 'multiple_response'
    const gap = type === 'gap_fill'
    for (const [label, applicable, initial] of [
        [shuffleLabel, choice, false],
        [caseLabel, gap, false],
        [trimLabel, gap, true]
    ]) {
        const field = card.getByRole('checkbox', { name: label, exact: true })
        assert.equal(await field.count(), applicable ? 1 : 0, label)
        if (!applicable) {
            continue
        }
        if (edit) {
            assert.equal(await field.isChecked(), initial)
            await field.setChecked(!initial)
        }
        assert.equal(await field.isChecked(), !initial)
    }
    const inputs = await card.getByRole('textbox').evaluateAll(nodes =>
        nodes.map(node => node.name)
    )
    assert.deepEqual(inputs, [
        'max_attempts', 'time_limit_seconds', 'hint', 'correct', 'incorrect',
        'explanation', 'comment'
    ])
    for (const [name, value] of [
        ['Обратная связь при правильном ответе', feedback.correct],
        ['Обратная связь при неправильном ответе', feedback.incorrect],
        ['Комментарий', adminComment]
    ]) {
        const field = textField(card, name)
        if (edit) {
            assert.equal(await field.inputValue(), '')
            await field.fill(value)
        }
        assert.equal(await field.inputValue(), value)
    }
    await button(card, 'Общие сведения').click()
}

async function fillNumbers(card, first, second) {
    const value = textField(first, 'Значение')
    const tolerance = textField(first, deviation)
    assert.equal(await value.inputValue(), '')
    assert.equal(await tolerance.inputValue(), '0')
    const save = button(card, 'Сохранить')
    const alert = card.getByRole('alert')
    for (const [input, message] of [
        ['-', /Введите число/],
        ['0.0000001', /не более 6 знаков/],
        ['1000000000', /Модуль числа/]
    ]) {
        await value.fill(input)
        await save.click()
        await alert.filter({ hasText: message }).waitFor()
        assert.equal(await value.inputValue(), input)
    }
    await value.fill('-999999999,999999')
    await tolerance.fill('-0,1')
    await save.click()
    await alert.filter({ hasText: /Допуск не может быть отрицательным/ })
        .waitFor()
    await tolerance.fill('0.000001')
    await textField(second, deviation).fill('')
}

async function fillChoices(card, type, first, second) {
    const single = type === 'multiple_choice'
    const role = single ? 'radio' : 'checkbox'
    const name = 'Правильный ответ'
    const a = first.getByRole(role, { name })
    const b = second.getByRole(role, { name })
    await a.check()
    await b.check()
    assert.equal(await a.isChecked(), !single)
    assert.ok(await b.isChecked())
    if (!single) {
        const limit = textField(card, limitLabel)
        assert.equal(await limit.inputValue(), '')
        for (const invalid of ['0', '1,5']) {
            await limit.fill(invalid)
            await button(card, 'Сохранить').click()
            await card.getByRole('alert')
                .filter({ hasText: /положительное целое/ }).waitFor()
        }
        await limit.fill('')
    }
}

function checkAnswerIds(type, answers) {
    const ids = answers.map(answer => answer.id)
    if (type === 'match_item') {
        for (const { left, right } of answers) {
            ids.push(left.id, right.id)
        }
    }
    const v4 = /^[a-f\d]{8}-[a-f\d]{4}-4[a-f\d]{3}-[89ab][a-f\d]{3}-[a-f\d]{12}$/
    assert.equal(new Set(ids).size, ids.length)
    for (const id of ids) {
        assert.match(id, v4)
    }
}

function checkInitialAnswers(type, data) {
    const [a, b] = data.answers
    assert.equal(data.answers.length, 2)
    checkAnswerIds(type, data.answers)
    assert.deepEqual(data.feedback, feedback)
    assert.equal(data.comment, adminComment)
    const gap = type === 'gap_fill'
    const grading = gap ? { case_sensitive: true, trim_spaces: false } : {}
    assert.deepEqual(data.grading, grading)
    if (type === 'multiple_choice' || type === 'multiple_response') {
        assert.equal(data.settings.shuffle_answers, true)
    } else {
        assert.deepEqual(data.settings, {})
    }
    if (type === 'numerical_fill_in_blank') {
        assert.deepEqual([a.value, a.tolerance], [-999999999.999999, 0.000001])
        assert.deepEqual([b.value, b.tolerance], [null, null])
        return
    }
    if (type === 'match_item') {
        assert.deepEqual([a.left.text, b.left.text], [rawText, 'Казань'])
        assert.deepEqual([a.right.text, b.right.text], ['Россия', 'Россия'])
        return
    }
    assert.deepEqual([a.text, b.text], [rawText, 'Казань'])
    if (type === 'order') {
        assert.deepEqual([a.correct_order, b.correct_order], [1, 2])
    }
    if (type === 'multiple_response') {
        assert.equal(data.settings.max_choices, null)
        assert.deepEqual([a.is_correct, b.is_correct], [true, true])
    }
    if (type === 'multiple_choice') {
        assert.deepEqual([a.is_correct, b.is_correct], [false, true])
    }
}

async function editMovedAnswers(type, row, input, answers) {
    const [second, first] = structuredClone(answers)
    if (type === 'numerical_fill_in_blank') {
        await input(1).fill('0')
        await textField(row(1), deviation).fill('999999999,999999')
        first.value = 0
        first.tolerance = 999999999.999999
        return [first, second]
    }

    if (type === 'match_item') {
        await textField(row(1), 'Правый элемент').fill('Россия\nРФ')
        first.right.text = 'Россия\nРФ'
        return [first, second]
    }

    await input(1).fill('Казань!')
    first.text = 'Казань!'
    if (type === 'order') {
        first.correct_order = 1
        second.correct_order = 2
    }
    return [first, second]
}

async function checkAnswerEditor(browser, type, title) {
    const { page, testing, errors, writes } = await openAdmin(browser)
    await testing.click()
    await button(page, 'Новая запись').click()
    const card = page.getByRole('dialog')
    await textField(card, 'Заголовок').fill(title)
    await card.getByRole('combobox', { name: 'Тип' }).selectOption(type)
    const [addLabel, label] = answerLabels[type]
    const add = button(card, addLabel)
    const row = i => card.getByRole('group', { name: 'Ответ ' + i, exact: true })
    const input = i => textField(row(i), label)
    const up = i => button(row(i), 'Переместить вверх')
    const down = i => button(row(i), 'Переместить вниз')
    const remove = i => button(row(i), 'Удалить ответ')
    const single = type === 'multiple_choice'
    const multiple = type === 'multiple_response'
    const number = type === 'numerical_fill_in_blank'
    const match = type === 'match_item'
    assert.equal(await textField(card, limitLabel).count(), multiple ? 1 : 0)
    assert.equal(await row(1).count(), 0)
    await add.press('Enter')
    await checkFocus(input(1))
    assert.ok(await up(1).isDisabled())
    assert.ok(await down(1).isDisabled())
    await add.click()
    await checkFocus(input(2))
    assert.ok(await down(1).isEnabled())
    assert.ok(await up(2).isEnabled())
    assert.ok(await down(2).isDisabled())

    if (number) {
        await fillNumbers(card, row(1), row(2))
    } else {
        await input(1).fill(rawText)
        await input(2).fill('Казань')
        if (match) {
            await textField(row(1), 'Правый элемент').fill('Россия')
            await textField(row(2), 'Правый элемент').fill('Россия')
        }
        if (single || multiple) {
            await fillChoices(card, type, row(1), row(2))
        }
    }
    await checkSettings(card, type, true)
    assert.equal(writes.length, 0)
    await button(card, 'Сохранить').click()
    await card.getByText('Вопрос сохранён').waitFor()
    assert.equal(writes[0].method, 'POST')
    assert.equal(writes[0].body.type, type)
    const { data } = writes[0].body
    checkInitialAnswers(type, data)
    await checkGuard(page, false)

    const original = await input(2).elementHandle()
    await add.click()
    await checkFocus(input(3))
    await up(2).click()
    await down(2).click()
    await remove(2).click()
    await checkFocus(input(2))
    assert.equal(await row(3).count(), 0)
    assert.ok(await input(1).evaluate((node, prev) => node === prev, original))
    const expected = number ? '-999999999.999999' : rawText
    assert.equal(await input(2).inputValue(), expected)
    assert.ok(await down(2).isDisabled())
    for (const i of [1, 2]) {
        await row(i).getByText(i + '.', { exact: true }).waitFor()
    }

    const edited = await editMovedAnswers(type, row, input, data.answers)
    if (multiple) {
        await textField(card, limitLabel).fill('2')
    }
    if (single || multiple) {
        const role = single ? 'radio' : 'checkbox'
        assert.ok(await row(1).getByRole(role).isChecked())
        assert.equal(await row(2).getByRole(role).isChecked(), multiple)
    }
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 2)
    assert.equal(writes[1].method, 'PUT')
    const saved = writes[1].body.data
    assert.deepEqual(saved.answers, edited)
    if (multiple) {
        assert.equal(saved.settings.max_choices, 2)
    }

    await page.getByRole('row', { name: title, exact: true }).dblclick()
    await input(2).waitFor()
    if (number) {
        assert.equal(await input(1).inputValue(), '0')
        const tolerance = textField(row(1), deviation)
        assert.equal(await tolerance.inputValue(), '999999999.999999')
    } else {
        assert.equal(await input(2).inputValue(), rawText)
        assert.equal(await row(2).locator('b, strong').count(), 0)
    }
    if (multiple) {
        assert.equal(await textField(card, limitLabel).inputValue(), '2')
    }
    await checkSettings(card, type, false)
    await checkGuard(page, false)

    const status = card.getByRole('combobox', { name: 'Статус' })
    const question = page.getByRole('row', { name: title, exact: true })
    const content = 'Формулировка\n' + title
    await textField(card, 'Вопрос').fill(content)
    for (const [value, label, revision] of [
        ['active', 'Активный', 2], ['archive', 'Архивный', 3]
    ]) {
        await status.selectOption(value)
        await button(card, 'Сохранить и закрыть').click()
        await card.waitFor({ state: 'hidden' })
        await question.getByRole('img', { name: label, exact: true }).waitFor()
        assert.equal(await question.getAttribute('aria-description'), label)
        assert.equal(writes.length, revision + 1)
        assert.deepEqual(writes.at(-1), {
            method: 'PUT',
            body: { ...writes[1].body, revision, content, status: value }
        })
        await question.press('Enter')
        assert.equal(await status.inputValue(), value)
        assert.equal(await textField(card, 'Вопрос').inputValue(), content)
        assert.equal(await input(2).inputValue(), expected)
        await checkGuard(page, false)
    }

    await button(card, 'Дополнительно').click()
    await checkCommonFields(card, true)
    await checkGuard(page, true)
    await button(card, 'Используется в тестах').click()
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    const extended = writes.at(-1).body.data
    assert.equal(extended.schema_version, 2)
    assert.deepEqual(extended.settings, {
        ...saved.settings, max_attempts: 3, time_limit_seconds: 90
    })
    assert.equal(extended.hint, hint)
    assert.deepEqual(extended.feedback, { ...feedback, explanation })
    assert.equal(extended.comment, adminComment)
    await question.dblclick()
    await button(card, 'Дополнительно').click()
    await checkCommonFields(card)
    await button(card, 'Общие сведения').click()
    await checkGuard(page, false)

    await remove(2).click()
    await checkFocus(input(1))
    await remove(1).click()
    await checkFocus(add)
    await checkGuard(page, true)
    assert.deepEqual(errors, [])
    await page.close()
}

function condition(row) {
    return row.getByRole('combobox', { name: 'Условие', exact: true })
}

async function openConditionEditor(browser, type, initial) {
    const admin = await openAdmin(browser)
    const { page, testing, records } = admin
    const question = questions.find(item => item.type === type)
    const record = getRecord(question)
    const id = crypto.randomUUID()
    record.data.answers = [{ id, ...initial }]
    record.answers_count = 1
    records.set(record.id, record)
    await testing.click()
    const entry = page.getByRole('row', { name: record.title, exact: true })
    await entry.dblclick()
    const card = page.getByRole('dialog').first()
    const row = i => card.getByRole('group', { name: 'Ответ ' + i, exact: true })
    const add = button(card, answerLabels[type][0])
    await condition(row(1)).waitFor()
    await checkGuard(page, false)
    return { ...admin, card, row, id, add, entry }
}

async function checkConditionLayout(page, row) {
    const fields = row.locator('select, input, textarea')
    const boxes = () => fields.evaluateAll(nodes =>
        nodes.map(node => node.getBoundingClientRect().toJSON())
    )
    const desktop = await boxes()
    assert.ok(desktop.length >= 2)
    for (let i = 1; i < desktop.length; i++) {
        assert.ok(desktop[i].left >= desktop[i - 1].right)
    }

    const viewport = page.viewportSize()
    await page.setViewportSize({ width: 360, height: 740 })
    const narrow = await boxes()
    for (let i = 1; i < narrow.length; i++) {
        assert.ok(narrow[i].top >= narrow[i - 1].bottom)
    }
    assert.ok(narrow.every(box => box.left >= 0 && box.right <= 360))
    assert.ok(await row.evaluate(node => node.scrollWidth <= node.clientWidth))
    await page.setViewportSize(viewport)
}

async function checkTextConditions(browser) {
    const initial = { text: rawText }
    const editor = await openConditionEditor(browser, 'gap_fill', initial)
    const { page, card, row, id, add, entry, writes, errors } = editor
    const first = condition(row(1))
    const text = i => textField(row(i), 'Допустимый ответ')
    assert.equal(await first.inputValue(), 'eq')
    const labels = await first.locator('option').allTextContents()
    assert.deepEqual(labels, ['Равно', 'Содержит'])
    await checkConditionLayout(page, row(1))
    await first.focus()
    await first.press('ArrowDown')
    assert.equal(await first.inputValue(), 'contains')
    await page.keyboard.press('Tab')
    await checkFocus(text(1))
    assert.equal(await text(1).inputValue(), rawText)
    await add.press('Enter')
    await checkFocus(text(2))
    assert.equal(await condition(row(2)).inputValue(), 'eq')
    await text(2).fill('Книга')
    await button(row(2), 'Переместить вверх').press('Enter')
    await checkFocus(text(1))
    assert.equal(await first.inputValue(), 'eq')
    assert.equal(await condition(row(2)).inputValue(), 'contains')
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    const { data } = writes[0].body
    assert.equal(data.schema_version, 2)
    checkAnswerIds('gap_fill', data.answers)
    assert.deepEqual(data.answers, [
        { id: data.answers[0].id, operator: 'eq', text: 'Книга' },
        { id, operator: 'contains', text: rawText }
    ])
    await entry.dblclick()
    assert.equal(await condition(row(2)).inputValue(), 'contains')
    assert.equal(await text(2).inputValue(), rawText)
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function confirmOperator(page, select, next, lost, action) {
    const before = await select.inputValue()
    await select.selectOption(next)
    const name = 'Изменение условия проверки'
    const prompt = page.getByRole('dialog', { name, exact: true })
    await prompt.getByText('«' + lost + '»').waitFor()
    await checkFocus(button(prompt, 'Отмена'))
    if (action === 'Escape') {
        await page.keyboard.press('Escape')
    } else {
        await button(prompt, action).press('Enter')
    }
    await prompt.waitFor({ state: 'hidden' })
    await checkFocus(select)
    const expected = action === 'Изменить условие' ? next : before
    assert.equal(await select.inputValue(), expected)
}

async function checkNumericConditions(browser) {
    const type = 'numerical_fill_in_blank'
    const editor = await openConditionEditor(browser, type, {
        value: -1, tolerance: 0
    })
    const { page, card, row, id, add, entry, writes, errors } = editor
    const select = condition(row(1))
    const value = textField(row(1), 'Значение')
    const tolerance = textField(row(1), deviation)
    const lower = textField(row(1), 'От')
    const upper = textField(row(1), 'До')
    const labels = await select.locator('option').allTextContents()
    assert.deepEqual(labels, [
        'Равно', 'Больше', 'Меньше', 'Больше или равно', 'Меньше или равно',
        'В диапазоне', 'С допустимой погрешностью'
    ])
    assert.equal(await select.inputValue(), 'tolerance')
    await checkConditionLayout(page, row(1))
    await confirmOperator(page, select, 'range', deviation, 'Escape')
    assert.equal(await value.inputValue(), '-1')
    assert.equal(await tolerance.inputValue(), '0')
    await checkGuard(page, false)
    await value.fill(' -01,000001 ')
    await confirmOperator(page, select, 'range', deviation, 'Изменить условие')
    assert.equal(await tolerance.count(), 0)
    await page.keyboard.press('Tab')
    await checkFocus(lower)
    assert.equal(await lower.inputValue(), ' -01,000001 ')
    await page.keyboard.press('Tab')
    await checkFocus(upper)
    assert.equal(await upper.inputValue(), '')
    await upper.fill('0,0000001')
    await button(card, 'Дополнительно').click()
    await button(card, 'Сохранить').click()
    const alert = card.getByRole('alert')
    await alert.filter({ hasText: /«До».*не более 6 знаков/ }).waitFor()
    await checkFocus(upper)
    assert.equal(await upper.getAttribute('aria-invalid'), 'true')
    assert.equal(writes.length, 0)
    await confirmOperator(page, select, 'eq', 'До', 'Отмена')
    assert.equal(await upper.inputValue(), '0,0000001')
    assert.equal(await lower.inputValue(), ' -01,000001 ')
    await upper.fill('0')
    await checkConditionLayout(page, row(1))

    await add.press('Enter')
    await textField(row(2), 'Значение').fill('2')
    await textField(row(2), deviation).fill('0,01')
    const simple = ['eq', 'gt', 'lt', 'gte', 'lte']
    for (const [index, operator] of simple.entries()) {
        await add.press('Enter')
        const current = row(index + 3)
        const number = textField(current, 'Значение')
        await checkFocus(number)
        await number.fill(String(index))
        await textField(current, deviation).fill('')
        await condition(current).selectOption(operator)
        assert.equal(await current.getByRole('textbox').count(), 1)
        assert.equal(await number.inputValue(), String(index))
    }
    await button(row(1), 'Переместить вниз').press('Enter')
    await checkFocus(textField(row(2), 'От'))
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    const { data } = writes[0].body
    assert.equal(data.schema_version, 2)
    checkAnswerIds(type, data.answers)
    const [first, range, ...others] = data.answers
    assert.deepEqual(first, {
        id: first.id, operator: 'tolerance', value: 2, tolerance: 0.01
    })
    assert.deepEqual(range, {
        id, operator: 'range', value: -1.000001, upper_bound: 0
    })
    assert.deepEqual(others, simple.map((operator, value) => ({
        id: others[value].id, operator, value
    })))
    await entry.dblclick()
    assert.equal(await condition(row(2)).inputValue(), 'range')
    assert.equal(await textField(row(2), 'До').inputValue(), '0')
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function changeType(page, to, warning, action = 'Изменить тип') {
    const type = page.locator('select[name="type"]')
    const before = await type.inputValue()
    const prompt = page.getByRole('dialog', { name: 'Изменение типа вопроса' })
    await type.focus()
    await type.selectOption(to)
    if (!warning) {
        assert.equal(await prompt.count(), 0)
        assert.equal(await type.inputValue(), to)
        return
    }

    await prompt.filter({ hasText: warning }).waitFor()
    assert.equal(await type.inputValue(), before)
    await checkFocus(button(prompt, 'Отмена'))
    if (action === 'Escape') {
        await page.keyboard.press('Escape')
    } else {
        await button(prompt, action).click()
    }
    await prompt.waitFor({ state: 'hidden' })
    assert.equal(await page.locator('dialog[open]').count(), 1)
    await checkFocus(type)
    const expected = action === 'Изменить тип' ? to : before
    assert.equal(await type.inputValue(), expected)
}

async function checkTypeChanges(browser) {
    const { page, testing, errors, writes } = await openAdmin(browser)
    await testing.click()
    await button(page, 'Новая запись').click()
    const card = page.getByRole('dialog').first()
    const title = 'Смена типа'
    await textField(card, 'Заголовок').fill(title)
    await textField(card, 'Вопрос').fill('Столица?')
    for (const text of [rawText, 'Казань']) {
        await button(card, 'Добавить ответ').click()
        await textField(card, 'Ответ').last().fill(text)
    }
    await card.getByRole('radio').first().check()
    await checkSettings(card, 'multiple_choice', true)

    async function save(type) {
        const count = writes.length
        await button(card, 'Сохранить').click()
        await card.getByText('Вопрос сохранён').waitFor()
        await checkGuard(page, false)
        assert.equal(writes.length, count + 1)
        const { body } = writes[count]
        assert.equal(body.type, type)
        assert.equal(body.title, title)
        assert.equal(body.content, 'Столица?')
        assert.deepEqual(body.data.feedback, feedback)
        assert.equal(body.data.comment, adminComment)
        return body.data
    }

    const initial = await save('multiple_choice')
    const reset = /существующие варианты ответов и связанные с ними настройки/
    await changeType(page, 'match_item', reset, 'Escape')
    await checkGuard(page, false)
    assert.ok(await card.getByRole('radio').first().isChecked())
    assert.equal(await textField(card, 'Ответ').first().inputValue(), rawText)
    await changeType(page, 'multiple_response')
    const checks = card.getByRole('checkbox', { name: 'Правильный ответ' })
    assert.ok(await checks.first().isChecked())
    await changeType(page, 'multiple_choice')
    await checkGuard(page, false)
    await changeType(page, 'multiple_response')
    await checks.last().check()
    await textField(card, limitLabel).fill('2')
    await button(card, 'Переместить вверх').last().click()
    const marks = /Отметки правильных ответов и настройки/
    await changeType(page, 'multiple_choice', marks, 'Отмена')
    await checkGuard(page, true)
    assert.equal(await textField(card, limitLabel).inputValue(), '2')
    assert.ok(await checks.first().isChecked())
    assert.ok(await checks.last().isChecked())
    assert.equal(writes.length, 1)
    const multiple = await save('multiple_response')
    const moved = initial.answers.toReversed()
    const marked = moved.map(item => ({ ...item, is_correct: true }))
    assert.deepEqual(multiple.answers, marked)
    assert.deepEqual(multiple.settings, { shuffle_answers: true, max_choices: 2 })

    await changeType(page, 'multiple_choice', marks)
    assert.equal(await card.locator('input[type="radio"]:checked').count(), 0)
    assert.equal(await textField(card, limitLabel).count(), 0)
    const single = await save('multiple_choice')
    const unchecked = moved.map(item => ({ ...item, is_correct: false }))
    assert.deepEqual(single.answers, unchecked)
    assert.deepEqual(single.settings, { shuffle_answers: true })

    const settings = /Настройки, недоступные для нового типа/
    await changeType(page, 'order', settings)
    const ordered = await save('order')
    const ranked = moved.map(({ id, text }, i) => ({
        id, text, correct_order: i + 1
    }))
    assert.deepEqual(ordered.answers, ranked)
    assert.deepEqual(ordered.settings, {})
    await changeType(page, 'multiple_response', /Порядок вариантов/)
    const back = await save('multiple_response')
    assert.deepEqual(back.answers, unchecked)
    assert.deepEqual(back.settings, { shuffle_answers: false, max_choices: null })

    await changeType(page, 'gap_fill', reset)
    const gap = await save('gap_fill')
    assert.deepEqual(gap.answers, [])
    assert.deepEqual(gap.settings, {})
    assert.deepEqual(gap.grading, { case_sensitive: false, trim_spaces: true })
    await button(card, 'Дополнительно').click()
    await card.getByRole('checkbox', { name: trimLabel }).uncheck()
    await button(card, 'Общие сведения').click()
    await changeType(page, 'numerical_fill_in_blank', settings, 'Отмена')
    await button(card, 'Дополнительно').click()
    const trim = card.getByRole('checkbox', { name: trimLabel })
    assert.equal(await trim.isChecked(), false)
    await button(card, 'Общие сведения').click()
    await changeType(page, 'numerical_fill_in_blank', settings)
    const numeric = await save('numerical_fill_in_blank')
    assert.deepEqual(numeric.grading, {})
    assert.deepEqual(errors, [])
    await page.close()
}

async function openActiveQuestion(browser, count = 2) {
    const admin = await openAdmin(browser)
    const { page, testing, records } = admin
    const record = getRecord(questions[6])
    record.content = 'Столица?'
    record.tests_count = count
    record.data.answers = [
        { id: crypto.randomUUID(), text: 'Москва', is_correct: true },
        { id: crypto.randomUUID(), text: 'Казань', is_correct: false }
    ]
    record.answers_count = record.data.answers.length
    records.set(record.id, record)
    await testing.click()
    await page.getByRole('row', { name: record.title, exact: true }).dblclick()
    const card = page.getByRole('dialog').first()
    const status = card.getByRole('combobox', { name: 'Статус' })
    await status.waitFor()
    return { ...admin, card, status, record }
}

async function checkUsage(browser) {
    const admin = await openActiveQuestion(browser, 53)
    const { page, card, record, usageReads, errors } = admin
    const usage = button(card, 'Используется в тестах')
    assert.deepEqual(usageReads, [])
    const path = '**/api/admin/questions/q6/tests?*'
    await page.route(path, route => route.fulfill({
        status: 500, json: { message: 'Не удалось загрузить тесты' }
    }), { times: 1 })
    await usage.click()
    await card.getByRole('alert').filter({ hasText: /загрузить тесты/ }).waitFor()
    const empty = card.getByText('Вопрос не используется в тестах')
    assert.equal(await empty.count(), 0)
    await button(card, 'Повторить').click()
    const table = card.getByRole('table', { name: 'Используется в тестах' })
    await table.waitFor()
    assert.ok(await button(card, 'Сохранить').isVisible())
    assert.ok(await button(card, 'Сохранить и закрыть').isVisible())
    assert.deepEqual(await table.getByRole('columnheader').allTextContents(),
        ['Код', 'Тест', 'Раздел', 'Баллы', 'Источник', 'Статус'])
    const rows = table.locator('tbody tr')
    const cells = i => rows.nth(i).getByRole('cell').allTextContents()
    const override = ['—', 'Тест 2', 'Основной', '3', 'Из теста', 'Закрытый']
    assert.equal(await rows.count(), 50)
    assert.deepEqual(await cells(0),
        ['001', 'Тест 1', 'Основной', '1', 'Из вопроса', 'Активный'])
    assert.deepEqual(await cells(1), override)
    await table.getByText('Архивный').first().waitFor()
    await table.getByText('Черновик').first().waitFor()
    const scroll = card.locator('[data-list-scroll]')
    await scroll.evaluate(node => { node.scrollTop = node.scrollHeight })
    await table.getByText('Тест 53', { exact: true }).waitFor()
    assert.equal(await rows.count(), 53)
    assert.deepEqual(usageReads, [['q6', 0], ['q6', 50]])

    record.tests_count = 2
    await button(card, 'Общие сведения').click()
    await textField(card, 'Баллы').fill('2,75')
    await usage.click()
    await card.getByText('Количество связанных тестов — 2').waitFor()
    await button(card, 'Сохранить').click()
    await card.getByText('Вопрос сохранён').waitFor()
    await table.getByRole('cell', { name: '2.75', exact: true }).waitFor()
    await card.getByText('Количество связанных тестов — 2').waitFor()
    assert.equal(await rows.count(), 2)
    assert.deepEqual(await cells(0),
        ['001', 'Тест 1', 'Основной', '2.75', 'Из вопроса', 'Активный'])
    assert.deepEqual(await cells(1), override)
    assert.deepEqual(usageReads, [['q6', 0], ['q6', 50], ['q6', 0], ['q6', 0]])

    await button(card, 'Дополнительно').click()
    await textField(card, 'Комментарий').fill('Правка из другой вкладки')
    await usage.click()
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(admin.writes.at(-1).body.data.comment, 'Правка из другой вкладки')
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkNestedTest(browser) {
    const admin = await openAdmin(browser)
    const { page, rows, records, testing, errors, writes } = admin
    const row = { ...rows[6], id: crypto.randomUUID() }
    rows[6] = row
    const question = { ...getRecord(row), tests_count: 1 }
    records.set(row.id, question)
    const { createKey, ...fields } = newTest()
    const test = {
        ...fields, id: crypto.randomUUID(), name: 'Инструктаж', revision: 3,
        sections_count: 1, questions_count: 1, selected_questions_count: 1,
        published_version: null, published_at: null, created_at: created,
        updated_at: updated, created_by: null, updated_by: null,
        has_unpublished_changes: true, has_changed_questions: false,
        changed_questions_count: 0, has_archived_questions: false,
        can_publish: false
    }
    const [main] = test.sections
    main.items.push({
        id: crypto.randomUUID(), sort_order: 1, data: { schema_version: 1 },
        is_required: false, points: null, question_id: row.id,
        question_title: row.title, question_type: row.type, question_code: null,
        question_status: row.status, question_revision: question.revision,
        default_points: 1, effective_points: 1, points_source: 'question'
    })
    let usageReads = 0
    await page.route('**/api/admin/questions/' + row.id + '/tests?*', route => {
        usageReads++
        const [section] = test.sections
        const items = section.items.map(item => ({
            id: test.id, name: test.name, code: null, status: test.status,
            section_name: section.name, points: item.effective_points,
            points_source: item.points_source
        }))
        return route.fulfill({ json: { items, total: items.length } })
    })
    const edits = []
    await page.route('**/api/admin/tests/' + test.id, route => {
        const request = route.request()
        if (request.method() === 'PUT') {
            const body = request.postDataJSON()
            edits.push(body)
            const [section] = body.sections
            const [original] = test.sections[0].items
            section.items = section.items.map(item => ({
                ...original, ...item, effective_points: item.points,
                points_source: 'test'
            }))
            Object.assign(test, body, {
                revision: test.revision + 1,
                questions_count: section.items.length,
                selected_questions_count: section.items.length
            })
            question.tests_count = section.items.length
        }
        return route.fulfill({ json: test })
    })

    await testing.click()
    await page.getByRole('row', { name: row.title, exact: true }).dblclick()
    const parent = page.locator('dialog[open]').first()
    await textField(parent, 'Заголовок').fill('Локальная правка вопроса')
    await button(parent, 'Используется в тестах').click()
    const nested = page.locator('dialog[open]').nth(1)
    await button(parent, 'Инструктаж').press('Enter')
    await textField(nested, 'Название').fill('Новый инструктаж')
    await button(nested, 'Структура теста').click()
    await button(nested, row.title).click()
    const child = page.locator('dialog[open]').nth(2)
    assert.equal(await textField(child, 'Заголовок').inputValue(), row.title)
    const ids = await page.locator('dialog[open] form').evaluateAll(forms =>
        forms.map(form => form.id)
    )
    assert.equal(new Set(ids).size, 3)
    await page.keyboard.press('Escape')
    await nested.locator('button[data-placement]:focus').waitFor()
    await textField(nested, 'Баллы').fill('4,5')
    await button(nested, 'Сохранить и закрыть').click()
    const link = button(parent, 'Новый инструктаж')
    await link.waitFor()
    await parent.getByRole('cell', { name: '4.5' }).waitFor()
    await checkFocus(link)
    assert.equal(usageReads, 2)
    assert.equal(writes.length, 0)
    assert.equal(question.revision, 1)
    await checkGuard(page, true)

    await link.click()
    await button(nested, 'Структура теста').click()
    await button(nested, 'Удалить').click()
    await button(nested, 'Сохранить и закрыть').click()
    const empty = parent.getByText('Вопрос не используется в тестах')
    await empty.waitFor()
    await checkFocus(empty)
    assert.equal(usageReads, 3)
    assert.deepEqual(edits.map(body => body.revision), [3, 4])
    await button(parent, 'Общие сведения').click()
    const name = textField(parent, 'Заголовок')
    assert.equal(await name.inputValue(), 'Локальная правка вопроса')
    await parent.getByRole('combobox', { name: 'Статус' }).selectOption('draft')
    await button(parent, 'Сохранить и закрыть').click()
    await parent.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 1)
    assert.equal(writes[0].body.revision, 1)
    assert.equal(writes[0].body.confirmation, undefined)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkStatusChanges(browser) {
    const admin = await openActiveQuestion(browser)
    const { page, card, record, status, records, writes, reads, errors } = admin
    const archive = page.getByRole('dialog', { name: 'Архивирование вопроса' })
    const draft = page.getByRole('dialog', { name: 'Перевод вопроса в черновик' })
    const save = button(card, 'Сохранить')
    const finish = button(card, 'Сохранить и закрыть')
    const cancel = button(archive, 'Отмена')
    const confirm = button(archive, 'Архивировать')
    const content = textField(card, 'Вопрос')
    await status.selectOption('draft')
    await page.keyboard.press('Escape')
    const prompt = page.getByRole('dialog', { name: 'Внимание' })
    await button(prompt, 'Да').click()
    await draft.waitFor()
    await button(draft, 'Отмена').click()
    await draft.waitFor({ state: 'hidden' })
    assert.equal(await status.inputValue(), 'active')
    await checkGuard(page, false)

    await content.fill('Новая формулировка')
    await status.selectOption('archive')
    await finish.press('Enter')
    await archive.getByText(/используется в 2 тестах/).waitFor()
    await checkFocus(cancel)
    await page.keyboard.press('Escape')
    await archive.waitFor({ state: 'hidden' })
    assert.equal(await page.locator('dialog[open]').count(), 1)
    assert.equal(await status.inputValue(), 'active')
    assert.equal(await content.inputValue(), 'Новая формулировка')
    assert.equal(writes.length, 0)
    await checkGuard(page, true)
    await checkFocus(finish)

    await status.selectOption('archive')
    await save.click()
    await archive.waitFor()
    record.tests_count = 4
    await confirm.click()
    await archive.getByText(/используется в 4 тестах/).waitFor()
    await checkFocus(cancel)
    await cancel.click()
    assert.equal(await status.inputValue(), 'active')
    assert.equal(await content.inputValue(), 'Новая формулировка')
    assert.equal(writes.length, 1)
    assert.equal(writes[0].body.confirmation.tests_count, 2)
    await checkGuard(page, true)

    await status.selectOption('archive')
    await button(card, 'Дополнительно').click()
    await textField(card, 'Комментарий').fill(adminComment)
    await save.click()
    await archive.waitFor()
    record.tests_count = 7
    await confirm.click()
    await archive.getByText(/используется в 7 тестах/).waitFor()
    await confirm.click()
    await card.getByText('Вопрос сохранён').waitFor()
    await checkGuard(page, false)
    assert.equal(writes.length, 3)
    assert.deepEqual(writes[2].body, {
        ...writes[1].body, confirmation: { tests_count: 7 }
    })
    assert.equal(writes[2].body.data.comment, adminComment)
    assert.equal(writes[2].body.revision, 1)
    assert.equal(writes[2].body.status, 'archive')
    await button(card, 'Общие сведения').click()
    await status.selectOption('active')
    await save.click()
    await card.getByText('Вопрос сохранён').waitFor()
    assert.equal(writes[3].body.confirmation, undefined)

    await status.selectOption('draft')
    await finish.click()
    await draft.getByText(/используется в 7 тестах/).waitFor()
    await checkFocus(button(draft, 'Отмена'))
    records.get(record.id).tests_count = 1
    await button(draft, 'Перевести в черновик').click()
    await draft.getByText(/используется в 1 тесте\./).waitFor()
    records.get(record.id).tests_count = 0
    await button(draft, 'Перевести в черновик').click()
    await card.waitFor({ state: 'hidden' })
    await checkGuard(page, false)
    assert.equal(writes.length, 6)
    assert.deepEqual(writes[5].body, {
        ...writes[4].body, confirmation: { tests_count: 1 }
    })
    assert.equal(writes[5].body.status, 'draft')
    assert.equal(writes[5].body.revision, 3)
    assert.equal(records.get(record.id).tests_count, 0)
    assert.deepEqual(reads, ['q6'])
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkRevisionConflict(browser) {
    const admin = await openActiveQuestion(browser)
    const { page, card, record, writes, reads, errors } = admin
    const prompt = page.getByRole('dialog', {
        name: 'Вопрос был изменён другим пользователем'
    })
    const back = button(prompt, 'Вернуться к редактированию')
    const reload = button(prompt, 'Загрузить актуальную версию')
    const finish = button(card, 'Сохранить и закрыть')
    const content = textField(card, 'Вопрос')
    const answers = textField(card, 'Ответ')
    await content.fill('Локальная формулировка')
    await answers.last().fill('Правка второго ответа')
    await button(card, 'Дополнительно').click()
    const comment = textField(card, 'Комментарий')
    await checkCommonFields(card, true)
    await comment.fill(adminComment)
    record.revision = 9
    record.title = 'Новая редакция вопроса'
    record.status = 'archive'
    admin.rows[6] = {
        ...admin.rows[6], title: record.title, status: record.status
    }
    record.content = 'Актуальная формулировка'
    record.updated_by = 'other'
    record.updated_at = updated
    record.data.comment = 'Серверный комментарий'

    for (const action of ['Вернуться', 'Escape']) {
        await finish.press('Enter')
        await prompt.getByText(/Ваши изменения не сохранены/).waitFor()
        await checkFocus(back)
        if (action === 'Escape') {
            await page.keyboard.press('Escape')
        } else {
            await back.click()
        }
        await prompt.waitFor({ state: 'hidden' })
        await checkFocus(finish)
        await checkGuard(page, true)
        assert.equal(await comment.inputValue(), adminComment)
        await checkCommonFields(card)
        assert.deepEqual(reads, ['q6'])
    }

    const path = '**/api/admin/questions/q6'
    await finish.click()
    await prompt.waitFor()
    await page.route(path, route => route.fulfill({
        status: 500, json: { message: 'Не удалось загрузить новую редакцию' }
    }), { times: 1 })
    await reload.click()
    await card.getByRole('alert').filter({ hasText: /новую редакцию/ }).waitFor()
    await checkGuard(page, true)
    assert.equal(await comment.inputValue(), adminComment)
    assert.equal(await button(card, 'other').count(), 0)
    await finish.click()
    await prompt.waitFor()
    const data = { ...record.data, feedback: { correct: [], incorrect: null } }
    await page.route(path, route => route.fulfill({
        status: 200, json: { ...record, data }
    }), { times: 1 })
    await reload.click()
    await card.getByText('Не удалось прочитать карточку вопроса.').waitFor()
    await checkGuard(page, true)
    assert.equal(await comment.inputValue(), adminComment)
    assert.equal(await button(card, 'other').count(), 0)
    assert.deepEqual(admin.requests, [['', 0]])
    await button(card, 'Общие сведения').click()
    assert.equal(await content.inputValue(), 'Локальная формулировка')
    assert.equal(await answers.last().inputValue(), 'Правка второго ответа')

    await finish.click()
    await prompt.waitFor()
    const gate = Promise.withResolvers()
    await page.route(path, async route => {
        await gate.promise
        await route.fallback()
    }, { times: 1 })
    const sent = page.waitForRequest(path)
    await reload.click()
    const pending = await sent
    try {
        assert.equal(pending.method(), 'GET')
        assert.ok(await finish.isDisabled())
        assert.equal(await content.inputValue(), 'Локальная формулировка')
        await checkGuard(page, true)
        await page.keyboard.press('Escape')
        assert.ok(await card.isVisible())
    } finally {
        gate.resolve()
    }
    await button(card, 'other').waitFor()
    await checkGuard(page, false)
    assert.equal(await content.inputValue(), record.content)
    assert.equal(await answers.last().inputValue(), 'Казань')
    assert.equal(await card.locator('time').last().getAttribute('datetime'),
        updated)
    assert.equal(await card.getByRole('alert').count(), 0)
    assert.deepEqual(reads, ['q6', 'q6'])
    assert.equal(writes.length, 5)
    assert.equal(writes[0].body.revision, 1)
    for (const write of writes) {
        assert.deepEqual(write, writes[0])
    }
    await button(card, 'Дополнительно').click()
    assert.equal(await comment.inputValue(), record.data.comment)
    assert.equal(await textField(card, attemptsLabel).inputValue(), '1')
    for (const label of [timeLabel, 'Подсказка', explanationLabel]) {
        assert.equal(await textField(card, label).inputValue(), '')
    }
    assert.equal(await card.getByText('Вопрос сохранён').count(), 0)
    await button(card, 'Закрыть карточку').click()
    await card.waitFor({ state: 'hidden' })
    const updatedRow = page.getByRole('row', { name: record.title, exact: true })
    await updatedRow.getByRole('img', { name: 'Архивный' }).waitFor()
    assert.deepEqual(admin.requests, [['', 0], ['', 0]])
    assert.equal(writes.length, 5)
    await updatedRow.dblclick()
    await button(card, 'Дополнительно').click()
    await comment.fill('Исправление новой версии')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes[5].body.revision, 9)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkAttemptSettings(browser) {
    const { page, card, writes, errors } = await openActiveQuestion(browser)
    const alert = card.getByRole('alert')
    const attempts = textField(card, attemptsLabel)
    const time = textField(card, timeLabel)
    await textField(card, 'Вопрос').fill('Новая формулировка')
    await button(card, 'Дополнительно').click()
    await checkCommonFields(card, true)
    for (const [field, help] of [
        [attempts, /при возврате.*«Ответить».*расходует одну попытку/],
        [time, /общее для всех попыток/],
        [textField(card, explanationLabel), /правильных ответов и обратной связи/]
    ]) {
        const description = await field.getAttribute('aria-description')
        assert.match(description, help)
        await card.getByText(description, { exact: true }).waitFor()
    }

    await attempts.fill('')
    await time.fill('1.5')
    await button(card, 'Общие сведения').click()
    await button(card, 'Сохранить').click()
    await alert.filter({ hasText: 'Укажите количество попыток ответа' }).waitFor()
    await checkFocus(attempts)
    assert.equal(await attempts.getAttribute('aria-invalid'), 'true')
    await attempts.fill('2')
    await button(card, 'Используется в тестах').click()
    await button(card, 'Сохранить и закрыть').click()
    await alert.filter({ hasText: /целое число от 1 до 2147483647/ }).waitFor()
    await checkFocus(time)
    assert.equal(await time.inputValue(), '1.5')
    assert.equal(await time.getAttribute('aria-invalid'), 'true')
    assert.deepEqual(writes, [])

    await time.fill('')
    assert.equal(await alert.count(), 0)
    await checkSavePrompt(page, card)
    assert.equal(writes.length, 1)
    const { body } = writes[0]
    assert.equal(body.content, 'Новая формулировка')
    assert.equal(body.data.settings.max_attempts, 2)
    assert.equal(body.data.settings.time_limit_seconds, null)
    assert.equal(body.data.hint, hint)
    assert.equal(body.data.feedback.explanation, explanation)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkFieldErrors(browser) {
    const { page, card, writes, errors } = await openActiveQuestion(browser)
    const alert = card.getByRole('alert')
    const save = button(card, 'Сохранить и закрыть')
    const general = button(card, 'Общие сведения')
    const additional = button(card, 'Дополнительно')
    const title = textField(card, 'Заголовок')
    const add = button(card, 'Добавить ответ')

    async function rejectField(field, target) {
        const message = 'Проверьте поле ' + field
        const json = { error: 'question_validation_failed', message, field }
        await page.route('**/api/admin/questions/q6', route =>
            route.fulfill({ status: 400, json }), { times: 1 })
        await save.click()
        await alert.filter({ hasText: message }).waitFor()
        await checkFocus(target)
        const invalid = card.locator('[aria-invalid="true"]')
        assert.equal(await invalid.count(), 1)
        assert.equal(await target.getAttribute('aria-invalid'), 'true')
        assert.equal(await target.getAttribute('aria-describedby'),
            await alert.getAttribute('id'))
        assert.ok(await target.evaluate(node => {
            const rect = node.getBoundingClientRect()
            const header = node.closest('dialog').querySelector('header')
            const bottom = header.getBoundingClientRect().bottom
            return rect.top >= bottom && rect.bottom <= window.innerHeight
        }))
        await checkGuard(page, true)
    }

    await title.fill('Исправленный вопрос')
    for (let i = 0; i < 6; i++) {
        await add.click()
    }
    await additional.click()
    const last = textField(card, 'Ответ').last()
    await rejectField('data.answers[7].text', last)
    assert.equal(await general.getAttribute('aria-current'), 'page')
    const border = await last.evaluate(node => getComputedStyle(node).borderColor)
    assert.equal(border, 'rgb(172, 52, 52)')
    await last.fill('Новый ответ')
    assert.equal(await alert.count(), 0)
    assert.equal(await card.locator('[aria-invalid="true"]').count(), 0)
    const radio = card.getByRole('radio').first()
    await rejectField('data.answers[0].is_correct', radio)
    await rejectField('data.answers', add)
    const feedback = textField(card, 'Обратная связь при неправильном ответе')
    await rejectField('data.feedback.incorrect', feedback)
    assert.equal(await additional.getAttribute('aria-current'), 'page')
    await feedback.fill('Локальный комментарий')
    await checkCommonFields(card, true)
    for (const [path, label] of [
        ['data.settings.max_attempts', attemptsLabel],
        ['data.settings.time_limit_seconds', timeLabel],
        ['data.hint', 'Подсказка'],
        ['data.feedback.explanation', explanationLabel]
    ]) {
        await general.click()
        await rejectField(path, textField(card, label))
        assert.equal(await additional.getAttribute('aria-current'), 'page')
    }
    await rejectField('title', title)
    assert.equal(await title.inputValue(), 'Исправленный вопрос')
    assert.equal(await last.inputValue(), 'Новый ответ')
    const points = textField(card, 'Баллы')
    await points.fill('0')
    await additional.click()
    await save.click()
    await alert.filter({ hasText: /Укажите баллы/ }).waitFor()
    await checkFocus(points)
    await points.fill('1')
    await changeType(page, 'match_item', /варианты ответов/)
    await button(card, 'Добавить пару').click()
    await button(card, 'Добавить пару').click()
    await additional.click()
    assert.equal(await feedback.inputValue(), 'Локальный комментарий')
    await checkCommonFields(card)
    const right = textField(card, 'Правый элемент').last()
    await rejectField('data.answers[1].right.text', right)

    await changeType(page, 'gap_fill', /варианты ответов/)
    await button(card, 'Добавить допустимый ответ').click()
    const first = card.getByRole('group', { name: 'Ответ 1' })
    const second = card.getByRole('group', { name: 'Ответ 2' })
    await condition(first).selectOption('contains')
    await additional.click()
    await rejectField('data.answers[0].operator', condition(first))
    const allowed = textField(first, 'Допустимый ответ')
    await rejectField('data.answers[0].text', allowed)

    await changeType(page, 'numerical_fill_in_blank', /варианты ответов/)
    await button(card, 'Добавить значение').click()
    await button(card, 'Добавить значение').click()
    await textField(second, deviation).fill('')
    await condition(second).selectOption('range')
    await additional.click()
    await rejectField('data.answers[1].operator', condition(second))
    await rejectField('data.answers[1].value', textField(second, 'От'))
    await rejectField('data.answers[1].upper_bound', textField(second, 'До'))
    await rejectField('data.answers[0].tolerance', textField(first, deviation))
    assert.deepEqual(writes, [])
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkLoadError(browser) {
    const { page, testing, errors } = await openAdmin(browser)
    await testing.click()
    const message = 'Поддерживается только версия 1 документа вопроса'
    await page.route('**/api/admin/questions/q3', route => route.fulfill({
        status: 400,
        json: { error: 'question_unsupported_schema_version', message }
    }))
    await page.getByRole('row', { name: 'Задание 3', exact: true }).dblclick()
    const card = page.getByRole('dialog')
    await card.getByText(message).waitFor()
    assert.equal(await card.locator('form').count(), 0)
    assert.equal(await button(card, 'Сохранить').count(), 0)
    await page.keyboard.press('Escape')
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkCloseDuringLoad(browser) {
    const { page, testing, errors } = await openAdmin(browser)
    await testing.click()
    const path = '**/api/admin/questions/q3'
    const pending = page.waitForRequest(path)
    const gate = Promise.withResolvers()
    await page.route(path, async route => {
        await gate.promise
        await route.fulfill({ json: getRecord(questions[3]) })
    })
    await page.getByRole('row', { name: 'Задание 3', exact: true }).dblclick()
    const loading = await pending
    await page.getByText('Загрузка карточки…').waitFor()
    const aborted = page.waitForEvent('requestfailed', {
        predicate: request => request === loading
    })
    await page.keyboard.press('Escape')
    await button(page, 'Новая запись').click()
    const card = page.getByRole('dialog', { name: 'Новый вопрос' })
    const title = card.getByLabel('Заголовок')
    await title.fill('Другой вопрос')
    gate.resolve()
    await aborted
    assert.equal(await title.inputValue(), 'Другой вопрос')
    await checkGuard(page, true)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkCreateRetry(browser, concurrentEdit) {
    const { page, testing, records, rows, writes, errors } = await openAdmin(browser)
    await testing.click()
    await button(page, 'Новая запись').click()
    const card = page.getByRole('dialog').first()
    const title = textField(card, 'Заголовок')
    const finish = button(card, 'Сохранить и закрыть')
    const keys = []
    await page.route('**/api/admin/questions', route => {
        const request = route.request()
        if (request.method() !== 'POST') {
            return route.fallback()
        }
        keys.push(request.headers()['idempotency-key'])
        if (keys.length === 1) {
            const row = { ...request.postDataJSON(), id: newId }
            rows.unshift(row)
            records.set(newId, getRecord(row))
            return route.fulfill({ status: 201, body: '{"id":' })
        }
        const json = { error: 'question_creation_conflict', id: newId }
        return route.fulfill({ status: 409, json })
    })
    await title.fill('Исходный заголовок')
    await finish.click()
    await card.getByRole('alert').filter({ hasText: /прочитать ответ/ }).waitFor()
    await checkGuard(page, true)
    assert.equal(await title.inputValue(), 'Исходный заголовок')
    await title.fill('Локальные правки')
    if (concurrentEdit) {
        Object.assign(records.get(newId), { revision: 2, title: 'Чужая правка' })
        rows[0].title = 'Чужая правка'
        await finish.click()
        await button(page, 'Вернуться к редактированию').click()
        assert.equal(await title.inputValue(), 'Локальные правки')
        await checkGuard(page, true)
        await finish.click()
        await button(page, 'Загрузить актуальную версию').click()
        await card.getByRole('heading', { name: 'Чужая правка — Вопрос' }).waitFor()
        assert.equal(await title.inputValue(), 'Чужая правка')
        assert.deepEqual(writes, [])
    } else {
        await finish.click()
        await card.getByText(/Вопрос уже создан/).waitFor()
        assert.equal(await title.inputValue(), 'Локальные правки')
        await checkGuard(page, true)
        await finish.click()
        await card.waitFor({ state: 'hidden' })
        assert.equal(writes.length, 1)
        assert.equal(writes[0].method, 'PUT')
        assert.equal(writes[0].body.revision, 1)
        assert.equal(records.get(newId).title, 'Локальные правки')
    }
    assert.equal(keys.length, concurrentEdit ? 3 : 2)
    assert.match(keys[0], /^[a-f\d-]{36}$/)
    assert.equal(new Set(keys).size, 1)
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkNetworkRetry(browser) {
    const { page, card, record, writes, reads, errors } =
        await openActiveQuestion(browser, 0)
    const answer = textField(card.getByRole('group', { name: 'Ответ 2' }), 'Ответ')
    await answer.fill(rawText)
    await textField(card, 'Вопрос').fill('Правка без связи')
    const path = '**/api/admin/questions/' + record.id
    await page.route(path, route => route.abort('failed'), { times: 1 })
    const failed = page.waitForRequest(path)
    await button(card, 'Сохранить и закрыть').click()
    await card.getByRole('alert').filter({ hasText: /связаться с сервером/ }).waitFor()
    await checkGuard(page, true)
    assert.equal(await answer.inputValue(), rawText)
    assert.equal(await textField(card, 'Вопрос').inputValue(), 'Правка без связи')
    assert.equal(writes.length, 0)
    await button(card, 'Сохранить').click()
    await card.getByText('Вопрос сохранён').waitFor()
    assert.deepEqual(writes, [{ method: 'PUT', body: (await failed).postDataJSON() }])
    assert.equal(writes[0].body.data.answers[1].id, record.data.answers[1].id)
    assert.deepEqual(reads, [record.id])
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

function unauthorized(route) {
    return route.fulfill({ status: 401, json: { error: 'unauthorized' } })
}

async function signInAgain(page, id = 'a') {
    await page.getByLabel('Логин', { exact: true }).fill('admin')
    await page.getByLabel('Пароль', { exact: true }).fill('test-password')
    const user = { id, login: 'admin', role: 'admin' }
    await page.route('**/api/auth/login', route => route.fulfill({ json: user }),
        { times: 1 })
    await button(page, 'Войти').click()
    await page.locator('nav[aria-label="Разделы LMS"]').waitFor()
}

async function expireOnFocus(page) {
    await page.route('**/api/auth/me', unauthorized, { times: 1 })
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await button(page, 'Войти').waitFor()
}

async function checkExpiredCreate(browser) {
    const { page, testing, writes, errors } = await openAdmin(browser)
    await testing.click()
    await button(page, 'Новая запись').click()
    const card = page.getByRole('dialog', { name: 'Новый вопрос' })
    const title = textField(card, 'Заголовок')
    await title.fill('Несохранённый вопрос')
    await button(card, 'Дополнительно').click()
    const comment = textField(card, 'Комментарий')
    await comment.fill(adminComment)
    await checkCommonFields(card, true)
    const requests = []
    await page.route('**/api/auth/me', unauthorized, { times: 1 })
    await page.route('**/api/admin/questions', route => {
        if (route.request().method() !== 'POST') {
            return route.fallback()
        }
        requests.push(route.request())
        return requests.length === 1 ? unauthorized(route) : route.fallback()
    })
    const finish = button(card, 'Сохранить и закрыть')
    await finish.click()
    await button(page, 'Войти').waitFor()
    await checkGuard(page, true)
    await signInAgain(page)
    await checkGuard(page, true)
    const current = page.locator('aside [aria-current="page"]')
    assert.equal(await current.textContent(), 'База вопросов')
    assert.equal(await comment.inputValue(), adminComment)
    await checkCommonFields(card)
    await button(card, 'Общие сведения').click()
    assert.equal(await title.inputValue(), 'Несохранённый вопрос')
    assert.equal(requests.length, 1)
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 1)
    assert.equal(requests.length, 2)
    const keys = requests.map(request => request.headers()['idempotency-key'])
    assert.match(keys[0], /^[a-f\d-]{36}$/)
    assert.equal(keys[1], keys[0])
    assert.deepEqual(requests[0].postDataJSON(), writes[0].body)
    assert.equal(writes[0].body.data.hint, hint)
    assert.equal(writes[0].body.data.feedback.explanation, explanation)
    await checkGuard(page, false)
    await expireOnFocus(page)
    await signInAgain(page)
    assert.equal(await page.getByRole('dialog').count(), 0)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkExpiredReload(browser) {
    const { page, card, record, writes, reads, errors } =
        await openActiveQuestion(browser)
    const answer = textField(card, 'Ответ').last()
    await answer.fill('Локальная правка')
    record.revision++
    await button(card, 'Сохранить').click()
    const reload = button(page, 'Загрузить актуальную версию')
    await reload.waitFor()
    await page.route('**/api/auth/me', unauthorized, { times: 1 })
    await page.route('**/api/admin/questions/q6', unauthorized, { times: 1 })
    await reload.click()
    await signInAgain(page)
    assert.equal(await answer.inputValue(), 'Локальная правка')
    await checkGuard(page, true)
    await button(card, 'Сохранить').click()
    await reload.waitFor()
    assert.deepEqual(reads, [record.id])
    assert.equal(writes.length, 2)
    assert.equal(writes[1].body.revision, 1)
    assert.deepEqual(writes[1], writes[0])
    await button(page, 'Вернуться к редактированию').click()
    await page.keyboard.press('Escape')
    await button(page, 'Нет').click()
    await card.waitFor({ state: 'hidden' })
    await expireOnFocus(page)
    await signInAgain(page)
    assert.equal(await card.count(), 0)
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkQuestionOwner(browser) {
    const { page, card, errors } = await openActiveQuestion(browser)
    await textField(card, 'Вопрос').fill('Локальный текст')
    await expireOnFocus(page)
    await signInAgain(page)
    assert.equal(await textField(card, 'Вопрос').inputValue(), 'Локальный текст')
    await expireOnFocus(page)
    // Даже при совпадении логинов у другой учётной записи нет черновика.
    await signInAgain(page, 'b')
    assert.equal(await card.count(), 0)
    await checkGuard(page, false)
    await expireOnFocus(page)
    await signInAgain(page)
    assert.equal(await card.count(), 0)
    // Проверка при возврате фокуса может сразу вернуть другую учётную запись.
    await button(page, 'Тестирование').click()
    await button(page, 'Новая запись').click()
    await textField(card, 'Заголовок').fill('Новый черновик')
    const user = { id: 'b', login: 'other', role: 'admin' }
    await page.route('**/api/auth/me', route => route.fulfill({ json: user }),
        { times: 1 })
    await page.evaluate(() => window.dispatchEvent(new Event('focus')))
    await page.locator('nav [aria-label="other"]').waitFor()
    assert.equal(await card.count(), 0)
    await checkGuard(page, false)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkIncompleteDrafts(browser) {
    const { page, testing, records, rows, writes, errors } = await openAdmin(browser)
    const answers = ['Москва', 'Казань'].map(text => ({
        id: crypto.randomUUID(), text
    }))
    const card = page.getByRole('dialog')
    const status = card.getByRole('combobox', { name: 'Статус' })
    const finish = button(card, 'Сохранить и закрыть')
    const single = answers.map(answer => ({ ...answer, is_correct: true }))
    const ranked = answers.map(answer => ({ ...answer, correct_order: 0 }))
    for (const [index, variants] of [[6, single], [5, ranked]]) {
        rows[index] = { ...rows[index], status: 'draft' }
        const record = getRecord(rows[index])
        record.content = 'Города России'
        record.answers_count = variants.length
        record.data.answers = variants
        records.set(record.id, record)
    }
    await testing.click()
    await page.getByRole('row', { name: rows[6].title, exact: true }).dblclick()
    const warning = card.getByRole('alert').filter({ hasText: /варианты 1, 2/ })
    const radios = card.getByRole('radio')
    await warning.waitFor()
    assert.equal(await card.locator('input:checked').count(), 0)
    await checkGuard(page, false)
    await textField(card, 'Код').fill('001')
    await button(card, 'Сохранить').click()
    await card.getByText('Вопрос сохранён').waitFor()
    assert.deepEqual(writes[0].body.data.answers, single)
    await warning.waitFor()
    await radios.last().check()
    await warning.waitFor({ state: 'hidden' })
    await status.selectOption('active')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(writes[1].body.data.answers, [
        { ...single[0], is_correct: false }, single[1]
    ])
    await page.getByRole('row', { name: rows[5].title, exact: true }).dblclick()
    await status.selectOption('active')
    await finish.click()
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(writes[2].body.data.answers, [
        { ...ranked[0], correct_order: 1 }, { ...ranked[1], correct_order: 2 }
    ])
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkLongHeading(browser) {
    const viewport = { width: 375, height: 667 }
    const { page, testing, errors } = await openAdmin(browser, { viewport })
    await testing.click()
    await button(page, 'Новая запись').click()
    const card = page.getByRole('dialog')
    const title = 'Подробный заголовок '.repeat(160) + 'конец'
    await textField(card, 'Заголовок').fill(title)
    await button(card, 'Сохранить').click()
    await card.getByText('Вопрос сохранён').waitFor()
    const heading = card.getByRole('heading', { level: 1 })
    assert.equal(await heading.textContent(), title + ' — Вопрос')
    const height = await heading.evaluate(el => {
        el.scrollTop = el.scrollHeight
        return { visible: el.clientHeight, scrolled: el.scrollTop }
    })
    assert.ok(height.scrolled > 0)
    assert.ok(height.visible <= Math.ceil(viewport.height / 4))
    const content = textField(card, 'Вопрос')
    await content.click()
    await checkFocus(content)
    await content.fill('После сохранения форма остаётся доступной')
    await button(card, 'Сохранить и закрыть').click()
    await card.waitFor({ state: 'hidden' })
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkTouch(browser) {
    const options = { hasTouch: true, viewport: { width: 375, height: 812 } }
    const admin = await openAdmin(browser, options, () => {
        Object.defineProperty(crypto, 'randomUUID', { value: undefined })
    })
    const { page, testing, errors, writes } = admin
    assert.equal(await page.evaluate(() => typeof crypto.randomUUID), 'undefined')
    await testing.tap()
    const first = page.getByRole('row', { name: longTitle, exact: true })
    await first.waitFor()
    await checkColumns(page)
    const width = await page.evaluate(() => document.documentElement.scrollWidth)
    assert.ok(width <= options.viewport.width)
    const open = page.getByRole('button', { name: 'Открыть выбранную запись' })
    assert.equal(await open.count(), 0)
    await first.tap()
    assert.equal(await first.getAttribute('aria-selected'), 'true')
    await open.tap()
    const name = longTitle + ' — Вопрос'
    const card = page.getByRole('dialog', { name, exact: true })
    const heading = card.getByRole('heading', { name, exact: true })
    await heading.waitFor()
    assert.ok(await heading.evaluate(el =>
        el.scrollWidth <= el.clientWidth && el.scrollHeight <= el.clientHeight
    ))
    await button(card, 'Закрыть карточку').tap()
    await button(page, 'Новая запись').tap()
    const draft = page.getByRole('dialog', { name: 'Новый вопрос' })
    await textField(draft, 'Заголовок').fill('Пары')
    await draft.getByRole('combobox', { name: 'Тип' }).selectOption('match_item')
    const add = button(draft, 'Добавить пару')
    const pair = draft.getByRole('group', { name: 'Ответ 1', exact: true })
    const left = textField(pair, 'Левый элемент')
    const right = textField(pair, 'Правый элемент')
    await add.tap()
    await checkFocus(left)
    await left.fill('Москва')
    await right.fill('Россия')
    const box = await left.boundingBox()
    assert.ok((await right.boundingBox()).y >= box.y + box.height)
    await add.tap()
    await button(pair, 'Переместить вниз').tap()
    const moved = draft.getByRole('group', { name: 'Ответ 2', exact: true })
    await checkFocus(textField(moved, 'Левый элемент'))
    assert.equal(await left.inputValue(), '')
    await button(pair, 'Удалить ответ').tap()
    await checkFocus(left)
    assert.equal(await left.inputValue(), 'Москва')
    assert.ok(await draft.evaluate(el => el.scrollWidth <= el.clientWidth))
    assert.ok(await pair.evaluate(el => el.scrollWidth <= el.clientWidth))
    await button(draft, 'Дополнительно').tap()
    const attempts = await textField(draft, attemptsLabel).boundingBox()
    const time = await textField(draft, timeLabel).boundingBox()
    assert.ok(time.y >= attempts.y + attempts.height)
    await checkCommonFields(draft, true)
    assert.ok(await draft.evaluate(el => el.scrollWidth <= el.clientWidth))
    await button(draft, 'Сохранить и закрыть').tap()
    await draft.waitFor({ state: 'hidden' })
    assert.equal(writes.length, 1)
    const { answers } = writes[0].body.data
    assert.equal(answers.length, 1)
    checkAnswerIds('match_item', answers)
    assert.equal(answers[0].right.text, 'Россия')
    assert.deepEqual(errors, [])
    await page.close()
}

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
    await checkExpiredCreate(browser)
    await checkExpiredReload(browser)
    await checkQuestionOwner(browser)
    console.log('PASS Firefox: восстановление правок после истечения сессии')
    await checkDesktop(browser)
    await checkTouch(browser)
    await checkLongHeading(browser)
    console.log('PASS Firefox: фокус, сенсорное управление и UUID без randomUUID')
    await checkQuestionCard(browser)
    await checkIncompleteDrafts(browser)
    console.log('PASS Firefox: активация неполных черновиков выбора и ранжирования')
    await checkCreateRetry(browser, false)
    await checkCreateRetry(browser, true)
    await checkNetworkRetry(browser)
    console.log('PASS Firefox: повторная отправка после обрыва связи')
    await checkUsage(browser)
    await checkNestedTest(browser)
    console.log('PASS Firefox: связанные тесты и актуальные баллы')
    await checkStatusChanges(browser)
    console.log('PASS Firefox: отмена и повторное подтверждение статуса')
    await checkRevisionConflict(browser)
    console.log('PASS Firefox: конфликт редакций и защита черновика')
    await checkAttemptSettings(browser)
    console.log('PASS Firefox: попытки, время и запись обеих вкладок через Esc')
    await checkFieldErrors(browser)
    console.log('PASS Firefox: раздел, сообщение, фокус и выделение поля')
    await checkTypeChanges(browser)
    console.log('PASS Firefox: смена типа, подтверждение и отмена')
    await checkTextConditions(browser)
    await checkNumericConditions(browser)
    console.log('PASS Firefox: условия ответов, отмена, клавиатура и узкий экран')
    for (const [type, title] of questionTypes) {
        await checkAnswerEditor(browser, type, title)
        console.log('PASS Firefox: создание, правка, активация и архив «' + title + '»')
    }
    await checkLoadError(browser)
    await checkCloseDuringLoad(browser)
    console.log('PASS Firefox: создание, сохранение, автор и защита карточки')
    console.log('PASS Firefox: база вопросов, поиск, подгрузка и управление')
} finally {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
