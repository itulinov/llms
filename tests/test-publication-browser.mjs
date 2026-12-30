import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { newQuestion } from '../admin/src/Questions/helpers.js'
import { getTestQuestions } from '../admin/src/Tests/helpers.js'
import { server } from './admin-browser-server.mjs'
import {
    history,
    mixedVersionDetails,
    preview,
    publication,
    publishedTest,
    restoredVersion,
    savedTest,
    versionDetails,
    versionPage
} from './test-publication-fixtures.mjs'

const user = { id: crypto.randomUUID(), login: 'admin', role: 'admin' }
const root = '/api/admin/tests'
const save = 'Сохранить и продолжить'
const version = 'Версия 1 от 29.12.2026'

function button(scope, name) {
    return scope.getByRole('button', { name, exact: true })
}

function field(card, name) {
    return card.getByRole('textbox', { name, exact: true })
}

function dialog(page, name) {
    return page.getByRole('dialog', { name, exact: true })
}

async function focused(control) {
    await control.waitFor()
    assert.ok(await control.evaluate(node => node === document.activeElement))
}

async function serve(route, context) {
    const { record, calls, errors } = context
    const request = route.request()
    const { pathname, searchParams } = new URL(request.url())
    const method = request.method()
    if (pathname === '/api/auth/me') {
        return route.fulfill({ json: user })
    }
    const empty = ['/api/admin/collaborators', '/api/admin/questions']
    if (empty.includes(pathname)) {
        return route.fulfill({ json: { items: [], total: 0 } })
    }
    if (pathname === root && method === 'GET') {
        context.lists++
        return route.fulfill({ json: { items: [record], total: 1 } })
    }
    if (pathname === root + '/question-options') {
        const questions = getTestQuestions(record)
        const items = Object.values(questions)
        return route.fulfill({ json: { items, total: items.length } })
    }
    const path = root + '/' + record.id
    if (pathname === path && method === 'GET') {
        return route.fulfill({ json: record })
    }
    if (pathname === path + '/versions' && method === 'GET') {
        const offset = Number(searchParams.get('offset'))
        const limit = Number(searchParams.get('limit'))
        context.reads.push([offset, limit])
        const json = versionPage(record, context.rows, offset, limit)
        return route.fulfill({ json })
    }
    if (pathname.startsWith(path + '/versions/') && method === 'GET') {
        const row = context.rows.find(item => {
            return pathname.endsWith('/' + item.version)
        })
        const json = versionDetails(savedTest(), row)
        json.name = 'Историческое название'
        return route.fulfill({ json })
    }
    const body = request.postDataJSON()
    const key = request.headers()['idempotency-key']
    calls.push({ pathname, method, body, key })
    if (context.next) {
        const next = context.next
        context.next = null
        return next(route)
    }
    if (pathname === path && method === 'PUT') {
        const revision = record.revision + 1
        const { sections, ...fields } = body
        Object.assign(record, fields, { revision })
        return route.fulfill({ json: record })
    }
    if (pathname === root && method === 'POST') {
        const item = body.sections[0].items[0]
        const original = record.sections[0].items[0]
        body.sections[0].items[0] = { ...original, ...item }
        const id = crypto.randomUUID()
        context.record = {
            ...record, ...body, id, revision: 3, sections_count: 1,
            questions_count: 1, selected_questions_count: 1
        }
        return route.fulfill({ status: 201, json: context.record })
    }
    if (pathname === path + '/publish') {
        const number = (record.published_version ?? 0) + 1
        const json = publication(record, number)
        addVersion(context, json)
        return route.fulfill({ status: 201, json })
    }
    const restore = context.rows.find(row =>
        pathname === path + '/versions/' + row.version + '/restore')
    if (restore && method === 'POST') {
        const number = record.published_version + 1
        const json = restoredVersion(record, restore, number)
        addVersion(context, json, restore.version)
        context.record.has_unpublished_changes = true
        context.record.has_changed_questions = true
        context.record.changed_questions_count = 2
        context.record.has_archived_questions = true
        return route.fulfill({ status: 201, json })
    }
    if (pathname === path + '/preview') {
        if (body.action === 'close') {
            return route.fulfill({ status: 204 })
        }
        return route.fulfill({ json: preview(record) })
    }
    errors.push(method + ' ' + pathname)
    return route.fulfill({ status: 404 })
}

