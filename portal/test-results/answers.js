const decimal = value => String(value).replace('.', ',');
const operators = {
  eq: 'Равно', contains: 'Содержит', gt: 'Больше', gte: 'Больше или равно',
  lt: 'Меньше', lte: 'Меньше или равно'
};

function condition({ operator, text, value, upper_bound, tolerance }) {
  if (text !== undefined) return operators[operator] + ' «' + text + '»';
  if (operator === 'range') return 'От ' + decimal(value) + ' до ' + decimal(upper_bound) + ' включительно';
  if (operator === 'tolerance') return decimal(value) + ' ± ' + decimal(tolerance);
  return operators[operator] + ' ' + decimal(value);
}

function choices(answer) {
  const ids = answer?.option_ids ?? (answer ? [answer.option_id] : []);
  return new Set(ids.map(id => id.toLowerCase()));
}

export function choiceMarks(row) {
  if (row.answer === undefined) return;
  const selected = choices(row.answer);
  const correct = choices(row.correct_answers[0]);
  return row.options.map(({ id }) => {
    const key = id.toLowerCase();
    // У перенесённого ответа может не быть сохранённой оценки.
    if (row.answer && row.is_correct === null) return selected.has(key) ? 'Ваш выбор' : '';
    if (selected.has(key)) return correct.has(key) ? 'Выбрано верно' : 'Лишний выбор';
    if (correct.has(key)) return row.answer ? 'Пропущен правильный вариант' : 'Правильный вариант';
    return '';
  });
}

// В перенесённом ответе может быть известен только UUID без текста варианта.
function optionText(items) {
  const texts = new Map(items?.map(item => [item.id.toLowerCase(), item.text]));
  return id => texts.get(id.toLowerCase()) ?? id;
}

export function answerFacts(row) {
  const facts = [];
  if (row.answer !== undefined) {
    const option = optionText(row.options), left = optionText(row.left), right = optionText(row.right);
    function format(answer) {
      if (!answer) return 'Нет ответа';
      if (answer.option_id) return option(answer.option_id);
      if (answer.option_ids) return answer.option_ids.map(option).join('\n');
      if (answer.ordered_ids) return answer.ordered_ids.map(option).join(' → ');
      if (answer.pairs) return answer.pairs.map(pair => left(pair.left_id) + ' → ' + right(pair.right_id)).join('\n');
      return answer.text ?? decimal(answer.value);
    }
    facts.push(['Ваш ответ', format(row.answer)]);
    if (row.is_correct !== null) facts.push(['Проверка', row.is_correct ? 'Верно' : 'Неверно']);
    if (row.correct_conditions) facts.push(['Допустимые условия', row.correct_conditions.map(condition).join('\n')]);
    else facts.push(['Правильный ответ', row.correct_answers.map(format).join('\n')]);
  }
  if (row.feedback) facts.push(['Обратная связь', row.feedback]);
  if (row.explanation) facts.push(['Объяснение', row.explanation]);
  return facts;
}
