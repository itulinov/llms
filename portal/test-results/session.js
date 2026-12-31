import { readAttempts, readResult, readReview } from './api.js';

const overview = { view: 'result', offset: 0, sectionId: null };

function empty(id = null) {
  return { id, ...overview, result: null, page: null, busy: false, problem: null };
}

export function createResultSession(render, onExpired) {
  let employee, controller;
  let enabled = false;
  let model = empty();

  function update(next) {
    model = next;
    render(model);
  }

  function close() {
    controller?.abort();
    update(empty());
  }

  // Передаём сюда состояния createAuth, включая начало проверки при
  // focus и visibilitychange. До ответа me оставляем только позицию.
  function onAuthChange({ user, action, busy, error }) {
    const changed = employee !== user?.id;
    employee = user?.id;
    enabled = Boolean(employee && !busy && !error);
    if (changed || !employee || action !== 'check') return close();
    if (!model.id) return;
    if (enabled) return refresh();
    controller?.abort();
    const { id, view, offset, sectionId } = model;
    update({ ...empty(id), view, offset, sectionId });
  }

  async function load({ id, view, offset, sectionId }, result = null) {
    if (!enabled) return;
    controller?.abort();
    controller = new AbortController();
    const { signal } = controller;
    const target = { id, view, offset, sectionId };
    update({ ...empty(), ...target, result, busy: true });
    let page = null;
    try {
      result ??= await readResult(id, signal);
      if (signal.aborted) return;
      const { summary } = result;
      if (!summary || view === 'review' && !summary.can_review) {
        update({ ...empty(id), result });
        return;
      }
      const query = { id, summary, offset, sectionId };
      if (view === 'attempts') page = await readAttempts(query, signal);
      if (view === 'review') page = await readReview(query, signal);
    } catch (problem) {
      if (signal.aborted) return;
      if (problem.status === 401) {
        employee = null;
        enabled = false;
        close();
        onExpired();
        return;
      }
      // Аннулирование между двумя GET закрывает подробности. Убираем
      // прежний итог и один раз запрашиваем только актуальное сообщение.
      if (problem.status === 404 && result) return open(id);
      if (problem.status === 403 || problem.status === 404) {
        update({ ...empty(id), problem });
      } else {
        update({ ...empty(), ...target, result, problem });
      }
      return;
    }
    if (!signal.aborted) update({ ...empty(), ...target, result, page });
  }

  function open(id) {
    return load({ id, ...overview });
  }

  function attempts(offset = 0) {
    if (!model.result?.summary) return;
    return load({ id: model.id, view: 'attempts', offset, sectionId: null }, model.result);
  }

  function review(sectionId = null, offset = 0) {
    if (!model.result?.summary?.can_review) return;
    return load({ id: model.id, view: 'review', offset, sectionId }, model.result);
  }

  function refresh() {
    if (model.id) return load(model);
  }

  function retry() {
    if (model.problem) return load(model, model.result);
  }

  return { onAuthChange, open, attempts, review, refresh, retry, close, get state() { return model; } };
}
