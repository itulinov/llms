package main

import (
	"fmt"
	"math"
	"slices"
)

// Для повторной выдачи достаточно снимка и состава до перемешивания.
// При новой выборке fixedItems остаётся nil.
type variantSelection struct {
	snapshot   *testSnapshot
	fixedItems [][]*snapshotItem
}

// Внутреннее состояние одного прохождения. Ссылки ведут в неизменяемый
// снимок, а порядок выдачи и списки ответов принадлежат только варианту.
// Все maxPoints выражены в десятитысячных долях балла.
type testVariant struct {
	variantSelection
	sections  []variantSection
	maxPoints int64
}

type variantSection struct {
	source     *snapshotSection
	navigation testNavigation
	items      []variantItem
	maxPoints  int64
}

type variantItem struct {
	source    *snapshotItem
	maxPoints int64
	options   []textAnswer
	left      []textAnswer
	right     []textAnswer
}

func (item *variantItem) maxAttempts() int {
	if attempts := item.source.snapshotAnswerAttempts; attempts != nil {
		return attempts.EffectiveMaxAnswerAttempts
	}
	return item.source.Question.defaultMaxAnswerAttempts()
}

// Подходит как rand.Shuffle, так и метод Shuffle отдельного генератора.
type variantShuffle func(n int, swap func(i, j int))

func shuffleVariant[T any](items []T, shuffle variantShuffle) {
	shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
}

// Снимок уже проверен при чтении публикации или запуске предпросмотра.
func buildTestVariant(snapshot *testSnapshot, shuffle variantShuffle) (*testVariant, *testError) {
	selection := variantSelection{snapshot: snapshot}
	if !snapshot.Test.Data.attemptSettings().ReselectQuestions {
		selection.fixedItems = make([][]*snapshotItem, len(snapshot.Sections))
		for i := range snapshot.Sections {
			selection.fixedItems[i] = selectVariantItems(&snapshot.Sections[i], shuffle)
		}
	}
	return selection.buildVariant(shuffle)
}

// Индексы выбора соответствуют снимку. Сортируем только разделы выдачи.
func (s variantSelection) buildVariant(shuffle variantShuffle) (*testVariant, *testError) {
	v := &testVariant{variantSelection: s, sections: make([]variantSection, len(s.snapshot.Sections))}
	for i := range s.snapshot.Sections {
		src := &s.snapshot.Sections[i]
		var selected []*snapshotItem
		if s.fixedItems == nil {
			selected = selectVariantItems(src, shuffle)
		} else {
			selected = slices.Clone(s.fixedItems[i])
		}
		orderVariantItems(src, selected, shuffle)
		if problem := v.prepareSection(i, selected); problem != nil {
			return nil, problem
		}
		for j := range v.sections[i].items {
			v.sections[i].items[j].prepareAnswers(shuffle)
		}
	}
	v.sortSections()
	return v, nil
}

// При первом запуске и восстановлении состав уже известен. Навигацию
// и стоимость всегда берём из той же редакции публикации.
func (v *testVariant) prepareSection(i int, selected []*snapshotItem) *testError {
	section := &v.sections[i]
	section.source = &v.snapshot.Sections[i]
	section.navigation = variantNavigation(v.snapshot.Test.Data.Navigation, section.source.Data.Navigation)
	section.items = make([]variantItem, len(selected))
	for j, item := range selected {
		points, ok := scaledQuestionNumber([]byte(item.EffectivePoints), 12, 4)
		if !ok || points <= 0 || points > math.MaxInt64-v.maxPoints {
			field := fmt.Sprintf("sections[%d].items", i)
			return invalidTestField(field, "Не удалось рассчитать баллы варианта").forQuestion(item.QuestionID)
		}
		v.maxPoints += points
		section.maxPoints += points
		section.items[j] = variantItem{source: item, maxPoints: points}
	}
	return nil
}

func (v *testVariant) sortSections() {
	slices.SortFunc(v.sections, func(a, b variantSection) int {
		return a.source.SortOrder - b.source.SortOrder
	})
}

func variantNavigation(nav testNavigation, overrides testNavigationOverrides) testNavigation {
	if overrides.Mode != nil {
		nav.Mode = *overrides.Mode
	}
	if overrides.AllowBack != nil {
		nav.AllowBack = *overrides.AllowBack
	}
	if overrides.AllowSkip != nil {
		nav.AllowSkip = *overrides.AllowSkip
	}
	// В автоматическом режиме учитываем уже выбранный режим раздела.
	show := nav.Mode == "free"
	if overrides.ShowQuestionMap != nil {
		show = *overrides.ShowQuestionMap
	} else if nav.ShowQuestionMap != nil {
		show = *nav.ShowQuestionMap
	}
	nav.ShowQuestionMap = &show
	return nav
}

func selectVariantItems(section *snapshotSection, shuffle variantShuffle) []*snapshotItem {
	selected := make([]*snapshotItem, 0, len(section.Items))
	var optional []*snapshotItem
	for i := range section.Items {
		item := &section.Items[i]
		if section.SelectionMode == "all" || item.IsRequired {
			selected = append(selected, item)
		} else {
			optional = append(optional, item)
		}
	}
	if section.SelectionMode == "random" {
		need := *section.SelectionCount - len(selected)
		if need > 0 && need < len(optional) {
			shuffleVariant(optional, shuffle)
		}
		selected = append(selected, optional[:need]...)
	}
	return selected
}

// После выборки обязательные и остальные вопросы упорядочиваем вместе.
func orderVariantItems(section *snapshotSection, selected []*snapshotItem, shuffle variantShuffle) {
	if section.OrderMode == "random" {
		shuffleVariant(selected, shuffle)
	} else {
		slices.SortFunc(selected, func(a, b *snapshotItem) int { return a.SortOrder - b.SortOrder })
	}
}

// Копируем только UUID и текст. Эталоны, порядок ранжирования и связи
// между сторонами соответствия остаются в исходном документе вопроса.
func (item *variantItem) copyAnswers() {
	q := item.source.Question
	answers := q.Data.Answers
	switch q.Type {
	case questionMultipleChoice, questionMultipleResponse:
		item.options = make([]textAnswer, len(answers))
		for i, answer := range answers {
			item.options[i] = answer.(*choiceAnswer).textAnswer
		}
	case questionMatchItem:
		item.left = make([]textAnswer, len(answers))
		item.right = make([]textAnswer, len(answers))
		for i, answer := range answers {
			pair := answer.(*matchAnswer)
			item.left[i], item.right[i] = pair.Left, pair.Right
		}
	case questionOrder:
		item.options = make([]textAnswer, len(answers))
		for i, answer := range answers {
			item.options[i] = answer.(*orderAnswer).textAnswer
		}
	}
}

func (item *variantItem) shuffleOptions() bool {
	q := item.source.Question
	return q.Type == questionOrder || (q.Type == questionMultipleChoice || q.Type == questionMultipleResponse) && *q.Data.Settings.ShuffleAnswers
}

func (item *variantItem) prepareAnswers(shuffle variantShuffle) {
	item.copyAnswers()
	if item.shuffleOptions() {
		shuffleVariant(item.options, shuffle)
	}
	if item.source.Question.Type == questionMatchItem {
		shuffleVariant(item.left, shuffle)
		shuffleVariant(item.right, shuffle)
	}
}
