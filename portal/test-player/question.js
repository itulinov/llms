import { changePair, moveOrder } from './answers.js';
import { element } from './assignments.js';
import { filled } from './response.js';

function button(text) {
  const control = element('button', text, 'secondary');
  control.type = 'button';
  return control;
}

function choices(field, question, input, edit) {
  const multiple = question.type === 'multiple_response';
  const limit = question.max_choices;
  const help = multiple ? 'Выберите подходящие варианты.' : 'Выберите один вариант.';
  field.append(element('p', limit ? 'Максимум вариантов — ' + limit + '.' : help));
  const selected = new Set(input?.option_ids);
  const controls = question.options.map(({ id, text }) => {
    const label = element('label', null, 'test-choice');
    const control = element('input');
    control.type = multiple ? 'checkbox' : 'radio';
    control.name = question.item_id;
    control.value = id;
    control.checked = multiple ? selected.has(id) : input?.option_id === id;
    control.onchange = () => {
      if (!multiple) return edit({ option_id: id });
      if (control.checked) selected.add(id);
      else selected.delete(id);
      updateLimit();
      edit(selected.size ? { option_ids: [...selected] } : null);
    };
    label.append(control, element('span', text, 'test-text'));
    field.append(label);
    return control;
  });
  function updateLimit() {
    if (!limit) return;
    for (const control of controls) control.disabled = !control.checked && selected.size >= limit;
  }
  updateLimit();
}

function textAnswer(field, question, input, edit) {
  const number = question.type === 'numerical_fill_in_blank';
  const key = number ? 'value' : 'text';
  const label = element('label', number ? 'Числовой ответ' : 'Текстовый ответ');
  const control = element(number ? 'input' : 'textarea');
  control.autocomplete = 'off';
  control.value = String(input?.[key] ?? '');
  control.oninput = () => edit(control.value === '' ? null : { [key]: control.value });
  if (number) {
    control.type = 'text';
    control.inputMode = 'decimal';
    const help = element('span', 'До 9 цифр до запятой и до 6 после. Можно использовать точку.', 'test-help');
    help.id = 'number-help-' + question.item_id;
    control.setAttribute('aria-describedby', help.id);
    field.append(help);
  } else {
    control.rows = 4;
  }
  label.append(control);
  field.append(label);
}

function matching(field, question, input, edit) {
  const { left, right } = question;
  let pairs = input?.pairs ?? [];
  const selected = new Map(pairs.map(pair => [pair.left_id, pair.right_id]));
  let used = new Set(selected.values());
  const variants = element('ol', null, 'test-variants');
  const labels = new Map();
  for (const [index, row] of right.entries()) {
    variants.append(element('li', row.text, 'test-text'));
    labels.set(row.id, (index + 1) + '. ' + row.text);
  }
  field.append(element('p', 'Подберите соответствие для каждой строки.'), variants);

  // Для длинных списков держим все варианты только у активной строки,
  // чтобы число DOM-элементов не росло как квадрат числа пар.
  const compact = right.length > 20;
  function populate(select, value, full) {
    const empty = element('option', 'Выберите соответствие');
    empty.value = '';
    select.replaceChildren(empty);
    const ids = full ? labels.keys() : value ? [value] : [];
    for (const id of ids) {
      const choice = element('option', labels.get(id));
      choice.value = id;
      choice.disabled = used.has(id) && id !== value;
      select.append(choice);
    }
    select.value = value;
  }

  const controls = left.map(row => {
    const label = element('label', null, 'test-pair');
    const select = element('select');
    select.setAttribute('aria-label', row.text);
    populate(select, selected.get(row.id) ?? '', !compact);
    if (compact) {
      select.onpointerdown = () => select.focus();
      select.onfocus = () => populate(select, select.value, true);
      select.onblur = () => populate(select, select.value, false);
    }
    select.onchange = () => {
      const next = changePair(pairs, row.id, select.value);
      pairs = next?.pairs ?? [];
      used = new Set(pairs.map(pair => pair.right_id));
      if (!compact) updateChoices();
      edit(next);
    };
    label.append(element('span', row.text, 'test-text'), select);
    field.append(label);
    return select;
  });

  function updateChoices() {
    for (const select of controls) {
      for (const option of select.options) {
        option.disabled = used.has(option.value) && option.value !== select.value;
      }
    }
  }
}

