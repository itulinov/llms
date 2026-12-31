import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
const source=await readFile(new URL('../admin/src/auth.js',import.meta.url),'utf8');
const {createAuth}=await import('data:text/javascript;base64,'+Buffer.from(source).toString('base64'));
globalThis.window=new EventTarget();globalThis.document=new EventTarget();document.visibilityState='visible';
const response=(status,data)=>new Response(status===204?null:JSON.stringify(data),{status});
test('общий код авторизации идентичен',async()=>assert.equal(source,await readFile(new URL('../portal/auth.js',import.meta.url),'utf8')));
test('жизненный цикл и ошибки',async()=>{
 const states=[];const a=createAuth(s=>states.push(s));
 globalThis.fetch=async()=>response(200,{id:'a',login:'admin',role:'admin'});await a.check();assert.equal(states.at(-1).user.role,'admin');
 globalThis.fetch=async()=>response(503,{});await a.check();assert.equal(states.at(-1).user.login,'admin');assert.equal(states.at(-1).unavailable,true);
 globalThis.fetch=async()=>response(401,{});await a.check();assert.equal(states.at(-1).user,null);
 globalThis.fetch=async()=>response(429,{});await a.login('admin','password');assert.equal(states.at(-1).retry,300);
 globalThis.fetch=async()=>response(204);await a.logout();assert.equal(states.at(-1).user,null);assert.equal(states.at(-1).error,'');a.dispose();
});
test('старый me не восстанавливает кабинет после выхода',async()=>{
 const states=[];const a=createAuth(s=>states.push(s));let finish;
 globalThis.fetch=()=>new Promise(resolve=>finish=resolve);const pending=a.check();
 globalThis.fetch=async()=>response(204);await a.logout();
 finish(response(200,{id:'a',login:'admin'}));await pending;
 assert.equal(states.at(-1).user,null);a.dispose();
});
test('ошибка выхода скрывает кабинет и сохраняет возможность повторить',async()=>{
 let state;const a=createAuth(s=>state=s);globalThis.fetch=async()=>response(200,{id:'a',login:'admin'});await a.check();
 globalThis.fetch=async()=>{throw new TypeError('network')};await a.logout();assert.equal(state.user,null);assert.equal(state.logoutPending,true);assert.equal(state.unavailable,true);a.dispose();
});
test('403 не превращается в отсутствие сессии',async()=>{
 let state;const a=createAuth(s=>state=s);globalThis.fetch=async()=>response(200,{id:'b',role:'employee'});await a.check();globalThis.fetch=async()=>response(403,{});await a.check();assert.equal(state.user.role,'employee');assert.equal(state.unavailable,true);a.dispose();
});
test('фокус не стирает ошибку входа и не скрывает анонимную форму',async()=>{
 const states=[];const a=createAuth(s=>states.push(s));globalThis.fetch=async()=>response(401,{});
 await a.login('ivanov','wrong-password');const before=states.length;
 window.dispatchEvent(new Event('focus'));await new Promise(r=>setTimeout(r,0));
 assert.equal(states.length,before);assert.equal(states.at(-1).error,'Неверный логин или пароль.');
 globalThis.fetch=async()=>response(200,{id:'b',login:'ivanov'});window.dispatchEvent(new Event('focus'));await new Promise(r=>setTimeout(r,0));assert.equal(states.at(-1).user.login,'ivanov');a.dispose();
});

test('неполный ответ me сохраняет владельца до успешной проверки или 401', async t => {
 let state
 const auth = createAuth(next => { state = next }, 'portal/auth/')
 t.after(() => auth.dispose())
 const employee = { id: 'first', login: 'anna' }
 let reply = response(200, employee)
 t.mock.method(globalThis, 'fetch', async () => reply)
 await auth.check()
 const owner = state.user
 assert.deepEqual(owner, employee)
 for (const invalid of [
  new Response('{"id":'),
  new Response(new ReadableStream({
   start(controller) { controller.error(new TypeError('network')) }
  })),
  response(200, null),
  response(200, { login: 'anna' }),
  response(200, { id: ' ' }),
  response(204)
 ]) {
  reply = invalid
  await auth.check()
  assert.equal(state.user, owner)
  assert.equal(state.unavailable, true)
  assert.equal(state.busy, false)
 }
 reply = response(200, employee)
 await auth.check()
 assert.deepEqual(state.user, employee)
 assert.equal(state.error, '')
 reply = new Response('{"error":', { status: 401 })
 await auth.check()
 assert.equal(state.user, null)
 assert.equal(state.unavailable, false)
 assert.equal(reply.bodyUsed, false)
})

