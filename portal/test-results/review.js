import { element, factsList } from '../test-player/assignments.js';
import { answerFacts, choiceMarks } from './answers.js';
import { sectionLabel } from './attempts.js';

const types = {
  multiple_choice: 'Единственный выбор', multiple_response: 'Множественный выбор',
  gap_fill: 'Текстовый ввод', numerical_fill_in_blank: 'Числовой ввод',
  order: 'Ранжирование', match_item: 'Соответствие'
};

function variants(card, label, items, marks) {
  const list = element('ol', null, 'test-variants');
  items.forEach(({ text }, index) => {
    const item = element('li');
    item.append(element('span', text, 'test-text'));
    if (marks?.[index]) item.append(element('strong', marks[index], 'test-help'));
    list.append(item);
  });
  card.append(element('p', label, 'player-number'), list);
}

function questionCard(row, section) {
  const card = element('article', null, 'test-card');
  const number = row.question_number && 'Вопрос ' + row.question_number;
  const meta = [section, number, types[row.type]].filter(Boolean).join(' · ');
  card.append(element('p', meta, 'player-number'), element('h4', row.content, 'test-text'));
  if (row.left) {
    variants(card, 'Слева', row.left);
    variants(card, 'Справа', row.right);
  } else if (row.options) {
    if (row.type === 'order') variants(card, 'Исходный порядок', row.options);
    else variants(card, 'Выданные варианты', row.options, choiceMarks(row));
  } else if (row.type !== 'gap_fill' && row.type !== 'numerical_fill_in_blank') {
    card.append(element('p', 'Порядок вариантов не сохранился.', 'test-help'));
  }
  const facts = answerFacts(row);
  card.append(facts.length ? factsList(facts) : element('p', 'Нет обратной связи.', 'test-help'));
  return card;
}

export function review(sections, sectionId, items, session) {
  const labels = new Map(sections.map((row, i) => [row.section_id.toLowerCase(), sectionLabel(row, i)]));
  const cards = items.map(row => questionCard(row, labels.get(row.section_id.toLowerCase())));
  if (!sections.length) return cards;
  const filter = element('label', 'Раздел теста');
  const select = element('select');
  select.id = 'result-filter';
  for (const [id, text] of [['', 'Все разделы'], ...labels]) {
    const option = element('option', text);
    option.value = id;
    select.append(option);
  }
  select.value = sectionId?.toLowerCase() ?? '';
  select.onchange = () => session.review(select.value || null);
  filter.append(select);
  return [filter, ...cards];
}