function ranking(field, question, input, edit) {
  const options = new Map(question.options.map(row => [row.id, row.text]));
  let ids = input?.ordered_ids ?? input?.unconfirmedOrder ?? [...options.keys()];
  const list = element('ol', null, 'test-order');
  const status = element('p', null, 'test-help');
  status.setAttribute('role', 'status');
  const label = element('label', null, 'test-choice');
  const confirm = element('input');
  confirm.type = 'checkbox';
  confirm.checked = Boolean(input?.ordered_ids);
  confirm.onchange = () => {
    status.textContent = '';
    edit(confirm.checked ? { ordered_ids: ids } : { unconfirmedOrder: ids });
  };
  label.append(confirm, element('span', 'Подтверждаю порядок'));
  field.append(element('p', 'Расположите элементы по порядку и подтвердите выбор.'), list, label, status);

  function renderOrder(focusIndex, direction) {
    list.replaceChildren();
    ids.forEach((id, index) => {
      const row = element('li');
      const line = element('div');
      const text = options.get(id);
      const up = button('↑');
      const down = button('↓');
      up.setAttribute('aria-label', 'Переместить вверх «' + text + '»');
      down.setAttribute('aria-label', 'Переместить вниз «' + text + '»');
      up.disabled = index === 0;
      down.disabled = index === ids.length - 1;
      up.onclick = () => move(index, -1);
      down.onclick = () => move(index, 1);
      line.append(element('span', text, 'test-text'), up, down);
      row.append(line);
      list.append(row);
      if (index === focusIndex) {
        const focusUp = down.disabled || (direction === -1 && !up.disabled);
        (focusUp ? up : down).focus();
      }
    });
  }

  function move(index, direction) {
    const next = moveOrder(ids, index, direction);
    ids = next.unconfirmedOrder;
    confirm.checked = false;
    const target = index + direction;
    renderOrder(target, direction);
    status.textContent = 'Позиция ' + (target + 1) + ' из ' + ids.length + '. Подтвердите порядок.';
    edit(next);
  }
  renderOrder();
}

const editors = {
  multiple_choice: choices,
  multiple_response: choices,
  gap_fill: textAnswer,
  numerical_fill_in_blank: textAnswer,
  match_item: matching,
  order: ranking
};

// Редактор сам обновляет элементы при вводе. Новый экземпляр нужен при
// смене вопроса или восстановлении состояния, но не при каждом нажатии.
export function questionEditor(state, onEdit, input = state.answer) {
  const { question, answer_locked, time_expired } = state;
  const panel = element('section', null, 'test-question');
  const title = element('h3', question.content, 'test-text');
  title.id = 'question-' + question.item_id;
  title.tabIndex = -1;
  const field = element('fieldset');
  field.setAttribute('aria-labelledby', title.id);
  field.disabled = Boolean(answer_locked || time_expired);
  panel.append(title, field);

  const clear = button('Очистить ответ');
  function edit(next) {
    if (field.disabled) return;
    clear.disabled = next === null;
    onEdit(next);
  }
  function render(value) {
    field.replaceChildren();
    editors[question.type](field, question, value, edit);
    clear.disabled = value === null;
    field.append(clear);
  }
  clear.onclick = () => {
    if (field.disabled) return;
    render(null);
    edit(null);
    field.querySelector(':enabled').focus();
  };
  render(field.disabled ? state.answer : input);

  if (field.disabled) {
    const message = time_expired ? 'Время ответа истекло.' : 'Ответ изменить нельзя.';
    const status = element('p', message, 'test-notice');
    status.setAttribute('role', 'status');
    panel.append(status);
  }
  if (filled(question.hint)) {
    const hint = element('details');
    hint.append(element('summary', 'Подсказка'), element('p', question.hint, 'test-text'));
    panel.append(hint);
  }
  return panel;
}
