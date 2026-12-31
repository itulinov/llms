import { listAssignments, play, playerCommand, readAssignment } from './api.js';
import { serializeAnswer } from './answers.js';
import { atDeadline, playerTiming } from './timers.js';

function emptySession({ offset = 0, size = 10 } = {}) {
  return {
    busy: null, problem: null, page: null, offset, size,
    id: null, detail: null, confirmed: null, timing: null,
    input: null, dirty: false, answerConflict: false, pending: null, needsState: false, notice: ''
  };
}

// Порядок выбора флажков и составления пар не меняет ответ.
function changed(input, saved) {
  if (!input || !saved) return input !== saved;
  if (input.option_ids) {
    const ids = new Set(saved.option_ids);
    return ids.size !== input.option_ids.length || input.option_ids.some(id => !ids.has(id));
  }
  if (input.pairs) {
    const pairs = new Map(saved.pairs.map(pair => [pair.left_id, pair.right_id]));
    return pairs.size !== input.pairs.length || input.pairs.some(pair => pairs.get(pair.left_id) !== pair.right_id);
  }
  if (input.value !== undefined) return String(input.value) !== String(saved.value);
  if (input.ordered_ids) return input.ordered_ids.some((id, i) => id !== saved.ordered_ids[i]);
  return Boolean(input.unconfirmedOrder) || input.option_id !== saved.option_id || input.text !== saved.text;
}

// Ввод может быть незавершённым, например строкой с десятичной запятой.
// Не подменяем им серверный ответ и не переносим в следующую попытку.
function accept(model, confirmed, action, sentAt) {
  const { state, attempt_id } = confirmed;
  const previous = model.confirmed;
  const keep = action === 'state' && model.dirty && state && !state.answer_locked && !state.time_expired &&
    attempt_id === previous?.attempt_id && state.question.item_id === previous.state.question.item_id;
  const dirty = Boolean(keep && changed(model.input, state.answer));
  // Новая редакция может отражать только продление срока. Если изменился
  // сам ответ, не разрешаем затереть его черновиком без выбора сотрудника.
  const answerConflict = dirty && (model.answerConflict || changed(previous.state.answer, state.answer));
  let notice = '';
  if (confirmed.replayed && confirmed.accepted_revision < confirmed.revision) {
    notice = 'Команда принята. Показано актуальное состояние.';
  } else if (state && model.pending?.sendsAnswer) {
    notice = 'Ответ сохранён.';
  }
  return {
    timing: playerTiming(model.timing, confirmed, sentAt, performance.now()),
    confirmed, pending: null, needsState: false, notice, dirty, answerConflict,
    input: keep ? model.input : structuredClone(state?.answer ?? null)
  };
}

