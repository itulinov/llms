// Проверяем только публичный контракт Portal. Поля снимка и разбора ответов
// недопустимы даже во вложенных объектах.
export function check(valid) {
  if (!valid) throw new Error('Получены некорректные данные прохождения.');
}

export function fields(value, allowed) {
  check(value && typeof value === 'object' && !Array.isArray(value) && !JSON.isRawJSON(value));
  const keys = allowed.split(' ');
  check(Object.keys(value).every(key => keys.includes(key)));
}

const text = value => typeof value === 'string';
// Как strings.TrimSpace в Go, считаем U+0085 пробелом, а U+FEFF частью текста.
export const filled = value => text(value) && /\P{White_Space}/u.test(value);
const flag = value => typeof value === 'boolean';
const positive = value => Number.isSafeInteger(value) && value > 0;
const count = value => Number.isInteger(value) && value >= 0 && value <= 2147483647;
export const limit = value => count(value) && value > 0;
const percent = value => Number.isFinite(value) && value >= 0 && value <= 100 &&
  /^\d+(\.\d{1,2})?$/.test(String(value));

export function isUUID(value) {
  return text(value) && /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(value);
}

// Как в Admin, сохраняем литерал, если при чтении в Number теряются цифры.
// numeric(18,4) может превышать точность Number даже при небольшой дроби.
export function parsePlayerJSON(source) {
  return JSON.parse(source, (key, value, context) => {
    if (typeof value !== 'number') return value;
    const literal = context.source;
    const normalized = literal.includes('.') ? literal.replace(/0+$/, '').replace(/\.$/, '') : literal;
    return normalized === String(value) || normalized === '-0' ? value : JSON.rawJSON(literal);
  });
}

export function pointUnits(value) {
  check(Number.isFinite(value) || JSON.isRawJSON(value));
  const literal = JSON.isRawJSON(value) ? value.rawJSON : String(value);
  check(/^\d{1,14}(\.\d{1,4})?$/.test(literal));
  const [whole, fraction = ''] = literal.split('.');
  return BigInt(whole + fraction.padEnd(4, '0'));
}

// Date.parse нормализует несуществующие дни и отбрасывает доли миллисекунды.
// Для сравнения с server_time сохраняем точность исходной метки Go.
export function instant(value) {
  const match = text(value) && /^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.(\d{1,9}))?(Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.exec(value);
  check(match && !value.startsWith('0000') && Number.isFinite(Date.parse(value)));
  check(new Date(match[1] + 'Z').toISOString().startsWith(match[1]));
  return BigInt(Date.parse(match[1] + match[3])) * 1000000n + BigInt((match[2] ?? '').padEnd(9, '0'));
}

const rowFields = 'id test_name version status assigned_at available_from due_at effective_due_at server_time ' +
  'availability attempts_started attempts_limit attempts_remaining can_start can_continue can_start_next_attempt can_finalize next_attempt_at';

function checkRow(row, detail = false) {
  fields(row, detail ? rowFields + ' revision instruction' : rowFields);
  const { availability, status, attempts_started: started, attempts_limit: total, attempts_remaining: left } = row;
  const waiting = availability === 'waiting_next_attempt';
  const next = availability === 'next_attempt_available';
  check(isUUID(row.id) && limit(row.version) && text(row.test_name));
  check(row.can_start === (availability === 'available') && row.can_continue === (availability === 'in_progress') &&
    row.can_start_next_attempt === next && row.can_finalize === (waiting || next));
  check(count(started) && limit(total) && started <= total && count(left));
  const now = instant(row.server_time);
  instant(row.assigned_at);
  const from = row.available_from === null ? null : instant(row.available_from);
  const due = row.due_at === null ? null : instant(row.due_at);
  check(from === null || due === null || from < due);
  if (row.effective_due_at !== null) instant(row.effective_due_at);
  check(waiting ? instant(row.next_attempt_at) > now : row.next_attempt_at === null);

  if (status === 'assigned') {
    check(!started && ['available', 'waiting_start', 'window_closed'].includes(availability));
    // В списке может быть недоступная публикация без настроек и названия.
    check(left === total || (availability === 'window_closed' && left === 0));
    if (availability === 'waiting_start') check(from !== null && from > now);
    if (row.can_start) check((from === null || from <= now) && (due === null || now < due));
  } else if (status === 'in_progress') {
    check(started > 0 && (row.can_continue || row.can_finalize || availability === 'window_closed'));
    check(left === total - started && (!row.can_finalize || left > 0));
  } else {
    check(['completed', 'expired', 'cancelled'].includes(status) && left === 0);
    check(availability === (status === 'expired' ? 'window_closed' : status));
  }
  if (row.can_start || row.can_continue || row.can_finalize) check(filled(row.test_name));
}

