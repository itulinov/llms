package main

import (
	"errors"
	"strings"
	"testing"
)

func TestAssignmentFingerprint(t *testing.T) {
	cmd := assignmentCommand{
		assignmentID: snapshotTestID, attemptID: answerID1, requestID: answerID2,
		expectedRevision: 9007199254740993,
		attemptCommand:   attemptCommand{action: moveQuestion, itemID: answerID3, position: 2, answer: []byte(`{"value":0.1}`)},
	}
	hash := func(c assignmentCommand) commandHash {
		t.Helper()
		h, err := c.fingerprint()
		if err != nil || h == (commandHash{}) {
			t.Fatalf("нет отпечатка команды %s: %v", c.action, err)
		}
		return h
	}
	want := hash(cmd)
	same := cmd
	same.attemptID, same.itemID = strings.ToUpper(cmd.attemptID), strings.ToUpper(cmd.itemID)
	same.answer = []byte(" { \"value\" : 1.00000e-1 } ")
	if hash(same) != want {
		t.Fatal("формат JSON и регистр UUID изменили отпечаток")
	}
	for _, change := range []func(*assignmentCommand){
		func(c *assignmentCommand) { c.expectedRevision-- },
		func(c *assignmentCommand) { c.assignmentID = answerID1 },
		func(c *assignmentCommand) { c.attemptID = answerID2 },
		func(c *assignmentCommand) { c.itemID = answerID1 },
		func(c *assignmentCommand) { c.position++ },
		func(c *assignmentCommand) { c.position, c.nextSection = 0, true },
		func(c *assignmentCommand) { c.position, c.action = 0, finishAttempt },
		func(c *assignmentCommand) { c.answer = []byte(`{"value":0.100001}`) },
	} {
		other := cmd
		change(&other)
		if hash(other) == want {
			t.Fatal("отпечаток не учитывает изменение команды")
		}
	}
	for _, tc := range []struct {
		a, b  string
		equal bool
	}{
		{`{"pairs":[{"left_id":"a","right_id":"b"}]}`, `{"pairs":[{"right_id":"b","left_id":"a"}]}`, true},
		{`{"text":"пример"}`, `{"text":" пример"}`, false},
		{`{"value":0}`, "null", false},
		{`{"ordered_ids":["a","b"]}`, `{"ordered_ids":["b","a"]}`, false},
		{`{"option_ids":["a","b"]}`, `{"option_ids":["b","a"]}`, false},
		{rightChoice, wrongChoice, false},
	} {
		a, b := cmd, cmd
		a.answer, b.answer = []byte(tc.a), []byte(tc.b)
		if (hash(a) == hash(b)) != tc.equal {
			t.Fatalf("неверное сравнение %s и %s", tc.a, tc.b)
		}
	}
	seen := make(map[commandHash]bool)
	for _, action := range []attemptAction{startAttempt, nextAttempt, finalizeAssignment} {
		c := assignmentCommand{assignmentID: cmd.assignmentID, requestID: cmd.requestID,
			expectedRevision: 1, attemptCommand: attemptCommand{action: action}}
		h := hash(c)
		if seen[h] {
			t.Fatal("отпечаток не учитывает действие")
		}
		seen[h] = true
	}
}

func TestAssignmentCommandValidation(t *testing.T) {
	valid := assignmentCommand{assignmentID: snapshotTestID, attemptID: answerID1, requestID: answerID2,
		expectedRevision: 1, attemptCommand: attemptCommand{action: submitAnswer, itemID: answerID3, answer: []byte(rightChoice)}}
	for _, tc := range []struct {
		field  string
		change func(*assignmentCommand)
	}{
		{"assignment_id", func(c *assignmentCommand) { c.assignmentID = "нет" }},
		{"request_id", func(c *assignmentCommand) { c.requestID = "" }},
		{"request_id", func(c *assignmentCommand) { c.requestID = "123" }},
		{"expected_revision", func(c *assignmentCommand) { c.expectedRevision = 0 }},
		{"attempt_id", func(c *assignmentCommand) { c.attemptID = "" }},
		{"item_id", func(c *assignmentCommand) { c.itemID = "1" }},
		{"answer", func(c *assignmentCommand) { c.answer = nil }},
		{"answer", func(c *assignmentCommand) { c.answer = []byte("null") }},
		{"answer", func(c *assignmentCommand) { c.answer = []byte("{}") }},
		{"answer", func(c *assignmentCommand) { c.answer = []byte{0xff} }},
		{"answer.value", func(c *assignmentCommand) { c.answer = []byte(`{"value":1,"value":2}`) }},
		{"answer.value", func(c *assignmentCommand) { c.answer = []byte(`{"value":0.0000001}`) }},
		{"position", func(c *assignmentCommand) { c.action = moveQuestion }},
		{"position", func(c *assignmentCommand) { c.nextSection = true }},
		{"position", func(c *assignmentCommand) { c.action, c.position, c.nextSection = moveQuestion, 2, true }},
		{"action", func(c *assignmentCommand) { c.action = startAttempt }},
		{"action", func(c *assignmentCommand) { c.action = readAttempt }},
		{"action", func(c *assignmentCommand) { c.action = "advance_wait" }},
	} {
		cmd := valid
		tc.change(&cmd)
		var problem *testError
		if _, err := cmd.fingerprint(); !errors.As(err, &problem) || problem.Field != tc.field {
			t.Fatalf("ожидалась ошибка поля %s, получено %v", tc.field, err)
		}
	}
}