export function createPlayerSession(render, onExpired) {
  let employee, controller, stopDeadline;
  let checkAfterRequest = false;
  let synchronizing = false;
  let model = emptySession();

  function update(change) {
    model = { ...model, ...change };
    render(model);
  }

  function stop() {
    stopDeadline?.();
    stopDeadline = null;
    checkAfterRequest = false;
    controller?.abort();
  }

  function close() {
    stop();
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
    stop();
    controller = new AbortController();
    const { signal } = controller;
    update({ ...patch, busy, problem: null, notice: '' });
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
        change = { ...emptySession(model), problem };
      } else if ([400, 409, 413, 415].includes(problem.status)) {
        change = { pending: null, problem };
      } else {
        // При тайм-ауте, 5xx или неполном подтверждении повтор возможен
        // только по явному действию и с тем же сериализованным телом.
        change = { problem };
      }
    }
    if (signal.aborted) return;
    update({ ...change, busy: null });
    // После задержанного ответа срок уже мог наступить. При обрыве
    // записи оставляем только явный повтор исходной команды.
    if (!model.pending && !model.needsState && !model.busy) {
      if (checkAfterRequest && model.timing && !model.problem) return command('state');
      stopDeadline = atDeadline(model.timing, synchronize);
    }
  }

  function list(offset = 0, size = 10) {
    if (!employee || model.pending) return;
    return run('list', emptySession({ offset, size }), async signal => ({
      page: await listAssignments(offset, size, signal)
    }));
  }

  function open(id) {
    if (!employee || model.pending) return;
    return run('detail', { ...emptySession(model), id }, async signal => ({
      detail: await readAssignment(id, signal)
    }));
  }

  function edit(input) {
    const state = model.confirmed?.state;
    if (!state || state.answer_locked || state.time_expired ||
        model.busy || model.pending || model.needsState || model.answerConflict) return;
    update({ input: structuredClone(input), dirty: changed(input, state.answer), problem: null, notice: '' });
  }

  function resolveAnswer(keepDraft) {
    if (!model.answerConflict || model.busy || model.needsState) return;
    const input = keepDraft ? model.input : structuredClone(model.confirmed.state.answer);
    update({ input, dirty: keepDraft, answerConflict: false, problem: null });
  }

  async function restore(signal, conflict = null) {
    const { detail, confirmed } = model;
    const body = playerCommand(detail, confirmed, 'state');
    const sentAt = performance.now();
    const current = await play(detail, confirmed, body, signal);
    if (current.status === 'assigned' && (conflict || current.revision !== detail.revision)) {
      // До первого запуска state не содержит изменённых сроков и can_start.
      const fresh = await readAssignment(detail.id, signal);
      if (fresh.revision < current.revision) throw new Error('Получена устаревшая инструкция.');
      return { detail: fresh, confirmed: null, needsState: false, problem: conflict };
    }
    return { ...accept(model, current, 'state', sentAt), problem: conflict };
  }

  function send(pending) {
    const { detail, confirmed } = model;
    return run(pending.action, { pending }, async signal => {
      try {
        const sentAt = performance.now();
        const current = await play(detail, confirmed, pending.body, signal);
        return accept(model, current, pending.action, sentAt);
      } catch (problem) {
        if (signal.aborted || problem.status !== 409) throw problem;
        // Ни конфликт редакции, ни занятый ключ не разрешают переотправку.
        // Если сверка оборвётся, оставляем доступным только чтение state.
        update({ pending: null, needsState: true, busy: 'state' });
        return restore(signal, problem);
      }
    });
  }

  function synchronize() {
    // Объединяем одновременные события возврата. Если предыдущий запрос
    // начался до сна, даже его state на момент получения уже мог устареть.
    if (synchronizing) return;
    if (model.busy && (model.pending || model.busy === 'state')) {
      checkAfterRequest = true;
    } else if (model.timing && !model.pending) {
      synchronizing = true;
      queueMicrotask(() => { synchronizing = false; });
      return command('state');
    }
  }

  function command(action, params = {}) {
    if (!employee || !model.detail || model.busy || model.pending) return;
    if (action === 'state') return run(action, { needsState: model.needsState || Boolean(model.timing) }, restore);
    if (model.needsState || model.answerConflict) return;
    // Событие от кнопки может опередить задержанный браузером таймер.
    if (model.timing && performance.now() >= model.timing.next) return synchronize();
    let pending;
    try {
      const state = model.confirmed?.state;
      const values = { answer: model.input, ...params };
      const moving = action === 'move' || action === 'finish';
      const submit = state && (action === 'attempt' ||
        (moving && (state.question.max_attempts ?? 1) === 1 && !state.answer_locked));
      // При переходе из проигрывателя ответ уже подготовлен до подтверждения.
      if (submit && params.answer === undefined) {
        values.answer = serializeAnswer(state.question, values.answer);
      }
      const body = playerCommand(model.detail, model.confirmed, action, values);
      pending = Object.freeze({ action, body, sendsAnswer: Boolean(submit && values.answer) });
    } catch (problem) {
      update({ problem });
      return;
    }
    return send(pending);
  }

  function retry() {
    if (!employee || model.busy) return;
    if (model.pending) return send(model.pending);
    if (model.needsState) return command('state');
  }

  return { setEmployee, list, open, edit, resolveAnswer, command, synchronize, retry, close, get state() { return model; } };
}