function addVersion(context, json, source = null) {
    if (context.rows.length) {
        context.rows[0].is_latest = false
    }
    const row = { ...json, restored_from_version: source, is_latest: true }
    context.rows.unshift(row)
    context.record = publishedTest(context.record, json.version)
}

async function open(browser, fresh = false, count = 0) {
    const page = await browser.newPage({ timezoneId: 'Europe/Moscow' })
    page.setDefaultTimeout(5000)
    const card = page.locator('dialog[open]').first()
    const record = count ? publishedTest(savedTest(), count) : savedTest()
    const rows = history(record, count)
    const errors = []
    const context = {
        page, card, record, rows, errors, reads: [], calls: [], lists: 0
    }
    page.on('pageerror', error => errors.push(error.message))
    await page.route('**/api/**', route => serve(route, context))
    await page.goto('http://127.0.0.1:' + server.address().port)
    await button(page, 'Тестирование').click()
    await button(page, 'Тесты').click()
    const row = page.getByRole('row', { name: record.name, exact: true })
    await row.waitFor()
    if (fresh) {
        await button(page, 'Новая запись').click()
    } else {
        await row.dblclick()
    }
    await field(card, 'Название').waitFor()
    context.publish = button(card.locator('header').first(), 'Опубликовать')
    context.start = button(card, 'Предпросмотр')
    return context
}

async function close(context) {
    assert.deepEqual(context.errors, [])
    await context.page.close()
}

async function confirm(page, number = 1) {
    const prompt = dialog(page, 'Опубликовать версию ' + number + '?')
    await button(prompt, 'Опубликовать').click()
}

async function checkPublishing(browser) {
    const context = await open(browser)
    const { card, page, publish, calls } = context
    const name = field(card, 'Название')
    await name.fill('Контрольный тест')
    await publish.click()
    const prompt = dialog(page, 'Сохранить изменения перед публикацией?')
    await button(prompt, 'Отмена').click()
    await focused(publish)
    assert.equal(await name.inputValue(), 'Контрольный тест')
    assert.deepEqual(calls, [])
    const description = button(card, 'Описание')
    await description.click()
    await field(card, 'Описание теста').fill('Новая программа')
    await publish.click()
    await button(prompt, save).click()
    const release = dialog(page, 'Опубликовать версию 1?')
    await release.getByText(/Контрольный тест.*редакция 7/).waitFor()
    assert.equal(calls.length, 1)
    assert.equal(calls[0].body.data.description, 'Новая программа')
    await page.keyboard.press('Escape')
    await focused(publish)
    assert.equal(await description.getAttribute('aria-current'), 'page')
    assert.equal(calls.length, 1)
    await page.setViewportSize({ width: 1100, height: 420 })
    const position = await card.evaluate(node => {
        node.scrollTop = 100
        return node.scrollTop
    })
    assert.ok(position > 0)
    await publish.click()
    await confirm(page)
    await card.getByText('Опубликована версия 1').waitFor()
    await focused(publish)
    assert.equal(await card.evaluate(node => node.scrollTop), position)
    assert.equal(calls.length, 2)
    assert.equal(calls[1].body.revision, 7)
    assert.equal(calls[1].body.expected_published_version, null)
    assert.equal(calls[1].body.question_revisions.length, 3)
    assert.equal(await description.getAttribute('aria-current'), 'page')
    await button(card, 'Общие сведения').click()
    await card.getByText(version).waitFor()
    await card.getByText(/соответствует последней публикации/).waitFor()
    await publish.click()
    const second = dialog(page, 'Опубликовать версию 2?')
    await second.getByText(/Изменений с последней публикации нет/).waitFor()
    await button(second, 'Отмена').click()
    await focused(publish)
    await button(card, 'Закрыть карточку').click()
    await card.waitFor({ state: 'hidden' })
    const row = page.getByRole('row', { name: 'Контрольный тест' })
    await row.getByText(version).waitFor()
    assert.ok(context.lists >= 3)
    await close(context)
}

