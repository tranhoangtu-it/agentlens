package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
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

func TestEvalAndPromptsFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/eval/criteria":
			if got := r.URL.Query().Get("enabled"); got != "true" {
				t.Fatalf("expected enabled=true, got %q", got)
			}
			_, _ = w.Write([]byte(`{"criteria":[{"id":"cr-on","name":"Active Judge","score_type":"numeric","agent_name":"coder","enabled":true},{"id":"cr-off","name":"Disabled Judge","score_type":"numeric","agent_name":"coder","enabled":false}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/eval/runs":
			q := r.URL.Query()
			if q.Get("min_score") != "3.5" || q.Get("max_score") != "4.8" || q.Get("model") != "gpt-4o" {
				t.Fatalf("unexpected eval runs query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"runs":[{"id":"run-low","criteria_id":"cr-1","trace_id":"tr-1","score":2.0,"llm_model":"gpt-4o-mini","created_at":"2026-11-29T00:00:00Z"},{"id":"run-ok","criteria_id":"cr-1","trace_id":"tr-2","score":4.2,"llm_model":"gpt-4o-mini","created_at":"2026-11-29T00:00:00Z"},{"id":"run-other-model","criteria_id":"cr-1","trace_id":"tr-3","score":4.4,"llm_model":"claude-sonnet","created_at":"2026-11-29T00:00:00Z"}],"total":3}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts":
			if got := r.URL.Query().Get("q"); got != "planner" {
				t.Fatalf("expected q=planner, got %q", got)
			}
			_, _ = w.Write([]byte(`{"prompts":[{"id":"pr-1","name":"planner-system","description":"planning step","latest_version":2,"updated_at":"2026-11-29T00:00:00Z"},{"id":"pr-2","name":"reviewer-system","description":"code review","latest_version":1,"updated_at":"2026-11-29T00:00:00Z"}]}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var critBuf bytes.Buffer
	if err := writeEvalCriteriaWithOptions(&critBuf, "", true, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(critBuf.String(), "Active Judge") || strings.Contains(critBuf.String(), "Disabled Judge") {
		t.Fatalf("expected only enabled criteria in output, got:\n%s", critBuf.String())
	}

	minS, maxS := 3.5, 4.8
	var runsBuf bytes.Buffer
	if err := writeEvalRunsWithOptions(&runsBuf, evalRunsOptions{
		Model:    "gpt-4o",
		MinScore: &minS,
		MaxScore: &maxS,
	}); err != nil {
		t.Fatal(err)
	}
	outRuns := runsBuf.String()
	if !strings.Contains(outRuns, "run-ok") || strings.Contains(outRuns, "run-low") || strings.Contains(outRuns, "run-other-model") {
		t.Fatalf("expected only run-ok after filters, got:\n%s", outRuns)
	}

	if err := writeEvalRunsWithOptions(&runsBuf, evalRunsOptions{
		MinScore: &maxS,
		MaxScore: &minS,
	}); err == nil {
		t.Fatal("expected error when min-score > max-score")
	}

	var promptsBuf bytes.Buffer
	if err := writePromptsListWithOptions(&promptsBuf, "planner", 0, false); err != nil {
		t.Fatal(err)
	}
	outPrompts := promptsBuf.String()
	if !strings.Contains(outPrompts, "planner-system") || strings.Contains(outPrompts, "reviewer-system") {
		t.Fatalf("expected only planner-system after search, got:\n%s", outPrompts)
	}
}

func TestPromptsListLimitAndDiffExitCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts":
			_, _ = w.Write([]byte(`{"prompts":[{"id":"pr-1","name":"planner","latest_version":2,"updated_at":"2026-11-29T00:00:00Z"},{"id":"pr-2","name":"coder","latest_version":1,"updated_at":"2026-11-29T00:00:00Z"},{"id":"pr-3","name":"reviewer","latest_version":3,"updated_at":"2026-11-29T00:00:00Z"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts/pr-changed/diff":
			_, _ = w.Write([]byte(`{"v1":1,"v2":2,"diff":"--- v1\n+++ v2\n-old\n+new\n"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/prompts/pr-same/diff":
			_, _ = w.Write([]byte(`{"v1":1,"v2":2,"diff":""}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var negBuf bytes.Buffer
	if err := writePromptsListWithOptions(&negBuf, "", -1, false); err == nil {
		t.Fatal("expected error for negative --limit")
	}

	var limitJSON bytes.Buffer
	if err := writePromptsListWithOptions(&limitJSON, "", 2, true); err != nil {
		t.Fatalf("prompts list --limit JSON failed: %v", err)
	}
	var parsed struct {
		Prompts []map[string]interface{} `json:"prompts"`
		Total   int                      `json:"total"`
	}
	if err := json.Unmarshal(limitJSON.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, limitJSON.String())
	}
	if parsed.Total != 2 || len(parsed.Prompts) != 2 {
		t.Fatalf("expected 2 prompts after --limit 2, got total=%d len=%d", parsed.Total, len(parsed.Prompts))
	}

	var sameBuf bytes.Buffer
	if err := writePromptDiffWithOptions(&sameBuf, "pr-same", 1, 2, false, true); err != nil {
		t.Fatalf("expected nil on empty prompt diff with --exit-code, got %v", err)
	}

	var changedJSON bytes.Buffer
	err := writePromptDiffWithOptions(&changedJSON, "pr-changed", 1, 2, true, true)
	if err == nil {
		t.Fatal("expected error on non-empty prompt diff with --exit-code")
	}
	if !strings.Contains(changedJSON.String(), "+new") {
		t.Fatalf("expected diff JSON still written before exit-code error:\n%s", changedJSON.String())
	}
}

func TestEvalScoresFiltersAndFailBelowGate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/scores" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"scores":[
			{"criteria_id":"cr-high","avg_score":4.6,"run_count":5},
			{"criteria_id":"cr-low","avg_score":2.1,"run_count":4},
			{"criteria_id":"cr-tiny","avg_score":4.9,"run_count":1}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalScoresWithOptions(&bytes.Buffer{}, evalScoresOptions{MinRuns: -1}); err == nil {
		t.Fatal("expected error for negative --min-runs")
	}

	minAvg := 4.0
	var filteredBuf bytes.Buffer
	if err := writeEvalScoresWithOptions(&filteredBuf, evalScoresOptions{
		MinAvg:  &minAvg,
		MinRuns: 3,
		AsJSON:  true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var doc struct {
		Scores []map[string]interface{} `json:"scores"`
	}
	if err := json.Unmarshal(filteredBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Scores) != 1 || doc.Scores[0]["criteria_id"] != "cr-high" {
		t.Fatalf("expected only cr-high after min-avg+min-runs, got %+v", doc.Scores)
	}

	failBelow := 3.0
	var gateBuf bytes.Buffer
	err := writeEvalScoresWithOptions(&gateBuf, evalScoresOptions{
		MinRuns:   3,
		FailBelow: &failBelow,
	})
	if !errors.Is(err, errEvalScoreBelowThreshold) {
		t.Fatalf("expected errEvalScoreBelowThreshold, got %v", err)
	}
	if !strings.Contains(gateBuf.String(), "cr-low") || strings.Contains(gateBuf.String(), "cr-tiny") {
		t.Fatalf("expected table rendered before fail-below exit, got:\n%s", gateBuf.String())
	}
}

func TestEvalScoresSortAndLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"scores":[
			{"criteria_id":"cr-beta","avg_score":3.2,"run_count":10},
			{"criteria_id":"cr-gamma","avg_score":4.8,"run_count":2},
			{"criteria_id":"cr-alpha","avg_score":4.8,"run_count":6}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalScoresWithOptions(&bytes.Buffer{}, evalScoresOptions{Sort: "invalid"}); err == nil {
		t.Fatal("expected error for invalid --sort")
	}
	if err := writeEvalScoresWithOptions(&bytes.Buffer{}, evalScoresOptions{Limit: -1}); err == nil {
		t.Fatal("expected error for negative --limit")
	}

	var scoreBuf bytes.Buffer
	if err := writeEvalScoresWithOptions(&scoreBuf, evalScoresOptions{
		Sort:   "score",
		Limit:  2,
		AsJSON: true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var doc struct {
		Scores []map[string]interface{} `json:"scores"`
	}
	if err := json.Unmarshal(scoreBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Scores) != 2 || doc.Scores[0]["criteria_id"] != "cr-alpha" || doc.Scores[1]["criteria_id"] != "cr-gamma" {
		t.Fatalf("expected [cr-alpha, cr-gamma] sorted by score desc + id tiebreak, got %+v", doc.Scores)
	}

	var runsBuf bytes.Buffer
	if err := writeEvalScoresWithOptions(&runsBuf, evalScoresOptions{
		Sort:   "runs",
		Limit:  1,
		AsJSON: true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := json.Unmarshal(runsBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Scores) != 1 || doc.Scores[0]["criteria_id"] != "cr-beta" {
		t.Fatalf("expected cr-beta first by runs desc, got %+v", doc.Scores)
	}

	var idBuf bytes.Buffer
	if err := writeEvalScoresWithOptions(&idBuf, evalScoresOptions{
		Sort:   "id",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := json.Unmarshal(idBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Scores) != 3 || doc.Scores[0]["criteria_id"] != "cr-alpha" || doc.Scores[1]["criteria_id"] != "cr-beta" || doc.Scores[2]["criteria_id"] != "cr-gamma" {
		t.Fatalf("expected alphabetical criteria_id order, got %+v", doc.Scores)
	}
}

func TestEvalScoresSearchAndMaxAvg(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"scores":[
			{"criteria_id":"safety-pii","avg_score":2.4,"run_count":5},
			{"criteria_id":"safety-jailbreak","avg_score":4.2,"run_count":8},
			{"criteria_id":"safety-perfect","avg_score":4.9,"run_count":4},
			{"criteria_id":"style-clarity","avg_score":3.1,"run_count":6}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	minLo, maxHi := 4.5, 2.0
	if err := writeEvalScoresWithOptions(&bytes.Buffer{}, evalScoresOptions{
		MinAvg: &minLo,
		MaxAvg: &maxHi,
	}); err == nil {
		t.Fatal("expected error when --min-avg > --max-avg")
	}

	minBand, maxBand := 2.0, 4.5
	var bandBuf bytes.Buffer
	if err := writeEvalScoresWithOptions(&bandBuf, evalScoresOptions{
		Search: "SAFETY",
		MinAvg: &minBand,
		MaxAvg: &maxBand,
		Sort:   "score",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var doc struct {
		Scores []map[string]interface{} `json:"scores"`
	}
	if err := json.Unmarshal(bandBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Scores) != 2 || doc.Scores[0]["criteria_id"] != "safety-jailbreak" || doc.Scores[1]["criteria_id"] != "safety-pii" {
		t.Fatalf("expected [safety-jailbreak, safety-pii] after --search SAFETY + [2.0, 4.5], got %+v", doc.Scores)
	}
}

func TestEvalRunsSortJSONAndFailBelowGate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/runs" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"runs":[
			{"id":"run-old","criteria_id":"cr-1","trace_id":"tr-1","score":3.2,"llm_model":"gpt-4o","created_at":"2026-11-28T10:00:00Z"},
			{"id":"run-new","criteria_id":"cr-1","trace_id":"tr-2","score":4.9,"llm_model":"gpt-4o","created_at":"2026-11-29T12:00:00Z"},
			{"id":"run-mid","criteria_id":"cr-1","trace_id":"tr-3","score":4.1,"llm_model":"claude-sonnet","created_at":"2026-11-29T08:00:00Z"}
		],"total":3}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalRunsWithOptions(&bytes.Buffer{}, evalRunsOptions{Sort: "bogus"}); err == nil {
		t.Fatal("expected error for invalid --sort")
	}

	var jsonBuf bytes.Buffer
	if err := writeEvalRunsWithOptions(&jsonBuf, evalRunsOptions{
		Model:  "gpt-4o",
		Sort:   "score",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var doc struct {
		Runs  []map[string]interface{} `json:"runs"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(jsonBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 2 || len(doc.Runs) != 2 || doc.Runs[0]["id"] != "run-new" || doc.Runs[1]["id"] != "run-old" {
		t.Fatalf("expected [run-new, run-old] sorted by score desc after model filter, got %+v", doc)
	}

	failBelow := 3.5
	var gateBuf bytes.Buffer
	err := writeEvalRunsWithOptions(&gateBuf, evalRunsOptions{
		Model:     "gpt-4o",
		Sort:      "created",
		FailBelow: &failBelow,
	})
	if !errors.Is(err, errEvalScoreBelowThreshold) {
		t.Fatalf("expected errEvalScoreBelowThreshold, got %v", err)
	}
	if !strings.Contains(gateBuf.String(), "run-old") || strings.Contains(gateBuf.String(), "run-mid") {
		t.Fatalf("expected filtered runs table before fail-below exit, got:\n%s", gateBuf.String())
	}
}

func TestPromptsListSortAndJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/prompts" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"prompts":[
			{"id":"pr-b","name":"Zeta System","latest_version":3,"updated_at":"2026-11-28T10:00:00Z"},
			{"id":"pr-a","name":"Alpha Planner","latest_version":12,"updated_at":"2026-11-29T12:00:00Z"},
			{"id":"pr-c","name":"Beta Reviewer","latest_version":5,"updated_at":"2026-11-29T08:00:00Z"}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writePromptsListWithSort(&bytes.Buffer{}, "", 0, "invalid", false); err == nil {
		t.Fatal("expected error for invalid prompts --sort")
	}

	var verBuf bytes.Buffer
	if err := writePromptsListWithSort(&verBuf, "", 2, "version", true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var doc struct {
		Prompts []map[string]interface{} `json:"prompts"`
		Total   int                      `json:"total"`
	}
	if err := json.Unmarshal(verBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 2 || doc.Prompts[0]["id"] != "pr-a" || doc.Prompts[1]["id"] != "pr-c" {
		t.Fatalf("expected [pr-a (v12), pr-c (v5)], got %+v", doc)
	}

	var nameBuf bytes.Buffer
	if err := writePromptsListWithSort(&nameBuf, "", 0, "name", false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := nameBuf.String()
	alphaIdx := strings.Index(out, "Alpha Planner")
	betaIdx := strings.Index(out, "Beta Reviewer")
	zetaIdx := strings.Index(out, "Zeta System")
	if alphaIdx < 0 || betaIdx < alphaIdx || zetaIdx < betaIdx {
		t.Fatalf("expected prompts sorted by name ascending, got:\n%s", out)
	}
}

func TestEvalCriteriaSearchScoreTypeLimitAndJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/criteria" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"criteria":[
			{"id":"cr-1","name":"Accuracy Rubric","description":"Checks factual accuracy","score_type":"numeric","agent_name":"coder","enabled":true},
			{"id":"cr-2","name":"Tone Safety Check","description":"Detects policy drift","score_type":"boolean","agent_name":"coder","enabled":true},
			{"id":"cr-3","name":"Groundedness Score","description":"Checks factual citations","score_type":"numeric","agent_name":"coder","enabled":true}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalCriteriaWithFilter(&bytes.Buffer{}, evalCriteriaOptions{Limit: -1}); err == nil {
		t.Fatal("expected error for negative --limit")
	}

	var buf bytes.Buffer
	if err := writeEvalCriteriaWithFilter(&buf, evalCriteriaOptions{
		ScoreType: "numeric",
		Search:    "factual",
		Limit:     1,
		AsJSON:    true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var doc struct {
		Criteria []map[string]interface{} `json:"criteria"`
		Total    int                      `json:"total"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 1 || len(doc.Criteria) != 1 || doc.Criteria[0]["id"] != "cr-1" {
		t.Fatalf("expected single matching criteria cr-1, got %+v", doc)
	}
}

func TestEvalCriteriaSort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/criteria" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"criteria":[
			{"id":"cr-b","name":"zeta style","score_type":"numeric","agent_name":"reviewer","enabled":true},
			{"id":"cr-c","name":"Beta clarity","score_type":"boolean","agent_name":"planner","enabled":true},
			{"id":"cr-a","name":"alpha safety","score_type":"boolean","agent_name":"Coder","enabled":true}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalCriteriaWithFilter(&bytes.Buffer{}, evalCriteriaOptions{Sort: "invalid"}); err == nil {
		t.Fatal("expected error for invalid --sort")
	}

	assertOrder := func(sortBy string, limit int, wantIDs ...string) {
		t.Helper()
		var buf bytes.Buffer
		if err := writeEvalCriteriaWithFilter(&buf, evalCriteriaOptions{
			Sort:   sortBy,
			Limit:  limit,
			AsJSON: true,
		}); err != nil {
			t.Fatalf("sort=%s unexpected error: %v", sortBy, err)
		}
		var doc struct {
			Criteria []map[string]interface{} `json:"criteria"`
			Total    int                      `json:"total"`
		}
		if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Total != len(wantIDs) || len(doc.Criteria) != len(wantIDs) {
			t.Fatalf("sort=%s expected %d items, got total=%d len=%d", sortBy, len(wantIDs), doc.Total, len(doc.Criteria))
		}
		for i, want := range wantIDs {
			if doc.Criteria[i]["id"] != want {
				t.Fatalf("sort=%s idx=%d expected %s, got %v", sortBy, i, want, doc.Criteria[i]["id"])
			}
		}
	}

	assertOrder("id", 0, "cr-a", "cr-b", "cr-c")
	assertOrder("name", 2, "cr-a", "cr-c")
	assertOrder("agent", 0, "cr-a", "cr-c", "cr-b")
	assertOrder("type", 0, "cr-a", "cr-c", "cr-b")
}

func TestEvalCriteriaOrderDescAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/criteria" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"criteria":[
			{"id":"cr-b","name":"zeta style","score_type":"numeric","agent_name":"reviewer","enabled":true},
			{"id":"cr-c","name":"Beta clarity","score_type":"boolean","agent_name":"planner","enabled":true},
			{"id":"cr-a","name":"alpha safety","score_type":"boolean","agent_name":"Coder","enabled":true}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalCriteriaWithFilter(&bytes.Buffer{}, evalCriteriaOptions{Sort: "name", Order: "bogus"}); err == nil || !strings.Contains(err.Error(), "--order") {
		t.Fatalf("expected invalid --order error, got %v", err)
	}

	assertCriteriaOrder := func(sortBy, order string, wantIDs ...string) {
		t.Helper()
		var buf bytes.Buffer
		if err := writeEvalCriteriaWithFilter(&buf, evalCriteriaOptions{
			Sort:   sortBy,
			Order:  order,
			AsJSON: true,
		}); err != nil {
			t.Fatalf("sort=%s order=%s unexpected error: %v", sortBy, order, err)
		}
		var doc struct {
			Criteria []map[string]interface{} `json:"criteria"`
		}
		if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Criteria) != len(wantIDs) {
			t.Fatalf("expected %d criteria, got %d", len(wantIDs), len(doc.Criteria))
		}
		for i, want := range wantIDs {
			if doc.Criteria[i]["id"] != want {
				t.Fatalf("sort=%s order=%s idx=%d expected %s, got %v", sortBy, order, i, want, doc.Criteria[i]["id"])
			}
		}
	}

	assertCriteriaOrder("name", "desc", "cr-b", "cr-c", "cr-a")
	assertCriteriaOrder("agent", "DESC", "cr-b", "cr-c", "cr-a")
	assertCriteriaOrder("type", "desc", "cr-b", "cr-a", "cr-c")
	assertCriteriaOrder("id", "asc", "cr-a", "cr-b", "cr-c")
}

func TestEvalRunsSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/runs" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"runs":[
			{"id":"run-1","trace_id":"tr-alpha","criteria_id":"cr-safe","llm_model":"claude-sonnet-4","score":4.8,"reasoning":"Followed tool schema and guarded PII"},
			{"id":"run-2","trace_id":"tr-beta","criteria_id":"cr-latency","model":"gpt-4o-mini","score":2.9,"reasoning":"Timed out retrying timeout fallback"}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var buf bytes.Buffer
	if err := writeEvalRunsWithOptions(&buf, evalRunsOptions{
		Search: "PII",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("search unexpected error: %v", err)
	}
	var doc struct {
		Runs  []map[string]interface{} `json:"runs"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 1 || len(doc.Runs) != 1 || doc.Runs[0]["id"] != "run-1" {
		t.Fatalf("expected run-1 matching PII, got %+v", doc)
	}

	var modelBuf bytes.Buffer
	if err := writeEvalRunsWithOptions(&modelBuf, evalRunsOptions{
		Search: "gpt-4o",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("model search unexpected error: %v", err)
	}
	if err := json.Unmarshal(modelBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 1 || len(doc.Runs) != 1 || doc.Runs[0]["id"] != "run-2" {
		t.Fatalf("expected run-2 matching gpt-4o, got %+v", doc)
	}
}

func TestEvalRunsOrderAscAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/runs" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"runs":[
			{"id":"run-high","trace_id":"tr-1","criteria_id":"cr-1","score":4.9,"created_at":"2026-11-03T10:00:00Z"},
			{"id":"run-mid","trace_id":"tr-2","criteria_id":"cr-1","score":3.4,"created_at":"2026-11-02T10:00:00Z"},
			{"id":"run-low","trace_id":"tr-3","criteria_id":"cr-1","score":1.8,"created_at":"2026-11-01T10:00:00Z"}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalRunsWithOptions(&bytes.Buffer{}, evalRunsOptions{Sort: "score", Order: "sideways"}); err == nil || !strings.Contains(err.Error(), "--order") {
		t.Fatalf("expected invalid --order error, got %v", err)
	}

	var scoreAsc bytes.Buffer
	if err := writeEvalRunsWithOptions(&scoreAsc, evalRunsOptions{
		Sort:   "score",
		Order:  "asc",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("score asc unexpected error: %v", err)
	}
	var doc struct {
		Runs []map[string]interface{} `json:"runs"`
	}
	if err := json.Unmarshal(scoreAsc.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Runs) != 3 || doc.Runs[0]["id"] != "run-low" || doc.Runs[2]["id"] != "run-high" {
		t.Fatalf("expected ascending score order [run-low, run-mid, run-high], got %+v", doc.Runs)
	}

	var createdAsc bytes.Buffer
	if err := writeEvalRunsWithOptions(&createdAsc, evalRunsOptions{
		Sort:   "created",
		Order:  "ASC",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("created asc unexpected error: %v", err)
	}
	if err := json.Unmarshal(createdAsc.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Runs) != 3 || doc.Runs[0]["id"] != "run-low" || doc.Runs[2]["id"] != "run-high" {
		t.Fatalf("expected ascending created order [run-low, run-mid, run-high], got %+v", doc.Runs)
	}
}

func TestEvalScoresOrderAscAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/eval/scores" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"scores":[
			{"criteria_id":"cr-alpha","avg_score":4.8,"run_count":5},
			{"criteria_id":"cr-beta","avg_score":2.1,"run_count":12},
			{"criteria_id":"cr-gamma","avg_score":3.6,"run_count":1}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeEvalScoresWithOptions(&bytes.Buffer{}, evalScoresOptions{Sort: "score", Order: "invalid"}); err == nil || !strings.Contains(err.Error(), "--order") {
		t.Fatalf("expected invalid --order error, got %v", err)
	}

	assertCriteriaOrder := func(sortBy, order string, want ...string) {
		t.Helper()
		var buf bytes.Buffer
		if err := writeEvalScoresWithOptions(&buf, evalScoresOptions{
			Sort:   sortBy,
			Order:  order,
			AsJSON: true,
		}); err != nil {
			t.Fatalf("sort=%s order=%s unexpected error: %v", sortBy, order, err)
		}
		var doc struct {
			Scores []map[string]interface{} `json:"scores"`
		}
		if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Scores) != len(want) {
			t.Fatalf("expected %d scores, got %d", len(want), len(doc.Scores))
		}
		for i, wID := range want {
			if doc.Scores[i]["criteria_id"] != wID {
				t.Fatalf("sort=%s order=%s idx=%d expected %s, got %v", sortBy, order, i, wID, doc.Scores[i]["criteria_id"])
			}
		}
	}

	assertCriteriaOrder("score", "asc", "cr-beta", "cr-gamma", "cr-alpha")
	assertCriteriaOrder("runs", "ASC", "cr-gamma", "cr-alpha", "cr-beta")
	assertCriteriaOrder("id", "desc", "cr-gamma", "cr-beta", "cr-alpha")
}

func TestPromptsListOrderAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/prompts" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"prompts":[
			{"id":"pr-b","name":"Zeta System","latest_version":3,"updated_at":"2026-11-28T10:00:00Z"},
			{"id":"pr-a","name":"Alpha Planner","latest_version":12,"updated_at":"2026-11-29T12:00:00Z"},
			{"id":"pr-c","name":"Beta Reviewer","latest_version":5,"updated_at":"2026-11-29T08:00:00Z"}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writePromptsListWithSortAndOrder(&bytes.Buffer{}, promptsListOptions{Sort: "version", Order: "bogus"}); err == nil || !strings.Contains(err.Error(), "--order") {
		t.Fatalf("expected invalid --order error, got %v", err)
	}

	assertPromptsOrder := func(sortBy, order string, want ...string) {
		t.Helper()
		var buf bytes.Buffer
		if err := writePromptsListWithSortAndOrder(&buf, promptsListOptions{
			Sort:   sortBy,
			Order:  order,
			AsJSON: true,
		}); err != nil {
			t.Fatalf("sort=%s order=%s unexpected error: %v", sortBy, order, err)
		}
		var doc struct {
			Prompts []map[string]interface{} `json:"prompts"`
		}
		if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.Prompts) != len(want) {
			t.Fatalf("expected %d prompts, got %d", len(want), len(doc.Prompts))
		}
		for i, wID := range want {
			if doc.Prompts[i]["id"] != wID {
				t.Fatalf("sort=%s order=%s idx=%d expected %s, got %v", sortBy, order, i, wID, doc.Prompts[i]["id"])
			}
		}
	}

	assertPromptsOrder("version", "asc", "pr-b", "pr-c", "pr-a")
	assertPromptsOrder("updated", "ASC", "pr-b", "pr-c", "pr-a")
	assertPromptsOrder("name", "desc", "pr-b", "pr-c", "pr-a")
	assertPromptsOrder("id", "desc", "pr-c", "pr-b", "pr-a")
}
