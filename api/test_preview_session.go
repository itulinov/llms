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
	maxPreviews           = 32
	previewLifetime       = 24 * time.Hour
	previewIdle           = 30 * time.Minute
	previewResultLifetime = 15 * time.Minute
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
	active                  *testAttempt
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
			attemptSeries: attemptSeries{settings: snapshot.Test.Data.attemptSettings(), startBefore: boundary},
			selection:     v.variantSelection,
			extended:      snapshot.Test.Data.SchemaVersion == 2, showResult: snapshot.Test.Data.Results.ShowResult,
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
		if p.phase(now) != assignmentWaiting {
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
		if phase != assignmentWaiting && phase != assignmentReady {
			return nil, invalidTestField("action", "Завершить назначение можно только между попытками")
		}
		p.finalize(now)
	case "attempt", "move", "finish":
		if p.phase(now) != assignmentActive {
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
	p.active = nil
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

// Сроки попытки определяются моделируемыми часами. Бездействие
// и хранение результата ограничивают только время жизни сессии.
func (p *previewSession) advanceAndCheckExpiry(realNow time.Time) bool {
	if p.closed || !realNow.Before(p.expiresAt) {
		return true
	}
	now := p.clock.modelTime(realNow)
	if a := p.active; a != nil {
		previous := a.section
		p.version += a.advance(now)
		part := a.currentSection()
		if previous != a.section {
			p.lastActivity = p.clock.realTime(part.startedAt)
		}
		if part.deadline == nil && a.variant.snapshot.Test.TimeLimitSeconds == nil {
			idle := p.lastActivity.Add(previewIdle)
			if !realNow.Before(idle) && (a.testDeadline == nil || p.clock.modelTime(idle).Before(*a.testDeadline)) {
				return true
			}
		}
		if a.result == nil {
			return false
		}
		p.complete()
	}
	// За время отсутствия браузера могло закрыться и окно следующего
	// запуска. Хранение итога отсчитываем от самой границы.
	if a := &p.assignment; !a.final && a.startWindowClosed(now) {
		p.finalize(a.startBefore)
		p.version++
	}
	return !realNow.Before(p.expiresAt)
}

func (p *previewSession) response(id string, now time.Time) *previewResponse {
	out := &previewResponse{
		issuedAt: p.lastActivity, PreviewID: id, StateVersion: p.version, ServerTime: now,
		Assignment: p.assignmentForPlayer(now),
	}
	if a := p.active; a != nil {
		out.TestDeadline = a.testDeadline
		out.SectionDeadline = a.currentSection().deadline
		out.State, out.QuestionDeadline = a.issueState(now)
	} else if !p.assignment.extended {
		// Для конструктора версии 1 единственная попытка содержит весь разбор.
		out.Result = p.assignment.creditedResult
	} else {
		out.Result = p.assignment.latestSummary
		out.CreditedResult = p.assignment.creditForPlayer(p.assignment.creditedResult, p.assignment.showResult)
	}
	return out
}
