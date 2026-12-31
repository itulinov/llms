import { checkAnswer, filled } from './response.js';

// Проверяем исходную строку до преобразования в Number. Иначе лишние
// дробные знаки у границы диапазона могут исчезнуть при округлении.
function decimal(source) {
  const parts = /^([+-]?)(\d{0,9})(?:[.,](\d{1,6}))?$/.exec(source.trim());
  if (!parts || (!parts[2] && !parts[3])) {
    throw new RangeError('Введите число. Допустимо до 9 цифр до запятой и до 6 после неё.');
  }
  const [, sign, whole, fraction = ''] = parts;
  const integer = whole.replace(/^0+/, '') || '0';
  const digits = fraction.replace(/0+$/, '');
  const negative = sign === '-' && (integer !== '0' || digits.length > 0);
  const literal = (negative ? '-' : '') + integer + (digits ? '.' + digits : '');
  const value = Number(literal);
  if (JSON.stringify(value) !== literal) throw new RangeError('Не удалось сохранить число без округления.');
  return value;
}

// Порядок выбора флажков и составления пар не меняет ответ.
export function answerChanged(input, saved) {
  if (!input || !saved) return input !== saved;
  if (input.option_ids) {
    const ids = new Set(saved.option_ids);
    return ids.size !== input.option_ids.length || input.option_ids.some(id => !ids.has(id));
  }
  if (input.pairs) {
    const pairs = new Map(saved.pairs.map(pair => [pair.left_id, pair.right_id]));
    return pairs.size !== input.pairs.length || input.pairs.some(pair => pairs.get(pair.left_id) !== pair.right_id);
  }
  if (typeof input.value === 'string') {
    // «1,50» и «1.5» дают одну команду. Незавершённое число остаётся черновиком.
    try { return decimal(input.value) !== saved.value; }
    catch { return true; }
  }
  if (input.value !== undefined) return input.value !== saved.value;
  if (input.ordered_ids) return input.ordered_ids.some((id, i) => id !== saved.ordered_ids[i]);
  return Boolean(input.unconfirmedOrder) || input.option_id !== saved.option_id || input.text !== saved.text;
}

// Пустой ввод допускает пропуск. Незавершённый ввод остаётся в редакторе
// до исправления или явной очистки.
export function serializeAnswer(question, input) {
  if (input === null) return null;
  let answer = input;
  switch (question.type) {
    case 'gap_fill':
      if (typeof input.text === 'string' && !filled(input.text)) return null;
      break;
    case 'numerical_fill_in_blank':
      if (typeof input.value === 'string') {
        if (!input.value.trim()) return null;
        answer = { ...input, value: decimal(input.value) };
      }
      break;
    case 'multiple_response':
      if (Array.isArray(input.option_ids) && !input.option_ids.length) return null;
      if (input.option_ids?.length > question.max_choices) {
        throw new RangeError('Превышено допустимое количество вариантов.');
      }
      break;
    case 'match_item':
      if (Array.isArray(input.pairs) && !input.pairs.length) return null;
      if (input.pairs?.length !== question.left.length) throw new RangeError('Составьте все пары.');
      break;
    case 'order':
      if (input.unconfirmedOrder) throw new RangeError('Подтвердите порядок элементов.');
      break;
  }
  checkAnswer(question, answer);
  return answer;
}

// Совпадающие надписи не объединяют разные варианты. При смене пары
// предыдущий правый элемент снова доступен для выбора.
export function changePair(pairs, left_id, right_id) {
  const next = pairs.filter(pair => pair.left_id !== left_id);
  if (right_id) {
    if (next.some(pair => pair.right_id === right_id)) throw new RangeError('Элемент уже выбран.');
    next.push({ left_id, right_id });
  }
  return next.length ? { pairs: next } : null;
}

export function moveOrder(ids, index, direction) {
  const target = index + direction;
  if (!ids[index] || !ids[target] || Math.abs(direction) !== 1) {
    throw new RangeError('Перемещение недоступно.');
  }
  const order = [...ids];
  order[index] = ids[target];
  order[target] = ids[index];
  return { unconfirmedOrder: order };
}
