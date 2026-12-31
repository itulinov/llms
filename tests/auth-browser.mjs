// Сначала: cd admin && npm install && npx playwright install firefox
import { firefox } from '../admin/node_modules/playwright/index.mjs';
import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { resolve, extname } from 'node:path';
import assert from 'node:assert/strict';
const root=resolve(import.meta.dirname,'..');
const server=createServer(async(req,res)=>{
 const url=new URL(req.url,'http://localhost');
 const path=url.pathname.startsWith('/portal/')?url.pathname.slice(1):'admin/dist'+url.pathname;
 try {const file=resolve(root,path.endsWith('/')?path+'index.html':path);if(!file.startsWith(root+'/'))throw Error();const data=await readFile(file);res.setHeader('Content-Type',({'.js':'application/javascript','.css':'text/css','.html':'text/html'})[extname(file)]||'application/octet-stream');res.end(data);}catch{res.statusCode=404;res.end();}
});
await new Promise(r=>server.listen(0,'127.0.0.1',r));
let browser;
try {
 browser=await firefox.launch();
 await checkSelfAssignment(browser, `http://127.0.0.1:${server.address().port}`);
 // Реальный fetch в браузере при зависшем HTTP-запросе должен завершиться по таймауту.
 {
 const context=await browser.newContext();const page=await context.newPage();
 let calls=0;const errors=[];page.on('pageerror',e=>errors.push(e.message));
 await page.route('**/api/**',route=>{calls++; /* Не отвечаем: имитируем зависший API. */});
 await page.goto(`http://127.0.0.1:${server.address().port}/portal/`);
 await page.getByText('Сервис временно недоступен. Повторите запрос.',{exact:true}).waitFor({timeout:13000});
 assert.equal(await page.locator('#status').textContent(),'Вход в корпоративную LMS');
 assert.equal(calls,1);assert.deepEqual(errors,[]);
 await context.close();console.log('PASS Firefox: зависший API прекращает проверку через 10 секунд');
 }
 for (const path of ['/','/portal/']) {
 const context=await browser.newContext();const page=await context.newPage();page.setDefaultTimeout(10000);let user=null;let mode=200;
 const admin={id:'a',login:'admin',role:'admin',fullname:null,collaborator_id:null};
 await page.route('**/api/**',async route=>{
  const url=new URL(route.request().url());
  if(url.pathname.includes('/auth/'))assert.ok(url.pathname.startsWith(path==='/'?'/api/auth/':'/api/portal/auth/'))
  let status=200,data;
  if(url.pathname.endsWith('/login')){if(mode!==200){status=mode;data={error:'error'};}else{user={...admin};data=user;}}
  else if(url.pathname.endsWith('/logout')){user=null;status=204;}
  else if(url.pathname.endsWith('/me')){status=user?200:401;data=user||{error:'Unauthorized'};}
  else if(url.pathname==='/api/admin/collaborators')data={items:[],total:0};
  else data={status:'ok',database:'connected'};
  await route.fulfill({status,headers:{'Content-Type':'application/json','Retry-After':'1'},body:status===204?'':JSON.stringify(data)});
 });
 const base=`http://127.0.0.1:${server.address().port}`;
 await page.goto(base+path);
 await page.getByRole('button',{name:'Войти',exact:true}).waitFor({state:'visible'});
 await page.getByLabel('Логин',{exact:true}).fill('admin');await page.getByLabel('Пароль',{exact:true}).fill('valid-password-123');
 mode=401;await page.getByRole('button',{name:'Войти',exact:true}).click();await page.getByText('Неверный логин или пароль.',{exact:true}).waitFor();
 assert.equal(await page.getByLabel('Пароль',{exact:true}).inputValue(),'');
 mode=200;await page.getByLabel('Пароль',{exact:true}).fill('valid-password-123');await page.getByRole('button',{name:'Войти',exact:true}).click();
 await page.getByRole('button',{name:'Выйти',exact:true}).waitFor();
 await page.reload();await page.getByRole('button',{name:'Выйти',exact:true}).waitFor();
 user={...admin,role:'employee',fullname:'Иванов Иван'};await page.reload();
 if(path==='/')await page.getByText('Нет доступа к администрированию.',{exact:true}).waitFor();
 else await page.getByRole('heading',{name:'Иванов Иван'}).waitFor();
 await page.getByRole('button',{name:'Выйти',exact:true}).click();await page.getByRole('button',{name:'Войти',exact:true}).waitFor({state:'visible'});
 mode=503;await page.getByLabel('Логин',{exact:true}).fill('admin');await page.getByLabel('Пароль',{exact:true}).fill('valid-password-123');await page.getByRole('button',{name:'Войти',exact:true}).click();await page.getByText('Сервис временно недоступен. Повторите запрос.',{exact:true}).waitFor();
 await page.setViewportSize({width:375,height:812});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);
 await context.close();console.log(`PASS Firefox ${path}`);
 }
}finally{await browser?.close();await new Promise(r=>server.close(r));}

