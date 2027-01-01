import { analyticsPage, overview } from './test-analytics-fixtures.mjs'
import {firefox} from '../admin/node_modules/playwright/index.mjs';
import { getStatesAfterSave } from '../admin/src/AdminWorkspace/helpers.js'
import { getEditorCallbacks } from '../admin/src/AdminWorkspace/RecordDialog/helpers.js'
import {
    history, publishedTest, savedTest, versionPage
} from './test-publication-fixtures.mjs'
import {createServer} from 'node:http';import {readFile} from 'node:fs/promises';import {resolve,extname} from 'node:path';import assert from 'node:assert/strict';

// Проверяем уведомление о сохранении независимо от реализации формы вопроса.
const staff = { q: 'Работает', selected: 'row1', revision: 3 }
const bank = { q: 'Вопрос', selected: 'q64', revision: 2 }
const tests = { q: 'Контроль', selected: 't70', revision: 1 }
const assignments = {
    q: 'Петров', filters: { status: 'assigned' }, selected: 'a64', revision: 4
}
let states = {
    collaborators: staff, questions: bank, tests, 'test-assignments': assignments
}
const changed = { current: false }
const callbacks = getEditorCallbacks({
    entity: 'questions', changed,
    refreshLists(entity) {
        states = getStatesAfterSave(states, entity)
    }
})
callbacks.onSaved()
assert.equal(changed.current, true)
assert.equal(states.collaborators, staff)
assert.deepEqual(states.questions, { ...bank, revision: 3 })
assert.equal(states.tests, tests)
assert.equal(states['test-assignments'], assignments)
const refreshed = getStatesAfterSave(states, 'tests')
assert.equal(refreshed.questions, states.questions)
assert.equal(refreshed.collaborators, staff)
assert.deepEqual(refreshed.tests, { ...tests, revision: 2 })
assert.deepEqual(refreshed['test-assignments'], { ...assignments, revision: 5 })
const assigned = getStatesAfterSave(states, 'test-assignments')
assert.deepEqual(assigned, {
    ...states, 'test-assignments': { ...assignments, revision: 5 }
})

