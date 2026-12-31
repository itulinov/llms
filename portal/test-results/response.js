import {
  check, checkAnswer, checkPage, checkQuestion, checkTotals, fields, filled, instant,
  isOperand, isUUID, limit as positive, pointUnits
} from '../test-player/response.js';

const scoreFields = 'score max_score score_percent is_passed';
const totals = scoreFields + ' grade';

// Публикация одна для всех попыток и разделов. Пороги разделов
// независимы, поэтому у них может отличаться наличие is_passed.
function checkVisibility(row, summary) {
  checkTotals(row);
  check((row.score === undefined) === (summary.score === undefined) &&
    (row.score_percent === undefined) === (summary.score_percent === undefined));
}

export function checkResult(result) {
  fields(result, 'completion_message summary');
  const { completion_message, summary } = result;
  if (summary === undefined) {
    check(filled(completion_message));
    return;
  }
  fields(summary, 'test_name version finished_at credited_attempt_number valid_until validity legacy can_review sections ' + totals);
  check(typeof completion_message === 'string' && filled(summary.test_name) && positive(summary.version) &&
    positive(summary.credited_attempt_number) && typeof summary.legacy === 'boolean' &&
    typeof summary.can_review === 'boolean' && Array.isArray(summary.sections) &&
    (summary.legacy || summary.sections.length > 0));
  instant(summary.finished_at);
  if (summary.valid_until !== null) instant(summary.valid_until);
  check(summary.validity === 'current' || summary.validity === 'expired' && summary.valid_until !== null);
  checkTotals(summary);

  const ids = new Set();
  for (const section of summary.sections) {
    fields(section, 'section_id name ' + scoreFields);
    check(isUUID(section.section_id) && !ids.has(section.section_id.toLowerCase()));
    ids.add(section.section_id.toLowerCase());
    check((section.name === undefined) === (summary.sections[0].name === undefined) &&
      (section.name === undefined || filled(section.name)));
    checkVisibility(section, summary);
  }
}

function checkCreditedTotals(row, summary) {
  if (row.score !== undefined) {
    check(pointUnits(row.score) === pointUnits(summary.score) &&
      pointUnits(row.max_score) === pointUnits(summary.max_score));
  }
  check(row.score_percent === summary.score_percent && row.is_passed === summary.is_passed &&
    row.grade === summary.grade);
}

export function checkAttempts(page, { summary, offset, limit }) {
  checkPage(page, offset, limit);
  check(positive(page.total) && page.total >= summary.credited_attempt_number);
  const finish = instant(summary.finished_at);
  let previous;
  for (const [index, row] of page.items.entries()) {
    fields(row, 'attempt_number is_credited started_at finished_at ' + totals);
    check(row.attempt_number === offset + index + 1 &&
      row.is_credited === (row.attempt_number === summary.credited_attempt_number));
    const start = instant(row.started_at);
    const end = instant(row.finished_at);
    check(start <= end && end <= finish && (previous === undefined || previous <= start));
    previous = end;
    checkVisibility(row, summary);
    check((row.is_passed === undefined) === (summary.is_passed === undefined) &&
      (row.grade === undefined) === (summary.grade === undefined));
    if (row.is_credited) checkCreditedTotals(row, summary);
  }
}

function checkCondition(type, condition) {
  const operator = condition?.operator;
  if (type === 'gap_fill') {
    fields(condition, 'operator text');
    check(['eq', 'contains'].includes(operator) && filled(condition.text));
    return;
  }
  check(type === 'numerical_fill_in_blank' && isOperand(condition?.value));
  if (operator === 'range') {
    fields(condition, 'operator value upper_bound');
    check(isOperand(condition.upper_bound) && condition.upper_bound >= condition.value);
  } else if (operator === 'tolerance') {
    fields(condition, 'operator value tolerance');
    check(isOperand(condition.tolerance) && condition.tolerance >= 0);
  } else {
    fields(condition, 'operator value');
    check(['eq', 'gt', 'gte', 'lt', 'lte'].includes(operator));
  }
}

function checkSolution(row, partial) {
  const {
    section_id, question_number, answer, is_correct, correct_answers, correct_conditions,
    explanation, feedback, ...question
  } = row;
  check(question.hint === undefined && question.max_attempts === undefined);
  checkQuestion(question, partial);
  check(feedback === undefined || typeof feedback === 'string');
  // Без решений допустима только обратная связь. Пустой текст Go опускает,
  // в том числе для перенесённого ответа без оценки.
  if (answer === undefined) {
    check(is_correct === undefined && correct_answers === undefined &&
      correct_conditions === undefined && explanation === undefined);
    return;
  }
  checkAnswer(question, answer, partial);
  check(answer === null ? is_correct === null :
    typeof is_correct === 'boolean' || partial && is_correct === null);
  check(explanation === undefined || filled(explanation));
  if (correct_conditions !== undefined) {
    check(correct_answers === undefined && Array.isArray(correct_conditions) && correct_conditions.length);
    for (const condition of correct_conditions) checkCondition(question.type, condition);
  } else {
    check(Array.isArray(correct_answers) && correct_answers.length);
    if (!['gap_fill', 'numerical_fill_in_blank'].includes(question.type)) check(correct_answers.length === 1);
    for (const solution of correct_answers) {
      check(solution !== null);
      checkAnswer(question, solution, partial);
    }
  }
}

export function checkReview(page, { summary, sectionId, offset, limit }) {
  checkPage(page, offset, limit);
  check(summary.can_review === true && (positive(page.total) || sectionId && page.total === 0));
  const partial = summary.legacy && !summary.sections.length;
  const sections = new Set(summary.sections.map(section => section.section_id.toLowerCase()));
  const ids = new Set();
  const first = page.items[0];
  let previous = offset;
  for (const [index, row] of page.items.entries()) {
    check(isUUID(row?.section_id) && isUUID(row.item_id));
    const section = row.section_id.toLowerCase();
    check((partial || sections.has(section)) && (!sectionId || section === sectionId));
    check(!ids.has(row.item_id.toLowerCase()));
    ids.add(row.item_id.toLowerCase());
    const number = row.question_number;
    check((number === undefined) === (first.question_number === undefined) &&
      (row.answer === undefined) === (first.answer === undefined));
    if (number !== undefined) {
      // Фильтр раздела сохраняет сквозную нумерацию. В legacy возможны пропуски.
      check(positive(number) && number > previous);
      if (!partial) check(number === (sectionId ? first.question_number + index : offset + index + 1));
      previous = number;
    }
    checkSolution(row, partial);
  }
}
