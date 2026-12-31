import { element } from '../test-player/assignments.js';
import { resultPageSize } from './api.js';
import { attemptCard, overview } from './attempts.js';
import { review } from './review.js';

function button(label, click) {
  const control = element('button', label, 'secondary');
  control.onclick = () => click();
  return control;
}

function navigation({ id, view, result }, session) {
  const nav = element('nav', null, 'actions');
  nav.setAttribute('aria-label', 'Разделы результата');
  function add(key, label, click) {
    const control = button(label, click);
    if (key === view) control.setAttribute('aria-current', 'page');
    nav.append(control);
  }
  add('result', 'Итог', () => session.open(id));
  add('attempts', 'История попыток', session.attempts);
  if (result.summary.can_review) add('review', 'Разбор вопросов', session.review);
  return nav;
}

export function resultContent(model, session) {
  const { view, result, page, offset, sectionId } = model;
  const { summary } = result;
  if (!summary) return [element('p', result.completion_message, 'test-text')];

  const header = element('div');
  const meta = 'Версия ' + summary.version + ' · Засчитана попытка ' + summary.credited_attempt_number;
  header.append(element('h4', summary.test_name), element('p', meta, 'test-meta'));
  if (summary.legacy) {
    header.append(element('p', 'Данные перенесены из прежней версии. Доступны только сохранённые сведения.', 'test-notice'));
  }
  header.append(navigation(model, session));
  if (view === 'result') return [header, ...overview(result, session)];
  const history = view === 'attempts';
  if (!page) return history ? [header] : [header, ...review(summary.sections, sectionId, [], session)];
  const { items, total } = page;
  const end = offset + items.length;
  const nodes = [header];
  if (total > resultPageSize) {
    const current = Math.floor(offset / resultPageSize) + 1;
    nodes.push(element('p', 'Страница ' + current + ' из ' + Math.ceil(total / resultPageSize), 'test-meta'));
  }
  if (history) nodes.push(...items.map(attemptCard));
  else nodes.push(...review(summary.sections, sectionId, items, session));
  if (!items.length) nodes.push(element('p', history ? 'Нет попыток на этой странице.' : 'Нет вопросов для показа.'));
  const load = start => history ? session.attempts(start) : session.review(sectionId, start);
  const actions = element('div', null, 'actions');
  if (offset) actions.append(button('Предыдущая страница', () => load(Math.max(0, offset - resultPageSize))));
  if (end < total) actions.append(button('Следующая страница', () => load(end)));
  actions.append(button('К началу страницы', () => document.getElementById('result-title').focus()));
  return [...nodes, actions];
}