const root=resolve(import.meta.dirname,'../admin/dist');
const server=createServer(async(req,res)=>{try{const path=resolve(root,'.'+(req.url==='/'?'/index.html':req.url));if(!path.startsWith(root+'/'))throw Error();res.setHeader('Content-Type',extname(path)==='.js'?'application/javascript':extname(path)==='.css'?'text/css':'text/html');res.end(await readFile(path))}catch{res.statusCode=404;res.end()}});await new Promise(r=>server.listen(0,'127.0.0.1',r));let browser;
try{browser=await firefox.launch();const page=await browser.newPage();page.setDefaultTimeout(10000);
const rows=Array.from({length:250},(_,i)=>({id:'row'+i,fullname:'Иванов '+String(i+1).padStart(2,'0'),lastname:'Иванов',firstname:String(i+1).padStart(2,'0'),is_dismiss:false,updated_at:'2026-11-13T00:00:00.000001Z',account:null}));
const accounts = [
    {id:'a',collaborator_id:null,updated_at:'2026-10-10T00:00:00Z',login:'admin',fullname:null,role:'admin',is_active:true},
    {id:'b',login:'ivanov+1',fullname:'Иванов Иван',role:'admin',is_active:false,collaborator_id:'row0'},
    ...Array.from({length:50},(_,i)=>({id:'c'+i,login:'user'+i,role:'admin',is_active:true,fullname:'Имя '+i}))
]
const requests = []
const questionRequests = []
const testRequests = []
const assignmentRequests = []
const analyticsPath = '/api/admin/test-analytics/'
const reports = []
const lookups = []
const archived = Array.from({ length: 51 }, (_, index) => ({
    id: crypto.randomUUID(), name: 'Закрытый тест ' + (index + 1)
}))
const issue = {
    id: crypto.randomUUID(), test_id: archived[0].id,
    name: archived[0].name, version: 4
}
const company = {
    id: crypto.randomUUID(), name: 'Прежнее название', staff_source: 'snapshot'
}
function analyticsResponse(request, url) {
    assert.equal(request.method(), 'POST')
    assert.equal(url.search, '')
    const query = request.postDataJSON()
    if (url.pathname === analyticsPath + 'options') {
        lookups.push(query)
        const rows = {
            tests: archived, publications: [issue], organizations: [company]
        }
        const { report, q, offset, limit } = query
        const matches = rows[report].filter(row => row.name.includes(q))
        const items = matches.slice(offset, offset + limit)
        return analyticsPage(query, { items, total: matches.length, totals: [] })
    }
    reports.push(query)
    if (query.report === 'summary') {
        assert.equal(url.pathname, analyticsPath + 'summary')
        return overview(query)
    }
    assert.equal(url.pathname, analyticsPath + 'report')
    return analyticsPage(query)
}
const resultRequests = []
const resultPath = '/api/admin/test-results'
const closedTest = { ...publishedTest(savedTest(), 2), status: 'closed' }
const versions = history(closedTest, 2)
const resultRows = Array.from({ length: 124 }, (_, i) => ({
    id: crypto.randomUUID(),
    collaborator_id: crypto.randomUUID(),
    collaborator_fullname: 'Смирнов ' + i,
    test_id: closedTest.id,
    test_name: 'Охрана труда & 1',
    test_version_id: versions[1].id,
    version: 1,
    finished_at: '2026-12-31T10:00:00Z',
    credited_attempt_id: crypto.randomUUID(),
    credited_attempt_number: 2,
    valid_until: i < 2 ? '2027-01-01T00:00:00Z' : null,
    validity: ['invalidated', 'expired'][i] ?? 'current',
    server_time: '2027-01-01T00:00:00Z',
    score: i ? 7.4999 : JSON.rawJSON('99999999999999.9998'),
    max_score: i ? 10 : JSON.rawJSON('99999999999999.9999'),
    score_percent: i ? 75 : 100,
    is_passed: i === 1 ? null : i === 0,
    grade: i ? null : 'Отлично',
    finish_reason: 'submitted',
    duration_seconds: 60
}))
const organization = { id: crypto.randomUUID(), name: 'Филиал' }
const unit = {
    id: crypto.randomUUID(), name: 'Бухгалтерия', org_name: 'Другая организация'
}
function resultPage(params) {
    assert.equal(params.get('limit'), '50')
    const query = Object.fromEntries(params)
    resultRequests.push(query)
    const person = query.collaborator_id
    const matches = resultRows.filter(row => {
        const outcome = row.is_passed === null ? 'diagnostic' :
            row.is_passed ? 'passed' : 'failed'
        return row.test_name.includes(query.q ?? '') &&
            (!query.outcome || query.outcome === outcome) &&
            (!query.validity || query.validity === row.validity) &&
            (!person || person === row.collaborator_id)
    })
    const start = Number(query.offset)
    return { items: matches.slice(start, start + 50), total: matches.length }
}
function resultCard(row) {
    return {
        ...row, revision: 4, source_type: 'manual', result_policy: 'best',
        test_code: null, position_id: null, position_name: null,
        org_id: organization.id, org_name: organization.name,
        subdivision_id: unit.id, subdivision_name: unit.name,
        attempts_started: 3, assigned_at: '2026-12-31T08:00:00Z',
        started_at: '2026-12-31T09:00:00Z',
        credited_started_at: '2026-12-31T09:30:00Z',
        credited_finished_at: '2026-12-31T09:31:00Z',
        invalidated_at: null, invalidated_by: null,
        invalidated_by_login: null, invalidation_reason: null
    }
}
const assignmentRows = Array.from({ length: 123 }, (_, i) => ({
    id: 'a' + i,
    collaborator_fullname: 'Петров ' + i,
    test_name: 'Основы',
    version: 2,
    status: i ? 'assigned' : 'expired',
    attempts_started: 0,
    attempts_limit: 3,
    assigned_at: '2026-12-31T10:00:00Z',
    source_type: 'manual'
}))
const testRows = Array.from({ length: 123 }, (_, i) => ({
    id: 't' + i,
    name: i ? 'Контроль ' + i : 'Вводный тест',
    status: 'draft',
    sections_count: 1,
    questions_count: 0,
    selected_questions_count: 0
}))
const questions = Array.from({ length: 121 }, (_, i) => ({
    id: 'q' + i,
    title: i ? 'Вопрос ' + i : 'Вводное задание',
    type: 'multiple_choice',
    status: 'draft'
}))
let failOnce = true
let passwordChanges = 0
const mock=async route=>{const r=route.request(),u=new URL(r.url()),path=u.pathname;let data;
if(path==='/api/auth/me')data={id:'a',login:'admin',role:'admin'};else if(path==='/api/admin/health')data={status:'ok',database:'connected'};
else if (path.startsWith('/api/admin/test-analytics')) {
    data = analyticsResponse(r, u)
}
else if (path === resultPath) {
    assert.equal(r.method(), 'GET')
    const results = resultPage(u.searchParams)
    const body = JSON.stringify(results)
    return route.fulfill({ contentType: 'application/json', body })
}
else if (path.startsWith(resultPath + '/')) {
    assert.equal(r.method(), 'GET')
    const row = resultRows.find(item => path === resultPath + '/' + item.id)
    assert.ok(row)
    data = resultCard(row)
}
else if (path === '/api/admin/questions') {
    assert.equal(r.method(), 'GET')
    assert.equal(u.searchParams.get('limit'), '50')
    const offset = Number(u.searchParams.get('offset'))
    const q = u.searchParams.get('q') || ''
    questionRequests.push([q, offset])
    const matches = questions.filter(row => row.title.includes(q))
    data = { items: matches.slice(offset, offset + 50), total: matches.length }
}
else if (path === '/api/admin/test-assignments') {
    assert.equal(r.method(), 'GET')
    assert.equal(u.searchParams.get('limit'), '50')
    const offset = Number(u.searchParams.get('offset'))
    const q = u.searchParams.get('q') || ''
    const status = u.searchParams.get('status') || ''
    assignmentRequests.push([q, status, offset])
    const matches = assignmentRows.filter(row =>
        row.collaborator_fullname.includes(q) && (!status || status === row.status))
    data = { items: matches.slice(offset, offset + 50), total: matches.length }
}
else if (path === '/api/admin/tests') {
    assert.equal(r.method(), 'GET')
    assert.equal(u.searchParams.get('limit'), '50')
    const offset = Number(u.searchParams.get('offset'))
    const q = u.searchParams.get('q') || ''
    testRequests.push([q, offset])
    const matches = testRows.filter(row => row.name.includes(q))
    data = { items: matches.slice(offset, offset + 50), total: matches.length }
}
else if(path==='/api/admin/accounts' && r.method()==='POST'){
    const body=r.postDataJSON()
    assert.deepEqual(Object.keys(body).sort(),['collaborator_id','is_active','login','password'])
    assert.equal(body.password,'valid-password-123')
    const login=body.login.toLowerCase()
    if(accounts.some(a=>a.login===login))return route.fulfill({status:409,json:{error:'account_login_taken'}})
    const account={id:login,login,role:'admin',is_active:body.is_active,updated_at:'2026-10-12T00:00:00Z',
        collaborator_id:body.collaborator_id,fullname:rows.find(row=>row.id===body.collaborator_id)?.fullname}
    accounts.splice(1,0,account)
    return route.fulfill({status:201,json:account})
}
else if(path==='/api/admin/accounts'){
    assert.equal(r.method(),'GET')
    assert.equal(u.searchParams.get('limit'),'50')
    const offset=Number(u.searchParams.get('offset'))
    const matches=accounts.filter(a=>a.login.includes(u.searchParams.get('q')||''))
    data={items:matches.slice(offset,offset+50),total:matches.length}
}
else if(path==='/api/admin/accounts/by-login'){
    data=accounts.find(a=>a.login===u.searchParams.get('login'))
    assert.ok(data)
}
else if(path==='/api/admin/accounts/new.admin/password'){
    assert.equal(r.method(),'PUT')
    assert.deepEqual(r.postDataJSON(),{password:'new-password-123',updated_at:accounts[1].updated_at})
    passwordChanges++
    accounts[1].updated_at='2026-10-13T00:00:00Z'
    data={updated_at:accounts[1].updated_at}
}
else if(path==='/api/admin/accounts/new.admin'){
    assert.equal(r.method(),'PUT')
    assert.deepEqual(r.postDataJSON(),{is_active:false,collaborator_id:null,updated_at:'2026-10-13T00:00:00Z'})
    accounts[1].is_active=false
    data=accounts[1]
}
else if(path==='/api/admin/accounts/a'){
    const body=r.postDataJSON()
    assert.equal(r.method(),'PUT')
    assert.equal(body.updated_at,accounts[0].updated_at)
    const person=rows.find(row=>row.id===body.collaborator_id)
    accounts[0]={...accounts[0],is_active:body.is_active,collaborator_id:body.collaborator_id,fullname:person?.fullname??null,updated_at:'2026-10-11T00:00:00Z'}
    data=accounts[0]
}
else if(path==='/api/admin/collaborators' && u.searchParams.has('available_for')){
    assert.ok(['new','a'].includes(u.searchParams.get('available_for')))
    data={items:[rows[1]],total:1}
}
else if(path==='/api/admin/collaborators'){let selected=rows.filter(x=>(!u.searchParams.get('q')||(u.searchParams.get('q')==='Работает'?!x.is_dismiss:x.fullname.includes(u.searchParams.get('q'))))&&(u.searchParams.get('status')!=='active'||!x.is_dismiss));const offset=Number(u.searchParams.get('offset')||0);assert.equal(u.searchParams.get('limit'),'50')
if (u.searchParams.get('q') === 'Работает') {
    requests.push(offset)
    if (offset === 50 && failOnce) {
        failOnce = false
        return route.fulfill({status:503,json:{}})
    }
}
data={items:selected.slice(offset,offset+50),total:selected.length};}
else if(path.endsWith('/positions'))data={collaborator:{main_position_id:null},positions:[]};else if(path.endsWith('/position-history')) {
    const start = Number(u.searchParams.get('offset'))
    data = {items:Array.from({length:65},(_,i)=>({id:i,event_seq:65-i,event_type:['assigned','unassigned','main_set','main_unset'][i%4],
        date:'2026-12-18',created_at:'2026-12-18T12:05:00Z',position_name:'Эксперт',subdivision_name:'Отдел',org_name:'Компания'})).slice(start,start+50),total:65}
}
else if (path.includes('/collaborators/')) {
    const id = path.split('/').at(-1)
    const row = rows.find(x => x.id === id)
    data = row
    if (r.method() === 'PUT') {
        Object.assign(row, r.postDataJSON())
        row.fullname = row.lastname + ' ' + row.firstname
        const account = accounts.find(item => item.collaborator_id === id)
        if (account) {
            account.fullname = row.fullname
        }
        data = { id }
    }
}
else data={items:[{id:'org',name:'Компания'}],total:1};await route.fulfill({status:200,json:data});};await page.route('**/api/**',mock);
await page.goto(`http://127.0.0.1:${server.address().port}/`);
await page.getByLabel('Поиск',{exact:true}).waitFor();assert.equal(await page.getByRole('textbox').count(),1);assert.equal(await page.getByRole('button',{name:'Обновить',exact:true}).count(),0);assert.equal(await page.getByRole('navigation',{name:'Разделы LMS'}).locator('small').count(),0);
const workspace = page.getByRole('main');
// Фиксированная ширина типа вопроса и узкая таблица относятся только к банку.
async function checkPersonnelTable(secondColumn) {
    const table = workspace.getByRole('table')
    const layout = await table.evaluate(node => ({
        minWidth: getComputedStyle(node).minWidth,
        width: node.getBoundingClientRect().width,
        column: node.querySelector('th:nth-child(2)').getBoundingClientRect().width
    }))
    assert.equal(layout.minWidth, '680px')
    assert.ok(Math.abs(layout.column - layout.width * secondColumn) < 1)
}
await checkPersonnelTable(0.11)
assert.equal(await workspace.getByRole('heading', { name: 'Сотрудники' }).count(), 0);
assert.deepEqual(await workspace.getByRole('columnheader').allTextContents(), [
    'ФИО', 'Почта', 'Основная должность', 'Основное подразделение', 'Основная организация'
]);
await workspace.getByRole('button', { name: 'Новая запись', exact: true }).click();
await page.getByRole('heading', { name: 'Новый сотрудник', exact: true }).waitFor();
await page.getByRole('button', { name: 'Закрыть карточку', exact: true }).click();
await page.getByRole('heading',{name:'Персонал',exact:true}).waitFor()
const navigation = page.getByRole('navigation',{name:'Разделы LMS'})
assert.equal(await navigation.getByText('LMS',{exact:true}).count(),0)
const personnel = navigation.getByRole('button',{name:'Персонал'})
assert.equal(await personnel.getAttribute('aria-current'),'page')
assert.equal((await personnel.locator('svg').boundingBox()).width,22)
const items = page.getByRole('navigation',{name:'Меню персонала'}).getByRole('button')
assert.deepEqual(await items.allTextContents(),['Сотрудники','Администраторы','Должности','Типовые должности','Подразделения','Организации'])
const bounds = await items.evaluateAll(buttons => buttons.map(button => button.getBoundingClientRect()))
bounds.forEach(({top,height}, i) => {
    assert.equal(height,22)
    assert.equal(top,bounds[0].top + i * 22 + (i >= 2 ? 8 : 0))
})
const menu=page.getByRole('button',{name:'Организации',exact:true});const baseColor=await menu.evaluate(e=>getComputedStyle(e).backgroundColor);await menu.hover();await page.waitForTimeout(180);assert.notEqual(await menu.evaluate(e=>getComputedStyle(e).backgroundColor),baseColor);
const rail=page.getByRole('button',{name:'Курсы',exact:true});const railBase=await rail.evaluate(e=>getComputedStyle(e).backgroundColor);await rail.hover();await page.waitForTimeout(180);assert.notEqual(await rail.evaluate(e=>getComputedStyle(e).backgroundColor),railBase);
const tableScroll = workspace.locator('[data-list-scroll]')
const bottom = () => tableScroll.evaluate(el => { el.scrollTop = el.scrollHeight })
const administrators=items.filter({hasText:'Администраторы'})
await administrators.click()
const adminRow=workspace.getByRole('row',{name:'admin',exact:true})
await adminRow.waitFor()
await checkPersonnelTable(0.4)
assert.deepEqual(await workspace.getByRole('columnheader').allTextContents(),['Логин','ФИО сотрудника','Роль','Статус'])
const newAccount=workspace.getByRole('button',{name:'Новая запись',exact:true})
await newAccount.getByText('+',{exact:true}).waitFor()
assert.deepEqual(await adminRow.locator('td').allTextContents(),['admin','','Администратор','Активен'])
await adminRow.dblclick()
const adminCard=page.getByRole('dialog',{name:'admin — Администратор'})
const statusField=card=>card.getByRole('combobox',{name:'Статус'})
assert.equal(await statusField(adminCard).inputValue(),'active')
const more=card=>card.getByRole('button',{name:'Дополнительные действия'})
assert.equal(await more(adminCard).count(),0)
const pickEmployee=adminCard.getByRole('button',{name:'Выбрать сотрудника'})
const chooseEmployee=async()=>{
    await pickEmployee.click()
    const picker=page.getByRole('dialog',{name:'Выбор объекта'})
    await picker.getByLabel('Поиск: Сотрудник').fill('Иванов')
    await picker.getByRole('row',{name:'Иванов 02'}).dblclick()
}
await chooseEmployee()
assert.equal(accounts[0].collaborator_id,null)
const clearEmployee=adminCard.getByRole('button',{name:'Очистить сотрудника'})
assert.equal(await clearEmployee.locator('img, svg circle').count(),0)
await clearEmployee.click()
await chooseEmployee()
await page.keyboard.press('Escape')
await page.getByRole('dialog',{name:'Внимание'}).getByRole('button',{name:'Отмена'}).click()
await statusField(adminCard).selectOption('blocked')
const saveLink=adminCard.getByRole('button',{name:'Сохранить',exact:true})
await saveLink.click()
await adminCard.locator('button[type=submit]:enabled').waitFor()
assert.equal(accounts[0].collaborator_id,'row1')
assert.equal(accounts[0].is_active,false)
await statusField(adminCard).selectOption('active')
await saveLink.click()
await adminCard.locator('button[type=submit]:enabled').waitFor()
assert.equal(accounts[0].is_active,true)
await adminCard.getByRole('button',{name:'Иванов 02'}).click({button:'right'})
await page.getByRole('menuitem',{name:'Очистить'}).click()
await saveLink.click()
await adminCard.locator('button[type=submit]:enabled').waitFor()
assert.equal(accounts[0].collaborator_id,null)
await page.keyboard.press('Escape')
await page.waitForFunction(()=>document.activeElement.dataset.recordId==='a')
const newCard=page.getByRole('dialog',{name:'Новый администратор'})
const newLogin=newCard.getByLabel('Логин',{exact:true})
const newPassword=newCard.getByLabel('Пароль',{exact:true})
const confirmation=newCard.getByLabel('Подтверждение пароля')
const saveNew=newCard.getByRole('button',{name:'Сохранить',exact:true})
await newAccount.click()
const closeAccount=newCard.getByRole('button',{name:'Закрыть карточку'})
const saveAndClose=newCard.getByRole('button',{name:'Сохранить и закрыть'})
assert.equal(await closeAccount.innerText(),'')
const cross=await closeAccount.boundingBox()
assert.ok(cross.y < 5 && cross.x + cross.width >= page.viewportSize().width - 20)
await closeAccount.hover()
assert.equal(await closeAccount.evaluate(el=>getComputedStyle(el).backgroundColor),'rgb(196, 43, 28)')
assert.equal(await more(newCard).count(),0)
await newLogin.fill('cancelled')
await closeAccount.click()
await page.getByRole('dialog',{name:'Внимание'}).getByRole('button',{name:'Нет'}).click()
await newAccount.click()
assert.equal(await newLogin.inputValue(),'')
await newLogin.fill('ADMIN')
const lengthError=newCard.locator('header').getByText('Пароль должен содержать от 12 до 128 символов.')
await newPassword.fill('short')
await confirmation.fill('short')
await saveAndClose.click()
await lengthError.waitFor()
const closeBox=await saveAndClose.boundingBox()
const errorBox=await lengthError.boundingBox()
assert.ok(errorBox.x >= closeBox.x + closeBox.width)
assert.ok(errorBox.y < closeBox.y + closeBox.height && errorBox.y + errorBox.height > closeBox.y)
await newPassword.fill('valid-password-123')
await confirmation.fill('wrong')
await saveNew.click()
await newCard.getByText('Пароли должны совпадать.').waitFor()
await confirmation.fill('valid-password-123')
await saveNew.click()
await newCard.getByText('Этот логин администратора уже используется.').waitFor()
await newLogin.fill('new.admin')
await saveNew.click()
const createdCard=page.getByRole('dialog',{name:'new.admin — Администратор'})
assert.equal(await statusField(createdCard).inputValue(),'active')
assert.equal(await createdCard.locator('input[type=password]').count(),0)
assert.equal(accounts[1].collaborator_id,null)
await statusField(createdCard).selectOption('blocked')
const passwordItem=createdCard.getByRole('menuitem',{name:'Изменить пароль'})
await more(createdCard).click()
await passwordItem.waitFor()
await page.keyboard.press('Escape')
await passwordItem.waitFor({state:'hidden'})
const passwordDialog=page.getByRole('dialog',{name:'Изменить пароль — new.admin'})
const passwordField=passwordDialog.getByLabel('Новый пароль',{exact:true})
const confirmField=passwordDialog.getByLabel('Подтверждение пароля',{exact:true})
const applyPassword=passwordDialog.getByRole('button',{name:'Сохранить',exact:true})
async function openPasswordDialog(){
    await more(createdCard).click()
    await passwordItem.click()
    await passwordDialog.waitFor()
    assert.equal(await passwordField.inputValue(),'')
}
await openPasswordDialog()
const desktopSize=page.viewportSize()
for (const size of [desktopSize,{width:375,height:812}]) {
    await page.setViewportSize(size)
    const button=await applyPassword.boundingBox()
    for (const input of [passwordField,confirmField]) {
        const field=await input.boundingBox()
        assert.ok(Math.abs(button.x+button.width-field.x-field.width)<1)
        if (size.width===375) assert.equal(button.width,field.width)
        else assert.ok(button.width<field.width)
    }
}
await page.setViewportSize(desktopSize)
await passwordField.fill('cancelled-password')
await page.keyboard.press('Escape')
await passwordDialog.waitFor({state:'hidden'})
await openPasswordDialog()
const indicator=passwordDialog.getByRole('button',{name:/Ошибка в поле/})
const tooltip=passwordDialog.getByRole('tooltip')
async function checkIndicator(input,message){
    await indicator.waitFor()
    assert.equal(await tooltip.isVisible(),false)
    const field=await input.boundingBox()
    const icon=await indicator.boundingBox()
    assert.ok(await indicator.locator('img').evaluate(img=>img.complete && img.naturalWidth===22 && img.naturalHeight===22))
    assert.ok(icon.x >= field.x+field.width-30 && icon.x+icon.width <= field.x+field.width)
    assert.ok(icon.y >= field.y && icon.y+icon.height <= field.y+field.height)
    await indicator.hover()
    await tooltip.waitFor()
    assert.equal(await tooltip.innerText(),message)
    assert.equal(await input.getAttribute('aria-describedby'),await tooltip.getAttribute('id'))
    const panel=await tooltip.boundingBox()
    const modal=await passwordDialog.boundingBox()
    assert.ok(panel.y >= modal.y && panel.x >= modal.x && panel.x+panel.width <= modal.x+modal.width)
    await applyPassword.hover()
    await tooltip.waitFor({state:'hidden'})
}
await passwordField.fill('short')
await confirmField.fill('different')
const originalHeight=(await passwordDialog.boundingBox()).height
await applyPassword.click()
await checkIndicator(passwordField,'Пароль должен содержать от 12 до 128 символов.')
await passwordField.fill('new-password-123')
await applyPassword.click()
await checkIndicator(confirmField,'Пароли должны совпадать.')
await indicator.focus()
await tooltip.waitFor()
assert.equal((await passwordDialog.boundingBox()).height,originalHeight)
assert.equal(passwordChanges,0)
await confirmField.fill('new-password-123')
assert.equal(await indicator.count(),0)
await applyPassword.click()
await createdCard.getByText('Пароль успешно изменён').waitFor()
assert.equal(passwordChanges,1)
assert.equal(accounts[1].is_active,true)
assert.equal(await statusField(createdCard).inputValue(),'blocked')
await createdCard.getByRole('button',{name:'Сохранить и закрыть'}).click()
await createdCard.waitFor({state:'hidden'})
assert.equal(accounts[1].is_active,false)
await workspace.getByRole('row',{name:'new.admin',exact:true}).waitFor()
await page.setViewportSize({width:375,height:812})
await newAccount.click()
await newLogin.fill('linked.admin')
await statusField(newCard).selectOption({label:'Заблокирован'})
await newPassword.fill('short')
await confirmation.fill('short')
await saveAndClose.click()
await lengthError.waitFor()
assert.ok((await lengthError.boundingBox()).y > (await saveAndClose.boundingBox()).y)
assert.ok((await lengthError.boundingBox()).y < (await confirmation.boundingBox()).y)
assert.ok(await newCard.evaluate(el=>el.scrollWidth<=el.clientWidth))
await newPassword.fill('valid-password-123')
await confirmation.fill('valid-password-123')
assert.ok(await newCard.evaluate(el=>el.scrollWidth<=el.clientWidth))
await newCard.getByRole('button',{name:'Выбрать сотрудника'}).click()
await page.getByRole('dialog',{name:'Выбор объекта'}).getByRole('row',{name:'Иванов 02'}).dblclick()
await saveAndClose.click()
await workspace.getByRole('row',{name:'linked.admin',exact:true}).waitFor()
assert.equal(accounts[1].collaborator_id,'row1')
assert.equal(accounts[1].is_active,false)
await page.setViewportSize({width:1280,height:720})
await bottom()
await workspace.getByRole('row',{name:'user49',exact:true}).waitFor()
await workspace.getByLabel('Поиск').fill('ivanov+1')
await adminRow.waitFor({state:'detached'})
const employeeAccount=workspace.getByRole('row',{name:'ivanov+1',exact:true})
await employeeAccount.waitFor()
assert.deepEqual(await employeeAccount.locator('td').allTextContents(),['ivanov+1','Иванов Иван','Администратор','Заблокирован'])
await employeeAccount.press('Enter')
assert.equal(await statusField(page.getByRole('dialog',{name:'ivanov+1 — Администратор'})).inputValue(),'blocked')
await page.keyboard.press('Escape')
await employeeAccount.click()

const testing = navigation.getByRole('button', {
    name: 'Тестирование', exact: true
})
const testingMenu = page.getByRole('navigation', { name: 'Меню тестирования' })
const search = workspace.getByLabel('Поиск', { exact: true })
const scrollTop = () => tableScroll.evaluate(el => el.scrollTop)
const selectedRows = workspace.locator('tr[aria-selected="true"]')
const question = id => workspace.locator('[data-record-id="q' + id + '"]')
await testing.click()
await question(0).waitFor()
assert.deepEqual(await testingMenu.getByRole('button').allTextContents(), [
    'База вопросов', 'Тесты', 'Назначения', 'Результаты', 'Аналитика'
])
const bankMenu = testingMenu.getByRole('button', { name: 'База вопросов' })
const testsMenu = testingMenu.getByRole('button', { name: 'Тесты' })
const assignmentMenu = testingMenu.getByRole('button', { name: 'Назначения' })
assert.equal(await bankMenu.getAttribute('aria-current'), 'page')
assert.equal(await items.count(), 0)
assert.equal(await search.inputValue(), '')
assert.equal(await selectedRows.count(), 0)
await question(2).click()
await search.fill('Вопр')
await search.fill('Вопрос')
await question(50).waitFor()
assert.equal(await workspace.locator('tbody tr').count(), 50)
assert.deepEqual(questionRequests, [['', 0], ['Вопрос', 0]])
assert.equal(await selectedRows.count(), 0)
assert.equal(await scrollTop(), 0)
await bottom()
await question(100).waitFor()
await question(64).click()
const questionPosition = await scrollTop()
assert.ok(questionPosition > 0)

await testsMenu.click()
await workspace.getByRole('row', { name: 'Вводный тест' }).waitFor()
assert.equal(await search.inputValue(), '')
assert.equal(await selectedRows.count(), 0)
assert.equal(await scrollTop(), 0)
await search.fill('Кон')
await search.fill('Контроль')
await workspace.locator('[data-record-id="t50"]').waitFor()
await bottom()
await workspace.locator('[data-record-id="t100"]').waitFor()
const chosenTest = workspace.locator('[data-record-id="t70"]')
await chosenTest.click()
const testPosition = await scrollTop()
assert.ok(testPosition > 0)
await bankMenu.click()
await checkQuestionState()
await testsMenu.click()
await personnel.click()
await testing.click()
assert.equal(await testsMenu.getAttribute('aria-current'), 'page')
assert.equal(await search.inputValue(), 'Контроль')
assert.equal(await chosenTest.getAttribute('aria-selected'), 'true')
assert.equal(await scrollTop(), testPosition)
assert.equal(await workspace.locator('tbody tr').count(), 100)
assert.deepEqual(testRequests, [['', 0], ['Контроль', 0], ['Контроль', 50]])
await assignmentMenu.click()
const assignment = id => workspace.locator('[data-record-id="a' + id + '"]')
const filters = workspace.getByRole('button', { name: 'Фильтры', exact: true })
const statusFilter = workspace.getByRole('combobox', { name: 'Статус' })
await assignment(49).waitFor()
assert.equal(await search.inputValue(), '')
assert.equal(await scrollTop(), 0)
assert.equal(await selectedRows.count(), 0)
await search.fill('Пет')
await search.fill('Петров')
await assignment(49).waitFor()
await bottom()
await assignment(99).waitFor()
await assignment(64).click()
await filters.click()
await statusFilter.selectOption('assigned')
await workspace.getByRole('button', { name: 'Применить' }).click()
await assignment(50).waitFor()
assert.equal(await selectedRows.count(), 0)
assert.equal(await scrollTop(), 0)
assert.equal(await assignment(0).count(), 0)
await bottom()
await assignment(100).waitFor()
await assignment(64).click()
await tableScroll.evaluate(el => { el.scrollLeft = 95 })
const assignmentPosition = await scrollTop()
assert.ok(assignmentPosition > 0)
await testsMenu.click()
assert.equal(await filters.count(), 0)
assert.equal(await statusFilter.count(), 0)
assert.equal(await tableScroll.evaluate(el => el.scrollLeft), 0)
assert.equal(await chosenTest.getAttribute('aria-selected'), 'true')
assert.equal(await scrollTop(), testPosition)
await assignmentMenu.click()
await personnel.click()
await testing.click()
await checkAssignmentState()
assert.deepEqual(assignmentRequests, [
    ['', '', 0], ['Петров', '', 0], ['Петров', '', 50],
    ['Петров', 'assigned', 0], ['Петров', 'assigned', 50]
])

const resultMenu = testingMenu.getByRole('button', { name: 'Результаты' })
const resultRow = i => {
    const id = resultRows[i].id
    return workspace.locator('[data-record-id="' + id + '"]')
}
const outcome = workspace.getByLabel('Результат прохождения', { exact: true })
const validity = workspace.getByLabel('Состояние результата', { exact: true })
const applyFilters = workspace.getByRole('button', { name: 'Применить' })
await resultMenu.click()
await resultRow(49).waitFor()
assert.equal(await search.inputValue(), '')
assert.equal(await filters.getAttribute('aria-expanded'), 'false')
assert.equal(await workspace.getByRole('button', {
    name: /Новая запись|Массовое назначение/
}).count(), 0)
assert.deepEqual(await workspace.getByRole('columnheader').allTextContents(), [
    'Сотрудник', 'Тест', 'Версия', 'Дата завершения', 'Засчитанная попытка',
    'Баллы', 'Процент', 'Оценка', 'Результат прохождения', 'Срок действия',
    'Состояние результата'
])
const firstResult = await resultRow(0).locator('td').allTextContents()
assert.deepEqual(firstResult.slice(4, 9), [
    '2', '99999999999999,9998 из 99999999999999,9999', '100,00 %',
    'Отлично', 'Пройден'
])
assert.equal(firstResult[10], 'Аннулирован')
assert.deepEqual(await resultRow(1).getByRole('img').evaluateAll(icons =>
    icons.map(icon => icon.getAttribute('aria-label'))
), ['Диагностический тест', 'Срок истёк'])
assert.deepEqual((await resultRow(2).locator('td').allTextContents()).slice(5), [
    '7,4999 из 10', '75,00 %', '—', 'Не пройден', 'Бессрочно', 'Действует'
])
const resultSearch = 'труда & 1'
await search.fill('тру')
await search.fill(resultSearch)
await resultRow(49).waitFor()
await filters.click()
await outcome.selectOption('failed')
await validity.selectOption('current')
assert.equal(resultRequests.length, 2)
await applyFilters.click()
await resultRow(51).waitFor()
await bottom()
await resultRow(101).waitFor()
await resultRow(64).click()
await tableScroll.evaluate(el => { el.scrollLeft = 143 })
const resultPosition = await scrollTop()
assert.ok(resultPosition > 0)
const analyticsMenu = testingMenu.getByRole('button', { name: 'Аналитика' })
const generated = workspace.getByText(/Сформировано/)
const filterPanel = workspace.getByRole('form', { name: 'Фильтры аналитики' })
const applied = workspace.getByRole('region', { name: 'Применённые фильтры' })
const optionDialog = page.getByRole('dialog')
const action = (root, name) => root.getByRole('button', { name, exact: true })
const choose = name => action(workspace, 'Выбрать · ' + name)
const confirmSelection = action(optionDialog, 'Выбрать')
const reportSelect = workspace.getByLabel('Отчёт', { exact: true })
const reportValidity = filterPanel.getByLabel('Состояние результата')
async function checkAnalytics() {
    assert.equal(reports.length, 0)
    const extra = []
    function track(request) {
        const url = new URL(request.url())
        if (!url.pathname.startsWith(analyticsPath)) {
            extra.push(url.pathname)
        }
    }
    page.on('request', track)
    await analyticsMenu.click()
    await generated.waitFor()
    assert.equal(await analyticsMenu.getAttribute('aria-current'), 'page')
    assert.equal(await search.count(), 0)
    assert.equal(await workspace.getByRole('table').count(), 0)
    assert.equal(await action(workspace, 'Новая запись').count(), 0)
    assert.equal(await reportSelect.inputValue(), 'summary')
    assert.equal(reports.length, 1)
    assert.equal(lookups.length, 0)
    const zone = filterPanel.getByLabel('Часовой пояс')
    await zone.selectOption('Europe/Moscow')
    await filterPanel.getByLabel('Начало периода').fill('2026-12-01')
    await filterPanel.getByLabel('Конец периода').fill('2026-12-31')
    await choose('Тесты').click()
    const boxes = optionDialog.getByRole('checkbox')
    await boxes.first().check()
    await action(optionDialog, 'Далее').click()
    await optionDialog.getByText('51–51 из 51').waitFor()
    await boxes.first().check()
    const historical = optionDialog.getByRole('searchbox')
    await historical.fill('Закрытый тест 1')
    await historical.press('Enter')
    await optionDialog.getByText('1–11 из 11').waitFor()
    assert.ok(await boxes.first().isChecked())
    assert.deepEqual(lookups.map(q => q.offset), [0, 50, 0])
    await confirmSelection.click()
    await choose('Публикации').click()
    await boxes.first().check()
    const ids = [archived[0].id, archived[50].id].sort()
    assert.deepEqual(lookups.at(-1).filters, { test_ids: ids })
    await confirmSelection.click()
    await action(filterPanel, 'Дополнительные фильтры').click()
    await choose('Организации').click()
    await optionDialog.getByText(/Прежнее название.*Исторический/).waitFor()
    await boxes.first().check()
    await confirmSelection.click()
    await filterPanel.locator('summary').filter({ hasText: 'Статус' }).click()
    await filterPanel.getByLabel('Назначен', { exact: true }).check()
    await filterPanel.getByLabel('В процессе', { exact: true }).check()
    await reportValidity.selectOption('expired')
    assert.equal(reports.length, 1)
    await applied.getByText('Активные фильтры (0)').waitFor()
    await action(filterPanel, 'Применить').click()
    await applied.getByText('Активные фильтры (5)').waitFor()
    await generated.waitFor()
    assert.deepEqual(reports[1].period, {
        basis: 'assigned_at',
        from: '2026-11-30T21:00:00.000Z',
        to: '2026-12-31T21:00:00.000Z'
    })
    assert.deepEqual(reports[1].filters, {
        test_ids: ids, test_version_ids: [issue.id], org_ids: [company.id],
        statuses: ['assigned', 'in_progress'], validity: 'expired'
    })
    await reportValidity.selectOption('current')
    await action(filterPanel, 'Обновить').click()
    await generated.waitFor()
    assert.deepEqual(reports[2], reports[1])
    await reportSelect.selectOption('results')
    await workspace.getByText(/Несовместимые фильтры/).waitFor()
    await generated.waitFor()
    assert.equal(reports[3].filters.statuses, undefined)
    assert.equal(reports[3].filters.validity, 'expired')
    assert.equal(await reportValidity.inputValue(), 'current')
    await applied.getByText(/Закрытый тест 1.*Версия 4/).waitFor()
    await choose('Тесты').click()
    await boxes.first().uncheck()
    await confirmSelection.click()
    assert.equal(await choose('Публикации').textContent(), 'Выбрать')
    await applied.getByText(/Закрытый тест 1.*Версия 4/).waitFor()
    await choose('Тесты').click()
    await boxes.first().waitFor()
    await page.keyboard.press('Escape')
    await optionDialog.waitFor({ state: 'hidden' })
    assert.equal(await choose('Тесты').textContent(), archived[50].name)
    await bottom()
    const top = await scrollTop()
    assert.ok(top > 0)
    page.off('request', track)
    assert.deepEqual(extra, [])
    await resultMenu.click()
    await resultRow(64).waitFor()
    assert.equal(await scrollTop(), resultPosition)
    await analyticsMenu.click()
    await generated.waitFor()
    assert.equal(await scrollTop(), top)
    assert.equal(await reportSelect.inputValue(), 'results')
    assert.equal(await reportValidity.inputValue(), 'current')
    assert.equal(reports.length, 4)
    assert.equal(lookups.length, 7)
}
await checkAnalytics()
await assignmentMenu.click()
await checkAssignmentState()
await resultMenu.click()
await personnel.click()
await testing.click()
assert.equal(await resultMenu.getAttribute('aria-current'), 'page')
assert.equal(await search.inputValue(), resultSearch)
assert.equal(await outcome.inputValue(), 'failed')
assert.equal(await validity.inputValue(), 'current')
assert.equal(await filters.textContent(), 'Фильтры (2)')
assert.equal(await selectedRows.getAttribute('data-record-id'), resultRows[64].id)
assert.equal(await scrollTop(), resultPosition)
assert.equal(await tableScroll.evaluate(el => el.scrollLeft), 143)
assert.equal(await workspace.locator('tbody tr').count(), 100)
const firstPage = { limit: '50', offset: '0' }
const searched = { ...firstPage, q: resultSearch }
const filtered = { ...searched, outcome: 'failed', validity: 'current' }
assert.deepEqual(resultRequests, [
    firstPage, searched, filtered, { ...filtered, offset: '50' }
])

const resultTitle = /Охрана труда & 1.*Смирнов 64/
const resultDialog = page.getByRole('dialog', { name: resultTitle })
await resultRow(64).press('Enter')
await resultDialog.waitFor()
const closeResult = resultDialog.getByRole('button', { name: 'Закрыть карточку' })
assert.ok(await closeResult.evaluate(el => document.activeElement === el))
await page.keyboard.press('Escape')
await workspace.locator('tr[aria-selected="true"]:focus').waitFor()
await resultRow(64).dblclick()
await closeResult.click()
await page.waitForFunction(id => document.activeElement.dataset.recordId === id,
    resultRows[64].id)

// Строка исчезает из отбора после закрытия диалога. При изменившемся total
// подгрузка обновляет обе прежние страницы и возвращает фокус в поиск.
resultRows[64].validity = 'invalidated'
await bottom()
await resultRow(64).waitFor({ state: 'detached' })
await workspace.locator('input[aria-label="Поиск"]:focus').waitFor()
assert.equal(await selectedRows.count(), 0)
assert.equal(await search.inputValue(), resultSearch)
await checkResultFilters()
await assignmentMenu.click()
await checkAssignmentState()
await bankMenu.click()

async function checkResultFilters() {
    const employee = {
        id: resultRows[4].collaborator_id,
        fullname: 'Бывший сотрудник',
        is_dismiss: true
    }
    const options = {
        collaborators: employee,
        tests: { ...closedTest, name: 'Закрытый тест' },
        orgs: organization,
        subdivisions: unit
    }
    const lookups = '**/api/admin/**'
    async function lookup(route) {
        const url = new URL(route.request().url())
        const path = url.pathname.slice('/api/admin/'.length)
        if (path === 'tests/' + closedTest.id + '/versions') {
            return route.fulfill({ json: versionPage(closedTest, versions) })
        }
        const item = options[path]
        if (!item) {
            return route.fallback()
        }
        const query = Object.fromEntries(url.searchParams)
        assert.deepEqual(query, { ...firstPage, q: '' })
        return route.fulfill({ json: { items: [item], total: 1 } })
    }
    await page.route(lookups, lookup)
    const form = workspace.getByRole('form', { name: 'Фильтры результатов' })
    const picker = page.getByRole('dialog', { name: 'Выбор объекта' })
    async function choose(object, name) {
        const trigger = form.getByRole('button', { name: 'Выбрать ' + object })
        await trigger.click()
        await picker.getByRole('gridcell', { name, exact: true }).dblclick()
        await picker.waitFor({ state: 'hidden' })
        assert.ok(await trigger.evaluate(el => document.activeElement === el))
    }
    const publication = form.getByRole('button', {
        name: 'Выбрать опубликованную версию'
    })
    assert.ok(await publication.isDisabled())
    await choose('сотрудника', employee.fullname)
    await choose('тест', 'Закрытый тест')
    await choose('опубликованную версию', '1')
    await choose('организацию', organization.name)
    await choose('подразделение', unit.name)
    const from = form.getByLabel('Дата завершения от')
    const to = form.getByLabel('Дата завершения до')
    await from.fill('2026-12-31T00:00')
    await to.fill('2026-12-30T12:00')
    const count = resultRequests.length
    await applyFilters.click()
    await form.getByRole('alert').waitFor()
    assert.ok(await to.evaluate(el => document.activeElement === el))
    assert.equal(resultRequests.length, count)
    await to.fill('2027-01-01T00:00')
    const utc = input => input.evaluate(el => new Date(el.value).toISOString())
    await applyFilters.click()
    await resultRow(4).waitFor()
    assert.equal(await workspace.locator('tbody tr').count(), 1)
    assert.equal(await scrollTop(), 0)
    assert.deepEqual(resultRequests.at(-1), {
        ...filtered, test_id: closedTest.id, test_version_id: versions[1].id,
        collaborator_id: employee.id, org_id: organization.id,
        subdivision_id: unit.id,
        finished_from: await utc(from), finished_to: await utc(to)
    })
    await filters.click()
    await filters.click()
    await form.getByText('Версия 1', { exact: true }).waitFor()
    await form.getByRole('button', { name: 'Очистить тест' }).click()
    assert.ok(await publication.isDisabled())
    assert.equal(await form.getByText('Версия 1').count(), 0)
    await form.getByRole('button', { name: 'Сбросить' }).click()
    await resultRow(0).waitFor()
    assert.deepEqual(resultRequests.at(-1), searched)
    assert.equal(await validity.inputValue(), '')
    assert.equal(await outcome.inputValue(), '')
    assert.equal(await from.inputValue(), '')
    await page.unroute(lookups, lookup)
}

async function checkAssignmentState() {
    await assignment(100).waitFor()
    assert.equal(await assignmentMenu.getAttribute('aria-current'), 'page')
    assert.equal(await search.inputValue(), 'Петров')
    assert.equal(await filters.getAttribute('aria-expanded'), 'true')
    assert.equal(await statusFilter.inputValue(), 'assigned')
    assert.equal(await assignment(64).getAttribute('aria-selected'), 'true')
    assert.equal(await workspace.locator('tbody tr').count(), 100)
    assert.equal(await scrollTop(), assignmentPosition)
    assert.equal(await tableScroll.evaluate(el => el.scrollLeft), 95)
}

async function checkQuestionState() {
    await testing.click()
    await question(100).waitFor()
    assert.equal(await search.inputValue(), 'Вопрос')
    assert.equal(await question(64).getAttribute('aria-selected'), 'true')
    assert.equal(await scrollTop(), questionPosition)
    assert.equal(await workspace.locator('tbody tr').count(), 100)
    assert.deepEqual(questionRequests, [['', 0], ['Вопрос', 0], ['Вопрос', 50]])
}

for (const name of ['Курсы', 'Опросы']) {
    await navigation.getByRole('button', { name, exact: true }).click()
    await workspace.getByRole('heading', { name, exact: true }).waitFor()
    await workspace.getByText(/Раздел находится в разработке/).waitFor()
    assert.equal(await page.locator('aside nav').count(), 0)
    assert.equal(await search.count(), 0)
}
await checkQuestionState()
await personnel.click()
assert.equal(await administrators.getAttribute('aria-current'), 'page')
await checkPersonnelTable(0.4)
assert.equal(await search.inputValue(), 'ivanov+1')
assert.equal(await employeeAccount.getAttribute('aria-selected'), 'true')
await items.filter({hasText:'Сотрудники'}).click()
assert.equal(await workspace.getByLabel('Поиск').inputValue(),'')
assert.equal(await selectedRows.count(), 0)
await administrators.click()
assert.equal(await workspace.getByLabel('Поиск').inputValue(),'ivanov+1')
assert.equal(await employeeAccount.getAttribute('aria-selected'), 'true')
await items.filter({hasText:'Сотрудники'}).click()
await page.getByLabel('Поиск',{exact:true}).fill('Работает')
await page.waitForResponse(r => new URL(r.url()).searchParams.get('q') === 'Работает')
await page.getByRole('row',{name:'Иванов 50'}).waitFor()
assert.equal(await page.getByText(/страница/i).count(),0)
await bottom()
await page.getByRole('alert').waitFor()
assert.equal(await workspace.locator('tbody tr').count(),50)
await page.getByRole('button',{name:'Повторить',exact:true}).click()
for (const n of [100,150,200,250]) {
    await page.getByRole('row',{name:'Иванов '+n,exact:true}).waitFor()
    await bottom()
}
await page.waitForTimeout(150)
assert.deepEqual(requests,[0,50,50,100,150,200])
assert.equal(await workspace.locator('tbody tr').count(),250)
assert.equal(await workspace.locator('tbody tr').evaluateAll(rows=>new Set(rows.map(r=>r.dataset.recordId)).size),250)
const employee51 = workspace.getByRole('row', { name: 'Иванов 51', exact: true })
await employee51.click()
assert.equal(await page.locator('dialog').evaluate(d => d.open), false)
const staffPosition = await scrollTop()
assert.ok(staffPosition > 0)
await checkQuestionState()
await personnel.click()
await checkPersonnelTable(0.11)
assert.equal(await employee51.getAttribute('aria-selected'), 'true')
assert.equal(await search.inputValue(), 'Работает')
assert.equal(await scrollTop(), staffPosition)
assert.equal(await workspace.locator('tbody tr').count(), 250)
assert.deepEqual(requests, [0, 50, 50, 100, 150, 200])
const blankCell = employee51.locator('td').nth(1)
const box = await blankCell.boundingBox()
await blankCell.dblclick({ position: { x: box.width - 3, y: box.height - 3 } })
assert.equal(await page.locator('dialog').evaluate(d=>d.open),true);
await page.getByLabel('Уволен',{exact:true}).check();await page.getByRole('button',{name:'Сохранить',exact:true}).click();await page.getByRole('button',{name:'Закрыть карточку',exact:true}).click();
await page.getByRole('row',{name:'Иванов 250',exact:true}).waitFor();assert.equal(await page.getByLabel('Поиск',{exact:true}).inputValue(),'Работает');assert.equal(await page.getByLabel('Статус',{exact:true}).count(),0);await page.getByRole('row',{name:'Иванов 51',exact:true}).waitFor({state:'detached'});
assert.equal(await page.getByRole('button',{name:'Новая запись',exact:true}).evaluate(e=>document.activeElement===e),true);
const position = await tableScroll.evaluate(el=>el.scrollTop)
assert.ok(position>0)
await page.getByRole('button',{name:'Организации',exact:true}).click();await page.getByRole('row',{name:'Компания',exact:true}).waitFor();await page.getByRole('navigation',{name:'Меню персонала'}).getByRole('button',{name:'Сотрудники',exact:true}).click();await page.getByRole('row',{name:'Иванов 250',exact:true}).waitFor();
assert.equal(await tableScroll.evaluate(el=>el.scrollTop),position)

// Сохранение сотрудника во вложенной карточке обновляет оба кадровых списка.
await administrators.click()
await employeeAccount.dblclick()
const parentCard = page.getByRole('dialog', { name: 'ivanov+1 — Администратор' })
await parentCard.getByRole('button', { name: 'Иванов Иван' }).dblclick()
const nestedCard = page.getByRole('dialog', { name: 'Иванов 01 — Сотрудник' })
await nestedCard.getByLabel('Фамилия', { exact: true }).fill('Сидоров')
// Запись снова попала в выборку до очередного обновления таблицы.
rows[50].is_dismiss = false
await nestedCard.getByRole('button', { name: 'Сохранить и закрыть' }).click()
await parentCard.getByRole('button', { name: 'Сидоров 01' }).waitFor()
await page.keyboard.press('Escape')
await employeeAccount.getByText('Сидоров 01').waitFor()
assert.equal(await employeeAccount.getAttribute('aria-selected'), 'true')
await items.filter({ hasText: 'Сотрудники' }).click()
await workspace.getByRole('row', { name: 'Сидоров 01' }).waitFor()
await employee51.waitFor()
assert.equal(await selectedRows.count(), 0)
assert.equal(await workspace.locator('tbody tr').count(), 250)
assert.deepEqual(requests.slice(-5), [0, 50, 100, 150, 200])
await checkQuestionState()
// Изменения в скрытой аналитике объединяются в одно обновление.
assert.equal(reports.length, 4)
await analyticsMenu.click()
await generated.waitFor()
assert.equal(reports.length, 5)
assert.deepEqual(reports[4], reports[3])
assert.equal(await reportValidity.inputValue(), 'current')
await action(filterPanel, 'Сбросить').click()
await applied.getByText('Активные фильтры (0)').waitFor()
await generated.waitFor()
assert.equal(reports[5].report, 'summary')
assert.deepEqual(reports[5].filters, {})
assert.equal(await reportValidity.inputValue(), '')
// После кадровых изменений перечитываем обе страницы с прежним отбором.
assignmentRows[64].collaborator_fullname = 'Петров Алексей'
await assignmentMenu.click()
await assignment(64).getByText('Петров Алексей').waitFor()
await checkAssignmentState()
assert.deepEqual(assignmentRequests.slice(5), [
    ['Петров', 'assigned', 0], ['Петров', 'assigned', 50]
])
await bankMenu.click()
await personnel.click()
await page.getByRole('row',{name:'Иванов 52',exact:true}).dblclick()
const surname = page.getByLabel('Фамилия',{exact:true})
await surname.fill('Петров')
const prompt = page.getByRole('dialog',{name:'Внимание'})
const dismiss = prompt.getByRole('button',{name:'Отмена'})
await page.keyboard.press('Escape')
await prompt.getByText('Сохранить изменения?').waitFor()
assert.equal(await dismiss.evaluate(el=>document.activeElement===el),true)
await page.keyboard.press('Escape')
await prompt.waitFor({state:'hidden'})
assert.equal(await surname.evaluate(el=>document.activeElement===el),true)
for (const action of ['Закрыть подтверждение','Отмена']) {
    await page.getByRole('button',{name:'Закрыть карточку'}).click()
    await prompt.getByRole('button',{name:action}).click()
    assert.equal(await surname.inputValue(),'Петров')
}
await page.keyboard.press('Escape')
await prompt.getByRole('button',{name:'Нет'}).click()
await page.getByRole('dialog').waitFor({state:'hidden'})
await page.waitForFunction(()=>document.activeElement?.getAttribute('aria-label')==='Иванов 52')
await page.getByRole('row',{name:'Иванов 52',exact:true}).focus();await page.keyboard.press('Enter');
await page.getByRole('button',{name:'Должности и история'}).click()
await page.getByText('Должности не назначены.').waitFor()
const historyTable=page.getByRole('table',{name:'Кадровая история'})
await historyTable.getByRole('cell',{name:'65',exact:true}).waitFor()
const firstEvent=await historyTable.locator('tbody tr').first().locator('td').allTextContents()
assert.deepEqual(firstEvent.slice(0,6),['65','Назначение','18.12.2026','Эксперт','Отдел','Компания'])
assert.match(firstEvent[6],/^\d{2}\.12\.2026 \d{2}:05$/)
assert.deepEqual(await historyTable.locator('tbody tr:nth-child(-n+4) td:nth-child(2)').allTextContents(),
    ['Назначение','Открепление','Установлена основная должность','Снята основная должность'])
await historyTable.getByRole('cell',{name:'16',exact:true}).scrollIntoViewIfNeeded()
await historyTable.getByRole('cell',{name:'1',exact:true}).waitFor()
await page.setViewportSize({width:375,height:812})
assert.ok(await historyTable.evaluate(t=>t.parentElement.scrollWidth>t.parentElement.clientWidth))
assert.ok(await page.locator('dialog').evaluate(d=>d.scrollWidth<=d.clientWidth))
assert.equal(await page.locator('dialog').evaluate(d=>d.open),true);await page.getByRole('button',{name:'Закрыть карточку',exact:true}).click();await page.setViewportSize({width:375,height:812});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
const mobileMenu = await items.evaluateAll(buttons => buttons.map(button => button.getBoundingClientRect()))
await checkPersonnelTable(0.11)
assert.ok(await tableScroll.evaluate(el => el.scrollWidth > el.clientWidth))
assert.equal(mobileMenu[0].top, mobileMenu[1].top)
assert.equal(mobileMenu[2].top - mobileMenu[1].bottom, 8)
await page.getByRole('button',{name:'Курсы',exact:true}).click();await page.getByText('Раздел находится в разработке. Функциональность появится в следующих версиях LMS.',{exact:true}).waitFor();const touchContext=await browser.newContext({hasTouch:true,viewport:{width:375,height:812}});const touch=await touchContext.newPage();await touch.route('**/api/**',mock);await touch.goto(`http://127.0.0.1:${server.address().port}/`);await touch.getByRole('row',{name:'Иванов 50',exact:true}).scrollIntoViewIfNeeded()
const touchOpen = touch.getByRole('button', { name: 'Открыть выбранную запись' })
await touch.getByRole('row', { name: 'Иванов 51', exact: true }).tap()
await touchOpen.tap()
assert.equal(await touch.locator('dialog').evaluate(d => d.open), true)
await touch.keyboard.press('Escape')
await touch.getByRole('button', { name: 'Тестирование', exact: true }).tap()
await touch.getByRole('button', { name: 'Результаты', exact: true }).tap()
const touchList = touch.getByRole('main')
await touchList.getByRole('row', { name: 'Смирнов 2', exact: true }).tap()
await touchOpen.tap()
const summary = touch.getByRole('dialog', { name: /Охрана труда & 1.*Смирнов 2/ })
await summary.getByRole('button', { name: 'Закрыть карточку' }).tap()
await touchList.locator('button:focus').waitFor()
assert.ok(await touchOpen.evaluate(el => document.activeElement === el))
await touchList.getByRole('button', { name: 'Фильтры' }).tap()
const panel = touchList.getByRole('form', { name: 'Фильтры результатов' })
assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth))
assert.ok(await touchList.locator('[data-list-scroll]').evaluate(el =>
    el.scrollWidth > el.clientWidth && el.clientHeight > 0))
const fits = await touch.evaluate(() => {
    return document.documentElement.scrollWidth <= innerWidth
})
assert.ok(fits)
await action(touch, 'Аналитика').tap()
await touchList.getByText(/Сформировано/).waitFor()
await action(touchList, 'Дополнительные фильтры').tap()
const surface = touchList.locator('[data-list-scroll]')
assert.ok(await surface.evaluate(node => node.scrollWidth <= node.clientWidth))
await action(touchList, 'Выбрать · Тесты').tap()
const lookup = touch.getByRole('dialog')
await lookup.getByRole('checkbox').first().tap()
assert.ok(await lookup.evaluate(node => node.scrollWidth <= node.clientWidth))
await action(lookup, 'Выбрать').tap()
await touchContext.close()
console.log('PASS Firefox: состояние разделов и таблиц, вложенные карточки, сброс выделения, фокус, Escape и мобильная ширина')
}finally{await browser?.close();await new Promise(r=>server.close(r))}
