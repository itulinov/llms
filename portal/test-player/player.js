import { element } from './assignments.js';
import { exitPrompt, navigation, positionLabel, transition } from './navigation.js';
import { questionEditor } from './question.js';
import { countdown } from './timers.js';

function button(label, click, disabled = false, primary = false) {
  const node = element('button', label, primary ? '' : 'secondary');
  node.type = 'button';
  node.disabled = disabled;
  node.onclick = event => {
    if (!node.disabled && event.detail <= 1) return click();
  };
  return node;
}

function message(role) {
  const node = element('p');
  node.setAttribute('role', role);
  node.tabIndex = -1;
  return node;
}

function summary({ state, assignment }, exit, timers) {
  const header = element('header');
  const title = element('h1', state.name, 'test-text');
  title.id = 'player-title';
  header.append(title, exit);
  const info = element('div', null, 'player-summary');
  info.append(element('strong', 'Попытка ' + assignment.attempt_number + ' из ' + assignment.attempt_limit));
  if (state.display.show_progress) {
    const label = element('label', 'Отвечено ' + state.answered_count + ' из ' + state.questions_count);
    const progress = element('progress');
    progress.max = state.questions_count;
    progress.value = state.answered_count;
    label.append(progress);
    info.append(label);
  }
  if (state.display.show_timer) info.append(timers);
  return [header, info];
}

function showTimers(container, timing) {
  const clocks = [];
  for (const [label, end] of [['Тест', timing.test], ['Раздел', timing.section], ['Вопрос', timing.question]]) {
    if (Number.isFinite(end)) clocks.push({ label, end, node: element('span') });
  }
  container.hidden = !clocks.length;
  container.replaceChildren(...clocks.map(clock => clock.node));
  if (clocks.length) return countdown(clocks);
}

function positions(state, nav, move) {
  const count = state.section_answered.length;
  if (!nav.showMap) {
    if (!nav.free || count === 1) return null;
    const select = element('select');
    select.setAttribute('aria-label', 'Перейти к вопросу');
    const title = element('option', 'Перейти к вопросу');
    title.value = '';
    title.disabled = title.selected = true;
    select.append(title);
    for (let i = 0; i < count; i++) {
      if (!nav.canMove(i + 1)) continue;
      const option = element('option', positionLabel(state, i));
      option.value = String(i + 1);
      select.append(option);
    }
    select.disabled = select.options.length === 1;
    select.onchange = () => {
      const target = Number(select.value);
      select.value = '';
      if (nav.canMove(target)) move(target);
    };
    return select;
  }

  const map = element('div', null, 'player-map');
  map.setAttribute('role', 'group');
  map.setAttribute('aria-label', 'Карта вопросов');
  state.section_answered.forEach((answered, index) => {
    const number = index + 1;
    const expired = state.section_expired?.[index];
    const mark = answered ? ' ✓' : number < state.position && !expired ? ' –' : '';
    const label = number + mark + (expired ? ' ◷' : '');
    const node = button(label, () => move(number), !nav.free || !nav.canMove(number));
    node.title = positionLabel(state, index);
    node.setAttribute('aria-label', node.title);
    if (number === state.position) node.setAttribute('aria-current', 'step');
    if (answered) node.setAttribute('data-answered', 'true');
    if (expired) node.setAttribute('data-expired', 'true');
    map.append(node);
  });
  return map;
}

function controls(state, nav, move, submit) {
  const { position, section_answered: flags } = state;
  const nodes = [];
  if (nav.separate) {
    const line = element('div', null, 'player-attempts');
    const count = 'Отправлено ответов — ' + state.attempts_used + ' из ' + state.question.max_attempts + '.';
    const left = nav.locked ? '' : ' Осталось — ' + state.attempts_remaining + '.';
    line.append(element('span', count + left), button('Ответить', submit, !nav.canSubmit, true));
    nodes.push(line);
  }
  if (!nav.locked) {
    const help = nav.separate ? 'Чтобы сохранить ответ, нажмите «Ответить».' :
      'Ответ сохранится при переходе или завершении.';
    nodes.push(element('p', help, 'test-help'));
  }
  const picker = positions(state, nav, move);
  if (picker) nodes.push(picker);
  const actions = element('div', null, 'actions');
  if (state.navigation.allow_back && position > 1) {
    actions.append(button('Назад', () => move(position - 1), !nav.canMove(position - 1)));
  }
  const next = position < flags.length;
  if (next && nav.canSkip) actions.append(button('Пропустить', () => move(position + 1, true)));
  if (nav.canFinish || !next) actions.append(button(nav.label, () => move(null), !nav.canFinish, !next));
  if (next) actions.append(button('Далее', () => move(position + 1),
    !nav.canAdvance || !nav.canMove(position + 1), true));
  nodes.push(actions);
  return nodes;
}

