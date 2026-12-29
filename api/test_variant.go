package main

import (
	"fmt"
	"math"
	"slices"
)

// Внутреннее состояние одного прохождения. Ссылки ведут в неизменяемый
// снимок, а порядок выдачи и списки ответов принадлежат только варианту.
// Все maxPoints выражены в десятитысячных долях балла.
type testVariant struct {
	snapshot  *testSnapshot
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

// Подходит как rand.Shuffle, так и метод Shuffle отдельного генератора.
type variantShuffle func(n int, swap func(i, j int))

func shuffleVariant[T any](items []T, shuffle variantShuffle) {
	shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
}

// Снимок уже проверен при чтении публикации или запуске предпросмотра.
func buildTestVariant(snapshot *testSnapshot, shuffle variantShuffle) (*testVariant, *testError) {
	v := &testVariant{snapshot: snapshot, sections: make([]variantSection, len(snapshot.Sections))}
	for i := range snapshot.Sections {
		src := &snapshot.Sections[i]
		section := &v.sections[i]
		section.source = src
		section.navigation = variantNavigation(snapshot.Test.Data.Navigation, src.Data.Navigation)
		selected := selectVariantItems(src, shuffle)
		section.items = make([]variantItem, len(selected))
		for j, item := range selected {
			points, ok := scaledQuestionNumber([]byte(item.EffectivePoints), 12, 4)
			if !ok || points <= 0 || points > math.MaxInt64-v.maxPoints {
				field := fmt.Sprintf("sections[%d].items", i)
				return nil, invalidTestField(field, "Не удалось рассчитать баллы варианта").forQuestion(item.QuestionID)
			}
			v.maxPoints += points
			section.maxPoints += points
			section.items[j] = variantItem{source: item, maxPoints: points}
			section.items[j].prepareAnswers(shuffle)
		}
	}
	slices.SortFunc(v.sections, func(a, b variantSection) int {
		return a.source.SortOrder - b.source.SortOrder
	})
	return v, nil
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
	// После выборки обязательные и остальные вопросы упорядочиваем вместе.
	if section.OrderMode == "random" {
		shuffleVariant(selected, shuffle)
	} else {
		slices.SortFunc(selected, func(a, b *snapshotItem) int { return a.SortOrder - b.SortOrder })
	}
	return selected
}

// Копируем только UUID и текст. Эталоны, порядок ранжирования и связи
// между сторонами соответствия остаются в исходном документе вопроса.
func (item *variantItem) prepareAnswers(shuffle variantShuffle) {
	q := item.source.Question
	answers := q.Data.Answers
	switch q.Type {
	case questionMultipleChoice, questionMultipleResponse:
		item.options = make([]textAnswer, len(answers))
		for i, answer := range answers {
			item.options[i] = answer.(*choiceAnswer).textAnswer
		}
		if *q.Data.Settings.ShuffleAnswers {
			shuffleVariant(item.options, shuffle)
		}
	case questionMatchItem:
		item.left = make([]textAnswer, len(answers))
		item.right = make([]textAnswer, len(answers))
		for i, answer := range answers {
			pair := answer.(*matchAnswer)
			item.left[i], item.right[i] = pair.Left, pair.Right
		}
		shuffleVariant(item.left, shuffle)
		shuffleVariant(item.right, shuffle)
	case questionOrder:
		item.options = make([]textAnswer, len(answers))
		for i, answer := range answers {
			item.options[i] = answer.(*orderAnswer).textAnswer
		}
		shuffleVariant(item.options, shuffle)
	}
}
