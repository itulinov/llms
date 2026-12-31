export function createAuth(onChange, prefix = 'auth/') {
 let generation = 0, controller, user = null;
 async function request(path, body, method = 'GET') {
  controller = new AbortController(); const current = controller;
  const timer = setTimeout(() => current.abort(), 10000);
  try {
   const response = await fetch('/api/' + path, {method, credentials: 'same-origin', cache: 'no-store', signal: current.signal,
    headers: body ? {'Content-Type':'application/json'} : {}, body: body ? JSON.stringify(body) : undefined});
    if (!response.ok) {
        const error = new Error('HTTP')
        const retry = response.headers.get('Retry-After')
        error.status = response.status
        error.retry = Number(retry) || 300
        throw error
    }
    if (path === prefix + 'logout') {
        return null
    }
    const data = await response.json()
    if (typeof data?.id !== 'string' || !data.id.trim()) {
        throw new Error('Не удалось определить владельца сессии')
    }
    return data
  } finally { clearTimeout(timer); }
 }
 function message(error, action) {
  if (error.status === 401) return action === 'login' ? 'Неверный логин или пароль.' : 'Войдите в систему.';
  if (error.status === 403) return 'Доступ запрещён. Проверьте настройки доступа.';
  if (error.status === 429) return `Слишком много попыток. Повторите через ${error.retry} сек.`;
  return 'Сервис временно недоступен. Повторите запрос.';
 }
 let pending
 let logoutPending = false
 async function run(action, body, background = false) {
    // До подтверждения выхода сервер ещё может вернуть прежнюю сессию.
    if (logoutPending && action === 'check') {
        return
    }
  const anonymousBackground = background && !user;
  const mine = ++generation
  controller?.abort()
  pending = { action, background }
    if (action === 'logout') {
        logoutPending = true
        user = null
    }
  if (!anonymousBackground) onChange({user, busy:true, error:'', action});
  try {
   const data = await request(prefix + (action === 'check' ? 'me' : action), body, action === 'check' ? 'GET' : 'POST');
   if (mine !== generation) return;
    logoutPending = false
    user = data
   onChange({user, busy:false, error:'', action});
  } catch (error) {
   if (mine !== generation) return;
   if (anonymousBackground && error.status === 401) return;
   if (error.status === 401) user = null;
   const retry = error.status === 429 ? error.retry : 0;
   onChange({user, busy:false, error:message(error,action), action, retry,
    unavailable: error.status !== 401, logoutPending})
  } finally {
    if (mine === generation) {
      pending = null
    }
  }
 }
 function refresh() {
    const changingSession = pending && pending.action !== 'check'
    if (document.visibilityState !== 'visible' || changingSession) {
        return
    }
    // При новом возврате владелец сессии мог смениться. Сохраняем режим
    // исходной проверки, чтобы при первом 401 показать форму входа.
    run('check', undefined, pending?.background ?? true)
 }
 window.addEventListener('focus',refresh); document.addEventListener('visibilitychange',refresh);
 return {check:()=>run('check'), login:(login,password)=>run('login',{login,password}), logout:()=>run('logout'),
 dispose(){++generation;controller?.abort();window.removeEventListener('focus',refresh);document.removeEventListener('visibilitychange',refresh);}};
}
