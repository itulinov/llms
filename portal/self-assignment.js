const base = '/api/portal/tests/';
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;
const pageSize = 5;

export function newRequestId() {
  if (crypto.randomUUID) return crypto.randomUUID();
  // В локальной сети по HTTP у браузера может быть только getRandomValues.
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  const hex = Array.from(bytes, value => value.toString(16).padStart(2, '0')).join('');
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-');
}

function validPage(page, offset) {
  return Number.isSafeInteger(page?.total) && page.total >= 0 &&
    Array.isArray(page.items) && page.items.length === Math.min(pageSize, Math.max(0, page.total - offset)) &&
    page.items.every(item => uuid.test(item?.test_id) && typeof item.name === 'string' && item.name.trim() &&
      Number.isSafeInteger(item.published_version) && item.published_version > 0 &&
      typeof item.published_at === 'string' && Number.isFinite(Date.parse(item.published_at)));
}

function rejection(status, code) {
  if (status === 403) return 'Нет доступа к самостоятельному назначению. Обратитесь к администратору.';
  switch (code) {
    case 'test_assignment_version_conflict':
      return 'Публикация изменилась. Обновите список и проверьте новую версию.';
    case 'test_assignment_self_unavailable':
      return 'Тест больше недоступен. Возможно, он уже назначен или доступ к нему закрыт.';
    case 'test_assignment_request_conflict':
      return 'Запрос уже использован для другого назначения. Выберите тест заново.';
    default:
      return 'Не удалось назначить тест. Обновите список доступных тестов.';
  }
}

export function createSelfAssignment(render, onExpired) {
  let employee, controller, timer, pending;
  let state = { step: 'closed' };

  function show(next) {
    state = next;
    render(state);
  }

  function stop() {
    clearTimeout(timer);
    controller?.abort();
  }

  function setEmployee(id) {
    if (employee === id) return;
    employee = id;
    stop();
    pending = null;
    show({ step: 'closed' });
  }

  async function request(path, options, receive) {
    controller = new AbortController();
    const { signal } = controller;
    let status = 0, data;
    try {
      const response = await fetch(base + path, {
        credentials: 'same-origin', cache: 'no-store', ...options,
        signal: AbortSignal.any([signal, AbortSignal.timeout(10000)])
      });
      status = response.status;
      data = await response.json();
    } catch {
      // При обрыве или неполном JSON исход операции записи неизвестен.
    }
    if (signal.aborted) return;
    if (status === 401) {
      setEmployee(null);
      onExpired();
      return;
    }
    return receive(status, data);
  }

  function search(query = '', offset = 0, delayed = false) {
    if (!employee || pending) return;
    stop();
    show({ step: 'loading', query });
    const params = new URLSearchParams({ q: query.trim(), limit: pageSize, offset });
    const load = () => request('self-options?' + params, {}, (status, page) => {
      if (status !== 200 || !validPage(page, offset)) {
        const error = status === 403 ? rejection(status) : 'Не удалось загрузить тесты. Повторите поиск.';
        show({ step: 'search', query, error });
        return;
      }
      if (offset && !page.items.length) return search(query);
      const next = offset + page.items.length;
      show({ step: 'search', query, offset, items: page.items, total: page.total,
        previous: offset ? offset - pageSize : null, next: next < page.total ? next : null });
    });
    if (delayed) timer = setTimeout(load, 300);
    else return load();
  }

  function choose(item) {
    if (state.items?.includes(item)) {
      show({ step: 'confirm', item, query: state.query });
    }
  }

  function confirm() {
    if (!employee || !['confirm', 'retry'].includes(state.step)) return;
    const { item, query } = state;
    pending ??= {
      item, query, key: newRequestId(),
      body: JSON.stringify({ expected_published_version: item.published_version })
    };
    show({ step: 'saving', item, query });
    return request(item.test_id + '/self-assign', {
      method: 'POST', body: pending.body,
      headers: { 'Content-Type': 'application/json', 'Idempotency-Key': pending.key }
    }, (status, data) => {
      if (status === 201 && uuid.test(data?.operation_id) && uuid.test(data.assignment_id) &&
          Number.isSafeInteger(data.revision) && data.revision > 0) {
        pending = null;
        show({ step: 'done', item, assignmentId: data.assignment_id });
      } else if ([400, 403, 404, 409, 413].includes(status)) {
        pending = null;
        show({ step: 'search', query, error: rejection(status, data?.error) });
      } else {
        retry();
      }
    });
  }

  function retry() {
    show({ step: 'retry', item: pending.item, query: pending.query,
      error: 'Подтверждение не получено. Повторите запрос, чтобы проверить назначение.' });
  }

  function open() {
    if (state.step !== 'closed') return;
    if (pending) retry();
    else return search();
  }

  function close() {
    if (state.step === 'saving') return;
    stop();
    // После потери ответа сохраняем запрос до повтора или смены сессии.
    show({ step: 'closed' });
  }

  return { setEmployee, open, close, search, choose, confirm };
}
