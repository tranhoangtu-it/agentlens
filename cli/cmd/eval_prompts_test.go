package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEvalCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			t.Fatalf("missing X-API-Key")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/eval/criteria":
			if got := r.URL.Query().Get("agent_name"); got != "coder" {
				t.Fatalf("expected agent_name=coder, got %q", got)
			}
			_, _ = w.Write([]byte(`{"criteria":[{"id":"cr-1","name":"Correctness","score_type":"numeric","agent_name":"coder","enabled":true}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/eval/runs":
			_, _ = w.Write([]byte(`{"runs":[{"id":"run-1","criteria_id":"cr-1","trace_id":"tr-1","score":4.5,"llm_model":"gpt-4o-mini","created_at":"2026-11-29T00:00:00Z"}],"total":1}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/eval/scores":
			_, _ = w.Write([]byte(`{"scores":[{"criteria_id":"cr-1","avg_score":4.5,"run_count":2}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/eval/run":
			var req struct {
				CriteriaID string   `json:"criteria_id"`
				TraceIDs   []string `json:"trace_ids"`
				Provider   string   `json:"provider"`
				Model      string   `json:"model"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.CriteriaID != "cr-1" || len(req.TraceIDs) != 2 || req.Model != "o4-mini" {
				t.Fatalf("unexpected POST body: %+v", req)
			}
			_, _ = w.Write([]byte(`{"runs":[{"id":"run-2","trace_id":"tr-1","score":5,"reasoning":"Accurate fix"}],"count":1,"errors":[{"trace_id":"tr-2","error":"Trace not found"}]}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var critBuf bytes.Buffer
	if err := writeEvalCriteria(&critBuf, "coder", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(critBuf.String(), "Correctness") || !strings.Contains(critBuf.String(), "numeric") {
		t.Fatalf("unexpected eval criteria output:\n%s", critBuf.String())
	}

	var runsJSON bytes.Buffer
	if err := writeEvalRuns(&runsJSON, "cr-1", "", 10, true); err != nil {
		t.Fatal(err)
	}
	var parsedRuns map[string]interface{}
	if err := json.Unmarshal(runsJSON.Bytes(), &parsedRuns); err != nil {
		t.Fatalf("invalid eval runs JSON: %v", err)
	}

	var scoresBuf bytes.Buffer
	if err := writeEvalScores(&scoresBuf, "", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(scoresBuf.String(), "cr-1") || !strings.Contains(scoresBuf.String(), "4.5") {
		t.Fatalf("unexpected eval scores output:\n%s", scoresBuf.String())
	}

	var runBuf bytes.Buffer
	if err := writeEvalRun(&runBuf, "cr-1", []string{"tr-1", "tr-2"}, "openai", "o4-mini", false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"run-2", "Accurate fix", "Completed: 1", "Error (tr-2): Trace not found"} {
		if !strings.Contains(runBuf.String(), want) {
			t.Fatalf("eval run output missing %q:\n%s", want, runBuf.String())
		}
	}
}

func TestPromptsCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts":
			_, _ = w.Write([]byte(`{"prompts":[{"id":"pr-1","name":"planner-system","latest_version":2,"updated_at":"2026-11-29T00:00:00Z"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts/pr-1":
			_, _ = w.Write([]byte(`{"id":"pr-1","name":"planner-system","latest_version":2,"versions":[{"version":1,"content":"You are helpful.","created_at":"2026-11-28T00:00:00Z"},{"version":2,"content":"You are concise and accurate.","created_at":"2026-11-29T00:00:00Z"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts/pr-1/versions/2":
			_, _ = w.Write([]byte(`{"prompt_id":"pr-1","version":2,"content":"You are concise and accurate.","created_at":"2026-11-29T00:00:00Z"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts/pr-1/diff":
			if r.URL.Query().Get("v1") != "1" || r.URL.Query().Get("v2") != "2" {
				t.Fatalf("unexpected diff query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"v1":1,"v2":2,"diff":"--- v1\n+++ v2\n@@ -1 +1 @@\n-You are helpful.\n+You are concise and accurate.\n"}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var listBuf bytes.Buffer
	if err := writePromptsList(&listBuf, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listBuf.String(), "planner-system") || !strings.Contains(listBuf.String(), "pr-1") {
		t.Fatalf("unexpected prompts list:\n%s", listBuf.String())
	}

	var showBuf bytes.Buffer
	if err := writePromptShow(&showBuf, "pr-1", 0, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(showBuf.String(), "--- v2") || !strings.Contains(showBuf.String(), "concise and accurate") {
		t.Fatalf("unexpected prompt show:\n%s", showBuf.String())
	}

	var showVerJSON bytes.Buffer
	if err := writePromptShow(&showVerJSON, "pr-1", 2, true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(showVerJSON.String(), `"version": 2`) {
		t.Fatalf("unexpected prompt version JSON:\n%s", showVerJSON.String())
	}

	var diffBuf bytes.Buffer
	if err := writePromptDiff(&diffBuf, "pr-1", 1, 2, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diffBuf.String(), "-You are helpful.") || !strings.Contains(diffBuf.String(), "+You are concise and accurate.") {
		t.Fatalf("unexpected prompt diff:\n%s", diffBuf.String())
	}

	if err := writePromptDiff(&diffBuf, "pr-1", 2, 2, false); err == nil {
		t.Fatal("expected error when v1 == v2")
	}
}