async function checkNewPreview(browser) {
    const context = await open(browser, true)
    const { card, page, calls, start } = context
    await page.setViewportSize({ width: 360, height: 640 })
    await field(card, 'Название').fill('Пробный запуск')
    await button(card, 'Шкалы').click()
    await field(card, 'Проходной балл (%)').fill('0')
    const structure = button(card, 'Структура теста')
    await structure.click()
    await button(card, '+ Добавить вопросы').click()
    const picker = dialog(page, 'Выбор вопросов')
    await picker.getByRole('checkbox').first().check()
    await button(picker, 'Добавить').click()
    await start.click()
    const prompt = dialog(page, 'Сохранить изменения перед предпросмотром?')
    await prompt.waitFor()
    await page.keyboard.press('Escape')
    await focused(start)
    assert.equal(calls.length, 0)
    await button(card, 'Сложение').waitFor()
    await start.click()
    await button(prompt, save).click()
    const view = dialog(page, 'Предпросмотр «Пробный запуск»')
    await button(view, 'Начать').waitFor()
    assert.equal(calls.length, 1)
    await button(view, 'Начать').click()
    await view.getByText('Сколько будет два плюс два?').waitFor()
    assert.equal(calls.length, 2)
    assert.equal(calls[0].pathname, root)
    assert.equal(calls[1].pathname, root + '/' + context.record.id + '/preview')
    assert.equal(calls[1].body.action, 'start')
    assert.equal(calls[1].body.revision, 3)
    assert.equal(calls[1].body.question_revisions.length, 1)
    await button(view, 'Закрыть').click()
    const confirm = dialog(page, 'Закрыть предпросмотр?')
    await button(confirm, 'Закрыть').click()
    await card.locator('header button:focus').waitFor()
    await focused(start)
    assert.equal(await card.getByRole('alert').count(), 0)
    assert.deepEqual(calls[2].body, {
        action: 'close', preview_id: 'temporary-preview', state_version: 1
    })
    assert.equal(await structure.getAttribute('aria-current'), 'page')
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    await close(context)
}

async function checkFailures(browser) {
    const context = await open(browser)
    const { card, page, record, start, publish, calls } = context
    const name = field(card, 'Название')
    await name.fill('  ')
    await button(card, 'Шкалы').click()
    await start.click()
    await button(page, save).click()
    await card.getByRole('alert').filter({ hasText: /Заполните/ }).waitFor()
    await focused(name)
    assert.equal(calls.length, 0)
    await name.fill('Исправленный тест')
    context.next = route => route.fulfill({
        status: 409, json: { error: 'test_revision_conflict' }
    })
    await publish.click()
    await button(page, save).click()
    await button(page, 'Вернуться к редактированию').click()
    assert.equal(await name.inputValue(), 'Исправленный тест')
    assert.equal(calls.length, 1)
    const item = record.sections[1].items[1]
    item.question_revision++
    item.question_title = 'Новая формулировка'
    await start.click()
    await button(page, save).click()
    await card.getByText(/Изменились вопросы.*Новая формулировка/).waitFor()
    assert.equal(calls.length, 2)
    await focused(start)
    const path = 'sections[1].items[1].question.data.answers'
    const problem = { field: path, message: 'Проверьте варианты' }
    context.next = route => route.fulfill({ status: 400, json: problem })
    await start.click()
    await button(page, 'Начать').click()
    const alert = card.getByRole('alert')
    await alert.filter({ hasText: problem.message }).waitFor()
    assert.equal(calls[2].body.question_revisions[2].revision, 3)
    const link = button(card, item.question_title)
    await focused(link)
    assert.equal(await link.getAttribute('aria-invalid'), 'true')
    assert.equal(await link.getAttribute('aria-describedby'),
        await alert.getAttribute('id'))
    await button(card, 'Описание').click()
    item.question_revision++
    item.question_title = 'Правка в банке'
    const changed = {
        question_id: item.question_id, title: item.question_title, revision: 4
    }
    const conflict = {
        error: 'test_question_revision_conflict', field: 'question_revisions',
        question_id: item.question_id, changed_questions: [changed]
    }
    context.next = route => route.fulfill({ status: 409, json: conflict })
    await publish.click()
    await confirm(page)
    await alert.filter({ hasText: /Правка в банке/ }).waitFor()
    await focused(button(card, item.question_title))
    assert.equal(calls.length, 4)
    assert.equal(await card.locator('[aria-current=page]').innerText(),
        'Структура теста')
    await close(context)
}

