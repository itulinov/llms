import assert from 'node:assert/strict'
import { firefox } from '../admin/node_modules/playwright/index.mjs'
import { getTestQuestions } from '../admin/src/Tests/helpers.js'
import { server } from './admin-browser-server.mjs'
import {
    preview,
    publication,
    publishedTest,
    savedTest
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
    const { pathname } = new URL(request.url())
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
        context.record = publishedTest(record, number)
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

async function open(browser, fresh = false) {
    const page = await browser.newPage({ timezoneId: 'Europe/Moscow' })
    page.setDefaultTimeout(5000)
    const card = page.locator('dialog[open]').first()
    const record = savedTest()
    const errors = []
    const context = { page, card, record, errors, calls: [], lists: 0 }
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
    await view.getByText('Сколько будет два плюс два?').waitFor()
    assert.equal(calls.length, 2)
    assert.equal(calls[0].pathname, root)
    assert.equal(calls[1].pathname, root + '/' + context.record.id + '/preview')
    assert.equal(calls[1].body.action, 'start')
    assert.equal(calls[1].body.revision, 3)
    assert.equal(calls[1].body.question_revisions.length, 1)
    await button(view, 'Закрыть').click()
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

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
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