export function checkPage(page, offset, size) {
  fields(page, 'items total');
  check(Number.isSafeInteger(page.total) && page.total >= 0 && Array.isArray(page.items) &&
    page.items.length === Math.min(size, Math.max(0, page.total - offset)));
}

export function checkAssignmentPage(page, offset, size) {
  checkPage(page, offset, size);
  const ids = new Set();
  for (const row of page.items) {
    checkRow(row);
    check(!ids.has(row.id.toLowerCase()) && row.server_time === page.items[0].server_time);
    ids.add(row.id.toLowerCase());
  }
}

export function checkAssignmentDetail(row, id) {
  checkRow(row, true);
  check(row.id === id && positive(row.revision));
  const info = row.instruction;
  if (!['assigned', 'in_progress'].includes(row.status)) {
    check(info === undefined);
    return;
  }
  fields(info, 'description instructions sections_count questions_count time_limit_seconds completion_period_days ' +
    'deadline_policy attempts passing_mode passing_percent passing_points require_all_sections');
  check(text(info.description) && text(info.instructions) && limit(info.sections_count) &&
    limit(info.questions_count) && info.questions_count >= info.sections_count &&
    (info.time_limit_seconds === null || limit(info.time_limit_seconds)) &&
    (info.completion_period_days === null || limit(info.completion_period_days)) &&
    ['hard', 'soft', 'require_full_time'].includes(info.deadline_policy) && flag(info.require_all_sections));
  const attempts = info.attempts;
  fields(attempts, 'limit allow_after_pass interval_seconds result_policy reselect_questions');
  check(attempts.limit === row.attempts_limit && flag(attempts.allow_after_pass) &&
    flag(attempts.reselect_questions) && count(attempts.interval_seconds) &&
    ['best', 'last'].includes(attempts.result_policy));
  check(['percent', 'points', 'none'].includes(info.passing_mode));
  check(info.passing_mode === 'percent' ? percent(info.passing_percent) : info.passing_percent === null);
  if (info.passing_mode === 'points') pointUnits(info.passing_points);
  else check(info.passing_points === null);
}

function options(values, ids = new Set()) {
  check(Array.isArray(values) && values.length >= 2);
  for (const item of values) {
    fields(item, 'id text');
    check(isUUID(item.id) && filled(item.text) && !ids.has(item.id.toLowerCase()));
    ids.add(item.id.toLowerCase());
  }
  return ids;
}

export function checkQuestion(question, partial = false) {
  const base = 'item_id type content hint max_attempts';
  check(isUUID(question?.item_id) && filled(question.content) &&
    (question.hint === undefined || text(question.hint)) &&
    (question.max_attempts === undefined || limit(question.max_attempts)));
  switch (question.type) {
    case 'gap_fill':
    case 'numerical_fill_in_blank':
      fields(question, base);
      break;
    case 'match_item':
      fields(question, base + ' left right');
      if (partial && question.left === undefined && question.right === undefined) break;
      options(question.right, options(question.left));
      check(question.left.length === question.right.length);
      break;
    case 'multiple_choice':
    case 'multiple_response':
    case 'order':
      fields(question, base + ' options max_choices');
      if (!partial || question.options !== undefined) options(question.options);
      if (question.max_choices !== undefined) {
        check(question.type === 'multiple_response' && limit(question.max_choices) &&
          (!question.options || question.max_choices <= question.options.length));
      }
      break;
    default:
      check(false);
  }
}