async function checkRetry(browser) {
    const context = await open(browser)
    const { page, publish, card, calls, record } = context
    context.next = route => route.abort()
    await publish.click()
    await confirm(page)
    await card.getByRole('alert').filter({ hasText: /связаться/ }).waitFor()
    await focused(publish)
    const sent = Promise.withResolvers()
    const gate = Promise.withResolvers()
    context.next = async route => {
        sent.resolve()
        await gate.promise
        context.record = publishedTest(record)
        return route.fulfill({ status: 201, json: publication(record) })
    }
    await publish.click()
    await confirm(page)
    await sent.promise
    try {
        assert.equal(calls[1].key, calls[0].key)
        assert.deepEqual(calls[1].body, calls[0].body)
        assert.ok(await publish.isDisabled())
        assert.ok(await context.start.isDisabled())
        await card.locator('form').evaluate(form => form.requestSubmit())
        await page.keyboard.press('Escape')
        assert.ok(await card.isVisible())
    } finally {
        gate.resolve()
    }
    await card.getByText('Опубликована версия 1').waitFor()
    assert.equal(calls.length, 2)
    context.record = publishedTest(record, 2)
    const conflict = {
        error: 'test_published_version_conflict',
        field: 'expected_published_version',
        message: 'Последняя публикация изменилась'
    }
    context.next = route => route.fulfill({ status: 409, json: conflict })
    await publish.click()
    await confirm(page, 2)
    await card.getByText('Версия 2 от 29.12.2026').waitFor()
    await card.getByRole('alert').filter({ hasText: conflict.message }).waitFor()
    assert.notEqual(calls[2].key, calls[1].key)
    await publish.click()
    await confirm(page, 3)
    await card.getByText('Опубликована версия 3').waitFor()
    assert.equal(calls[3].body.expected_published_version, 2)
    await close(context)
}

function versionTable(card) {
    return card.getByRole('table', { name: 'История публикаций' })
}

function versionRow(card, number) {
    const title = new RegExp('^' + number + '$')
    const has = card.page().locator('strong', { hasText: title })
    return versionTable(card).locator('tbody tr').filter({ has })
}

async function checkEmptyHistory(browser) {
    const context = await open(browser)
    const { card, page, publish, reads } = context
    assert.deepEqual(reads, [])
    const gate = Promise.withResolvers()
    await page.route('**/versions?*', async route => {
        await gate.promise
        await route.fulfill({ status: 500, json: { message: 'Ошибка истории' } })
    }, { times: 1 })
    await button(card, 'Публикации').click()
    const empty = card.getByText('Тест ещё не публиковался')
    try {
        await card.getByText('Загрузка…').waitFor()
        assert.ok(!await empty.isVisible())
    } finally {
        gate.resolve()
    }
    await card.getByRole('alert').filter({ hasText: 'Ошибка истории' }).waitFor()
    assert.ok(!await empty.isVisible())
    await button(card, 'Повторить').click()
    await empty.waitFor()
    assert.deepEqual(reads, [[0, 50]])
    await publish.click()
    await confirm(page)
    const latest = versionRow(card, 1)
    await latest.waitFor()
    assert.equal(await latest.getAttribute('aria-current'), 'true')
    assert.ok(!await empty.isVisible())
    assert.equal(await button(latest, 'Восстановить').count(), 0)
    assert.deepEqual(reads, [[0, 50], [0, 50]])
    await close(context)
}

