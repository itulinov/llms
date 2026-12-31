import { newRequestId } from '../self-assignment.js';
import {
  checkAnswer, checkAssignmentDetail, checkAssignmentPage, checkPlayerReceipt, isUUID, parsePlayerJSON
} from './response.js';

const base = '/api/portal/test-assignments';

function problem(status, data) {
  const messages = {
    400: 'Проверьте ответ и выбранное действие.',
    401: 'Войдите в систему.',
    403: 'Нет доступа к тестированию.',
    404: 'Назначение не найдено.',
    409: 'Состояние назначения изменилось.',
    413: 'Слишком большой ответ. Сократите его и повторите отправку.',
    415: 'Неподдерживаемый формат запроса.'
  };
  const code = typeof data?.error === 'string' ? data.error : '';
  const field = typeof data?.field === 'string' ? data.field : '';
  let message = messages[status] ?? 'Сервис временно недоступен. Повторите запрос.';
  if (status === 400 && code === 'test_validation_failed' && typeof data.message === 'string') {
    message = data.message;
  } else if (code === 'test_attempt_invalid_data') {
    message = 'Не удалось прочитать данные теста. Обратитесь к администратору.';
  }
  return Object.assign(new Error(message), { status, code, field });
}

export async function requestAssignment(path, signal, { body, failure = problem } = {}) {
  signal?.throwIfAborted();
  const timeout = AbortSignal.timeout(10000);
  const options = {
    credentials: 'same-origin', cache: 'no-store', mode: 'same-origin',
    signal: signal ? AbortSignal.any([signal, timeout]) : timeout
  };
  if (body) {
    options.method = 'POST';
    options.headers = { 'Content-Type': 'application/json' };
    options.body = body;
  }
  let status = 0, data;
  try {
    const response = await fetch(base + path, options);
    status = response.status;
    data = parsePlayerJSON(await response.text());
  } catch {
    // Даже если тело ответа оборвалось, сохраняем известный статус HTTP.
  }
  signal?.throwIfAborted();
  if (status !== 200 || !data) throw failure(status, data);
  return data;
}

export async function listAssignments(offset, size, signal) {
  if (!Number.isSafeInteger(offset) || offset < 0 || !Number.isInteger(size) || size < 1 || size > 100) {
    throw new RangeError('Неверные параметры страницы назначений.');
  }
  const query = new URLSearchParams({ limit: size, offset });
  const page = await requestAssignment('?' + query, signal);
  checkAssignmentPage(page, offset, size);
  return page;
}

export async function readAssignment(id, signal) {
  if (!isUUID(id)) throw new RangeError('Неверный идентификатор назначения.');
  const detail = await requestAssignment('/' + id, signal);
  checkAssignmentDetail(detail, id.toLowerCase());
  return detail;
}

function requireAction(valid) {
  if (!valid) throw new RangeError('Действие с назначением недоступно.');
}

// Идентификаторы и редакцию берём только из проверенного ответа сервера.
// Сериализуем один раз, до первого запроса, чтобы повтор не зависел от формы.
export function playerCommand(detail, confirmed, action, { answer, position, next_section } = {}) {
  if (action === 'state') return JSON.stringify({ action });
  const command = { action, request_id: newRequestId(), expected_revision: (confirmed ?? detail).revision };
  const state = confirmed?.state;
  switch (action) {
    case 'start':
      requireAction(detail.can_start && (!confirmed || confirmed.status === 'assigned'));
      break;
    case 'next_attempt':
      requireAction(confirmed ? confirmed.assignment?.can_start_next : detail.can_start_next_attempt);
      break;
    case 'finalize':
      requireAction(confirmed ? confirmed.result && !confirmed.assignment.is_final : detail.can_finalize);
      break;
    case 'attempt':
    case 'move':
    case 'finish': {
      requireAction(state);
      const separate = state.question.max_attempts > 1;
      if (action === 'attempt') requireAction(separate && !state.answer_locked && answer != null);
      else if (separate || state.answer_locked) answer = null;
      checkAnswer(state.question, answer);
      command.attempt_id = confirmed.attempt_id;
      command.item_id = state.question.item_id;
      command.answer = answer;
      if (action === 'move') {
        if (next_section === true) {
          requireAction(position === undefined && state.section_number < state.sections_count);
          command.next_section = true;
        } else {
          requireAction(next_section === undefined && Number.isInteger(position) && position > 0 &&
            position <= state.section_answered.length && position !== state.position);
          command.position = position;
        }
      }
      if (action === 'finish') requireAction(state.section_number === state.sections_count);
      break;
    }
    default:
      requireAction(false);
  }
  return JSON.stringify(command);
}

export async function play(detail, confirmed, body, signal) {
  if (!isUUID(detail?.id)) throw new RangeError('Неверный идентификатор назначения.');
  const data = await requestAssignment('/' + detail.id + '/play', signal, { body });
  checkPlayerReceipt(data, detail, confirmed, JSON.parse(body));
  return data;
}