function checkSelection(items, ids, partial) {
  check(Array.isArray(ids) && ids.length);
  // Только в разборе закрытой до 013 попытки может не быть порядка
  // вариантов. Проверяем известные UUID без восстановления этого порядка.
  if (partial && items === undefined) {
    check(ids.every(isUUID) && new Set(ids.map(id => id.toLowerCase())).size === ids.length);
    return ids;
  }
  check(Array.isArray(items));
  // В перенесённой попытке регистр UUID ответа и выданного элемента
  // может различаться. Для редактора берём написание из варианта.
  const remaining = new Map(items.map(item => [item.id.toLowerCase(), item.id]));
  const selected = [];
  for (const id of ids) {
    check(isUUID(id));
    const key = id.toLowerCase();
    selected.push(remaining.get(key));
    check(remaining.delete(key));
  }
  return selected;
}

// Проверяем только формат и принадлежность выданным элементам, без оценивания.
export function checkAnswer(question, answer, partial = false) {
  if (answer === null) return null;
  switch (question.type) {
    case 'gap_fill':
      fields(answer, 'text');
      check(filled(answer.text));
      return answer;
    case 'numerical_fill_in_blank':
      fields(answer, 'value');
      check(isOperand(answer.value));
      return answer;
    case 'multiple_choice':
      fields(answer, 'option_id');
      return { option_id: checkSelection(question.options, [answer.option_id], partial)[0] };
    case 'multiple_response':
      fields(answer, 'option_ids');
      check(Array.isArray(answer.option_ids));
      if (question.max_choices !== undefined) check(answer.option_ids.length <= question.max_choices);
      return { option_ids: checkSelection(question.options, answer.option_ids, partial) };
    case 'order':
      fields(answer, 'ordered_ids');
      check(Array.isArray(answer.ordered_ids) && answer.ordered_ids.length >= 2 &&
        (!question.options || answer.ordered_ids.length === question.options.length));
      return { ordered_ids: checkSelection(question.options, answer.ordered_ids, partial) };
    case 'match_item': {
      fields(answer, 'pairs');
      check(Array.isArray(answer.pairs) && answer.pairs.length >= 2 &&
        (!question.left || answer.pairs.length === question.left.length));
      for (const pair of answer.pairs) fields(pair, 'left_id right_id');
      const left = checkSelection(question.left, answer.pairs.map(pair => pair.left_id), partial);
      const right = checkSelection(question.right, answer.pairs.map(pair => pair.right_id), partial);
      return { pairs: left.map((left_id, i) => ({ left_id, right_id: right[i] })) };
    }
    default:
      check(false);
  }
}

export function isOperand(value) {
  return Number.isFinite(value) && /^-?\d{1,9}(\.\d{1,6})?$/.test(String(value));
}

function checkAnswerAttempts(state, deadline, now) {
  const { attempts_used: used, attempts_remaining: left, answer_locked: locked, time_expired: expired } = state;
  const limit = state.question.max_attempts ?? 1;
  const index = state.position - 1;
  if (state.section_expired !== undefined) {
    check(Array.isArray(state.section_expired) && state.section_expired.length === state.section_answered.length &&
      state.section_expired.every(flag));
  }
  if (deadline !== undefined) {
    check(flag(expired) && expired === (instant(deadline) <= now) && state.section_expired?.[index] === expired);
  } else {
    check(expired === undefined && !state.section_expired?.[index]);
  }
  if (limit === 1) {
    check(used === undefined && left === undefined && locked === expired);
  } else {
    check(count(used) && used <= limit && left === limit - used && (used > 0) === (state.answer !== null));
    check(flag(locked) && (locked || (left > 0 && !expired)) && (!locked || used > 0 || expired));
  }
}