async function checkHistory(browser) {
    const context = await open(browser, false, 53)
    const { page, card, calls, reads } = context
    await button(card, 'Публикации').click()
    const table = versionTable(card)
    await table.waitFor()
    assert.deepEqual(await table.getByRole('columnheader').allTextContents(), [
        'Версия', 'Дата публикации', 'Автор', 'Редакция теста',
        'Восстановлена из версии', 'Действия'
    ])
    const rows = table.locator('tbody tr')
    assert.equal(await rows.count(), 50)
    const latest = rows.first()
    assert.equal(await latest.getAttribute('aria-current'), 'true')
    await latest.getByText('29.12.2026, 13:00').waitFor()
    assert.equal(await button(latest, 'Восстановить').count(), 0)
    assert.equal(await button(table, 'Восстановить').count(), 49)
    const scroll = card.locator('[data-page=publications] [data-list-scroll]')
    await scroll.evaluate(node => { node.scrollTop = node.scrollHeight })
    const view = button(versionRow(card, 1), 'Просмотр')
    await view.waitFor()
    assert.deepEqual(reads, [[0, 50], [50, 50]])
    assert.equal(await rows.count(), 53)
    await page.route('**/versions/1', route => route.fulfill({
        status: 400, json: { message: 'Повреждён снимок' }
    }), { times: 1 })
    await view.click()
    const details = dialog(page, 'Версия 1')
    await details.getByRole('alert').filter({ hasText: 'Повреждён' }).waitFor()
    await button(details, 'Повторить').click()
    await details.getByText('Историческое название').waitFor()
    const height = await details.evaluate(node => {
        const content = node.querySelector('article').parentElement
        return node.clientHeight - content.clientHeight
    })
    assert.ok(height <= 60, 'Область просмотра заполняет диалог под заголовком')
    await details.getByText('Задание — Сложение').waitFor()
    await details.getByText('Цифровой ввод').waitFor()
    await details.getByText('2,5001').waitFor()
    await details.getByText('Настройки прохождения и описание').click()
    await details.getByText('Выполните задания без калькулятора.').waitFor()
    assert.equal(await details.locator('input, textarea, select').count(), 0)
    assert.equal(await details.getByRole('button').count(), 1)
    await page.keyboard.press('Escape')
    await details.waitFor({ state: 'hidden' })
    await focused(view)
    const gate = Promise.withResolvers()
    await page.route('**/versions/1', async route => {
        await gate.promise
        await route.fallback()
    }, { times: 1 })
    try {
        await view.click()
        await details.getByText('Загрузка версии…').waitFor()
        await button(details, 'Закрыть версию').click()
        await focused(view)
        await button(versionRow(card, 2), 'Просмотр').click()
    } finally {
        gate.resolve()
    }
    const second = dialog(page, 'Версия 2')
    await second.getByText('Историческое название').waitFor()
    await page.setViewportSize({ width: 360, height: 640 })
    assert.ok(await second.evaluate(node => node.scrollWidth <= node.clientWidth))
    await page.keyboard.press('Escape')
    await second.waitFor({ state: 'hidden' })
    assert.ok(await scroll.evaluate(node => node.scrollWidth <= node.clientWidth))
    assert.ok(await card.evaluate(node => node.scrollWidth <= node.clientWidth))
    assert.deepEqual(calls, [])
    await close(context)
}

async function metrics(list) {
    return list.evaluate(node => {
        const fields = Array.from(node.querySelectorAll('dt'), label => {
            return [label.textContent, label.nextElementSibling.textContent]
        })
        return Object.fromEntries(fields)
    })
}

