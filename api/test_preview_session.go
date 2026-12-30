package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"maps"
	randv2 "math/rand/v2"
	"sync"
	"time"
)

const (
	maxPreviews              = 32
	maxPreviewExtraTextBytes = 4 << 20
	previewLifetime          = 24 * time.Hour
	previewIdle              = 30 * time.Minute
	previewResultLifetime    = 15 * time.Minute
)

type previewOwner struct {
	testID, adminID string
	sessionHash     [32]byte
}

// Общая блокировка защищает только реестр. Чтение БД, проверка ответов
// и расчёт результата одного администратора не задерживают остальных.
type previewSessions struct {
	mu       sync.Mutex
	entries  map[string]*previewSession
	starting int
	now      func() time.Time
}

type previewSession struct {
	mu                      sync.Mutex
	owner                   previewOwner
	closed                  bool
	version                 int64
	expiresAt, lastActivity time.Time
	clock                   previewClock
	assignment              previewAssignment
	previewAttempt
}

// Позиции фиксированы в пределах раздела. После его завершения
// вернуться к этим размещениям нельзя, остаются только принятые ответы.
type previewQuestionTimer struct {
	deadline *time.Time
	expired  bool
}

func newPreviewSessions(now func() time.Time) *previewSessions {
	return &previewSessions{entries: make(map[string]*previewSession), now: now}
}

// Учитываем и запросы, которые ещё формируют снимок.
func (s *previewSessions) reserve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil || len(s.entries)+s.starting >= maxPreviews {
		return false
	}
	s.starting++
	return true
}

func (s *previewSessions) prepare(ctx context.Context, store testPreviewSource, owner previewOwner, revisions snapshotRevisions) (*previewSession, error) {
	snapshot, err := store.previewSnapshot(ctx, owner.testID, revisions)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := snapshot.marshalWithLimit(); err != nil {
		return nil, err
	}
	v, problem := buildTestVariant(snapshot, randv2.Shuffle)
	if problem != nil {
		return nil, problem
	}
	boundary := previewTimeBoundary(snapshot)
	now := s.now()
	p := &previewSession{
		owner: owner, version: 1, expiresAt: now.Add(previewLifetime),
		clock: previewClock{real: now, model: now},
		assignment: previewAssignment{
			selection: v.variantSelection, settings: snapshot.Test.Data.attemptSettings(),
			extended: snapshot.Test.Data.SchemaVersion == 2, showResult: snapshot.Test.Data.Results.ShowResult,
			startBefore: boundary,
		},
	}
	if problem := p.assignment.setPeriod(now); problem != nil {
		return nil, problem
	}
	p.beginAttempt(v, now)
	return p, nil
}

