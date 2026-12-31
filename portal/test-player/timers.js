import { instant } from './response.js';

// В миллисекунды переводим разность, чтобы не потерять доли миллисекунды
// у близких меток Go, в том числе у исключающей границы start_before.
function milliseconds(end, start) {
  return Number(end - start) / 1e6;
}

export function playerTiming(previous, receipt, sentAt, receivedAt) {
  if (receipt.status !== 'in_progress') return null;
  const { state, assignment, attempt_id: attempt } = receipt;
  const time = instant(receipt.server_time);
  const same = previous && previous.attempt === attempt;
  // Сервер прочитал часы где-то между отправкой и получением. Начинаем
  // с наиболее ранней оценки. Следующая сверка уточняет её даже без
  // смены редакции, при остановке часов устройства или долгом запросе.
  const earliest = same ? previous.origin + milliseconds(time, previous.time) : sentAt;
  const origin = Math.min(receivedAt, Math.max(sentAt, earliest));
  const local = end => origin + milliseconds(end, time);
  const deadline = value => value ? local(instant(value)) : Infinity;

  // test_deadline уже учитывает лимит попытки и политику срока назначения.
  // После продления прежняя дата из инструкции не ограничивает прохождение.
  const test = deadline(receipt.test_deadline);
  const section = deadline(receipt.section_deadline);
  const question = deadline(receipt.question_deadline);
  const wait = deadline(assignment.next_attempt_at);
  const startBefore = deadline(assignment.start_before);
  let next = Math.min(test, section, wait, startBefore);

  // API передаёт срок только текущей позиции. У ранее открытых вопросов
  // таймеры продолжают идти, даже если возврат к ним уже запрещён.
  const sectionNumber = state?.section_number;
  const questions = new Map(same && state && previous.sectionNumber === sectionNumber
    ? previous.questions : []);
  if (state) {
    questions.delete(state.position);
    if (receipt.question_deadline && !state.time_expired) {
      questions.set(state.position, instant(receipt.question_deadline));
    }
    for (const [position, end] of questions) {
      if (state.section_expired?.[position - 1] || end <= time) questions.delete(position);
      else next = Math.min(next, local(end));
    }
  }
  return { time, origin, attempt, sectionNumber, questions, test, section, question, wait, startBefore, next };
}

// При совпадении границ один state определит результат для всех таймеров.
// Большие сроки могут превышать предел задержки setTimeout.
export function atDeadline(timing, refresh) {
  if (!timing || !Number.isFinite(timing.next)) return;
  let timer;
  function schedule() {
    const delay = Math.max(0, Math.ceil(timing.next - performance.now()));
    timer = setTimeout(() => {
      if (performance.now() < timing.next) schedule();
      else refresh();
    }, Math.min(delay, 2147483647));
  }
  schedule();
  return () => clearTimeout(timer);
}

export function formatTime(seconds) {
  const digits = value => String(value).padStart(2, '0');
  const hours = Math.floor(seconds / 3600);
  return (hours ? hours + ':' : '') + digits(Math.floor(seconds / 60) % 60) + ':' + digits(seconds % 60);
}

// Обновляем только надписи. Секундный отсчёт не меняет модель ввода,
// не снимает подтверждение и не участвует в принятии решений о переходе.
export function countdown(clocks) {
  let timer;
  function tick() {
    const now = performance.now();
    let delay = Infinity;
    for (const { end, label, node } of clocks) {
      const left = Math.max(0, end - now);
      const value = label + ' ' + formatTime(Math.ceil(left / 1000));
      if (node.textContent !== value) node.textContent = value;
      if (left > 0) delay = Math.min(delay, left % 1000 || 1000);
    }
    if (Number.isFinite(delay)) timer = setTimeout(tick, Math.ceil(delay));
  }
  tick();
  return () => clearTimeout(timer);
}
