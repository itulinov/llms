import {firefox} from '../admin/node_modules/playwright/index.mjs';
import {createServer} from 'node:http';import {readFile} from 'node:fs/promises';import {resolve,extname} from 'node:path';import assert from 'node:assert/strict';
const root=resolve(import.meta.dirname,'../admin/dist');
const server=createServer(async(req,res)=>{try{const path=resolve(root,'.'+(req.url==='/'?'/index.html':req.url));if(!path.startsWith(root+'/'))throw Error();res.setHeader('Content-Type',extname(path)==='.js'?'application/javascript':extname(path)==='.css'?'text/css':'text/html');res.end(await readFile(path))}catch{res.statusCode=404;res.end()}});await new Promise(r=>server.listen(0,'127.0.0.1',r));let browser;
try{browser=await firefox.launch();const page=await browser.newPage();page.setDefaultTimeout(10000);page.on('pageerror',e=>console.error(e.message));
let releaseCreation
let orgCreations = 0
let positionCreations = 0
const pendingCreation = new Promise(resolve => { releaseCreation = resolve })
const audit={created_at:'2021-10-25T01:34:00Z',created_by:'creator',updated_by:'editor'}
const org={...audit,id:'org',name:'Организация',updated_at:'2026-11-13T00:00:00.000001Z'};
let transfers=0
const sub={org_name:org.name,...audit,id:'sub',name:'Разработка',org_id:'org',parent_id:null,status:'active',updated_at:org.updated_at};
const commons = [
    {...audit,id:'a',code:'A1',name:'Эксперт',status:'archive',updated_at:org.updated_at},
    {...audit,id:'b',code:'B2',name:'Эксперт',status:'plan',updated_at:org.updated_at},
    {...audit,id:'c',code:'C3',name:'Инженер',status:'active',updated_at:org.updated_at}
]
const staff=Array.from({length:105},(_,i)=>({id:'person'+i,fullname:'Кандидат '+i}))
staff.push({id:'employee',fullname:'Иванов Иван',lastname:'Иванов',is_dismiss:true,updated_at:org.updated_at})
const employeeName=id=>staff.find(item=>item.id===id)?.fullname ?? null
let position={...audit,id:'pos',name:'Разработчик',org_id:org.id,org_name:org.name,subdivision_name:sub.name,subdivision_id:'sub',status:'active',collaborator_id:null,updated_at:org.updated_at};
await page.route('**/api/**',async route=>{const r=route.request(),url=new URL(r.url()),path=url.pathname;let data;
if(path==='/api/auth/me')data={id:'a',login:'admin',role:'admin'};
else if(path==='/api/admin/health')data={status:'ok',database:'connected'};
else if(path==='/api/admin/accounts/by-login') {
    const login=url.searchParams.get('login')
    if(login==='creator') return route.fulfill({status:404,json:{}})
    assert.equal(login,'editor')
    data={id:'a',login,role:'admin',is_active:true,created_at:audit.created_at,updated_at:org.updated_at,
        collaborator_id:null,fullname:null}
}
else if(path==='/api/admin/position_commons') {
    if(r.method()==='POST') {
        data={...audit,...r.postDataJSON(),id:'new',updated_at:org.updated_at}
        commons.push(data)
    } else {
        const q=url.searchParams.get('q') || ''
        const items=commons.filter(x=>x.name.includes(q)||x.code.includes(q))
        const start=Number(url.searchParams.get('offset'))
        data={items:items.slice(start,start+50),total:items.length}
    }
}
else if(path.startsWith('/api/admin/position_commons/')) data=commons.find(x=>path.endsWith('/'+x.id))
else if(path==='/api/admin/positions/pos' && r.method()==='PUT') {
    const body=r.postDataJSON()
    const common=commons.find(x=>x.id===body.position_common_id)
    position={...position,...body,collaborator_fullname:employeeName(body.collaborator_id),position_common_name:common?.name || null}
    if (body.subdivision_id==='qa') position.subdivision_name='Тестирование'
    data=position
}
else if(r.method()==='POST' && ['/api/admin/orgs','/api/admin/subdivisions','/api/admin/positions'].includes(path)){
    if (path==='/api/admin/positions') positionCreations++
    if (path==='/api/admin/orgs') {
        orgCreations++
        await pendingCreation
    }
    data={...r.postDataJSON(),id:'new',updated_at:org.updated_at}
    if (path==='/api/admin/positions') data.collaborator_fullname=employeeName(data.collaborator_id)
}
else if(path==='/api/admin/orgs/org')data=org;
else if(path.endsWith('/transfer-preview')) {
    const body=r.postDataJSON()
    assert.equal(body.org_id,'org0')
    data={org_name:'Компания 0',parent_name:body.parent_id?'Продажи':null,subdivisions:3+transfers,
        positions:24,employees:21,revision:'version'+transfers}
}
else if(path.endsWith('/transfer')){
    const body=r.postDataJSON()
    assert.equal(body.parent_id,'target')
    assert.equal(body.revision,'version'+transfers)
    if(++transfers===1) return route.fulfill({status:409,json:{error:'transfer_changed'}})
    data={...sub,org_id:'org0',org_name:'Компания 0',parent_id:'target',parent_name:'Продажи'}
}
else if(path.endsWith('/transfer-history')){
    data={items:[{id:1,actor_login:'admin',old_org_name:org.name,new_org_name:'Компания 0',
        new_parent_name:'Продажи',transferred_at:org.updated_at}],total:1}
}
else if(path==='/api/admin/subdivisions/sub'){
    if(r.method()==='PUT')return route.fulfill({status:409,json:{}})
    data=sub
}
else if(path==='/api/admin/orgs' && url.searchParams.has('q')){
    const start = Number(url.searchParams.get('offset'))
    const items = Array.from({length:60},(_,i)=>({id:'org'+i,name:'Компания '+i}))
    data={items:items.slice(start,start+50),total:items.length}
}
else if(path==='/api/admin/orgs')data={items:[org],total:1};
else if(path==='/api/admin/subdivisions'){
    const orgId=url.searchParams.get('org_id')
    const item=orgId==='org0' ? {...sub,id:'target',org_id:orgId,org_name:'Компания 0',name:'Продажи'} : sub
    const items=orgId==='org' ? [sub,{...sub,id:'qa',name:'Тестирование'}] : [item]
    data={items,total:items.length}
}
else if(path==='/api/admin/orgs/org0') data={id:'org0',name:'Компания 0'}
else if(path==='/api/admin/subdivisions/target') data={...sub,id:'target',org_id:'org0',name:'Продажи'}
else if(path==='/api/admin/positions')data={items:[position],total:1};
else if(path==='/api/admin/collaborators' && !url.searchParams.has('status'))data={items:[{id:'employee',fullname:'Иванов Иван'}],total:1};
else if(path==='/api/admin/collaborators'){
    const options=staff.filter(item=>item.fullname.includes(url.searchParams.get('q') || ''))
    const start = Number(url.searchParams.get('offset'))
    data={items:options.slice(start,start+50),total:options.length}
}
else if(path.startsWith('/api/admin/collaborators/'))data=staff.find(item=>path.endsWith('/'+item.id))
else data=position;
await route.fulfill({status:200,json:data});});
await page.goto(`http://127.0.0.1:${server.address().port}/`);
await page.getByRole('navigation',{name:'Разделы LMS'}).getByRole('button',{name:'Персонал',exact:true}).click();
const main = page.getByRole('main');
const menu = page.getByRole('navigation', {name:'Меню персонала'});
let employeeLayout;
for (const [name, row, count] of [
    ['Сотрудники', 'Иванов Иван', 5],
    ['Организации', 'Организация', 3],
    ['Подразделения', 'Разработка', 5],
    ['Типовые должности', 'Инженер', 3],
    ['Должности', 'Разработчик', 7]
]) {
    await menu.getByRole('button', {name, exact:true}).click();
    await main.getByRole('row', {name:row, exact:true}).waitFor();
    assert.equal(await main.getByRole('heading').count(), 0);
    assert.equal(await main.getByText(/^Всего:/).count(), 0);
    assert.equal(await main.getByRole('textbox').count(), 1);
    await main.locator('header').getByPlaceholder('Поиск').waitFor();
    await main.locator('header').getByRole('button', {name:'Новая запись'}).waitFor();
    assert.equal(await main.getByRole('columnheader').count(), count);
    const layout = await main.locator('table').evaluate(table => {
        const bounds = table.getBoundingClientRect();
        return {
            left: bounds.left, top: bounds.top,
            height: table.rows[1].getBoundingClientRect().height,
            font: getComputedStyle(table).fontSize,
            header: getComputedStyle(table.rows[0].cells[0]).backgroundColor
        };
    });
    employeeLayout ??= layout;
    assert.deepEqual(layout, employeeLayout, name);
    await page.setViewportSize({width:375,height:812});
    assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth), true);
    assert.ok(await main.locator('table').evaluate(t=>t.parentElement.scrollWidth>t.parentElement.clientWidth));
    await page.setViewportSize({width:1280,height:720});
}
const dialog = page.getByRole('dialog')
const close = dialog.getByRole('button',{name:'Закрыть карточку'})
const prompt = page.getByRole('dialog',{name:'Внимание'})
const yes = prompt.getByRole('button',{name:'Да'})
const save = dialog.getByRole('button',{name:'Сохранить',exact:true})
async function checkHint(label, message) {
    const icon=dialog.getByRole('button',{name:'Ошибка в поле «'+label+'»'})
    const field=label==='Название' ? dialog.getByLabel(label,{exact:true}) : icon.locator('..')
    await icon.hover()
    const tooltip=dialog.getByRole('tooltip',{name:message})
    await tooltip.waitFor()
    assert.equal(await field.getAttribute('aria-describedby'), await tooltip.getAttribute('id'))
    assert.equal(await field.getAttribute('aria-invalid'),'true')
    assert.ok(await icon.locator('img').evaluate(img=>img.complete && img.naturalWidth===22 && img.naturalHeight===22))
    const input=await field.boundingBox()
    const cross=await icon.boundingBox()
    assert.ok(cross.x >= input.x+input.width-30 && cross.x+cross.width <= input.x+input.width)
    assert.ok(cross.y >= input.y && cross.y+cross.height <= input.y+input.height)
}
async function pickRelation(objectName, text) {
    await page.getByRole('button',{name:'Выбрать '+objectName,exact:true}).click()
    const picker=page.getByRole('dialog',{name:'Выбор объекта'})
    const search=picker.getByPlaceholder('Поиск')
    await search.fill(text)
    const row=picker.getByRole('row').filter({has:page.getByRole('gridcell',{name:text,exact:true})})
    if (objectName==='организацию') {
        await row.click()
        await picker.getByRole('button',{name:'Применить'}).click()
    } else await row.dblclick()
    await picker.waitFor({state:'hidden'})
}
async function checkFieldOrder(section) {
    const labels = await dialog.locator('form > div:first-child label').evaluateAll(
        fields => fields.map(field => field.firstChild.textContent.trim())
    )
    assert.deepEqual(labels, ['Код', 'Название', section === 'Организации' ? 'Отображаемое название' : 'Статус'])
}
for (const [section,row,type] of [
    ['Организации','Организация','Организация'],
    ['Типовые должности','Инженер','Типовая должность'],
    ['Подразделения','Разработка','Подразделение'],
    ['Должности','Разработчик','Должность']
]) {
    await menu.getByRole('button',{name:section,exact:true}).click()
    await main.getByRole('row',{name:row,exact:true}).dblclick()
    await dialog.getByRole('heading',{name:row+' — '+type}).waitFor()
    await checkFieldOrder(section)
    await dialog.locator('header').getByText('Сохранить',{exact:true}).waitFor()
    const nav = dialog.getByRole('navigation',{name:'Разделы карточки'})
    assert.equal(await nav.locator('[aria-current=page]').innerText(),'Общие сведения')
    assert.equal((await nav.locator('..').boundingBox()).width,247)
    assert.deepEqual(await dialog.locator('dl[aria-label="Сведения о карточке"] button').allTextContents(),['creator','editor'])
    const name = dialog.getByLabel('Название',{exact:true})
    assert.equal((await name.boundingBox()).height,28)
    if (section==='Подразделения') {
        assert.equal(await dialog.getByRole('button',{name:'Выбрать организацию'}).count(),0)
        const more=dialog.getByRole('button',{name:'Дополнительные действия'})
        const transferMenu=page.getByRole('menuitem',{name:'Перенести в другую организацию'})
        await name.fill('Изменение')
        await more.click()
        page.once('dialog',d=>d.dismiss())
        await transferMenu.click()
        assert.equal(await page.getByRole('dialog',{name:'Перенос подразделения'}).count(),0)
        await close.click()
        await yes.click()
        assert.equal(await name.inputValue(),'Изменение')
        await dialog.locator('header').getByRole('alert').waitFor()
        page.once('dialog',d=>d.accept())
        await dialog.getByText('Загрузить актуальную карточку').click()
        await page.waitForFunction(()=>document.querySelector('dialog input[aria-label="Название"]').value==='Разработка')
        await page.setViewportSize({width:375,height:812})
        await more.click()
        await transferMenu.click()
        const move=page.getByRole('dialog',{name:'Перенос подразделения'})
        const submit=move.getByRole('button',{name:'Перенести',exact:true})
        assert.ok(await submit.isDisabled())
        assert.ok(await move.getByRole('button',{name:'Выбрать родительское подразделение'}).isDisabled())
        const excluded=page.waitForRequest(r=>r.url().includes('orgs?exclude_id=org'))
        await pickRelation('новую организацию','Компания 0')
        await excluded
        await move.getByText('21',{exact:true}).waitFor()
        assert.ok(await move.evaluate(el=>el.scrollWidth<=el.clientWidth))
        await move.getByRole('button',{name:'Выбрать родительское подразделение'}).click()
        await page.getByRole('dialog',{name:'Выбор объекта'}).getByRole('row',{name:/Продажи/}).dblclick()
        page.once('dialog',d=>d.dismiss())
        await submit.click()
        assert.equal(transfers,0)
        page.once('dialog',d=>d.accept())
        await submit.click()
        await move.getByText(/Структура изменилась/).waitFor()
        await move.getByText('4',{exact:true}).waitFor()
        page.once('dialog',d=>d.accept())
        await submit.click()
        await move.waitFor({state:'hidden'})
        await dialog.getByRole('button',{name:'Компания 0',exact:true}).waitFor()
        await nav.getByRole('button',{name:'История переносов'}).click()
        await dialog.getByRole('table',{name:'История переносов'}).getByText('admin').waitFor()
        assert.equal(transfers,2)
        assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth))
        await page.setViewportSize({width:1280,height:720})
    }
    if (section==='Должности') {
        const editorLink=dialog.getByRole('button',{name:'editor',exact:true})
        await editorLink.click()
        const account=page.getByRole('dialog',{name:'editor — Администратор'})
        await account.getByText('Администратор',{exact:true}).waitFor()
        assert.equal(await account.getByRole('button',{name:'Сохранить',exact:true}).count(),1)
        assert.equal(await account.locator('time').count(),2)
        assert.equal(await account.locator('dt').filter({hasText:'Сотрудник'}).locator('+ dd').textContent(),'')
        await page.keyboard.press('Escape')
        await page.waitForFunction(()=>document.activeElement.textContent==='editor')
        await dialog.getByRole('button',{name:'creator',exact:true}).click()
        await page.getByText('Администратор не найден',{exact:true}).waitFor()
        await page.keyboard.press('Escape')
        await dialog.locator('dd').getByText('Разработка').waitFor()
        const picker = page.getByRole('dialog',{name:'Выбор объекта'})
        const choose = page.getByRole('button',{name:'Выбрать типовую должность'})
        const field=dialog.locator('dl').filter({hasText:'Типовая должность'}).locator('dd')
        const clear=field.getByRole('button',{name:'Очистить типовую должность'})
        const menuItem=page.getByRole('menuitem',{name:'Очистить'})
        async function checkEmpty() {
            assert.equal(await field.textContent(),'')
            assert.equal(await clear.count(),0)
        }
        const search = picker.getByLabel('Поиск: Типовая должность')
        const rowFor = name => picker.getByRole('row',{name})
        await page.setViewportSize({width:1600,height:900})
        await choose.click()
        assert.ok(await search.evaluate(el=>document.activeElement===el))
        assert.deepEqual(await picker.getByRole('columnheader').allTextContents(),['Название','Статус'])
        assert.deepEqual(await picker.evaluate(el=>[el.offsetWidth,el.offsetHeight]),[960,740])
        assert.equal(await picker.getByRole('button').count(),3)
        assert.equal(await picker.locator('svg').count(),1)
        await rowFor('Эксперт План').waitFor()
        assert.equal(await rowFor('Не выбрано').count(),0)
        assert.ok(await picker.getByRole('button',{name:'Применить'}).isDisabled())
        await search.fill('B2')
        await rowFor('Эксперт План').waitFor()
        assert.equal(await rowFor('Эксперт Архив').count(),0)
        await search.press('ArrowDown')
        assert.equal(await rowFor('Эксперт План').getAttribute('aria-selected'),'true')
        await page.keyboard.press('Escape')
        await checkEmpty()
        assert.equal(await choose.evaluate(el=>getComputedStyle(el).outlineStyle),'none')
        await choose.click()
        await rowFor('Эксперт План').click()
        const rowColor = name => rowFor(name).evaluate(el=>getComputedStyle(el).backgroundColor)
        await rowFor('Эксперт Архив').hover()
        assert.equal(await rowColor('Эксперт План'),'rgb(243, 246, 255)')
        assert.equal(await rowColor('Эксперт Архив'),'rgb(220, 232, 255)')
        await rowFor('Эксперт План').hover()
        assert.equal(await rowColor('Эксперт План'),'rgb(220, 232, 255)')
        await picker.getByRole('button',{name:'Отмена'}).click()
        await checkEmpty()
        await choose.click()
        const originalLength=commons.length
        commons.push(...Array.from({length:60},(_,i)=>({id:'extra'+i,code:'T'+i,name:'Пример '+i,status:'active'})))
        await search.fill('Пример')
        await rowFor('Пример 49 Действует').scrollIntoViewIfNeeded()
        await rowFor('Пример 59 Действует').waitFor()
        commons.length=originalLength
        await search.fill('missing')
        await picker.getByText('Ничего не найдено').waitFor()
        await picker.getByRole('button',{name:'Закрыть окно выбора'}).click()
        await page.setViewportSize({width:1280,height:720})
        await field.click({button:'right'})
        assert.equal(await menuItem.count(),0)
        async function saveCommon(id) {
            const submitted=page.waitForRequest(r=>r.method()==='PUT' && r.url().endsWith('/positions/pos'))
            await save.click()
            assert.equal((await submitted).postDataJSON().position_common_id,id)
            await dialog.locator('button[type=submit]:enabled').waitFor()
        }
        await choose.click()
        await rowFor('Эксперт Архив').click()
        await picker.getByRole('button',{name:'Применить'}).click()
        await saveCommon('a')
        await choose.click()
        await rowFor('Эксперт Архив').waitFor()
        assert.equal(await rowFor('Эксперт Архив').getAttribute('aria-selected'),'true')
        await search.fill('B2')
        await rowFor('Эксперт План').waitFor()
        await search.press('ArrowDown')
        await page.keyboard.press('Enter')
        await saveCommon('b')

        const expert=field.getByRole('button',{name:'Эксперт',exact:true})
        const department=dialog.getByRole('button',{name:'Разработка',exact:true})
        const border=button=>button.evaluate(el=>getComputedStyle(el.closest('dd')).borderColor)
        const normal=await border(expert)
        await expert.hover()
        assert.equal(await border(expert),normal)
        await expert.click()
        await department.hover()
        assert.equal(await border(expert),normal)
        assert.equal(await border(department),normal)
        assert.equal(await expert.evaluate(el=>getComputedStyle(el).outlineStyle),'none')
        await expert.click({button:'right'})
        await menuItem.waitFor()
        await page.keyboard.press('Escape')
        await menuItem.waitFor({state:'hidden'})
        await expert.press('Shift+F10')
        await menuItem.waitFor()
        await name.click()
        await menuItem.waitFor({state:'hidden'})
        await expert.click({button:'right'})
        await menuItem.click()
        await checkEmpty()
        assert.equal(position.position_common_id,'b')
        await close.click()
        await prompt.getByRole('button',{name:'Нет'}).click()
        await main.getByRole('row',{name:row,exact:true}).dblclick()
        await expert.waitFor()
        await clear.click()
        await checkEmpty()
        await saveCommon(null)
        await name.fill('')
        assert.equal(await nav.getByRole('button',{name:'Закрепление сотрудника'}).count(),0)
        await close.click()
        await yes.click()
        assert.equal(await name.evaluate(el=>el.validity.valueMissing && document.activeElement===el),true)
        await close.click()
        await prompt.getByRole('button',{name:'Нет'}).click()
        await main.getByRole('row',{name:row,exact:true}).dblclick()
        break
    }
    await close.click()
}
await dialog.getByRole('button',{name:'Выбрать сотрудника'}).waitFor()
assert.equal(await dialog.getByText('Кадровая дата').count(),0)
assert.deepEqual(await dialog.locator('form dt').allTextContents(),['Сотрудник','Типовая должность','Подразделение'])
const lookup=page.waitForRequest(r=>r.url().includes('collaborators?status=all'))
await dialog.getByRole('button',{name:'Выбрать сотрудника'}).click()
await lookup
const picker=page.getByRole('dialog',{name:'Выбор объекта'})
assert.deepEqual(await picker.getByRole('columnheader').allTextContents(),['ФИО','Код','Основная должность','Подразделение','Статус'])
for (const i of [49,99])
    await picker.getByText('Кандидат '+i,{exact:true}).scrollIntoViewIfNeeded()