func (s *previewSessions) start(ctx context.Context, store testPreviewSource, owner previewOwner, revisions snapshotRevisions) (*previewResponse, error) {
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	id := base64.RawURLEncoding.EncodeToString(token[:])
	if !s.reserve() {
		// Не заставляем ждать следующей периодической очистки.
		s.cleanup()
		if !s.reserve() {
			return nil, errPreviewLimit
		}
	}
	p, err := s.prepare(ctx, store, owner, revisions)
	var out *previewResponse
	if err == nil {
		out = p.response(id, p.lastActivity)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starting--
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.entries == nil {
		return nil, errPreviewExpired
	}
	s.entries[id] = p
	return out, nil
}

func (s *previewSessions) apply(owner previewOwner, in previewRequest) (*previewResponse, error) {
	s.mu.Lock()
	p := s.entries[in.id]
	s.mu.Unlock()
	if p == nil || p.owner != owner {
		return nil, errPreviewExpired
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	realNow := s.now()
	if p.advanceAndCheckExpiry(realNow) {
		s.remove(in.id, p)
		return nil, errPreviewExpired
	}
	// Истечение времени тоже меняет версию. Поздний ответ нельзя
	// применить к следующему разделу даже после потери ответа сервера.
	if in.action != "state" && in.version != p.version {
		return nil, errPreviewConflict
	}
	now := p.clock.modelTime(realNow)
	switch in.action {
	case "close":
		s.remove(in.id, p)
		return nil, nil
	case "state":
	case "advance_wait":
		if p.phase(now) != previewWaiting {
			return nil, invalidTestField("action", "Нет ожидания следующей попытки")
		}
		now = p.assignment.nextAt
		p.clock = previewClock{real: realNow, model: now}
	case "next_attempt":
		v, problem := p.nextVariant(now, randv2.Shuffle)
		if problem != nil {
			return nil, problem
		}
		// Подготовка варианта не расходует время новой попытки,
		// но может закончиться срок назначения или хранения.
		realNow = s.now()
		if p.advanceAndCheckExpiry(realNow) {
			s.remove(in.id, p)
			return nil, errPreviewExpired
		}
		if in.version != p.version {
			return nil, errPreviewConflict
		}
		now = p.clock.modelTime(realNow)
		p.beginAttempt(v, now)
	case "finalize":
		phase := p.phase(now)
		if phase != previewWaiting && phase != previewReady {
			return nil, invalidTestField("action", "Завершить назначение можно только между попытками")
		}
		p.finalize(now)
	case "attempt", "move", "finish":
		if p.phase(now) != previewActive {
			return nil, errPreviewConflict
		}
		if problem := p.submit(in, now); problem != nil {
			return nil, problem
		}
	default:
		return nil, invalidTestField("action", "Неизвестное действие предпросмотра")
	}
	if in.action != "state" {
		p.version++
	}
	p.lastActivity = realNow
	return p.response(in.id, now), nil
}

// Вызывается под p.mu. Запрос, ранее получивший ссылку на удалённую
// запись, увидит closed и не сможет продолжить прохождение.
func (s *previewSessions) remove(id string, p *previewSession) {
	p.closed = true
	p.previewAttempt = previewAttempt{}
	p.assignment = previewAssignment{}
	s.mu.Lock()
	delete(s.entries, id)
	s.mu.Unlock()
}

func (s *previewSessions) cleanup() {
	s.mu.Lock()
	entries := maps.Clone(s.entries)
	s.mu.Unlock()
	for id, p := range entries {
		p.mu.Lock()
		if p.advanceAndCheckExpiry(s.now()) {
			s.remove(id, p)
		}
		p.mu.Unlock()
	}
}

func (s *previewSessions) run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.cleanup()
		case <-ctx.Done():
			s.mu.Lock()
			s.entries = nil
			s.mu.Unlock()
			return
		}
	}
}

func previewDeadline(start time.Time, seconds *int) *time.Time {
	if seconds == nil {
		return nil
	}
	end := start.Add(time.Duration(*seconds) * time.Second)
	return &end
}

func (p *previewSession) beginSection(index int, start time.Time) {
	p.section, p.position = index, 0
	p.lastActivity = p.clock.realTime(start)
	p.sectionDeadline = previewDeadline(start, p.variant.sections[index].source.TimeLimitSeconds)
	p.questionTimers = make(map[int]previewQuestionTimer)
}

// Начинаем отсчёт только при выдаче вопроса. Фоновая очистка может
// сменить раздел задолго до первого запроса его состояния.
func (p *previewAttempt) issueQuestion(now time.Time) *time.Time {
	if timer, ok := p.questionTimers[p.position]; ok {
		return timer.deadline
	}
	item := &p.variant.sections[p.section].items[p.position]
	settings := item.source.Question.Data.Settings.attemptSettings
	if settings == nil || settings.TimeLimitSeconds == nil {
		return nil
	}
	deadline := previewDeadline(now, settings.TimeLimitSeconds)
	p.questionTimers[p.position] = previewQuestionTimer{deadline: deadline}
	return deadline
}

func (p *previewSession) expireQuestions(now time.Time, end *time.Time) {
	for position, timer := range p.questionTimers {
		// В момент окончания раздела или теста его таймер имеет приоритет.
		if timer.expired || now.Before(*timer.deadline) || (end != nil && !timer.deadline.Before(*end)) {
			continue
		}
		timer.expired = true
		p.questionTimers[position] = timer
		p.version++
	}
}

