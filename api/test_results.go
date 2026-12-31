package main

import "net/http"

func registerTestResults(mux *http.ServeMux, auth *authService, store pgAssignmentStore) {
	handle := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, auth.RequireAuth(RequireRole("admin", h)))
	}
	handle("GET "+testResultsPath, store.listResults)
	handle("GET "+testResultsPath+"/{id}", store.readResult)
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