async function checkExtendedHistory(browser) {
    const context = await open(browser, false, 3)
    const { page, card, calls, rows } = context
    await button(card, 'Прохождение').click()
    const limit = field(card, 'Количество попыток')
    await limit.fill('9')
    await button(card, 'Публикации').click()
    const reads = []
    let corrupted = true
    await page.route('**/versions/*', route => {
        const number = Number(route.request().url().split('/').at(-1))
        const row = rows.find(item => item.version === number)
        reads.push(number)
        const extended = (row.restored_from_version ?? number) === 1
        const details = mixedVersionDetails(row, extended)
        if (corrupted) {
            details.sections[0].items[0].correct_answers = ['Закрытый эталон']
            corrupted = false
        }
        if (extended) {
            details.passing_points = JSON.rawJSON('99999999999999.9999')
        }
        const body = JSON.stringify(details)
        return route.fulfill({ contentType: 'application/json', body })
    })
    const mixed = dialog(page, 'Версия 2')
    await button(versionRow(card, 2), 'Просмотр').click()
    await mixed.getByRole('alert').waitFor()
    assert.equal(await mixed.locator('article').count(), 0)
    assert.doesNotMatch(await mixed.innerText(), /Закрытый эталон/)
    await button(mixed, 'Повторить').click()
    await mixed.locator('summary').click()
    const old = await metrics(mixed.locator('details dl'))
    assert.equal(old['Попыток прохождения'], '1')
    assert.equal(old['Засчитываемый результат'], 'Лучшая попытка')
    const items = mixed.locator('li dl')
    assert.equal((await metrics(items.first()))['Попыток ответа'], '1')
    assert.equal((await metrics(items.nth(1)))['Попыток ответа'], '7')
    await page.keyboard.press('Escape')

    async function inspect(number) {
        const view = button(versionRow(card, number), 'Просмотр')
        await view.click()
        const details = dialog(page, 'Версия ' + number)
        await details.locator('summary').click()
        const summary = await metrics(details.locator('article > dl'))
        assert.equal(summary['Проходной балл'], '99999999999999,9999 балла')
        const settings = await metrics(details.locator('details dl'))
        assert.equal(settings['Попыток прохождения'], '4')
        assert.equal(settings['Засчитываемый результат'], 'Последняя попытка')
        assert.equal(settings['Улучшение результата'], 'Да')
        assert.equal(settings['Интервал между попытками'], '90 с')
        assert.equal(settings['Повторная выборка вопросов'], 'Нет')
        assert.equal(settings['Карта вопросов'], 'Видна')
        const sections = details.locator('section > dl')
        const inherited = await metrics(sections.first())
        assert.equal(inherited['Карта вопросов'], 'Видна (как в тесте)')
        const practice = await metrics(sections.last())
        assert.equal(practice['Карта вопросов'], 'Скрыта')
        assert.equal(practice['Проходной балл'], '0 баллов')
        const numeric = await metrics(details.locator('li dl').nth(1))
        assert.equal(numeric['Попыток ответа'], '2')
        assert.equal(numeric['Источник лимита'], 'Тест (в банке — 7)')
        assert.doesNotMatch(await details.innerText(), /Закрытый эталон/)
        await page.setViewportSize({ width: 360, height: 640 })
        const article = details.locator('article')
        const fits = await article.evaluate(node => {
            return node.scrollWidth <= node.clientWidth
        })
        assert.ok(fits)
        await page.setViewportSize({ width: 1280, height: 720 })
        await page.keyboard.press('Escape')
        await focused(view)
    }
    await inspect(1)
    assert.deepEqual(calls, [])
    const restore = button(versionRow(card, 1), 'Восстановить')
    const prompt = dialog(page, 'Восстановить версию 1?')
    context.next = route => route.abort()
    await restore.click()
    await button(prompt, 'Восстановить').click()
    await card.getByRole('alert').filter({ hasText: /связаться/ }).waitFor()
    await restore.click()
    await button(prompt, 'Восстановить').click()
    await inspect(4)
    assert.deepEqual(reads, [2, 2, 1, 4])
    assert.deepEqual(calls.map(call => call.method), ['POST', 'POST'])
    assert.match(calls[0].pathname, /\/versions\/1\/restore$/)
    assert.ok(calls[0].key)
    assert.deepEqual(calls[1], calls[0])
    await button(card, 'Прохождение').click()
    assert.equal(await limit.inputValue(), '9')
    await close(context)
}

async function checkHistoryChange(browser) {
    const context = await open(browser, false, 53)
    const { card, record, reads } = context
    await button(card, 'Публикации').click()
    const table = versionTable(card)
    await versionRow(card, 53).waitFor()
    addVersion(context, publication(record, 54))
    await table.evaluate(node => {
        node.parentElement.scrollTop = node.scrollHeight
    })
    await versionRow(card, 54).waitFor()
    await versionRow(card, 1).waitFor()
    assert.deepEqual(reads, [[0, 50], [50, 50], [0, 50], [50, 50]])
    const numbers = await table.locator('tbody strong').allTextContents()
    assert.deepEqual(numbers, context.rows.map(row => String(row.version)))
    assert.equal(await table.locator('[aria-current=true]').count(), 1)
    await button(card, 'Общие сведения').click()
    await card.getByText('Версия 54 от 29.12.2026').waitFor()
    await close(context)
}