function checkState(data, detail, now) {
  const s = data.state;
  fields(s, 'name display navigation section_number sections_count section_name section_instructions position ' +
    'section_answered section_expired question_number questions_count answered_count question answer ' +
    'attempts_used attempts_remaining answer_locked time_expired');
  fields(s.display, 'show_section_name show_question_number show_progress show_timer');
  fields(s.navigation, 'mode allow_back allow_skip show_question_map');
  const nav = s.navigation;
  check(['free', 'sequential'].includes(nav.mode) && flag(nav.allow_back) && flag(nav.allow_skip) &&
    (nav.show_question_map === undefined || flag(nav.show_question_map)));
  check(flag(s.display.show_section_name) && flag(s.display.show_question_number) &&
    flag(s.display.show_progress) && flag(s.display.show_timer) && text(s.section_instructions));
  check(s.display.show_section_name ? filled(s.section_name) : s.section_name === undefined);
  check(s.name === detail.test_name && s.sections_count === detail.instruction.sections_count &&
    s.questions_count === detail.instruction.questions_count);
  const flags = s.section_answered;
  check(Array.isArray(flags) && flags.every(flag) && limit(s.position) && s.position <= flags.length);
  check(limit(s.section_number) && s.section_number <= s.sections_count && limit(s.question_number));
  const before = s.question_number - s.position;
  const after = s.questions_count - before - flags.length;
  check(before >= s.section_number - 1 && after >= s.sections_count - s.section_number);
  check((s.section_number !== 1 || !before) && (s.section_number !== s.sections_count || !after));
  const answered = flags.filter(Boolean).length;
  check(count(s.answered_count) && s.answered_count >= answered && s.answered_count <= before + answered);
  checkQuestion(s.question);
  s.answer = checkAnswer(s.question, s.answer);
  check((s.answer !== null) === flags[s.position - 1]);
  checkAnswerAttempts(s, data.question_deadline, now);
  if (data.test_deadline !== undefined) check(instant(data.test_deadline) > now);
  if (data.section_deadline !== undefined) check(instant(data.section_deadline) > now);
}

function checkResult(row, credited = false) {
  const totals = 'score max_score score_percent is_passed grade';
  fields(row, (credited ? 'attempt_number ' : 'completion_message ') + totals);
  check(credited ? limit(row.attempt_number) : text(row.completion_message));
  checkTotals(row);
}

export function checkTotals(row) {
  if (row.score !== undefined || row.max_score !== undefined) {
    const max = pointUnits(row.max_score);
    check(max > 0n && pointUnits(row.score) <= max);
  }
  check((row.score_percent === undefined || percent(row.score_percent)) &&
    (row.is_passed === undefined || flag(row.is_passed)) && (row.grade === undefined || text(row.grade)));
}

function checkPhase(data, detail, now) {
  const { status, assignment: a, state, result, credited_result: credit } = data;
  const active = state !== undefined;
  if (!active) {
    check(data.attempt_id === undefined && data.test_deadline === undefined &&
      data.section_deadline === undefined && data.question_deadline === undefined);
  }
  if (['assigned', 'cancelled', 'expired'].includes(status)) {
    check(!active && a === undefined && result === undefined && credit === undefined);
    return;
  }
  check(status === 'in_progress' || status === 'completed');
  fields(a, 'attempt_number attempt_limit attempts_remaining can_start_next is_final next_attempt_at start_before');
  check(limit(a.attempt_number) && a.attempt_limit === detail.attempts_limit && a.attempt_number <= a.attempt_limit &&
    a.is_final === (status === 'completed') && flag(a.can_start_next) &&
    a.attempts_remaining === (a.is_final ? 0 : a.attempt_limit - a.attempt_number));
  if (active || a.is_final) {
    check(!a.can_start_next && a.next_attempt_at === undefined && a.start_before === undefined);
  } else {
    check(a.attempts_remaining > 0);
    if (a.can_start_next) {
      check(a.next_attempt_at === undefined && (a.start_before === undefined || instant(a.start_before) > now));
    } else {
      check(a.start_before === undefined && instant(a.next_attempt_at) > now);
    }
  }
  if (active) {
    check(!a.is_final && isUUID(data.attempt_id) && result === undefined && credit === undefined);
    checkState(data, detail, now);
  } else {
    checkResult(result);
    if (credit !== undefined) {
      checkResult(credit, true);
      check(credit.attempt_number <= a.attempt_number);
    }
  }
}

