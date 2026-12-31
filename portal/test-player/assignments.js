const labels = {
  available: 'Доступен',
  waiting_start: 'Ещё недоступен',
  in_progress: 'В процессе',
  waiting_next_attempt: 'Ожидание следующей попытки',
  next_attempt_available: 'Доступна повторная попытка',
  window_closed: 'Окно запуска закрыто',
  expired: 'Срок истёк',
  completed: 'Завершён',
  cancelled: 'Отменён'
};

const dateTime = new Intl.DateTimeFormat('ru-RU', { dateStyle: 'short', timeStyle: 'medium' });
export const localTime = value => dateTime.format(new Date(value));

export function availabilityLabel(row) {
  // После истечения срока сервер тоже возвращает window_closed.
  return labels[row.status === 'expired' ? row.status : row.availability ?? row.status];
}

export function assignmentInfo(row) {
  const open = row.status === 'assigned' || row.status === 'in_progress';
  const facts = [['Назначен', localTime(row.assigned_at)]];
  if (row.available_from) facts.push(['Доступен с', localTime(row.available_from)]);
  facts.push(['Срок назначения', row.due_at ? localTime(row.due_at) : 'Не задан']);
  if (row.effective_due_at && row.effective_due_at !== row.due_at) {
    facts.push(['Фактический срок', localTime(row.effective_due_at)]);
  }
  if (row.next_attempt_at) facts.push(['Следующая попытка с', localTime(row.next_attempt_at)]);
  facts.push(['Использовано попыток', row.attempts_started + ' из ' + row.attempts_limit]);
  if (open) facts.push(['Осталось попыток', row.attempts_remaining]);
  return {
    name: row.test_name.trim() ? row.test_name : 'Тест без названия',
    version: 'Версия ' + row.version, status: availabilityLabel(row), facts, open
  };
}

export function assignmentPage({ items, total }, offset, size) {
  const end = offset + items.length;
  let message = 'У вас пока нет назначенных тестов.';
  if (total && total <= size) message = 'Всего тестов — ' + total;
  if (total > size) {
    message = items.length === 1 ? `Показан тест ${end} из ${total}` :
      `Показаны тесты ${offset + 1}–${end} из ${total}`;
  }
  return {
    message,
    previous: offset ? Math.max(0, offset - size) : null,
    next: end < total ? end : null
  };
}

export function element(tag, text, className) {
  const node = document.createElement(tag);
  if (text != null) node.textContent = text;
  if (className) node.className = className;
  return node;
}

export function factsList(entries) {
  const list = element('dl', null, 'test-facts');
  for (const [label, value] of entries) list.append(element('dt', label), element('dd', value));
  return list;
}

export function assignmentCard(row, onOpen, onResult) {
  const { name, version, status, facts, open } = assignmentInfo(row);
  const card = element('article', null, 'test-card');
  const heading = element('h4', name);
  heading.id = 'test-' + row.id;
  card.setAttribute('aria-labelledby', heading.id);
  const meta = element('div', null, 'test-meta');
  meta.append(element('span', version), element('strong', status));
  card.append(heading, meta, factsList(facts));
  const action = open ? onOpen : row.status === 'completed' && onResult;
  if (action) {
    const button = element('button', open ? 'Открыть инструкцию' : 'Посмотреть результат', 'secondary');
    button.id = (open ? 'open-test-' : 'open-result-') + row.id;
    button.setAttribute('aria-describedby', heading.id);
    button.onclick = () => action(row.id);
    card.append(button);
  }
  return card;
}
