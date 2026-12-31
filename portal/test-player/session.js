import { listAssignments, play, playerCommand, readAssignment } from './api.js';

function emptySession() {
  return {
    busy: null, problem: null, page: null, offset: 0, size: 10,
    id: null, detail: null, confirmed: null,
    input: null, dirty: false, pending: null, needsState: false
  };
}

// Ввод может быть незавершённым, например строкой с десятичной запятой.
// Не подменяем им серверный ответ и не переносим в следующую попытку.
function accept(model, confirmed, action) {
  const { state, attempt_id } = confirmed;
  const previous = model.confirmed;
  const keep = action === 'state' && model.dirty && state && !state.answer_locked &&
    attempt_id === previous?.attempt_id && state.question.item_id === previous.state.question.item_id;
  return {
    confirmed, pending: null, needsState: false, dirty: Boolean(keep),
    input: keep ? model.input : structuredClone(state?.answer ?? null)
  };
}

export function createPlayerSession(render, onExpired) {
  let employee, controller;
  let model = emptySession();

  function update(change) {
    model = { ...model, ...change };
    render(model);
  }

  function close() {
    controller?.abort();
    model = emptySession();
    render(model);
  }

  function setEmployee(id) {
    if (id === employee) return;
    employee = id;
    close();
  }

  // Новый экран отменяет чтение предыдущего. Проверка signal нужна также
  // после разбора JSON, когда fetch уже мог завершиться до отмены.
  async function run(busy, patch, load) {
    controller?.abort();
    controller = new AbortController();
    const { signal } = controller;
    update({ ...patch, busy, problem: null });
    let change;
    try {
      change = await load(signal);
    } catch (problem) {
      if (signal.aborted) return;
      if (problem.status === 401) {
        setEmployee(null);
        onExpired();
        return;
      }
      if ([403, 404].includes(problem.status)) {
        change = { ...emptySession(), problem };
      } else if ([400, 409, 413, 415].includes(problem.status)) {
        change = { pending: null, problem };
      } else {
        // При тайм-ауте, 5xx или неполном подтверждении повтор возможен
        // только по явному действию и с тем же сериализованным телом.
        change = { problem };
      }
    }
    if (!signal.aborted) update({ ...change, busy: null });
  }

  function list(offset = 0, size = 10) {
    if (!employee || model.pending) return;
    return run('list', { ...emptySession(), offset, size }, async signal => ({
      page: await listAssignments(offset, size, signal)
    }));
  }

  function open(id) {
    if (!employee || model.pending) return;
    return run('detail', { ...emptySession(), id }, async signal => ({
      detail: await readAssignment(id, signal)
    }));
  }

  function edit(input) {
    const state = model.confirmed?.state;
    if (!state || state.answer_locked || model.pending || model.needsState) return;
    update({ input: structuredClone(input), dirty: true, problem: null });
  }

  async function restore(signal, conflict = null) {
    const { detail, confirmed } = model;
    const body = playerCommand(detail, confirmed, 'state');
    const current = await play(detail, confirmed, body, signal);
    if (current.status === 'assigned' && (conflict || current.revision !== detail.revision)) {
      // До первого запуска state не содержит изменённых сроков и can_start.
      const fresh = await readAssignment(detail.id, signal);
      if (fresh.revision < current.revision) throw new Error('Получена устаревшая инструкция.');
      return { detail: fresh, confirmed: null, needsState: false, problem: conflict };
    }
    return { ...accept(model, current, 'state'), problem: conflict };
  }

  function send(pending) {
    const { detail, confirmed } = model;
    return run(pending.action, { pending }, async signal => {
      try {
        const current = await play(detail, confirmed, pending.body, signal);
        return accept(model, current, pending.action);
      } catch (problem) {
        if (signal.aborted || problem.status !== 409) throw problem;
        // Ни конфликт редакции, ни занятый ключ не разрешают переотправку.
        // Если сверка оборвётся, оставляем доступным только чтение state.
        update({ pending: null, needsState: true, busy: 'state' });
        return restore(signal, problem);
      }
    });
  }

  function command(action, params = {}) {
    if (!employee || !model.detail || model.busy || model.pending) return;
    if (action === 'state') return run(action, {}, restore);
    if (model.needsState) return;
    let body;
    try {
      body = playerCommand(model.detail, model.confirmed, action, { answer: model.input, ...params });
    } catch (problem) {
      update({ problem });
      return;
    }
    return send(Object.freeze({ action, body }));
  }

  function retry() {
    if (!employee || model.busy) return;
    if (model.pending) return send(model.pending);
    if (model.needsState) return command('state');
  }

  return { setEmployee, list, open, edit, command, retry, close, get state() { return model; } };
}