function checkProgress(data, detail, previous) {
  const before = previous ?? detail;
  const number = previous?.assignment?.attempt_number ?? detail.attempts_started;
  const current = data.assignment?.attempt_number;
  check(positive(data.revision) && data.revision >= before.revision);
  if (before.status === 'in_progress') check(data.status !== 'assigned' && data.status !== 'expired');
  if (['completed', 'cancelled', 'expired'].includes(before.status)) check(data.status === before.status);
  if (data.revision === before.revision) {
    check(data.status === before.status && (current === undefined || current === number));
    if (previous) {
      check(data.attempt_id === previous.attempt_id &&
        data.state?.question.item_id === previous.state?.question.item_id &&
        data.state?.attempts_used === previous.state?.attempts_used);
      // Окончание интервала само по себе не меняет редакцию.
      if (previous.assignment?.can_start_next) check(data.assignment.can_start_next);
    }
  }
  if (current === undefined) return;
  check(current >= number);
  if (previous?.attempt_id && data.attempt_id) {
    check((current === number) === (previous.attempt_id === data.attempt_id));
    if (current === number) check(data.state.section_number >= previous.state.section_number);
  }
  if (previous?.result && current === number) check(!data.state);
}

function checkConfirmation(data, detail, previous, command) {
  const { action, expected_revision, attempt_id, request_id } = command;
  const { accepted_attempt_id: accepted, accepted_revision: revision, state, assignment } = data;
  if (action === 'state') {
    check(data.request_id === undefined && revision === undefined && accepted === undefined && data.replayed === undefined);
    return;
  }
  check(data.request_id === request_id && flag(data.replayed) && revision === expected_revision + 1 &&
    revision <= data.revision && (data.replayed || revision === data.revision));
  if (action === 'finalize') {
    check(accepted === undefined && data.status === 'completed');
    return;
  }
  check(isUUID(accepted) && (!attempt_id || accepted === attempt_id));
  // Журнал подтверждает исходную команду. Более новое состояние может
  // относиться уже к другой попытке, другому вопросу или отмене.
  if (revision < data.revision) {
    check(['in_progress', 'completed', 'cancelled'].includes(data.status));
    return;
  }
  const number = previous?.assignment?.attempt_number ?? detail.attempts_started;
  if (action === 'finish') {
    check(data.result && assignment.attempt_number === number);
    return;
  }
  check(data.attempt_id === accepted && state);
  if (action === 'start' || action === 'next_attempt') {
    check(assignment.attempt_number === number + 1 && state.question_number === 1 && state.answered_count === 0);
    return;
  }
  check(assignment.attempt_number === number);
  if (action === 'attempt') {
    check(state.question.item_id === command.item_id && state.attempts_used === previous.state.attempts_used + 1);
  } else {
    const section = previous.state.section_number;
    check(state.section_number === (command.next_section ? section + 1 : section) &&
      state.position === (command.next_section ? 1 : command.position) && state.question.item_id !== command.item_id);
  }
}

export function checkPlayerReceipt(data, detail, previous, command) {
  fields(data, 'assignment_id revision status server_time request_id accepted_revision accepted_attempt_id replayed ' +
    'attempt_id assignment state test_deadline section_deadline question_deadline result credited_result');
  check(data.assignment_id === detail.id);
  checkPhase(data, detail, instant(data.server_time));
  checkProgress(data, detail, previous);
  checkConfirmation(data, detail, previous, command);
}
