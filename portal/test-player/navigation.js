import { answerChanged, serializeAnswer } from './answers.js';
import { filled } from './response.js';

// Карту и прогресс строим по принятым ответам. Только для проверки
// предстоящего перехода учитываем ввод, который уйдёт вместе с ним.
export function navigation({ state, assignment }, input = state.answer) {
  const { navigation: rules, position, section_answered: flags, section_expired: expired } = state;
  const free = rules.mode === 'free';
  const separate = state.question.max_attempts > 1;
  const locked = Boolean(state.answer_locked || state.time_expired);
  const save = !separate && !locked;
  const hasInput = input !== null && (input.text === undefined || filled(input.text)) &&
    (typeof input.value !== 'string' || Boolean(input.value.trim()));
  const answered = save ? hasInput : flags[position - 1];
  const canAdvance = answered || Boolean(state.time_expired);
  const blocked = !rules.allow_skip && !canAdvance;
  // Как в testAttempt.checkMove, разрешаем дойти до первого пропуска,
  // но не за него. Истёкшая позиция не препятствует переходу.
  const gap = rules.allow_skip ? -1 : flags.findIndex((value, i) =>
    !value && !expired?.[i] && i + 1 !== position);
  const last = state.section_number === state.sections_count;
  const label = !last ? 'Завершить раздел' :
    assignment.attempt_limit > 1 ? 'Завершить попытку' : 'Завершить тест';

  function canMove(target) {
    return !blocked && Number.isInteger(target) && target >= 1 && target <= flags.length &&
      target !== position && (rules.allow_back || target > position) &&
      (free || Math.abs(position - target) === 1) && (gap < 0 || target <= gap + 1);
  }

  return {
    separate, locked, save, canAdvance, canMove, last, label,
    canSubmit: separate && !locked && state.attempts_remaining > 0 && hasInput && answerChanged(input, state.answer),
    canSkip: rules.allow_skip && (save || !canAdvance),
    canFinish: !blocked && gap < 0,
    free, showMap: rules.show_question_map ?? free
  };
}

export function positionLabel(state, index) {
  const current = index + 1 === state.position;
  const answered = state.section_answered[index];
  const expired = state.section_expired?.[index];
  const status = answered ? 'есть ответ' : !expired && index + 1 < state.position ? 'пропущен' : 'без ответа';
  return 'Позиция ' + (index + 1) + (current ? ', текущая' : '') +
    ', ' + status + (expired ? ', время истекло' : '');
}

const discard = 'Неотправленные изменения ответа будут потеряны.';

export function exitPrompt({ dirty, pending }) {
  const warnings = ['Принятые ответы сохранятся. Таймеры продолжат отсчёт.'];
  if (dirty) warnings.push(discard);
  if (pending) warnings.push('Подтверждение не получено. При продолжении проверьте, сохранились ли изменения.');
  return { label: 'Выйти из теста', message: warnings.join(' ') };
}

// Номер позиции относится только к текущему разделу. Отсутствие цели
// завершает раздел или попытку, в зависимости от состояния на сервере.
export function transition({ confirmed, input, dirty }, target = null, skip = false) {
  const nav = navigation(confirmed, input);
  const { state } = confirmed;
  const { position, section_answered: flags } = state;
  const end = target === null;
  if ((end ? !nav.canFinish : !nav.canMove(target)) || (skip && !nav.canSkip)) {
    throw new RangeError('Переход недоступен.');
  }

  const save = nav.save && !skip;
  const answer = save ? serializeAnswer(state.question, input) : null;
  const action = end && nav.last ? 'finish' : 'move';
  const params = { answer };
  if (!end) params.position = target;
  else if (!nav.last) params.next_section = true;

  const warnings = [];
  if (!save && dirty) warnings.push(discard);
  if (nav.save && !answer && state.answer) warnings.push('Ранее сохранённый ответ будет удалён.');

  // При отдельной отправке или блокировке null оставляет прежний ответ.
  // При обычном переходе он, наоборот, снимает ранее принятый ответ.
  const change = nav.save ? Number(flags[position - 1]) - Number(Boolean(answer)) : 0;
  if (end) {
    const missing = (nav.last ? state.questions_count - state.answered_count : flags.filter(v => !v).length) + change;
    if (missing) warnings.push('Вопросов без ответа — ' + missing + '.');
    warnings.push(nav.last ? 'Вернуться к вопросам будет нельзя.' : 'Вернуться к этому разделу будет нельзя.');
  } else if (!state.navigation.allow_back) {
    const missing = flags.slice(position - 1, target - 1).filter(v => !v).length + change;
    if (missing) warnings.push('Вопросов без ответа — ' + missing + '. Вернуться к ним будет нельзя.');
  }
  const label = end ? nav.label : skip ? 'Пропустить' : 'Перейти';
  const prompt = warnings.length ? { label, message: warnings.join(' ') } : null;
  return { action, params, prompt };
}