async function checkRestorePageBoundary(browser) {
    const context = await open(browser, false, 50)
    const { card, page, reads } = context
    await button(card, 'Публикации').click()
    const restore = button(versionRow(card, 1), 'Восстановить')
    await restore.click()
    const prompt = dialog(page, 'Восстановить версию 1?')
    await button(prompt, 'Восстановить').click()
    await versionRow(card, 51).waitFor()
    await focused(restore)
    assert.deepEqual(reads, [[0, 50], [0, 50], [50, 50]])
    await close(context)
}

async function checkRestore(browser) {
    const context = await open(browser, false, 3)
    const { page, card, calls, record, reads } = context
    const name = field(card, 'Название')
    await name.fill('Мой черновик')
    await button(card, 'Описание').click()
    await field(card, 'Описание теста').fill('Локальное описание')
    const tab = button(card, 'Публикации')
    await tab.click()
    const restore = button(versionRow(card, 1), 'Восстановить')
    await restore.click()
    const prompt = dialog(page, 'Восстановить версию 1?')
    await prompt.getByText(/версия 4 на основе версии 1/).waitFor()
    await button(prompt, 'Отмена').click()
    await focused(restore)
    assert.equal(calls.length, 0)
    await restore.click()
    const initialRevision = record.revision
    record.revision++
    record.name = 'Внешняя правка'
    await button(prompt, 'Восстановить').click()
    const notice = card.getByRole('status')
    const warning = /Создана версия 4.*изменён другим администратором/
    await notice.filter({ hasText: warning }).waitFor()
    const latest = versionRow(card, 4)
    await latest.waitFor()
    await focused(restore)
    assert.equal(await latest.getAttribute('aria-current'), 'true')
    assert.equal(await latest.locator('td').nth(4).textContent(), '1')
    assert.equal(await latest.locator('td').nth(3).textContent(), '2')
    const summary = card.locator('dl[aria-label="Сведения о публикации"]')
    assert.deepEqual(await summary.locator('dd').allTextContents(), [
        '4', '29.12.2026, 13:00', 'admin', 'Есть неопубликованные изменения',
        '2', 'Есть'
    ])
    assert.deepEqual(reads, [[0, 50], [0, 50]])
    assert.equal(calls.length, 1)
    assert.equal(calls[0].method, 'POST')
    assert.match(calls[0].pathname, /\/versions\/1\/restore$/)
    assert.deepEqual(calls[0].body, { expected_published_version: 3 })
    assert.equal(await tab.getAttribute('aria-current'), 'page')
    await button(card, 'Описание').click()
    const description = field(card, 'Описание теста')
    assert.equal(await description.inputValue(), 'Локальное описание')
    await button(card, 'Общие сведения').click()
    await card.getByText('Версия 4 от 29.12.2026').waitFor()
    assert.equal(await name.inputValue(), 'Мой черновик')
    context.next = route => route.fulfill({
        status: 409, json: { error: 'test_revision_conflict' }
    })
    await button(card, 'Сохранить').click()
    await button(page, 'Вернуться к редактированию').click()
    assert.equal(calls[1].body.revision, initialRevision)
    assert.equal(await name.inputValue(), 'Мой черновик')
    assert.ok(context.lists >= 2)
    await close(context)
}

async function checkRestoreConflict(browser) {
    const context = await open(browser, false, 3)
    const { card, page, calls, record } = context
    await field(card, 'Название').fill('Не потерять')
    await button(card, 'Публикации').click()
    const restore = button(versionRow(card, 2), 'Восстановить')
    await restore.click()
    const prompt = dialog(page, 'Восстановить версию 2?')
    addVersion(context, publication(record, 4))
    context.next = route => route.fulfill({
        status: 409, json: {
            error: 'test_published_version_conflict',
            field: 'expected_published_version',
            message: 'Последняя публикация изменилась'
        }
    })
    await button(prompt, 'Восстановить').click()
    const alert = card.getByRole('alert')
    await alert.filter({ hasText: /публикация изменилась/ }).waitFor()
    await versionRow(card, 4).waitFor()
    assert.equal(calls.length, 1)
    await restore.click()
    await prompt.getByText(/версия 5 на основе версии 2/).waitFor()
    await button(prompt, 'Восстановить').click()
    await versionRow(card, 5).waitFor()
    assert.equal(calls.length, 2)
    assert.notEqual(calls[0].key, calls[1].key)
    assert.equal(calls[1].body.expected_published_version, 4)
    await button(card, 'Общие сведения').click()
    assert.equal(await field(card, 'Название').inputValue(), 'Не потерять')
    await close(context)
}

