package main

import "net/http"

func registerTestResults(mux *http.ServeMux, auth *authService, store pgAssignmentStore) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, auth.RequireAuth(RequireRole("admin", h)))
	}
	handle("GET "+testResultsPath, store.listResults)
	handle("GET "+testResultsPath+"/{id}", store.readResult)
	handle("GET "+testResultsPath+"/{id}/attempts", store.listResultAttempts)
	handle("GET "+testResultsPath+"/{id}/attempts/{attempt_id}", store.readResultAttempt)
	handle("GET "+testResultsPath+"/{id}/attempts/{attempt_id}/questions", store.listResultQuestions)
	handle("GET "+testResultsPath+"/{id}/attempts/{attempt_id}/questions/{item_id}/events", store.listResultEvents)
	handle("POST "+testResultsPath+"/{id}/invalidate", store.invalidateResult)
}

func (s pgAssignmentStore) listResults(w http.ResponseWriter, r *http.Request) {
	query, problem := resultListParams(r)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	page, err := s.resultPage(r.Context(), query)
	if err != nil {
		writeResultError(w, err)
		return
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) readResult(w http.ResponseWriter, r *http.Request) {
	path, problem := resultPathParams(r)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	if _, problem := resultQueryParams(r); problem != nil {
		writeResultError(w, problem)
		return
	}
	card, err := s.resultByID(r.Context(), path.id)
	if err != nil {
		writeResultError(w, err)
		return
	}
	reply(w, http.StatusOK, card)
}

func (s pgAssignmentStore) listResultAttempts(w http.ResponseWriter, r *http.Request) {
	path, problem := resultPathParams(r)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	query, problem := resultPageParams(r, false)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	page, err := s.resultAttemptPage(r.Context(), path.id, query)
	if err != nil {
		writeResultError(w, err)
		return
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) readResultAttempt(w http.ResponseWriter, r *http.Request) {
	path, problem := resultPathParams(r)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	if _, problem := resultQueryParams(r); problem != nil {
		writeResultError(w, problem)
		return
	}
	detail, err := s.resultAttemptByID(r.Context(), path.id, path.attemptID)
	if err != nil {
		writeResultError(w, err)
		return
	}
	reply(w, http.StatusOK, detail)
}

func (s pgAssignmentStore) listResultQuestions(w http.ResponseWriter, r *http.Request) {
	path, problem := resultPathParams(r)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	query, problem := resultPageParams(r, true)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	page, err := s.resultQuestionPage(r.Context(), path, query)
	if err != nil {
		writeResultError(w, err)
		return
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) listResultEvents(w http.ResponseWriter, r *http.Request) {
	path, problem := resultPathParams(r)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	query, problem := resultPageParams(r, false)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	page, err := s.resultEventPage(r.Context(), path, query)
	if err != nil {
		writeResultError(w, err)
		return
	}
	reply(w, http.StatusOK, page)
}

func (s pgAssignmentStore) invalidateResult(w http.ResponseWriter, r *http.Request) {
	path, problem := resultPathParams(r)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	if _, problem := resultQueryParams(r); problem != nil {
		writeResultError(w, problem)
		return
	}
	var in resultInvalidateInput
	key, problem := readAssignmentRequest(r, &in)
	if problem != nil {
		writeResultError(w, problem)
		return
	}
	confirmation, err := s.invalidate(r.Context(), key, path.id, &in)
	if err != nil {
		writeResultError(w, err)
		return
	}
	reply(w, http.StatusOK, confirmation)
}
