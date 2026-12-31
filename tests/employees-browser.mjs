import {firefox} from '../admin/node_modules/playwright/index.mjs';
import {createServer} from 'node:http';import {readFile} from 'node:fs/promises';import {resolve,extname} from 'node:path';import assert from 'node:assert/strict';
const root=resolve(import.meta.dirname,'../admin/dist');
const server=createServer(async(req,res)=>{try{const path=resolve(root,'.'+(req.url==='/'?'/index.html':req.url));if(!path.startsWith(root+'/'))throw Error();res.setHeader('Content-Type',extname(path)==='.js'?'application/javascript':extname(path)==='.css'?'text/css':'text/html');res.end(await readFile(path))}catch{res.statusCode=404;res.end()}});await new Promise(r=>server.listen(0,'127.0.0.1',r));let browser;
try{browser=await firefox.launch();const page=await browser.newPage({hasTouch:true,locale:'en-US',timezoneId:'Europe/Moscow'});page.setDefaultTimeout(10000);let record={id:'one',lastname:'Иванов',fullname:'Иванов',is_dismiss:true,created_at:'2021-10-24T22:34:20Z',created_by:'creator',updated_at:'2026-11-13T00:00:00.000001Z',account:{id:'a',login:'creator'},sex:'legacy',birth_date:'1986-07-16'};let conflict=false;let warning=false;
const assignedTests = ['completed', 'expired', 'cancelled'].map((status, i) => ({
    id: crypto.randomUUID(), collaborator_fullname: 'Иванов',
    test_name: 'Тест ' + (i + 1), version: 1, status, source_type: 'manual',
    attempts_started: 1, attempts_limit: 1, assigned_at: '2026-11-13T00:00:00Z'
}))
const assignmentQueries = []
const related = {
    '/api/admin/position_commons/common': {id:'common',name:'Специалист',status:'active'},
    '/api/admin/positions/p': {position_common_id:'common',position_common_name:'Специалист',id:'p',name:'Инженер',subdivision_id:'s',status:'active'},
    '/api/admin/subdivisions/root': {id:'root',name:'Дирекция',org_id:'o',org_name:'Компания',status:'active'},
    '/api/admin/subdivisions/s': {id:'s',name:'Отдел',org_id:'o',status:'active'},
    '/api/admin/orgs/o': {id:'o',name:'Компания'}
}
const longDepartment = 'Департамент по обучению сотрудников и развитию профессиональных компетенций'
record.has_multiple_positions=true
let mainWrites=0
const assigned=[{id:'p',name:'Инженер'},{id:'other',name:'Эксперт'}]
const historyEvents=[]
record.subdivision_id='s'
record.subdivision_name=longDepartment
let missingPosition = false
page.on('dialog',async d=>{if(d.message().includes('При возвращении'))warning=true;await d.accept()});
await page.route('**/api/**',async route=>{const r=route.request(),path=new URL(r.url()).pathname;let status=200,data;
if(path==='/api/auth/me')data={id:'a',login:'creator',role:'admin'};else if(path==='/api/admin/health')data={status:'ok',database:'connected'};else if(path.endsWith('/position-history'))data={items:historyEvents,total:historyEvents.length};else if(path.endsWith('/positions'))data={collaborator:record,positions:assigned};
else if(path==='/api/admin/test-assignments'){
    assignmentQueries.push(Object.fromEntries(new URL(r.url()).searchParams))
    data = { items: assignedTests, total: assignedTests.length }
}
else if(path==='/api/admin/positions/other'){
    if(r.method()==='PUT') assigned[1].name=r.postDataJSON().name
    data={...assigned[1],status:'active',subdivision_id:'s',org_id:'o',updated_at:record.updated_at}
}
else if(path==='/api/admin/accounts/by-login'){
    const login=new URL(r.url()).searchParams.get('login')
    assert.equal(login,'creator')
    data={id:'a',login,role:'admin',is_active:true,collaborator_id:record.id,fullname:record.fullname,
        created_at:record.created_at,updated_at:record.updated_at}
}
else if(path.endsWith('/main-position')){
    mainWrites++
    const selected=assigned.find(p=>p.id===r.postDataJSON().position_id)
    if (conflict || !selected) {
        status=409
        data={error:'Conflict'}
    } else {
        record={...record,position_id:selected.id,position_name:selected.name,subdivision_id:'s',
            subdivision_path:[{id:'root',name:'Дирекция'},{id:'s',name:'Отдел'}],
            subdivision_name:'Отдел',org_id:'o',org_name:'Компания',main_position_id:selected.id,updated_by:'manager',updated_at:'2026-11-14T01:15:00Z'}
        data={collaborator:record,positions:assigned}
    }
}
else if (related[path]) {
    if (missingPosition && path.endsWith('/positions/p')) status = 404
    if (r.method()==='PUT') {
        assert.ok(['/api/admin/orgs/o','/api/admin/subdivisions/s','/api/admin/position_commons/common'].includes(path))
        related[path].name = r.postDataJSON().name
        if (path.endsWith('/orgs/o')) record.org_name = related[path].name
        else if (path.endsWith('/subdivisions/s')) {
            record.subdivision_name = related[path].name
            record.subdivision_path.at(-1).name = related[path].name
        }
        else related['/api/admin/positions/p'].position_common_name = related[path].name
    }
    data=related[path]
    if (path.endsWith('/subdivisions/s')) data={...data,org_name:related['/api/admin/orgs/o'].name}
    if (path.endsWith('/positions/p')) data={...data,org_id:'o',org_name:related['/api/admin/orgs/o'].name,
        subdivision_name:related['/api/admin/subdivisions/s'].name}
} else if (path==='/api/admin/subdivisions') data={items:[],total:0}
else if(path==='/api/admin/collaborators/one/password'){
    assert.equal(r.method(),'PUT')
    assert.deepEqual(r.postDataJSON(),{password:'valid-password-123',updated_at:record.updated_at})
    data={updated_at:'2026-12-18T02:13:59Z',updated_by:'creator'}
    record={...record,...data}
}
else if(path==='/api/admin/collaborators' && r.method()==='POST'){
    const {portal_password, ...fields}=r.postDataJSON()
    record={...fields,id:fields.lastname,fullname:fields.lastname,updated_at:'2026-12-19T00:00:00Z'}
    status=201
    data={id:record.id}
}
else if(path==='/api/admin/collaborators')data={items:[record],total:1};else if(r.method()==='PUT'){if(r.postDataJSON().login==='taken'){status=409;data={error:'employee_login_taken'}}else if(conflict){status=409;data={error:'Conflict'}}else{record={...record,...r.postDataJSON(),updated_by:'editor',updated_at:'2026-12-17T02:13:59Z'};delete record.portal_password;record.account=null;data={id:record.id}}}else data=record;
await route.fulfill({status,json:data});});
await page.goto(`http://127.0.0.1:${server.address().port}/`);
const row = page.getByRole('row', {name:'Иванов', exact:true});
await row.dblclick();
const nav = page.getByRole('navigation', {name:'Разделы карточки'});
const general = nav.getByRole('button', {name:'Общие сведения'});
assert.equal(await nav.getByRole('button',{name:'Доступ в LMS'}).count(),0)
const assignedTab = nav.getByRole('button', { name: 'Назначенные тесты' })
const assignTest = page.getByRole('button', { name: 'Назначить тест', exact: true })
assert.ok(await assignTest.isDisabled())
assert.deepEqual(await nav.getByRole('button').allTextContents(), [
    'Общие сведения', 'Должности и история', 'Назначенные тесты',
    'Результаты тестирования'
])
await assignedTab.tap()
const testList = page.getByRole('region', { name: 'Связанные назначения' })
for (const title of ['Завершён', 'Срок истёк', 'Отменён']) {
    await testList.getByRole('img', { name: title }).waitFor()
}
assert.deepEqual(assignmentQueries, [{ collaborator_id: 'one', limit: '50', offset: '0' }])
assert.equal(await testList.locator('tbody tr').count(), 3)
await general.click()
const birthDate = page.getByLabel('Дата рождения', {exact:true});
const sex = page.getByLabel('Пол', {exact:true});
assert.equal(await sex.inputValue(), 'legacy');
assert.equal(await birthDate.inputValue(), '16.07.1986');
const workPath = page.getByRole('list',{name:'Штатное расписание'})
assert.equal(await workPath.count(),0)
const metadata = page.locator('dl[aria-label="Сведения о карточке"]')
assert.deepEqual(await metadata.locator('dt').allTextContents(), ['Создана', 'Изменена'])
assert.deepEqual(await metadata.locator('time').allTextContents(), ['25.10.2021 01:34', '13.11.2026 03:00'])
assert.deepEqual(await metadata.locator('button').allTextContents(), ['creator'])
const more=page.getByRole('button',{name:'Дополнительные действия'})
assert.equal(await more.count(),0)
assert.equal(await page.locator('input[type=password]').count(),0)
const departmentField=page.getByRole('button',{name:longDepartment,exact:true})
const workFields=page.locator('dl').filter({hasText:'Основная должность'})
async function checkEmptyWorkFields() {
    const fields=workFields.locator('dd')
    assert.deepEqual(await fields.allTextContents(),['','',''])
    assert.deepEqual(await fields.evaluateAll(nodes=>nodes.map(node=>node.offsetHeight)),[28,28,28])
}
const desktop=page.viewportSize()
for (const size of [desktop,{width:1920,height:900},{width:375,height:812}]) {
    await page.setViewportSize(size)
    assert.deepEqual(await workFields.locator('dd').evaluateAll(fields=>fields.map(f=>f.offsetHeight)),[28,28,28])
    const loginBox=await page.getByLabel('Логин',{exact:true}).boundingBox()
    const adminBox=await page.locator('dt').filter({hasText:'Администратор'}).locator('+ dd').boundingBox()
    assert.equal(adminBox.height,28)
    assert.equal(adminBox.x,loginBox.x)
    assert.equal(adminBox.width,loginBox.width)
    assert.ok(adminBox.y>loginBox.y+loginBox.height && adminBox.y-loginBox.y<80)
    assert.ok(await workFields.evaluate(el=>el.scrollWidth<=el.clientWidth))
    assert.ok(await departmentField.evaluate(el=>{
        const css=getComputedStyle(el)
        return el.scrollWidth>el.clientWidth && css.whiteSpace==='nowrap' &&
            css.overflowX==='hidden' && css.textOverflow==='clip'
    }))
}
await page.setViewportSize(desktop)
await departmentField.dblclick()
const linkedDepartment=page.getByRole('dialog',{name:'Отдел — Подразделение'})
await linkedDepartment.waitFor()
await page.keyboard.press('Escape')
await linkedDepartment.waitFor({state:'hidden'})
const surname=page.getByLabel('Фамилия',{exact:true})
await surname.fill('Черновик')
const author=metadata.getByRole('button',{name:'creator'})
await author.click()
const userCard=page.getByRole('dialog',{name:'creator — Администратор'})
await userCard.getByRole('button',{name:'Закрыть карточку'}).click()
const linkedAdmin=page.locator('dt').filter({hasText:'Администратор'}).locator('+ dd')
assert.equal(await linkedAdmin.getByRole('button').count(),1)
await linkedAdmin.getByRole('button',{name:'creator'}).dblclick()
await userCard.getByRole('button',{name:'Иванов',exact:true}).dblclick()
await page.locator('dialog[open] form').nth(2).waitFor()
const employeeForms=await page.locator('dialog[open] form').evaluateAll(forms=>forms.map(f=>f.id))
assert.equal(new Set(employeeForms).size,3)
assert.equal(await page.locator('dialog[open]').last().getByRole('button',{name:'Сохранить',exact:true}).evaluate(b=>b.form.id),employeeForms[2])
await page.keyboard.press('Escape')
await userCard.getByRole('button',{name:'Закрыть карточку'}).click()
await author.waitFor()
assert.equal(await surname.inputValue(),'Черновик')
await surname.fill('Иванов')
const mainPositionField=workFields.locator('dd').first()
assert.equal(await mainPositionField.textContent(),'')
await mainPositionField.dblclick()
assert.equal(await page.locator('dialog[open]').count(),1)
const calendarButton = page.getByRole('button', {name:'Открыть календарь: Дата рождения'});
await calendarButton.click();
const calendar = page.getByRole('region', {name:'Календарь'});
assert.deepEqual(await calendar.locator('span').filter({hasText:/^(Пн|Вт|Ср|Чт|Пт|Сб|Вс)$/}).allTextContents(), [
    'Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'
]);
assert.equal(await calendar.getByRole('option', {name:'Июль'}).evaluate(option => option.selected), true);
assert.equal(await calendar.locator('button[aria-pressed]').count(), 42)
assert.equal(await calendar.getByRole('button', {name:/16 июля 1986/}).getAttribute('aria-pressed'), 'true')
const year = calendar.getByLabel('Год', {exact:true})
await calendar.getByRole('button', {name:'Следующий год'}).click()
assert.equal(await year.inputValue(), '1987')
await year.fill('2024')
await year.press('Enter')
await calendar.getByLabel('Месяц', {exact:true}).selectOption('1')
await calendar.getByRole('button', {name:/29 февраля 2024/}).waitFor()
await calendar.getByRole('button', {name:'Следующий месяц'}).click()
const leapDay = calendar.getByRole('button', {name:/29 февраля 2024/})
assert.equal(await leapDay.getAttribute('data-outside'), 'true')
await leapDay.click()
assert.equal(await birthDate.inputValue(), '29.02.2024')
await calendar.waitFor({state:'hidden'})
await birthDate.fill('16.07.1986')
for (const size of [{width:375,height:812}, desktop]) {
    await page.setViewportSize(size)
    await calendarButton.click()
    const box = await calendar.boundingBox()
    assert.ok(box.x >= 0 && box.x + box.width <= size.width)
    assert.ok(box.y >= 0 && box.y + box.height <= size.height)
    await page.keyboard.press('Escape')
}
await calendarButton.click()
await page.keyboard.press('Escape');
await calendar.waitFor({state:'hidden'});
assert.equal(await page.getByRole('dialog').evaluate(dialog => dialog.open), true);
await calendarButton.click();
await calendar.getByRole('button', {name:/17 июля 1986/}).click();
assert.equal(await birthDate.inputValue(), '17.07.1986');
await sex.selectOption('female');
await birthDate.fill('03.02.1990');
const positionArrow=page.getByTitle('Должности и история',{exact:true})
await positionArrow.click()
assert.equal(await page.locator('dialog[open]').count(),1)
await page.getByRole('heading', {name:'Должности',exact:true}).waitFor();
const positionsTable=page.getByRole('table',{name:'Должности',exact:true})
const engineerRow=positionsTable.getByRole('row').filter({hasText:'Инженер'})
await page.getByText('Событий пока нет.').waitFor()
const engineerRadio=engineerRow.getByRole('radio')
const expertRadio=positionsTable.getByRole('radio',{name:/Эксперт/})
await engineerRadio.waitFor()
assert.deepEqual(await positionsTable.locator('th').allTextContents(),['Основная','Должность'])
assert.equal(await positionsTable.getByRole('button').count(),2)
const expertLink=positionsTable.getByRole('button',{name:'Эксперт',exact:true})
await expertLink.hover()
assert.equal(await expertLink.evaluate(el=>getComputedStyle(el).textDecorationLine),'underline')
await expertLink.click()
const expertCard=page.getByRole('dialog',{name:'Эксперт — Должность'})
historyEvents.push({id:'h',event_seq:1,event_type:'assigned',date:'2026-11-13',
    created_at:record.updated_at,position_id:'other',position_name:'Эксперт'})
await expertCard.getByLabel('Название',{exact:true}).fill('Эксперт отдела')
await page.locator('dialog[open]').last().getByRole('button',{name:'Сохранить и закрыть'}).click()
await positionsTable.getByRole('button',{name:'Эксперт отдела'}).waitFor()
const pastPosition=page.getByRole('table',{name:'Кадровая история'}).getByRole('button',{name:'Эксперт',exact:true})
await pastPosition.tap()
await page.getByRole('dialog',{name:'Эксперт отдела — Должность'}).waitFor()
await page.keyboard.press('Escape')
await pastPosition.waitFor()
assert.equal(mainWrites,0)
assert.equal(await page.getByText('Обновить назначения').count(),0)
assert.equal(await positionsTable.locator(':checked').count(),0)
await engineerRadio.click()
await metadata.getByText('manager', {exact:true}).waitFor()
assert.equal(await metadata.locator('time').last().innerText(), '14.11.2026 04:15')
await general.click();
assert.equal(await sex.inputValue(), 'female');
assert.equal(await birthDate.inputValue(), '03.02.1990');
const employee = page.getByRole('dialog',{name:'Иванов — Сотрудник'})
assert.deepEqual(await workPath.getByRole('button').allTextContents(),['Компания','Дирекция','Отдел','Инженер'])
for (const [label,type] of [['Компания','Организация'],['Дирекция','Подразделение'],['Отдел','Подразделение'],['Инженер','Должность']]) {
    const link = workPath.getByRole('button',{name:label,exact:true})
    await link.click()
    const opened = page.getByRole('dialog',{name:label+' — '+type})
    await opened.waitFor()
    await page.keyboard.press('Escape')
    await opened.waitFor({state:'hidden'})
}
const position = workFields.getByRole('button',{name:'Инженер',exact:true})
assert.ok(await positionArrow.locator('img').evaluate(img=>img.naturalWidth===6 && img.naturalHeight===12))
await positionArrow.click()
const checkedPosition=positionsTable.locator('input:checked:enabled')
await checkedPosition.waitFor()
assert.equal(await checkedPosition.inputValue(),'p')
await engineerRadio.click()
assert.equal(mainWrites,1)
conflict=true
await expertRadio.click()
await page.getByRole('alert').filter({hasText:'Конфликт версии'}).waitFor()
assert.equal(await checkedPosition.inputValue(),'p')
conflict=false
await page.setViewportSize({width:375,height:812})
assert.ok(await positionsTable.evaluate(t=>t.offsetWidth<=t.parentElement.clientWidth))
await expertRadio.tap()
await positionsTable.locator('input[value="other"]:checked:enabled').waitFor()
assert.equal(await checkedPosition.inputValue(),'other')
await general.click()
await workPath.getByRole('button',{name:'Эксперт отдела'}).waitFor()
assert.ok(await workPath.evaluate(el=>el.scrollWidth<=el.clientWidth))
await positionArrow.tap()
await checkedPosition.waitFor()
await engineerRadio.tap()
await positionsTable.locator('input[value="p"]:checked:enabled').waitFor()
assert.equal(await checkedPosition.inputValue(),'p')
await page.setViewportSize(desktop)
await general.click()
assigned.pop()
await positionArrow.click()
await engineerRadio.waitFor()
assert.equal(await positionsTable.locator('tbody tr').count(),1)
assert.ok(await engineerRadio.isChecked())
assigned.push({id:'other',name:'Эксперт'})
await general.click()
assert.equal(await birthDate.inputValue(),'03.02.1990')
await position.click()
assert.equal(await page.locator('dialog[open]').count(),1)
for (const [label,type] of [['Инженер','Должность'],['Отдел','Подразделение'],['Компания','Организация']]) {
    const field = workFields.getByRole('button',{name:label,exact:true})
    await field.dblclick()
    const child = page.getByRole('dialog',{name:label+' — '+type})
    await child.waitFor()
    assert.equal(await child.getByLabel('Название',{exact:true}).inputValue(),label)
    if (type==='Организация') {
        await child.getByLabel('Название',{exact:true}).fill('Новая компания')
        await child.getByRole('button',{name:'Закрыть карточку'}).click()
        await page.getByRole('dialog',{name:'Внимание'}).getByRole('button',{name:'Да'}).click()
        await workPath.getByRole('button',{name:'Новая компания'}).waitFor()
    } else {
        await page.keyboard.press('Escape')
        await child.waitFor({state:'hidden'})
        await page.waitForFunction(text=>document.activeElement?.textContent===text,label)
    }
    assert.equal(await birthDate.inputValue(),'03.02.1990')
    assert.equal(await sex.inputValue(),'female')
}
// Четыре уровня открыты одновременно. Сохраняем только организацию.
const positionCard = page.getByRole('dialog',{name:'Инженер — Должность'})
const departmentCard = page.getByRole('dialog',{name:'Отдел — Подразделение'})
const companyCard = page.getByRole('dialog',{name:/ — Организация$/})
const relation = (card,name) => card.getByRole('button',{name,exact:true})
const codeField = card => card.getByLabel('Код',{exact:true})
await position.dblclick()
await codeField(positionCard).fill('draft-position')
await relation(positionCard,'Специалист').dblclick()
const commonCard = page.getByRole('dialog',{name:/ — Типовая должность$/})
await commonCard.getByLabel('Название',{exact:true}).fill('Старший специалист')
await page.keyboard.press('Escape')
await page.getByRole('dialog',{name:'Внимание'}).getByRole('button',{name:'Да'}).click()
await relation(positionCard,'Старший специалист').waitFor()
assert.equal(await codeField(positionCard).inputValue(),'draft-position')
assert.equal(await relation(positionCard,'Новая компания').count(),0)
await relation(positionCard,'Отдел').dblclick()
await codeField(departmentCard).fill('draft-department')
await relation(departmentCard,'Новая компания').dblclick()
await companyCard.waitFor()
const forms = await page.locator('dialog[open] form').evaluateAll(nodes=>nodes.map(n=>n.id))
assert.equal(forms.length,4)
assert.equal(new Set(forms).size,4)
await companyCard.getByLabel('Название',{exact:true}).fill('Головная компания')
const savedOrg = page.waitForResponse(r=>r.request().method()==='PUT' && r.url().endsWith('/orgs/o'))
await relation(companyCard,'Сохранить и закрыть').click()
await savedOrg
await companyCard.waitFor({state:'hidden'})
for (const [card,draft] of [[departmentCard,'draft-department'],[positionCard,'draft-position']]) {
    await relation(card,card===departmentCard?'Головная компания':'Отдел').waitFor()
    assert.equal(await codeField(card).inputValue(),draft)
    await page.keyboard.press('Escape')
    await page.getByRole('dialog',{name:'Внимание'}).getByRole('button',{name:'Нет'}).click()
}
await relation(workPath,'Головная компания').waitFor()
await relation(workFields,'Головная компания').waitFor()
assert.equal(await birthDate.inputValue(),'03.02.1990')
missingPosition = true
await position.press('Enter')
await page.getByText('Объект не найден.').waitFor()
await page.keyboard.press('Escape')
await employee.waitFor()
missingPosition = false
await page.keyboard.press('Escape')
await page.getByRole('dialog',{name:'Внимание'}).getByRole('button',{name:'Отмена'}).click()
const staffLogin = page.getByLabel('Логин', {exact:true});
await staffLogin.focus();
assert.equal(await staffLogin.evaluate(field => getComputedStyle(field).outlineStyle), 'none');
await page.keyboard.press('Tab');
assert.equal(await page.getByLabel('Email', {exact:true}).evaluate(field => field === document.activeElement), true);
await page.keyboard.press('Tab');
assert.equal(await page.getByLabel('Код', {exact:true}).evaluate(field => field === document.activeElement), true);

await staffLogin.fill('taken');
await page.getByRole('button', {name:'Сохранить и закрыть', exact:true}).click();
await page.locator('header').getByRole('alert').getByText('Этот кадровый логин уже используется.').waitFor();
assert.equal(await staffLogin.getAttribute('aria-invalid'), 'true');
assert.equal(await staffLogin.inputValue(), 'taken');
assert.equal(await birthDate.inputValue(), '03.02.1990');
assert.equal(await page.getByRole('button', {name:'Загрузить актуальную карточку'}).count(), 0);
await staffLogin.fill('ivanov.staff');
assert.equal(await staffLogin.getAttribute('aria-invalid'), 'false');

await page.getByLabel('Уволен',{exact:true}).uncheck();
assert.ok(await assignTest.isDisabled())
const saved = page.waitForResponse(response => response.request().method() === 'PUT');
await page.getByRole('button',{name:'Сохранить',exact:true}).click();
const requestBody = (await saved).request().postDataJSON()
assert.equal(requestBody.updated_at, '2026-11-14T01:15:00Z')
assert.ok(!('created_by' in requestBody || 'updated_by' in requestBody))
await metadata.getByText('editor', {exact:true}).waitFor()
assert.deepEqual(await metadata.locator('time').allTextContents(), ['25.10.2021 01:34', '17.12.2026 05:13'])
assert.deepEqual(await metadata.locator('button').allTextContents(), ['creator', 'editor'])
const box = await metadata.boundingBox()
assert.equal(box.x, 2)
assert.ok(Math.abs(box.y + box.height - page.viewportSize().height) < 1)
assert.equal(warning, true);
assert.equal(record.sex, 'female');
assert.equal(record.login, 'ivanov.staff');
assert.equal(record.birth_date, '1990-02-03');
const closeCard = page.getByRole('button',{name:'Закрыть карточку',exact:true})
const prompt = page.getByRole('dialog',{name:'Внимание'})
const adminField=page.locator('dt').filter({hasText:'Администратор'}).locator('+ dd')
assert.equal(await adminField.textContent(),'')
assert.equal(await adminField.locator('button').count(),0)
async function passwordMenu(){
    await more.click()
    await page.getByRole('menuitem',{name:'Изменить пароль'}).click()
}
await surname.fill('Черновик')
await assignTest.tap()
const newAssignment = page.getByRole('dialog', {name:'Новое назначение теста'})
await newAssignment.getByText('Иванов', {exact:true}).waitFor()
await page.keyboard.press('Escape')
await newAssignment.waitFor({state:'hidden'})
assert.ok(await assignTest.evaluate(node => node === document.activeElement))
assert.equal(await surname.inputValue(), 'Черновик')
await passwordMenu()
const passwordDialog=page.getByRole('dialog',{name:'Изменить пароль',exact:true})
const newPassword=passwordDialog.getByLabel('Новый пароль',{exact:true})
await newPassword.fill('cancelled-password')
assert.equal(await passwordDialog.getByRole('button',{name:'Отмена'}).count(),0)
const closePassword=passwordDialog.getByRole('button',{name:'Закрыть окно смены пароля'})
await closePassword.hover()
assert.deepEqual(await closePassword.evaluate(button=>{
    const style=getComputedStyle(button)
    return [style.backgroundColor,style.color]
}),['rgb(196, 43, 28)','rgb(255, 255, 255)'])
await closePassword.click()
await passwordDialog.waitFor({state:'hidden'})
await passwordMenu()
assert.equal(await newPassword.inputValue(),'')
await newPassword.fill('valid-password-123')
const applyPassword=passwordDialog.getByRole('button',{name:'Сохранить',exact:true})
await applyPassword.click()
await passwordDialog.getByRole('button',{name:/Ошибка в поле/}).hover()
await passwordDialog.getByRole('tooltip').filter({hasText:'Пароли должны совпадать.'}).waitFor()
await passwordDialog.getByLabel('Подтверждение пароля',{exact:true}).fill('valid-password-123')
await applyPassword.click()
await employee.getByText('Пароль успешно изменён').waitFor()
assert.equal(await surname.inputValue(),'Черновик')
assert.equal(record.lastname,'Иванов')
assert.equal(await metadata.locator('time').last().innerText(),'18.12.2026 05:13')
await surname.fill('Иванов')
const cardSave=page.waitForRequest(r=>r.method()==='PUT')
await page.getByRole('button',{name:'Сохранить',exact:true}).click()
const savedBody=(await cardSave).postDataJSON()
assert.equal(savedBody.updated_at,'2026-12-18T02:13:59Z')
assert.ok(!('portal_confirm' in savedBody || 'portal_password' in savedBody))
await metadata.getByText('editor',{exact:true}).waitFor()
await page.setViewportSize({width:375,height:812});
assert.equal(await page.getByRole('dialog').evaluate(node => node.scrollWidth <= node.clientWidth), true);
await position.scrollIntoViewIfNeeded()
const scrollBefore = await employee.evaluate(node => node.scrollTop)
await position.tap()
await relation(positionCard,'Отдел').tap()
await relation(departmentCard,'Головная компания').press('Enter')
await companyCard.waitFor()
await page.keyboard.press('Escape')
await departmentCard.getByLabel('Название',{exact:true}).fill('Новый отдел')
await page.keyboard.press('Escape')
await prompt.getByRole('button',{name:'Да'}).click()
await relation(positionCard,'Новый отдел').waitFor()
await page.keyboard.press('Escape')
await relation(workPath,'Новый отдел').waitFor()
await relation(workFields,'Новый отдел').waitFor()
await page.waitForFunction(()=>document.activeElement?.textContent==='Инженер')
assert.equal(await employee.evaluate(node=>node.scrollTop),scrollBefore)
conflict = true;
await page.getByLabel('Фамилия',{exact:true}).fill('Петров');
await page.getByRole('button',{name:'Сохранить',exact:true}).click();
await page.getByRole('button',{name:'Загрузить актуальную карточку',exact:true}).waitFor();
assert.equal(await page.getByLabel('Фамилия',{exact:true}).inputValue(),'Петров');
await closeCard.click()
await prompt.getByRole('button',{name:'Нет'}).click()
await page.waitForFunction(() => document.activeElement?.getAttribute('data-record-id') === 'one');
conflict = false
await row.dblclick()
const historyTab=nav.getByRole('button',{name:'Должности и история'})
const saveEmployee=employee.getByRole('button',{name:'Сохранить',exact:true})
await surname.fill('')
await historyTab.click()
await saveEmployee.click()
await surname.waitFor()
await employee.getByRole('button',{name:'Ошибка в поле «Фамилия»'}).waitFor()
await surname.fill('Иванов')
await staffLogin.fill('from-history')
await historyTab.click()
const savedFromHistory=page.waitForResponse(r=>r.request().method()==='PUT' && r.url().endsWith('/collaborators/one'))
await saveEmployee.click()
await savedFromHistory
await employee.locator('button[type=submit]:enabled').waitFor()
assert.equal(record.login,'from-history')
assert.equal(await historyTab.getAttribute('aria-current'),'page')
await positionsTable.waitFor()
await general.click()
await staffLogin.fill('final')
await nav.getByRole('button',{name:'Должности и история'}).click()
await closeCard.click()
assert.ok(await prompt.evaluate(node => node.scrollWidth <= node.clientWidth))
await prompt.getByRole('button',{name:'Да'}).click()
await page.getByRole('dialog').waitFor({state:'hidden'})
assert.equal(record.login,'final')
record.login=null
record.position_name='Старший инженер по обслуживанию технологического оборудования предприятия'
await row.dblclick()
const longPosition=workFields.getByRole('button',{name:record.position_name,exact:true})
assert.ok(await longPosition.evaluate(el=>el.scrollWidth>el.clientWidth))
assert.ok(await workPath.evaluate(el=>el.scrollWidth<=el.clientWidth))
const textBox=await longPosition.boundingBox()
const arrowBox=await positionArrow.boundingBox()
assert.ok(Math.abs(textBox.x+textBox.width-arrowBox.x)<1)
await positionArrow.tap()
await page.getByRole('heading',{name:'Должности',exact:true}).waitFor()
await general.click()
await closeCard.click()
await employee.waitFor({state:'hidden'})
record.has_multiple_positions=false
await row.dblclick()
await longPosition.waitFor()
assert.equal(await positionArrow.count(),0)
await staffLogin.fill('unsaved')
await passwordMenu()
await page.getByText('Для установки пароля укажите и сохраните логин.').waitFor()
assert.equal(await passwordDialog.count(),0)
await closeCard.click()
await prompt.getByRole('button',{name:'Нет'}).click()
await employee.waitFor({state:'hidden'})
Object.assign(record,{position_id:null,position_name:null,subdivision_id:null,subdivision_name:null,org_id:null,org_name:null})
await row.dblclick()
await surname.waitFor()
await checkEmptyWorkFields()
await closeCard.click()
await employee.waitFor({state:'hidden'})
for (const password of ['valid-password-123','']) {
    await page.getByRole('button',{name:'Новая запись',exact:true}).click()
    const card=page.getByRole('dialog',{name:'Новый сотрудник'})
    const initialPassword=card.getByLabel('Новый пароль портала')
    await initialPassword.waitFor()
    assert.equal(await card.getByRole('button', { name: 'Результаты тестирования' }).count(), 0)
    await checkEmptyWorkFields()
    assert.equal(await positionArrow.count(),0)
    assert.equal(await more.count(),0)
    assert.equal(await card.getByText(/12 до 128|Пароль можно задать позже/).count(),0)
    const saveAndClose=card.getByRole('button',{name:'Сохранить и закрыть'})
    const indicators=card.getByRole('button',{name:/Ошибка в поле/})
    assert.equal(await indicators.count(),0)
    if (password) {
        await card.getByRole('button',{name:'Сохранить',exact:true}).click()
        assert.equal(await indicators.count(),2)
        for (const [label,input] of [['Фамилия',surname],['Логин',staffLogin]]) {
            const icon=card.getByRole('button',{name:'Ошибка в поле «'+label+'»'})
            assert.ok(await icon.locator('img').evaluate(img=>img.complete && img.naturalWidth===22 && img.naturalHeight===22))
            await icon.hover()
            const hint=card.getByRole('tooltip')
            await hint.waitFor()
            assert.equal(await hint.innerText(),'Поле должно быть заполнено')
            assert.equal(await input.getAttribute('aria-describedby'),await hint.getAttribute('id'))
            const field=await input.boundingBox()
            const cross=await icon.boundingBox()
            assert.ok(cross.x >= field.x+field.width-30 && cross.x+cross.width <= field.x+field.width)
            assert.ok(cross.y >= field.y && cross.y+cross.height <= field.y+field.height)
        }
        await surname.fill('   ')
        await staffLogin.fill('   ')
        await saveAndClose.click()
        assert.equal(await indicators.count(),2)
        await staffLogin.fill('sidorov')
        assert.equal(await indicators.count(),1)
        assert.equal(await surname.getAttribute('aria-invalid'),'true')
    }
    await surname.fill(password ? 'Сидоров' : 'Петров')
    if (!password) {
        await closeCard.click()
        await prompt.getByRole('button',{name:'Да'}).click()
        await indicators.waitFor()
        assert.equal(await staffLogin.getAttribute('aria-invalid'),'true')
        await staffLogin.fill('petrov')
    }
    assert.equal(await indicators.count(),0)
    if (password) {
        await initialPassword.fill('short')
        await saveAndClose.click()
        const error=card.locator('header').getByRole('alert')
        await error.waitFor()
        assert.equal(await error.innerText(),'Пароль должен содержать от 12 до 128 символов.')
        assert.equal(await card.locator('form').getByRole('alert').count(),0)
        await initialPassword.fill(password)
        await card.getByLabel('Подтверждение пароля').fill(password)
    }
    const creation=page.waitForRequest(r=>r.method()==='POST' && r.url().endsWith('/collaborators'))
    await saveAndClose.click()
    const body=(await creation).postDataJSON()
    assert.equal(body.portal_password,password || undefined)
    assert.ok(!('portal_confirm' in body))
    await card.waitFor({state:'hidden'})
}
console.log('PASS Firefox employees: разделы, черновик, персональные поля, доступ, конфликт и фокус');
}finally{await browser?.close();await new Promise(r=>server.close(r))}