await picker.getByRole('row',{name:/Иванов Иван.*Уволен/}).dblclick()
assert.equal(position.collaborator_id,null)
await dialog.getByRole('button',{name:'Иванов Иван',exact:true}).dblclick()
await page.getByRole('dialog',{name:'Иванов Иван — Сотрудник'}).waitFor()
await page.keyboard.press('Escape')
await dialog.getByRole('button',{name:'Разработка',exact:true}).click({button:'right'})
await page.getByRole('menuitem',{name:'Очистить'}).click()
await save.click()
await checkHint('Подразделение','Выберите подразделение')
assert.equal(await dialog.getByText('Организация',{exact:true}).count(),0)
const scoped=page.waitForRequest(r=>r.url().includes('subdivisions?org_id=org&'))
await pickRelation('подразделение','Тестирование')
await scoped
assert.equal(position.subdivision_id,'sub')
const transfer=page.waitForRequest(r=>r.method()==='PUT' && r.url().endsWith('/positions/pos'))
await save.click()
const moveBody=(await transfer).postDataJSON()
assert.ok(!('org_id' in moveBody))
assert.equal(moveBody.subdivision_id,'qa')
assert.equal(moveBody.collaborator_id,'employee')
await dialog.locator('button[type=submit]:enabled').waitFor()
await close.click()
// Раздел и подразделение называются одинаково. Выбор связи оставляет нас в «Персонале».
const rail = page.getByRole('navigation', { name: 'Разделы LMS' })
const testing = rail.getByRole('button', { name: 'Тестирование', exact: true })
assert.equal(await testing.getAttribute('aria-current'), null)
assert.equal(await rail.getByRole('button', { name: 'Персонал' }).getAttribute('aria-current'), 'page')
const positionRow = main.getByRole('row', { name: 'Разработчик', exact: true })
await positionRow.getByRole('cell', { name: 'Тестирование', exact: true }).waitFor()
await positionRow.dblclick()
await dialog.getByRole('button',{name:'Тестирование',exact:true}).waitFor()
await dialog.getByRole('button',{name:'Иванов Иван',exact:true}).waitFor()
await pickRelation('сотрудника','Кандидат 10')
await close.click()
await prompt.getByRole('button',{name:'Нет'}).click()
assert.equal(position.collaborator_id,'employee')
await main.getByRole('row',{name:'Разработчик',exact:true}).dblclick()
await dialog.getByRole('button',{name:'Иванов Иван',exact:true}).click({button:'right'})
await page.getByRole('menuitem',{name:'Очистить'}).click()
assert.equal(position.collaborator_id,'employee')
const detached=page.waitForRequest(r=>r.method()==='PUT' && r.url().endsWith('/positions/pos'))
await save.click()
assert.equal((await detached).postDataJSON().collaborator_id,null)
await dialog.locator('button[type=submit]:enabled').waitFor()
await page.setViewportSize({width:375,height:812});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
await page.getByRole('button',{name:'Закрыть карточку',exact:true}).click();
for (const [section,title,type] of [
    ['Организации','Новая организация','Организация'],
    ['Типовые должности','Новая типовая должность','Типовая должность'],
    ['Должности','Новая должность','Должность'],
    ['Подразделения','Новое подразделение','Подразделение']
]) {
    await menu.getByRole('button',{name:section,exact:true}).click()
    await main.getByRole('button',{name:'Новая запись'}).click()
    await dialog.getByRole('heading',{name:title}).waitFor()
    assert.deepEqual(await dialog.locator('dl[aria-label="Сведения о карточке"] dd').allTextContents(),['—','—'])
    await checkFieldOrder(section)
    const indicators=dialog.getByRole('button',{name:/Ошибка в поле/})
    const warning=dialog.locator('header').getByText('Проверьте поля.',{exact:true})
    if (section==='Должности') {
        assert.equal(await indicators.count(),0)
        await save.click()
        await warning.waitFor()
        assert.equal(await indicators.count(),2)
        await checkHint('Название','Укажите название должности')
        await checkHint('Подразделение','Выберите подразделение')
        assert.equal(await dialog.getByText('Организация',{exact:true}).count(),0)
        assert.ok(await dialog.getByRole('button',{name:'Выбрать подразделение'}).isEnabled())
        await dialog.getByLabel('Название',{exact:true}).fill('   ')
        await dialog.getByRole('button',{name:'Сохранить и закрыть'}).click()
        assert.equal(await indicators.count(),2)
    }
    await dialog.getByLabel('Название',{exact:true}).fill('Пример')
    if (section==='Типовые должности') {
        const status = dialog.getByLabel('Статус')
        assert.equal(await status.inputValue(),'active')
        assert.deepEqual(await status.locator('option').allTextContents(),['Действует','План','Архив'])
        await status.selectOption('archive')
    } else if (section==='Подразделения') {
        await save.click()
        await checkHint('Организация','Выберите организацию')
        await pickRelation('родительское подразделение','Разработка')
        await dialog.getByRole('button',{name:'Организация',exact:true}).waitFor()
        await pickRelation('организацию','Компания 0')
        assert.equal(await dialog.getByRole('button',{name:'Разработка',exact:true}).count(),0)
        await pickRelation('родительское подразделение','Продажи')
    } else if (section==='Должности') {
        assert.equal(await indicators.count(),1)
        await checkHint('Подразделение','Выберите подразделение')
        await close.click()
        await yes.click()
        await warning.waitFor()
        assert.equal(positionCreations,0)
        await pickRelation('сотрудника','Иванов Иван')
        await dialog.getByRole('button',{name:'Очистить сотрудника'}).click()
        await pickRelation('сотрудника','Кандидат 10')
        const unscoped=page.waitForRequest(r=>r.url().includes('/subdivisions?') && !new URL(r.url()).searchParams.has('org_id'))
        await pickRelation('подразделение','Разработка')
        await unscoped
        await warning.waitFor({state:'hidden'})
        assert.equal(await indicators.count(),0)
        await dialog.getByRole('button',{name:'Очистить подразделение'}).click()
        await checkHint('Подразделение','Выберите подразделение')
        await pickRelation('подразделение','Разработка')
        assert.equal(await indicators.count(),0)
        await page.getByRole('button',{name:'Выбрать типовую должность'}).click()
        const picker=page.getByRole('dialog',{name:'Выбор объекта'})
        assert.ok(await picker.evaluate(el=>el.scrollWidth<=el.clientWidth))
        await picker.getByRole('row',{name:'Инженер Действует'}).dblclick()
        await dialog.getByRole('button',{name:'Очистить типовую должность'}).click()
        await page.getByRole('button',{name:'Выбрать типовую должность'}).click()
        await picker.getByRole('row',{name:'Инженер Действует'}).dblclick()
    }
    assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth))
    if (section==='Организации') {
        await close.click()
        const creation = page.waitForRequest(r=>r.method()==='POST' && r.url().endsWith('/orgs'))
        await yes.click()
        assert.equal((await creation).postDataJSON().name,'Пример')
        await dialog.locator('header').getByText('Загрузка…',{exact:true}).waitFor()
        assert.ok(await save.isDisabled())
        await page.keyboard.press('Escape')
        await close.click()
        assert.equal(await prompt.count(),0)
        assert.ok(await dialog.isVisible())
        releaseCreation()
        await dialog.waitFor({state:'hidden'})
        assert.equal(orgCreations,1)
        continue
    }
    const created = page.waitForRequest(r=>r.method()==='POST')
    await save.click()
    const body = (await created).postDataJSON()
    if (section==='Должности') {
        assert.equal(positionCreations,1)
        assert.equal(body.position_common_id,'c')
        assert.equal(body.collaborator_id,'person10')
        assert.ok(!('org_id' in body))
        assert.equal(body.subdivision_id,'sub')
    }
    if (section==='Подразделения') {
        assert.equal(body.org_id,'org0')
        assert.equal(body.parent_id,'target')
    }
    if (section==='Типовые должности') assert.equal(body.status,'archive')
    await dialog.getByRole('heading',{name:'Пример — '+type}).waitFor()
    await close.click()
}
await page.getByRole('button',{name:'Подразделения',exact:true}).click();
await page.getByRole('row',{name:'Разработка',exact:true}).waitFor();
await main.getByRole('button',{name:'Новая запись'}).click()
await dialog.getByRole('button',{name:'Выбрать организацию'}).click()
const orgs = page.getByRole('grid',{name:'Организация'})
await orgs.getByRole('row',{name:'Компания 49'}).scrollIntoViewIfNeeded()
const last = orgs.getByRole('row',{name:'Компания 59'})
await last.focus()
await page.keyboard.press('Enter')
await dialog.getByRole('button',{name:'Компания 59',exact:true}).waitFor()
console.log('PASS Firefox: таблицы оргструктуры, назначения, мобильная навигация');
}finally{await browser?.close();await new Promise(r=>server.close(r))}
