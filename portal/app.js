import { createAuth } from './auth.js';
import { createSelfAssignment } from './self-assignment.js';

const el = id => document.getElementById(id);
let state, lockedUntil = 0;

function render(s) {
  state = s;
  if (s.retry) lockedUntil = Date.now() + s.retry * 1000;
  el('status').textContent = s.busy ? 'Проверяем доступ…' : s.user ? 'Вы вошли в систему.' : 'Вход в корпоративную LMS';
  el('error').textContent = s.error || '';
  el('login').hidden = Boolean(s.busy || s.user || s.unavailable);
  el('profile').hidden = Boolean(s.busy || !s.user || s.error);
  el('fullname').textContent = s.user?.fullname || s.user?.login || '';
  el('username').textContent = s.user?.login || '';
  el('logout').hidden = Boolean(s.busy || (!s.user && !s.logoutPending));
  el('retry').hidden = Boolean(s.busy || !s.unavailable);
  el('login').querySelector('button').disabled = s.busy || Date.now() < lockedUntil;
  if (!s.busy || !s.user) assignment.setEmployee(s.user?.id);
}

const client = createAuth(render, 'portal/auth/');
el('login').addEventListener('submit', async e => {
  e.preventDefault();
  const f = e.currentTarget;
  try {
    await client.login(f.elements.login.value, f.elements.password.value);
  } finally {
    f.elements.password.value = '';
  }
});
el('logout').onclick = () => client.logout();
el('retry').onclick = () => state.logoutPending ? client.logout() : client.check();
setInterval(() => {
  el('login').querySelector('button').disabled = state?.busy || Date.now() < lockedUntil;
}, 1000);

function publication(item) {
  const name = document.createElement('strong');
  name.textContent = item.name;
  const details = document.createElement('span');
  const date = new Date(item.published_at).toLocaleDateString('ru-RU');
  details.textContent = `Версия ${item.published_version} от ${date}`;
  return [name, details];
}

function assignmentStatus({ step, error, total, query, offset, items }) {
  if (error || step === 'closed') return '';
  if (step === 'loading') return 'Ищем открытые тесты…';
  if (step === 'confirm') return 'Назначить себе этот тест?';
  if (step === 'saving') return 'Назначаем тест…';
  if (step === 'done') return 'Тест назначен.';
  if (total > 1 && items.length === 1) return `Показан тест ${offset + 1} из ${total}`;
  if (total > items.length) return `Показаны тесты ${offset + 1}–${offset + items.length} из ${total}`;
  if (total) return 'Выберите тест для назначения.';
  return query.trim() ? 'По вашему запросу тестов нет.' : 'Сейчас нет открытых тестов для самостоятельного назначения.';
}

const query = el('self-query');
function renderAssignment(s) {
  const { step, item, previous, next } = s;
  el('assign').hidden = step !== 'closed';
  el('self-panel').hidden = step === 'closed';
  el('self-search').hidden = step !== 'loading' && step !== 'search';
  query.value = s.query || '';
  el('self-find').textContent = s.error && !item ? 'Обновить список' : 'Найти';
  el('self-status').textContent = assignmentStatus(s);
  el('self-status').classList.toggle('success', step === 'done');
  el('self-error').textContent = s.error || '';
  el('self-options').replaceChildren(...(s.items || []).map(option => {
    const button = document.createElement('button');
    button.append(...publication(option));
    button.onclick = () => assignment.choose(option);
    return button;
  }));
  el('self-previous').hidden = previous == null;
  el('self-next').hidden = next == null;
  el('self-previous').onclick = () => assignment.search(s.query, previous);
  el('self-next').onclick = () => assignment.search(s.query, next);
  el('self-selected').hidden = !item;
  el('self-selected').replaceChildren(...(item ? publication(item) : []));
  el('self-confirm').hidden = step !== 'confirm' && step !== 'retry';
  el('self-confirm').textContent = step === 'retry' ? 'Повторить запрос' : 'Подтвердить назначение';
  el('self-back').hidden = step !== 'confirm';
  el('self-close').disabled = step === 'saving';
  el('self-close').textContent = step === 'done' ? 'Готово' : 'Закрыть';

  if (step === 'confirm' || step === 'retry') el('self-confirm').focus();
  if (step === 'done') el('self-close').focus();
  if (step === 'loading' || (step === 'search' && s.error)) query.focus();
}

const assignment = createSelfAssignment(renderAssignment, () => client.check());
el('assign').onclick = assignment.open;
el('self-search').onsubmit = event => {
  event.preventDefault();
  assignment.search(query.value);
};
query.oninput = () => assignment.search(query.value, 0, true);
el('self-confirm').onclick = assignment.confirm;
el('self-back').onclick = () => assignment.search(query.value);
el('self-close').onclick = () => {
  assignment.close();
  el('assign').focus();
};
client.check();
