import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'
import { createServer } from 'node:http'
import { extname, resolve } from 'node:path'
import { firefox } from '../admin/node_modules/playwright/index.mjs'

const root = resolve(import.meta.dirname, '../admin/dist')
const types = {
    '.js': 'application/javascript',
    '.css': 'text/css',
    '.html': 'text/html'
}
const server = createServer(async (req, res) => {
    try {
        const { pathname } = new URL(req.url, 'http://localhost')
        const path = pathname === '/' ? 'index.html' : '.' + pathname
        const file = resolve(root, path)
        if (!file.startsWith(root + '/')) {
            throw new Error('Путь за пределами admin/dist')
        }
        const type = types[extname(file)] || 'application/octet-stream'
        res.setHeader('Content-Type', type)
        res.end(await readFile(file))
    } catch {
        res.writeHead(404).end()
    }
})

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

async function openAdmin(browser, options) {
    const page = await browser.newPage(options)
    page.setDefaultTimeout(10000)
    const requests = []
    const errors = []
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
        if (pathname === '/api/admin/questions') {
            assert.equal(request.method(), 'GET')
            assert.equal(searchParams.get('limit'), '50')
            const offset = Number(searchParams.get('offset'))
            const q = searchParams.get('q') || ''
            requests.push([q, offset])
            const matches = questions.filter(row => row.title.includes(q))
            const items = matches.slice(offset, offset + 50)
            return route.fulfill({ json: { items, total: matches.length } })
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
    return { page, rail, testing, requests, errors }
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
    const bank = menu.getByRole('button')
    assert.deepEqual(await bank.allTextContents(), ['База вопросов'])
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
    await rail.getByRole('button', { name: 'Персонал' }).click()
    await staff.waitFor()
    await testing.click()
    await row('Задание 100').waitFor()
    assert.equal(await list.evaluate(node => node.scrollTop), position)
    assert.equal(await search.inputValue(), 'Задание')
    assert.equal(await row('Задание 55').getAttribute('aria-selected'), 'true')
    assert.equal(await page.locator('tbody tr').count(), 100)
    assert.deepEqual(requests, [['', 0], ['Задание', 0], ['Задание', 50]])
    await search.fill('Несуществующий вопрос')
    await page.getByText('Записей не найдено.').waitFor()
    assert.equal(await list.evaluate(node => node.scrollTop), 0)
    assert.deepEqual(errors, [])
    await page.close()
}

async function checkTouch(browser) {
    const options = { hasTouch: true, viewport: { width: 375, height: 812 } }
    const { page, testing, errors } = await openAdmin(browser, options)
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
    await page.getByRole('dialog').waitFor()
    assert.deepEqual(errors, [])
    await page.close()
}

await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
let browser
try {
    browser = await firefox.launch()
    await checkDesktop(browser)
    await checkTouch(browser)
    console.log('PASS Firefox: база вопросов, поиск, подгрузка и управление')
} finally {
    await browser?.close()
    await new Promise(resolve => server.close(resolve))
}