test('повторный возврат игнорирует запоздалый me даже после новой проверки', async t => {
 const states = []
 const auth = createAuth(state => states.push(state))
 t.after(() => auth.dispose())
 const first = Promise.withResolvers()
 const current = Promise.withResolvers()
 const requests = [first, current]
 t.mock.method(globalThis, 'fetch', () => requests.shift().promise)

 const initial = auth.check()
 window.dispatchEvent(new Event('focus'))
 assert.equal(requests.length, 0)
 current.resolve(response(401, {}))
 await new Promise(setImmediate)
 assert.equal(states.at(-1).busy, false, 'Первичная проверка должна открыть форму входа')
 assert.equal(states.at(-1).user, null)

 first.resolve(response(200, { id: 'first', login: 'anna' }))
 await initial
 assert.ok(states.every(state => !state.user))
})

test('возврат на вкладку не прерывает вход и выход', async t => {
 const auth = createAuth(() => {})
 t.after(() => auth.dispose())
 const paths = []
 const changes = [response(200, { id: 'first', login: 'anna' }), response(204)]
 t.mock.method(globalThis, 'fetch', async path => {
  paths.push(path)
  return changes.shift()
 })
 for (const start of [() => auth.login('anna', 'password'), auth.logout]) {
  const pending = start()
  document.dispatchEvent(new Event('visibilitychange'))
  window.dispatchEvent(new Event('focus'))
  await pending
 }
 assert.deepEqual(paths, ['/api/auth/login', '/api/auth/logout'])
})

test('после обрыва выхода проверка не возвращает прежнего владельца', async t => {
 let state
 const auth = createAuth(next => { state = next }, 'portal/auth/')
 t.after(() => auth.dispose())
 let offline = false
 const paths = []
 t.mock.method(globalThis, 'fetch', async path => {
  paths.push(path)
  if (offline) throw new TypeError('network')
  if (path.endsWith('/logout')) return response(204)
  return response(200, { id: 'first', login: 'anna' })
 })
 await auth.check()
 offline = true
 await auth.logout()
 const failed = state
 assert.equal(failed.logoutPending, true)
 assert.equal(failed.user, null)
 document.dispatchEvent(new Event('visibilitychange'))
 await new Promise(setImmediate)
 assert.equal(state, failed)
 offline = false
 window.dispatchEvent(new Event('focus'))
 await auth.check()
 await new Promise(setImmediate)
 assert.equal(state, failed)
 assert.deepEqual(paths, ['/api/portal/auth/me', '/api/portal/auth/logout'])

 await auth.logout()
 assert.equal(state.error, '')
 assert.equal(state.user, null)
 window.dispatchEvent(new Event('focus'))
 await new Promise(setImmediate)
 assert.deepEqual(paths.slice(2), ['/api/portal/auth/logout', '/api/portal/auth/me'])
})

test('новый вход после ошибки выхода разрешает проверку новой сессии', async t => {
 let state
 const auth = createAuth(next => { state = next })
 t.after(() => auth.dispose())
 const replies = [
  response(200, { id: 'first' }), response(503, {}), response(200, { id: 'second' }),
  response(401, {})
 ]
 t.mock.method(globalThis, 'fetch', async () => replies.shift())
 await auth.check()
 await auth.logout()
 assert.equal(state.logoutPending, true)
 await auth.login('second', 'password')
 assert.equal(state.user.id, 'second')
 window.dispatchEvent(new Event('focus'))
 await new Promise(setImmediate)
 assert.equal(state.action, 'check')
 assert.equal(state.user, null)
})
