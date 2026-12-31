import { assignmentCard, element, factsList } from './assignments.js';

const policies = {
  hard: 'Когда истечёт срок назначения, попытка завершится автоматически.',
  soft: 'Начатую попытку можно закончить после срока назначения в пределах её лимита времени.',
  require_full_time: 'Для запуска должно оставаться время на всю попытку.'
};

export function duration(seconds) {
  const parts = [];
  const minutes = Math.floor(seconds % 3600 / 60);
  if (seconds >= 3600) parts.push(Math.floor(seconds / 3600) + ' ч');
  if (minutes) parts.push(minutes + ' мин');
  if (seconds % 60) parts.push(seconds % 60 + ' с');
  return parts.join(' ');
}

function passing(info) {
  const rules = [];
  if (info.passing_mode === 'percent') {
    const percent = String(info.passing_percent).replace('.', ',');
    rules.push('Нужно набрать не менее ' + percent + ' % баллов.');
  }
  if (info.passing_mode === 'points') {
    // Сохраняем точное значение numeric(18,4), в том числе для JSON.rawJSON.
    const points = JSON.stringify(info.passing_points).replace('.', ',');
    rules.push('Проходной балл — ' + points + '.');
  }
  if (info.require_all_sections) rules.push('Нужно пройти все разделы с проходным баллом.');
  return rules.join(' ') || 'Диагностический тест. Успешность прохождения не оценивается.';
}

export function instructionFacts(row) {
  const info = row.instruction;
  const { attempts, time_limit_seconds: limit, completion_period_days: days } = info;
  const facts = [
    ['Разделов', info.sections_count],
    ['Вопросов', info.questions_count],
    ['Время на попытку', limit ? duration(limit) : 'Без общего таймера']
  ];
  if (days) facts.push(['Срок с первого запуска', days + ' сут.']);
  if (row.due_at || row.effective_due_at || days) facts.push(['Правило срока', policies[info.deadline_policy]]);
  facts.push(['Условия прохождения', passing(info)]);
  if (attempts.limit > 1) {
    facts.push(['Засчитывается', attempts.result_policy === 'last' ?
      'Последняя попытка. Новая попытка может ухудшить результат.' : 'Лучшая попытка.']);
    if (info.passing_mode !== 'none' || info.require_all_sections) {
      facts.push(['Повтор после успеха', attempts.allow_after_pass ? 'Разрешён' : 'Недоступен']);
    }
    facts.push(
      ['Интервал между попытками', attempts.interval_seconds ? duration(attempts.interval_seconds) : 'Без ожидания'],
      ['При повторе', attempts.reselect_questions ? 'Случайные вопросы выбираются заново.' : 'Состав вопросов сохраняется.']
    );
  }
  return facts;
}

export function repeatActions(attempts, canStart) {
  const actions = [];
  if (canStart) {
    const warning = attempts.result_policy === 'last' ?
      'Засчитывается последняя попытка. Результат может ухудшиться.' : null;
    actions.push({ action: 'next_attempt', label: 'Повторить попытку', warning });
  }
  actions.push({
    action: 'finalize', label: 'Завершить назначение',
    warning: 'Вы собираетесь отказаться от всех оставшихся попыток. Отменить это действие нельзя.'
  });
  return actions;
}

export function instructionActions(row) {
  if (row.can_start) return [{ action: 'start', label: 'Начать тест' }];
  if (row.can_continue) return [{ action: 'state', label: 'Продолжить тест' }];
  if (!row.can_finalize) return [];
  return [
    ...repeatActions(row.instruction.attempts, row.can_start_next_attempt),
    { action: 'state', label: 'Открыть итоги попытки' }
  ];
}

export function introduction(row, onAction) {
  const card = assignmentCard(row);
  const info = row.instruction;
  if (!info) return card;
  if (info.description) card.append(element('p', info.description, 'test-text'));
  if (info.instructions) card.append(element('p', info.instructions, 'test-text'));
  card.append(factsList(instructionFacts(row)));
  const notice = row.can_start ? 'Время начнёт отсчитываться после запуска. ' : '';
  card.append(element('p', notice + 'После выхода из теста таймеры продолжают отсчёт.', 'test-notice'));
  const controls = element('div', null, 'actions');
  for (const { action, label, warning } of instructionActions(row)) {
    const secondary = action === 'finalize' || (action === 'state' && row.can_start_next_attempt);
    const button = element('button', label, secondary ? 'secondary' : '');
    button.onclick = () => {
      if (!warning || window.confirm(label + '?\n' + warning)) onAction(action);
    };
    controls.append(button);
  }
  if (controls.childElementCount) card.append(controls);
  return card;
}