function questionView(confirmed, input, session, leave) {
  const { state } = confirmed;
  const { display } = state;
  const exit = button('Выйти из теста', leave);
  const layout = element('div', null, 'player-layout');
  const timers = element('div', null, 'player-timers');
  timers.setAttribute('role', 'timer');
  timers.setAttribute('aria-label', 'Осталось времени');
  layout.append(...summary(confirmed, exit, timers));
  if (display.show_section_name) {
    layout.append(element('h2', state.section_name, 'test-text'));
  }
  if (state.section_instructions) layout.append(element('p', state.section_instructions, 'test-text'));
  if (display.show_question_number) layout.append(element('p', 'Вопрос ' + state.question_number, 'player-number'));
  const editor = questionEditor(state, session.edit, input);
  const status = message('status');
  const error = message('alert');
  const actions = element('nav');
  actions.setAttribute('aria-label', 'Навигация по тесту');
  const retry = button('Повторить запрос', session.retry, false, true);
  layout.append(editor, status, error, retry, actions);
  return { layout, editor, status, error, retry, exit, actions, timers };
}

// Оба диалога модальные. Esc и кнопка выхода проходят через одну проверку,
// а отмена подтверждения возвращает фокус на вызвавший его элемент.
export function createPlayer(dialog, confirmation, session, onLeave) {
  let current, view, lastNav, stopCountdown, restoreFocus;

  function dismiss() {
    confirmation.oncancel = null;
    confirmation.close();
    confirmation.replaceChildren();
  }

  function ask({ label, message }, accept) {
    const origin = document.activeElement;
    const model = session.state;
    const title = element('h2', label + '?');
    title.id = 'player-confirm-title';
    const text = element('p', message);
    text.id = 'player-confirm-text';
    const actions = element('div', null, 'actions');
    function cancel() {
      dismiss();
      origin?.focus();
    }
    const back = button('Отмена', cancel);
    actions.append(back, button(label, () => {
      dismiss();
      if (session.state === model) return accept();
    }, false, true));
    confirmation.replaceChildren(title, text, actions);
    confirmation.oncancel = event => {
      event.preventDefault();
      cancel();
    };
    confirmation.showModal();
    back.focus();
  }

  function leave() {
    if (!session.state.busy && current) ask(exitPrompt(session.state), onLeave);
  }
  dialog.oncancel = event => {
    event.preventDefault();
    leave();
  };

  function move(target, skip) {
    const model = session.state;
    if (model.busy || model.pending || model.needsState) return;
    try {
      const { action, params, prompt } = transition(model, target, skip);
      const send = () => session.command(action, params);
      if (prompt) ask(prompt, send);
      else return send();
    } catch (error) {
      view.error.textContent = error.message;
      view.error.focus();
    }
  }

  return function render(model) {
    const { confirmed, busy, pending, needsState, input, problem, notice } = model;
    if (!confirmed?.state) {
      if (current) {
        stopCountdown?.();
        dismiss();
        dialog.close();
        dialog.replaceChildren();
        current = view = lastNav = stopCountdown = restoreFocus = null;
      }
      return false;
    }
    const { state } = confirmed;
    if (busy === 'state' && confirmation.open) dismiss();
    if (busy === 'state' && view?.editor.contains(document.activeElement)) restoreFocus = document.activeElement;
    if (current !== confirmed) {
      stopCountdown?.();
      const sameQuestion = current?.attempt_id === confirmed.attempt_id &&
        current.state.question.item_id === state.question.item_id;
      // При ранней сверке той же редакции оставляем поле, каретку и
      // прокрутку на месте. Оценку времени уточняем при каждом ответе.
      if (!sameQuestion || current.revision !== confirmed.revision) {
        const hintOpen = sameQuestion && view.editor.querySelector('details')?.open;
        dismiss();
        lastNav = restoreFocus = null;
        view = questionView(confirmed, input, session, leave);
        const hint = view.editor.querySelector('details');
        if (hint && hintOpen) hint.open = true;
        dialog.replaceChildren(view.layout);
        if (!dialog.open) dialog.showModal();
        dialog.scrollTop = 0;
        view.editor.querySelector('h3').focus({ preventScroll: true });
      }
      current = confirmed;
      stopCountdown = state.display.show_timer ? showTimers(view.timers, model.timing) : null;
    }

    // Ввод обновляет доступность кнопок без замены поля, каретки и подсказки.
    const nav = navigation(confirmed, input);
    if (!lastNav || lastNav.canAdvance !== nav.canAdvance || lastNav.canSubmit !== nav.canSubmit) {
      view.actions.replaceChildren(...controls(state, nav, move, () => session.command('attempt')));
      const selected = view.actions.querySelector('[aria-current="step"]');
      if (selected) {
        const map = selected.parentElement;
        map.scrollTop = selected.offsetTop - (map.clientHeight - selected.offsetHeight) / 2;
      }
      lastNav = nav;
    }
    const retry = Boolean(pending || needsState);
    view.exit.disabled = Boolean(busy);
    view.editor.querySelector('fieldset').disabled = nav.locked || retry || Boolean(busy);
    view.actions.inert = retry || Boolean(busy);
    view.retry.hidden = !retry || Boolean(busy);
    view.error.textContent = problem?.message || '';
    view.status.textContent = busy === 'state' ? 'Сверяем состояние теста…' :
      busy ? 'Получаем подтверждение…' :
      pending ? 'Подтверждение не получено. Повторите запрос.' :
      needsState ? 'Нужно сверить состояние теста.' : notice;
    if (!view.retry.hidden) view.retry.focus();
    else if (problem) view.error.focus();
    else if (!busy) restoreFocus?.focus({ preventScroll: true });
    if (!busy) restoreFocus = null;
    return true;
  };
}
