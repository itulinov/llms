import { element, factsList, localTime } from '../test-player/assignments.js';
import { totals } from '../test-player/completion.js';

export function sectionLabel(row, index) {
  return row.name || 'Раздел ' + (index + 1);
}

function card(title, facts) {
  const node = element('article', null, 'test-card');
  node.append(element('h4', title));
  if (facts.length) node.append(factsList(facts));
  return node;
}

export function overview({ completion_message, summary }, session) {
  const expired = summary.validity === 'expired';
  const facts = [
    ['Завершено', localTime(summary.finished_at)],
    ...totals(summary),
    ['Состояние результата', expired ? 'Срок истёк' : 'Действует'],
    summary.valid_until ? ['Действует до', localTime(summary.valid_until)] : ['Срок действия', 'Бессрочно']
  ];
  const main = card('Итог тестирования', facts);
  if (summary.is_passed === undefined) {
    main.append(element('p', 'Диагностический тест. Успешность прохождения не оценивается.'));
  }
  if (completion_message) main.append(element('p', completion_message, 'test-text'));
  const nodes = [main];
  if (summary.sections.length) nodes.push(element('h4', 'Результаты разделов'));
  summary.sections.forEach((row, index) => {
    const fields = totals(row, 'Раздел');
    const part = card(sectionLabel(row, index), fields);
    const heading = part.querySelector('h4');
    heading.id = 'result-section-' + index;
    if (!fields.length) part.append(element('p', 'Показатели раздела недоступны.', 'test-help'));
    if (summary.can_review) {
      const button = element('button', 'Разобрать вопросы раздела', 'secondary');
      button.setAttribute('aria-describedby', heading.id);
      button.onclick = () => session.review(row.section_id);
      part.append(button);
    }
    nodes.push(part);
  });
  return nodes;
}

export function attemptCard(row) {
  const title = 'Попытка ' + row.attempt_number + (row.is_credited ? ' · Засчитана' : '');
  const node = card(title, [
    ['Начало', localTime(row.started_at)],
    ['Завершение', localTime(row.finished_at)],
    ...totals(row)
  ]);
  if (row.is_credited) node.className += ' credited';
  return node;
}
