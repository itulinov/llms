package main

import (
	"strings"
	"time"
)

// Для скрытого или аннулированного результата в Portal остаётся только
// сообщение. Разбор не входит ни в сводку, ни в историю попыток.
type portalResult struct {
	CompletionMessage string               `json:"completion_message"`
	Summary           *portalResultSummary `json:"summary,omitempty"`
}

type portalResultSummary struct {
	TestName              string                `json:"test_name"`
	Version               int                   `json:"version"`
	FinishedAt            time.Time             `json:"finished_at"`
	CreditedAttemptNumber int                   `json:"credited_attempt_number"`
	ValidUntil            *time.Time            `json:"valid_until"`
	Validity              string                `json:"validity"`
	Legacy                bool                  `json:"legacy"`
	CanReview             bool                  `json:"can_review"`
	Sections              []portalResultSection `json:"sections"`
	playerTotals
}

type portalResultAttempt struct {
	AttemptNumber int       `json:"attempt_number"`
	IsCredited    bool      `json:"is_credited"`
	StartedAt     time.Time `json:"started_at"`
	FinishedAt    time.Time `json:"finished_at"`
	playerTotals
}

type portalResultSection struct {
	SectionID string `json:"section_id"`
	Name      string `json:"name,omitempty"`
	playerScore
}

type portalResultReview struct {
	SectionID      string `json:"section_id"`
	QuestionNumber int    `json:"question_number,omitempty"`
	playerReview
}

func (a resultAttempt) portalSummary(data *snapshotTestData) (playerResult, error) {
	score, err := savedResultScore(a.Score, a.MaxScore, a.ScorePercent, a.IsPassed)
	if err != nil {
		return playerResult{}, err
	}
	if a.Grade != nil {
		score.grade = *a.Grade
	}
	return resultSummaryForPlayer(data, score), nil
}

func (s portalResultSummary) forPortal(snapshot *testSnapshot, a resultAttempt, sections []resultSection) (portalResult, error) {
	data := &snapshot.Test.Data
	result, err := a.portalSummary(data)
	if err != nil {
		return portalResult{}, err
	}
	s.TestName, s.CreditedAttemptNumber, s.Legacy = snapshot.Test.Name, a.AttemptNumber, a.Legacy
	s.FinishedAt, s.ValidUntil = s.FinishedAt.UTC(), attemptDeadlineTime(s.ValidUntil)
	s.playerTotals = result.playerTotals
	s.CanReview = a.IssuedCount > 0 && (data.Results.ShowCorrectAnswers || data.Results.ShowFeedback)
	s.Sections = make([]portalResultSection, len(sections))
	for i, section := range sections {
		score, err := savedResultScore(section.Score, section.MaxScore, section.ScorePercent, section.IsPassed)
		if err != nil {
			return portalResult{}, err
		}
		part := &s.Sections[i]
		part.SectionID = strings.ToLower(section.SectionID)
		part.playerScore = scoreForPlayer(score, data.Results)
		if data.Display.ShowSectionName {
			part.Name = section.Name
		}
	}
	return portalResult{CompletionMessage: result.CompletionMessage, Summary: &s}, nil
}

func (p *resultProtocol) portalReview(row *attemptQuestionRecord, data *snapshotTestData) (portalResultReview, error) {
	review, err := p.review(row, data.Results)
	if err != nil {
		return portalResultReview{}, err
	}
	out := portalResultReview{SectionID: row.sectionID, playerReview: review}
	if data.Display.ShowQuestionNumber {
		out.QuestionNumber = row.position
	}
	return out, nil
}