async function checkSelfAssignment(browser, base) {
 const context = await browser.newContext({ viewport: { width: 375, height: 812 } });
 const page = await context.newPage();
 page.setDefaultTimeout(5000);
 const errors = [], writes = [];
 page.on('pageerror', error => errors.push(error.message));
 // Портал может работать в локальной сети без HTTPS.
 await page.addInitScript(() => Object.defineProperty(crypto, 'randomUUID', { value: undefined }));
 const employee = { id: 'first', login: 'ivanov', fullname: 'Иванов Иван' };
 const catalog = Array.from({ length: 6 }, (_, i) => ({
  test_id: '10000000-0000-4000-8000-00000000000' + i,
  name: i === 5 ? 'Охрана труда %_&' : 'Тест ' + (i + 1),
  published_version: 3, published_at: '2026-12-20T12:00:00Z'
 }));
 const test = catalog.at(-1);
 let user = null, outcome;
 await page.route('**/api/**', async route => {
  const request = route.request();
  const { pathname, searchParams } = new URL(request.url());
  const reply = (status, json) => route.fulfill({ status, json });
  if (pathname === '/api/portal/auth/login') {
   user = employee;
   return reply(200, user);
  }
  if (pathname === '/api/portal/auth/logout') {
   user = null;
   return route.fulfill({ status: 204 });
  }
  if (!user) return reply(401, {});
  if (pathname === '/api/portal/auth/me') return reply(200, user);
  if (pathname === '/api/portal/tests/self-options' && request.method() === 'GET') {
   const query = searchParams.get('q');
   const offset = Number(searchParams.get('offset'));
   const limit = Number(searchParams.get('limit'));
   const found = catalog.filter(item => item.name.includes(query));
   return reply(200, { total: found.length, items: found.slice(offset, offset + limit) });
  }
  if (pathname === '/api/portal/tests/' + test.test_id + '/self-assign' && request.method() === 'POST') {
   writes.push({ body: request.postDataJSON(), key: request.headers()['idempotency-key'] });
   if (outcome === 'lost') return route.abort();
   if (outcome === 'expired') {
    user = null;
    return reply(401, {});
   }
   if (outcome) return reply(409, { error: outcome });
   return reply(201, {
    operation_id: '20000000-0000-4000-8000-000000000001',
    assignment_id: '30000000-0000-4000-8000-000000000001', revision: 1
   });
  }
  errors.push(request.method() + ' ' + pathname);
  return reply(404, {});
 });

 const button = name => page.getByRole('button', { name, exact: true });
 const start = button('Назначить себе тест');
 const panel = page.locator('#self-panel');
 const search = page.getByRole('searchbox', { name: 'Поиск открытых тестов' });
 const item = page.getByRole('button', { name: /Охрана труда/ });
 const confirm = button('Подтвердить назначение');
 const retry = button('Повторить запрос');
 const login = async () => {
  await page.getByLabel('Логин', { exact: true }).fill(employee.login);
  await page.getByLabel('Пароль', { exact: true }).fill('valid-password-123');
  await button('Войти').click();
  await start.waitFor();
 };
 const cleared = async () => {
  assert.equal(await panel.isHidden(), true);
  assert.equal(await page.locator('#self-query').inputValue(), '');
  assert.doesNotMatch(await panel.textContent(), /Охрана труда|Подтверждение не получено|Тест назначен/);
 };
 const pick = async () => {
  await start.click();
  await search.fill('%_&');
  await item.click();
 };

 await page.goto(base + '/portal/');
 await button('Войти').waitFor();
 assert.equal(await start.count(), 0);
 await login();
 await start.click();
 await panel.getByText('Показаны тесты 1–5 из 6').waitFor();
 await button('Далее').click();
 await item.waitFor();
 await panel.getByText('Показан тест 6 из 6').waitFor();
 await button('Назад').click();
 await button('Далее').waitFor();
 assert.equal(await item.count(), 0);
 await search.fill('Нет такого теста');
 await page.getByText('По вашему запросу тестов нет.').waitFor();
 await search.fill('%_&');
 await item.press('Enter');
 await panel.getByText(/Версия 3 от/).waitFor();
 assert.equal(await confirm.evaluate(el => el === document.activeElement), true);
 await button('К поиску').click();
 assert.equal(await search.inputValue(), '%_&');
 await item.click();
 assert.equal(writes.length, 0);

 outcome = 'test_assignment_version_conflict';
 test.published_version = 4;
 await confirm.click();
 await panel.getByText(/Публикация изменилась/).waitFor();
 assert.equal(await confirm.count(), 0);
 await button('Обновить список').click();
 await item.click();
 await panel.getByText(/Версия 4 от/).waitFor();
 outcome = 'test_assignment_self_unavailable';
 await confirm.click();
 await panel.getByText(/Тест больше недоступен/).waitFor();
 await button('Обновить список').click();
 await item.click();
 outcome = 'lost';
 await confirm.click();
 await retry.waitFor();
 await button('Закрыть').click();
 await start.click();
 const checked = page.waitForResponse(response => response.url().endsWith('/portal/auth/me'));
 await page.evaluate(() => window.dispatchEvent(new Event('focus')));
 await checked;
 outcome = null;
 await retry.click();
 await panel.getByText('Тест назначен.', { exact: true }).waitFor();
 assert.deepEqual(writes.map(w => w.body), [3, 4, 4, 4].map(expected_published_version => ({ expected_published_version })));
 assert.equal(new Set(writes.map(w => w.key)).size, 3);
 assert.deepEqual(writes[2], writes[3]);
 assert.match(writes[2].key, /^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/);
 assert.doesNotMatch(await page.locator('body').textContent(), /Мои тесты|Мои назначения|Назначенные тесты|Результат|Пройти тест|Начать прохождение/i);
 assert.deepEqual(await page.getByRole('button').allTextContents(), ['Выйти', 'Готово']);
 assert.equal(await page.getByRole('link').count(), 0);
 assert.equal(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), true);
 await button('Готово').click();

 await pick();
 outcome = 'lost';
 await confirm.click();
 await retry.waitFor();
 user = { id: 'second', login: 'petrov', fullname: 'Петров Пётр' };
 await page.evaluate(() => window.dispatchEvent(new Event('focus')));
 await page.getByRole('heading', { name: user.fullname }).waitFor();
 await cleared();
 await pick();
 outcome = 'expired';
 await confirm.click();
 await button('Войти').waitFor();
 await cleared();
 assert.notEqual(writes.at(-1).key, writes.at(-2).key);
 await login();
 await pick();
 outcome = 'lost';
 await confirm.click();
 await retry.waitFor();
 await button('Выйти').click();
 await button('Войти').waitFor();
 await cleared();
 await login();
 await start.click();
 await search.waitFor();
 user = null;
 await search.fill('Истекла сессия');
 await button('Войти').waitFor();
 await cleared();
 assert.deepEqual(errors, []);
 await context.close();
 console.log('PASS Firefox Portal: поиск, публикация, повтор назначения, смена сотрудника, выход и истечение сессии');
}
