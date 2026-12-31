import { createAuth } from './auth.js';
import { createSelfAssignment } from './self-assignment.js';
import { createPlayerSession } from './test-player/session.js';
import { assignmentCard, assignmentPage, availabilityLabel } from './test-player/assignments.js';
import { introduction } from './test-player/introduction.js';
import { createPlayer } from './test-player/player.js';
import { createResultSession } from './test-results/session.js';
import { resultContent } from './test-results/result.js';

const el = id => document.getElementById(id);
let state, employee, lockedUntil = 0;

function render(s) {
  state = s;
  if (s.retry) lockedUntil = Date.now() + s.retry * 1000;
  el('status').textContent = s.busy ? 'Проверяем доступ…' : s.user ? 'Вы вошли в систему.' : 'Вход в корпоративную LMS';
  el('error').textContent = s.error || '';
  el('login').hidden = Boolean(s.busy || s.user || s.unavailable);
  const visible = Boolean(s.user && !s.busy && !s.error);
  el('profile').hidden = !visible;
  el('fullname').textContent = s.user?.fullname || s.user?.login || '';
  el('username').textContent = s.user?.login || '';
  el('logout').hidden = Boolean(s.busy || (!s.user && !s.logoutPending));
  el('retry').hidden = Boolean(s.busy || !s.unavailable);
  el('login').querySelector('button').disabled = s.busy || Date.now() < lockedUntil;
  results.onAuthChange(s);
  if (visible || !s.user) setEmployee(s.user?.id);
  // Диалоги расположены вне профиля. Возвращаем их только после проверки
  // владельца, в том числе при повторной проверке после сетевой ошибки.
  // Запущенная сверка сама отрисует диалог, скрыв прежнюю сводку.
  if (visible && s.action === 'check' && tests.synchronize()) return;
  renderPlayer(tests.state, visible);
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

const tests = createPlayerSession(renderTests, expired);
const results = createResultSession(renderResult, expired);
const title = el('tests-title');
const content = el('tests-content');
const renderPlayer = createPlayer(el('test-player'), el('player-confirm'), tests, () => {
  const { id, offset } = tests.state;
  tests.close();
  return showPage(offset, 'open-test-' + id);
}, openResult);

// При focus и visibilitychange проверку сессии уже запускает createAuth.
window.addEventListener('online', () => {
  if (state?.unavailable && state.user) client.check();
  else if (!el('profile').hidden) tests.synchronize();
});

window.addEventListener('beforeunload', event => {
  if (tests.state.dirty || tests.state.pending) {
    event.preventDefault();
    event.returnValue = true;
  }
});

function setEmployee(id) {
  if (employee === id) return;
  employee = id;
  assignment.setEmployee(id);
  tests.setEmployee(id);
  if (id) tests.list();
}

function expired() {
  setEmployee(null);
  client.check();
}

function openTest(id) {
  tests.open(id);
  title.focus();
}

let resultOffset = 0;
function openResult(id) {
  resultOffset = tests.state.offset;
  // Закрываем проигрыватель вместе с его таймерами и краткой сводкой.
  tests.close();
  return results.open(id);
}

function backFromResult() {
  const { id } = results.state;
  results.close();
  return showPage(resultOffset, 'open-result-' + id);
}

function renderResult(model) {
  const { id, busy, problem, result } = model;
  el('test-result').hidden = !id;
  el('my-tests').hidden = Boolean(id) || !el('self-panel').hidden;
  el('result-status').textContent = busy ? 'Загружаем результат…' : '';
  el('result-error').textContent = problem?.message || '';
  el('result-retry').hidden = !problem;
  el('result-refresh').disabled = busy;
  const filtering = document.activeElement?.id === 'result-filter';
  el('result-content').replaceChildren(...(result ? resultContent(model, results) : []));
  if (problem) el('result-retry').focus();
  else if (filtering && el('result-filter')) el('result-filter').focus();
  else if (busy) el('result-title').focus();
}

el('result-back').onclick = backFromResult;
el('result-refresh').onclick = results.refresh;
el('result-retry').onclick = results.retry;
el('test-result').onkeydown = event => {
  if (event.key === 'Escape' && !event.defaultPrevented && event.target.tagName !== 'SELECT') backFromResult();
};

async function showPage(offset = 0, returnTo) {
  const owner = employee;
  await tests.list(offset);
  if (owner !== employee || tests.state.offset !== offset || tests.state.busy) return;
  const previous = returnTo && el(returnTo);
  (previous || title).focus();
}

function renderPage({ page, offset, size }) {
  if (offset && !page.items.length) return showPage();
  const { previous, next, message } = assignmentPage(page, offset, size);
  el('tests-status').textContent = message;
  for (const item of page.items) content.append(assignmentCard(item, openTest, openResult));
  el('tests-previous').hidden = previous == null;
  el('tests-next').hidden = next == null;
  el('tests-previous').onclick = () => showPage(previous);
  el('tests-next').onclick = () => showPage(next);
}

function renderTests(s) {
  if (renderPlayer(s, !el('profile').hidden)) return;
  const { busy, page, detail, confirmed, problem } = s;
  const retry = Boolean(s.pending || s.needsState);
  const playing = Boolean(confirmed && confirmed.status !== 'assigned');
  const sending = busy && busy !== 'detail' && busy !== 'list';
  let heading = 'Мои тесты';
  if (s.id) heading = detail && !detail.instruction ? 'Сведения о тесте' : 'Инструкция';
  title.textContent = playing ? detail.test_name : heading;
  el('assign').hidden = Boolean(s.id);
  el('tests-back').hidden = !s.id;
  el('tests-back').disabled = Boolean(sending || retry);
  el('tests-refresh').hidden = playing || retry;
  el('tests-refresh').disabled = Boolean(busy);
  el('tests-retry').hidden = !retry || Boolean(busy);
  el('tests-error').textContent = problem?.message || '';
  const status = el('tests-status');
  status.textContent = '';
  content.replaceChildren();
  el('tests-previous').hidden = el('tests-next').hidden = true;
  if (busy) {
    status.textContent = sending ? 'Получаем состояние теста…' :
      busy === 'list' ? 'Загружаем тесты…' : 'Загружаем инструкцию…';
    if (sending) title.focus();
  } else if (retry) {
    status.textContent = s.pending ? 'Подтверждение не получено. Повторите запрос.' : 'Нужно сверить состояние теста.';
    el('tests-retry').focus();
  } else if (page) {
    renderPage(s);
  } else if (playing) {
    status.textContent = availabilityLabel(confirmed);
    title.focus();
  } else if (detail) {
    content.append(introduction(detail, tests.command));
  }
}

el('tests-refresh').onclick = () => tests.state.id ? openTest(tests.state.id) : showPage(tests.state.offset);
el('tests-back').onclick = () => showPage(tests.state.offset, 'open-test-' + tests.state.id);
el('tests-retry').onclick = tests.retry;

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
  el('my-tests').hidden = step !== 'closed';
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
  el('self-open').hidden = step !== 'done';
  el('self-open').onclick = step === 'done' ? () => {
    assignment.close();
    openTest(s.assignmentId);
  } : null;
  el('self-close').disabled = step === 'saving';
  el('self-close').textContent = step === 'done' ? 'Готово' : 'Закрыть';

  if (step === 'confirm' || step === 'retry') el('self-confirm').focus();
  if (step === 'done') {
    tests.list();
    el('self-open').focus();
  }
  if (step === 'loading' || (step === 'search' && s.error)) query.focus();
}

const assignment = createSelfAssignment(renderAssignment, expired);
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