async function checkNestedHistory(browser) {
    const context = await open(browser, false, 3)
    const { card, page, calls, record } = context
    const [option] = Object.values(getTestQuestions(record))
    const json = {
        ...newQuestion(), ...option, tests_count: 1, answers_count: 0,
        created_at: record.created_at, updated_at: record.updated_at,
        created_by: null, updated_by: null
    }
    const path = '**/api/admin/questions/' + option.id
    await page.route(path, route => route.fulfill({ json }))
    const item = {
        ...record, section_name: 'Основной', points: 2, points_source: 'question'
    }
    let reads = 0
    await page.route(path + '/tests?*', route => {
        reads++
        return route.fulfill({ json: { items: [item], total: 1 } })
    })
    await field(card, 'Название').fill('Родительский черновик')
    await button(card, 'Структура теста').click()
    const questionLink = button(card, option.title)
    await questionLink.click()
    const question = dialog(page, option.title + ' — Вопрос')
    await button(question, 'Используется в тестах').click()
    const link = button(question, record.name)
    await link.click()
    const nested = page.locator('dialog[open]').nth(2)
    await button(nested, 'Публикации').click()
    const row = versionRow(nested, 1)
    const view = button(row, 'Просмотр')
    await view.click()
    await dialog(page, 'Версия 1').getByText('Историческое название').waitFor()
    await page.keyboard.press('Escape')
    await focused(view)
    await button(row, 'Восстановить').click()
    const prompt = dialog(page, 'Восстановить версию 1?')
    await button(prompt, 'Восстановить').click()
    await versionRow(nested, 4).waitFor()
    await page.keyboard.press('Escape')
    await nested.waitFor({ state: 'hidden' })
    await focused(link)
    await page.keyboard.press('Escape')
    await question.waitFor({ state: 'hidden' })
    await focused(questionLink)
    await card.getByText('Версия 4 от 29.12.2026').waitFor()
    await button(card, 'Общие сведения').click()
    const name = field(card, 'Название')
    assert.equal(await name.inputValue(), 'Родительский черновик')
    assert.equal(calls.length, 1)
    assert.equal(reads, 2)
    await close(context)
}

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
    await checkEmptyHistory(browser)
    console.log('PASS Firefox: загрузка, ошибка, повтор и первая публикация')
    await checkHistory(browser)
    console.log('PASS Firefox: пагинация и историческая версия только для чтения')
    await checkExtendedHistory(browser)
    console.log('PASS Firefox: лимиты и пороги 2/2 и 3/3, повтор восстановления')
    await checkHistoryChange(browser)
    console.log('PASS Firefox: конкурирующая публикация между страницами истории')
    await checkRestorePageBoundary(browser)
    console.log('PASS Firefox: фокус после восстановления на границе страницы')
    await checkRestore(browser)
    console.log('PASS Firefox: восстановление, смена редакции и локальные правки')
    await checkRestoreConflict(browser)
    console.log('PASS Firefox: подтверждение после конкурирующего выпуска')
    await checkNestedHistory(browser)
    console.log('PASS Firefox: история и восстановление во вложенной карточке')
    await checkPublishing(browser)
    console.log('PASS Firefox: запись, отмена, публикация и обновление списка')
    await checkNewPreview(browser)
    console.log('PASS Firefox: предпросмотр нового теста и возврат фокуса')
    await checkFailures(browser)
    console.log('PASS Firefox: отказ от перезагрузки, вопросы и переход к ошибке')
    await checkRetry(browser)
    console.log('PASS Firefox: повтор после обрыва и конкурирующая публикация')
} finally {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