// Без запросов браузера отсчитываем каждый новый раздел от фактического
// конца предыдущего. При совпадении границ приоритет у общего лимита.
func (p *previewSession) advanceAndCheckExpiry(realNow time.Time) bool {
	if p.closed || !realNow.Before(p.expiresAt) {
		return true
	}
	now := p.clock.modelTime(realNow)
	for p.variant != nil {
		end := p.sectionDeadline
		if p.testDeadline != nil && (end == nil || !p.testDeadline.After(*end)) {
			end = p.testDeadline
		}
		if p.sectionDeadline == nil && p.variant.snapshot.Test.TimeLimitSeconds == nil {
			idle := p.lastActivity.Add(previewIdle)
			if !realNow.Before(idle) && (end == nil || p.clock.modelTime(idle).Before(*end)) {
				return true
			}
		}
		p.expireQuestions(now, end)
		if end == nil || now.Before(*end) {
			return false
		}
		p.version++
		if end == p.testDeadline || p.section+1 == len(p.variant.sections) {
			p.complete(*end)
		} else {
			p.beginSection(p.section+1, *end)
		}
	}
	// За время отсутствия браузера могло закрыться и окно следующего
	// запуска. Хранение итога отсчитываем от самой границы.
	if a := &p.assignment; !a.final && !now.Before(a.startBefore) {
		p.finalize(a.startBefore)
		p.version++
	}
	return !realNow.Before(p.expiresAt)
}

func (p *previewSession) response(id string, now time.Time) *previewResponse {
	out := &previewResponse{
		issuedAt: p.lastActivity, PreviewID: id, StateVersion: p.version, ServerTime: now,
		TestDeadline: p.testDeadline, SectionDeadline: p.sectionDeadline,
		Assignment: p.assignmentForPlayer(now),
	}
	if p.variant != nil {
		out.QuestionDeadline = p.issueQuestion(now)
		state := stateForPlayer(p.variant, p.answers, p.section, p.position)
		state.setQuestionTimers(p.questionTimers)
		out.State = &state
	} else if !p.assignment.extended {
		// Для конструктора версии 1 единственная попытка содержит весь разбор.
		out.Result = p.assignment.creditedResult
	} else {
		out.Result = p.assignment.latestSummary
		out.CreditedResult = p.assignment.creditForPlayer()
	}
	return out
}

func (p *previewSession) submit(in previewRequest, now time.Time) *testError {
	section := &p.variant.sections[p.section]
	item := &section.items[p.position]
	if in.action == "attempt" {
		return p.attempt(item, in)
	}
	if problem := p.answerBeforeMove(section, item, in); problem != nil {
		return problem
	}
	switch {
	case in.action == "finish":
		p.complete(now)
	case in.nextSection:
		p.beginSection(p.section+1, now)
	default:
		p.position = in.position - 1
	}
	return nil
}

func (p *previewAttempt) checkMove(section *variantSection, in previewRequest, skip bool) *testError {
	nav := section.navigation
	target := in.position - 1
	if in.action == "finish" || in.nextSection {
		last := p.section+1 == len(p.variant.sections)
		if last != (in.action == "finish") {
			return invalidTestField("action", "Завершайте разделы по порядку, затем завершите тест")
		}
		target = len(section.items)
	} else {
		if target < 0 || target >= len(section.items) || target == p.position {
			return invalidTestField("position", "Выберите другую позицию в текущем разделе")
		}
		if !nav.AllowBack && target < p.position {
			return invalidTestField("position", "Возврат к предыдущим вопросам запрещён")
		}
		if nav.Mode == "sequential" && target != p.position+1 && target != p.position-1 {
			return invalidTestField("position", "Доступен только последовательный переход")
		}
	}
	if !nav.AllowSkip {
		if skip {
			return invalidTestField("answer", "Ответьте на текущий вопрос")
		}
		for i, item := range section.items[:target] {
			if i != p.position && !p.questionTimers[i].expired && p.answers[item.source.ID].answer == nil {
				return invalidTestField("position", "Сначала ответьте на предыдущие вопросы")
			}
		}
	}
	return nil
}
