import { element } from './assignments.js';
import { completion } from './completion.js';
import { exitPrompt, navigation, positionLabel, transition } from './navigation.js';
import { questionEditor } from './question.js';
import { countdown } from './timers.js';

function button(label, click, disabled = false, primary = false) {
  const node = element('button', label, primary ? '' : 'secondary');
  node.type = 'button';
  node.disabled = disabled;
  node.onclick = () => {
    // Chrome может считать касания разных кнопок двойным кликом.
    // Повторную отправку блокирует сессия проигрывателя.
    if (!node.disabled) return click();
  };
  return node;
}

function message(role) {
  const node = element('p');
  node.setAttribute('role', role);
  node.tabIndex = -1;
  return node;
}

function summary({ state, assignment }, timers) {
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
  return info;
}

function showTimers(container, timing) {
  const clocks = [];
  const deadlines = [
    ['Тест', timing.test], ['Раздел', timing.section], ['Вопрос', timing.question],
    ['До следующей попытки', timing.wait], ['На запуск осталось', timing.startBefore]
  ];
  for (const [label, end] of deadlines) {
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
    const help = !nav.separate ? 'Ответ сохранится при переходе или завершении.' :
      state.answer ? 'Для новой отправки измените ответ и нажмите «Ответить».' :
      'Чтобы сохранить ответ, нажмите «Ответить».';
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

function questionView(layout, confirmed, timers, input, onEdit) {
  const { state } = confirmed;
  const { display } = state;
  layout.append(summary(confirmed, timers));
  if (display.show_section_name) {
    layout.append(element('h2', state.section_name, 'test-text'));
  }
  if (state.section_instructions) layout.append(element('p', state.section_instructions, 'test-text'));
  if (display.show_question_number) layout.append(element('p', 'Вопрос ' + state.question_number, 'player-number'));
  const editor = questionEditor(state, onEdit, input);
  layout.append(editor);
  return editor;
}

function playerView({ confirmed, detail, input, answerConflict, needsState }, session, leave, ask, onResult) {
  const { state } = confirmed;
  const layout = element('div', null, 'player-layout');
  const header = element('header');
  const title = element('h1', detail.test_name, 'test-text');
  title.id = 'player-title';
  const exit = button(state ? 'Выйти из теста' : 'Вернуться к списку', leave);
  header.append(title, exit);
  layout.append(header);
  const timers = element('div', null, 'player-timers');
  timers.setAttribute('role', 'timer');
  timers.setAttribute('aria-label', 'Осталось времени');
  const status = message('status');
  const error = message('alert');
  const actions = element('nav');
  actions.setAttribute('aria-label', 'Навигация по тесту');
  const retry = button('Повторить запрос', session.retry, false, true);
  let editor, heading, conflict;
  if (state) {
    editor = questionView(layout, confirmed, timers, input, session.edit);
    heading = editor.querySelector('h3');
    if (answerConflict) {
      const warning = message('alert');
      warning.textContent = 'Ответ изменён в другой вкладке. Сейчас показан ваш черновик. Выберите, какой ответ оставить.';
      conflict = element('div', null, 'actions');
      conflict.append(button('Оставить черновик', () => session.resolveAnswer(true)),
        button('Загрузить сохранённый ответ', () => session.resolveAnswer(false)));
      layout.append(warning, conflict);
    }
  } else if (needsState) {
    heading = element('h2', 'Проверка результата');
    heading.tabIndex = -1;
    layout.append(heading);
  } else {
    const result = completion(confirmed, detail.instruction, timers);
    layout.append(result.content);
    heading = result.heading;
    actions.className = 'actions';
    for (const { action, label, warning } of result.actions) {
      const send = () => session.command(action);
      const run = warning ? () => ask({ label, message: warning }, send) : send;
      actions.append(button(label, run, false, action === 'next_attempt'));
    }
    if (confirmed.assignment.is_final && onResult) {
      actions.append(button('Посмотреть результат', () => onResult(detail.id), false, true));
    }
    actions.hidden = !actions.childElementCount;
  }
  layout.append(status, error, retry, actions);
  return { layout, heading, editor, status, error, retry, exit, actions, timers, conflict };
}

// Оба диалога модальные. Esc и кнопка выхода проходят через одну проверку,
// а отмена подтверждения возвращает фокус на вызвавший его элемент.
export function createPlayer(dialog, confirmation, session, onLeave, onResult) {
  let current, view, lastNav, stopCountdown, restoreFocus;
  let checkingResult = false;

  function dismiss() {
    confirmation.oncancel = null;
    confirmation.close();
    confirmation.replaceChildren();
  }

  function ask({ label, message }, accept) {
    const model = session.state;
    if (model.busy || confirmation.open) return;
    const origin = document.activeElement;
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
    if (session.state.busy || !current) return;
    if (current.state) return ask(exitPrompt(session.state), onLeave);
    if (session.state.pending) return ask({
      label: 'Вернуться к списку',
      message: 'Подтверждение не получено. После выхода повторить этот запрос будет нельзя.'
    }, onLeave);
    return onLeave();
  }
  dialog.oncancel = event => {
    event.preventDefault();
    leave();
  };

  function move(target, skip) {
    const model = session.state;
    if (model.busy || model.pending || model.needsState || model.answerConflict) return;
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

  return function render(model, visible = true) {
    const { confirmed, busy, pending, needsState, input, problem, notice } = model;
    if (!confirmed?.state && !confirmed?.result) {
      if (current) {
        stopCountdown?.();
        dismiss();
        dialog.close();
        dialog.replaceChildren();
        current = view = lastNav = stopCountdown = restoreFocus = null;
      }
      return false;
    }
    // До подтверждения сессии убираем содержимое из DOM. Даже если за это
    // время пришёл ответ сервера, открывать окно пока нельзя.
    if (!visible) {
      if (dialog.open) {
        dismiss();
        view.scrollTop = dialog.scrollTop;
        if (dialog.contains(document.activeElement) && document.activeElement !== view.retry) {
          restoreFocus = { target: document.activeElement, preventScroll: true };
        }
        dialog.close();
        dialog.replaceChildren();
      }
      return true;
    }
    const { state } = confirmed;
    if (busy === 'state' && confirmation.open) dismiss();
    if (busy === 'state' && dialog.contains(document.activeElement)) {
      // После ошибки кнопка повтора могла прокрутить поле за край экрана.
      // При обычной фоновой сверке сохраняем положение прокрутки.
      const fromRetry = document.activeElement === view.retry;
      const target = fromRetry ? restoreFocus?.target ?? view.heading : document.activeElement;
      restoreFocus = { target, preventScroll: !fromRetry };
    }
    const checking = Boolean(confirmed.result && needsState);
    const modeChanged = Boolean(view?.conflict) !== model.answerConflict || checking !== checkingResult;
    if (current !== confirmed || modeChanged) {
      stopCountdown?.();
      const sameQuestion = state && current?.attempt_id === confirmed.attempt_id &&
        current.state.question.item_id === state.question.item_id;
      // Окончание ожидания меняет доступные действия без новой редакции.
      const sameResult = current?.result && confirmed.result &&
        current.assignment.can_start_next === confirmed.assignment.can_start_next;
      if (modeChanged || (!sameQuestion && !sameResult) || current.revision !== confirmed.revision) {
        const hintOpen = sameQuestion && view.editor.querySelector('details')?.open;
        dismiss();
        lastNav = restoreFocus = null;
        view = playerView(model, session, leave, ask, onResult);
        const hint = view.editor?.querySelector('details');
        if (hint && hintOpen) hint.open = true;
      }
      current = confirmed;
      checkingResult = checking;
      stopCountdown = model.timing && (!state || state.display.show_timer) ? showTimers(view.timers, model.timing) : null;
    }
    if (!dialog.contains(view.layout)) {
      dialog.replaceChildren(view.layout);
      if (!dialog.open) dialog.showModal();
      dialog.scrollTop = view.scrollTop ?? 0;
      view.heading.focus({ preventScroll: true });
    }

    // Ввод обновляет доступность кнопок без замены поля, каретки и подсказки.
    const nav = state && navigation(confirmed, input);
    if (nav && (!lastNav || lastNav.canAdvance !== nav.canAdvance || lastNav.canSubmit !== nav.canSubmit)) {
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
    const blocked = retry || Boolean(busy);
    if (view.conflict) view.conflict.inert = blocked;
    if (nav) view.editor.querySelector('fieldset').disabled = nav.locked || blocked || model.answerConflict;
    view.actions.inert = blocked || model.answerConflict;
    view.retry.hidden = !retry || Boolean(busy);
    view.error.textContent = problem?.message || '';
    view.status.textContent = busy === 'state' ? 'Сверяем состояние теста…' :
      busy ? 'Получаем подтверждение…' :
      pending ? 'Подтверждение не получено. Повторите запрос.' :
      needsState ? 'Нужно сверить состояние теста.' : notice;
    if (!view.retry.hidden) view.retry.focus();
    else if (view.conflict && !busy) view.conflict.querySelector('button').focus();
    else if (problem) view.error.focus();
    else if (!busy && restoreFocus) restoreFocus.target.focus({ preventScroll: restoreFocus.preventScroll });
    if (!busy && !needsState) restoreFocus = null;
    return true;
  };
}
