import { element, factsList, localTime } from './assignments.js';
import { duration, repeatActions } from './introduction.js';

// JSON.stringify сохраняет исходный литерал numeric(18,4) у JSON.rawJSON.
const points = value => JSON.stringify(value).replace('.', ',');

export function totals(result, subject = 'Тест') {
  const facts = [];
  if (result.is_passed !== undefined) {
    facts.push(['Результат', subject + (result.is_passed ? ' пройден' : ' не пройден')]);
  }
  if (result.score !== undefined) {
    facts.push(['Баллы', points(result.score) + ' из ' + points(result.max_score)]);
  }
  if (result.score_percent !== undefined) {
    facts.push(['Выполнение', result.score_percent.toFixed(2).replace('.', ',') + ' %']);
  }
  if (result.grade) facts.push(['Оценка', result.grade]);
  return facts;
}

function resultCard(title, facts) {
  const card = element('section', null, 'test-card');
  card.append(element('h3', title));
  if (facts.length) card.append(factsList(facts));
  return card;
}

function results(content, { assignment, result, credited_result: credit }, instruction) {
  const latest = assignment.attempt_number;
  const facts = totals(result);
  // В старых публикациях есть только result. При скрытой сводке даже
  // номер засчитанной попытки нельзя выводить из правил назначения.
  if (!credit && !facts.length) return;
  if (instruction.passing_mode === 'none' && !instruction.require_all_sections) {
    content.append(element('p', 'Диагностический тест. Успешность прохождения не оценивается.'));
  }
  const cards = element('div', null, 'player-results');
  if (credit) {
    const label = assignment.is_final ? 'Засчитана попытка ' : 'Засчитывается попытка ';
    cards.append(resultCard(label + credit.attempt_number, totals(credit)));
  }
  if (latest !== credit?.attempt_number) {
    cards.append(resultCard('Последняя попытка ' + latest, facts));
  }
  content.append(cards);
}

export function completion(confirmed, instruction, timers) {
  const { assignment, result } = confirmed;
  const { attempts } = instruction;
  const content = element('section', null, 'player-completion');
  const heading = element('h2', assignment.is_final ? 'Назначение завершено' : 'Попытка завершена');
  heading.tabIndex = -1;
  content.append(heading);
  if (result.completion_message) content.append(element('p', result.completion_message, 'test-text'));
  results(content, confirmed, instruction);
  if (assignment.is_final) return { content, heading, actions: [] };

  const ready = assignment.can_start_next;
  const facts = [
    ['Использовано попыток', assignment.attempt_number + ' из ' + assignment.attempt_limit],
    ['Осталось попыток', assignment.attempts_remaining],
    ['Интервал между попытками', attempts.interval_seconds ? duration(attempts.interval_seconds) : 'Без ожидания']
  ];
  if (assignment.next_attempt_at) facts.push(['Следующая попытка с', localTime(assignment.next_attempt_at)]);
  if (assignment.start_before) facts.push(['Начать до', localTime(assignment.start_before)]);
  const availability = resultCard(ready ? 'Доступна повторная попытка' : 'Ожидание следующей попытки', facts);
  availability.querySelector('h3').id = 'player-availability';
  heading.setAttribute('aria-describedby', 'player-availability');
  if (assignment.next_attempt_at || assignment.start_before) availability.append(timers);
  content.append(availability);
  return { content, heading, actions: repeatActions(attempts, ready) };
}
