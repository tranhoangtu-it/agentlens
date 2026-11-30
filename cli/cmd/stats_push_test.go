package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatsAndPushFileOTLPCommands(t *testing.T) {
	var seenPaths []string
	var otlpHits int
	var traceHits int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPaths = append(seenPaths, r.Method+" "+r.URL.String())
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/traces"):
			_, _ = w.Write([]byte(`{
				"total": 4,
				"traces": [
					{"id":"t1","agent_name":"planner","status":"completed","duration_ms":100,"total_cost_usd":0.10},
					{"id":"t2","agent_name":"planner","status":"error","duration_ms":200,"total_cost_usd":0.20},
					{"id":"t3","agent_name":"coder","status":"completed","duration_ms":400,"total_cost_usd":0.30},
					{"id":"t4","agent_name":"coder","status":"completed","duration_ms":1000,"total_cost_usd":0.40}
				]
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/traces":
			traceHits++
			_, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"trace_id":"t-jsonl","status":"completed"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/otel/v1/traces":
			otlpHits++
			_, _ = io.ReadAll(r.Body)
			_, _ = w.Write([]byte(`{"status":"ok","traces_received":2}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	setupTestConfig(t, srv.URL)

	var statsJSONBuf bytes.Buffer
	if err := writeTraceStats(&statsJSONBuf, "", "", 50, true); err != nil {
		t.Fatalf("writeTraceStats JSON failed: %v", err)
	}
	var report TraceStatsReport
	if err := json.Unmarshal(statsJSONBuf.Bytes(), &report); err != nil {
		t.Fatalf("invalid stats JSON: %v", err)
	}
	if report.TotalFetched != 4 || report.Completed != 3 || report.Error != 1 || report.ErrorRatePct != 25 {
		t.Fatalf("unexpected stats counts: %+v", report)
	}
	if report.P50DurationMs != 200 || report.P95DurationMs != 1000 || len(report.Agents) != 2 {
		t.Fatalf("unexpected latency/agent rollups: %+v", report)
	}

	var statsHumanBuf bytes.Buffer
	if err := writeTraceStats(&statsHumanBuf, "", "", 50, false); err != nil {
		t.Fatalf("writeTraceStats human failed: %v", err)
	}
	if !strings.Contains(statsHumanBuf.String(), "P95=1000ms") || !strings.Contains(statsHumanBuf.String(), "planner") {
		t.Fatalf("unexpected human stats output:\n%s", statsHumanBuf.String())
	}

	tmpDir := t.TempDir()
	jsonlFile := filepath.Join(tmpDir, "batch.jsonl")
	if err := os.WriteFile(jsonlFile, []byte("{\"trace_id\":\"a\"}\n\n{\"trace_id\":\"b\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var pushBatchOut bytes.Buffer
	if err := runPushWithStreams(&pushBatchOut, strings.NewReader(""), true, jsonlFile, false, false); err != nil {
		t.Fatalf("push --file batch.jsonl failed: %v", err)
	}
	if traceHits != 2 || !strings.Contains(pushBatchOut.String(), "Pushed 2 traces") {
		t.Fatalf("unexpected batch push result: hits=%d out=%q", traceHits, pushBatchOut.String())
	}

	otlpFile := filepath.Join(tmpDir, "otlp.json")
	if err := os.WriteFile(otlpFile, []byte(`{"resourceSpans":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var pushOTLPOut bytes.Buffer
	if err := runPushWithStreams(&pushOTLPOut, strings.NewReader(""), true, otlpFile, true, false); err != nil {
		t.Fatalf("push --file --otlp failed: %v", err)
	}
	if otlpHits != 1 || !strings.Contains(pushOTLPOut.String(), "traces_received=2") {
		t.Fatalf("unexpected OTLP push result: hits=%d out=%q", otlpHits, pushOTLPOut.String())
	}
	if len(seenPaths) != 5 {
		t.Fatalf("expected 5 HTTP calls, got %d (%v)", len(seenPaths), seenPaths)
	}
}

func TestTraceStatsDateBoundsQueryParams(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("from_date") != "2026-11-01T00:00:00Z" || q.Get("to_date") != "2026-11-29T23:59:59Z" || q.Get("agent_name") != "planner" {
			t.Fatalf("unexpected stats query params: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"traces":[{"id":"t1","agent_name":"planner","status":"completed","duration_ms":150,"total_cost_usd":0.02}],"total":1}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var buf bytes.Buffer
	err := writeTraceStatsWithOptions(&buf, traceStatsOptions{
		Agent:    "planner",
		FromDate: "2026-11-01T00:00:00Z",
		ToDate:   "2026-11-29T23:59:59Z",
		Limit:    25,
		AsJSON:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"total_matching": 1`) {
		t.Fatalf("unexpected JSON stats output:\n%s", buf.String())
	}
}

func TestPushDryRunOfflineValidation(t *testing.T) {
	setupTestConfig(t, "http://127.0.0.1:1")

	var singleOut bytes.Buffer
	if err := runPushWithOptions(&singleOut, strings.NewReader(`{"trace_id":"t1","spans":[]}`), false, "", false, true, true); err != nil {
		t.Fatalf("single dry-run failed: %v", err)
	}
	var singleDoc map[string]interface{}
	if err := json.Unmarshal(singleOut.Bytes(), &singleDoc); err != nil {
		t.Fatal(err)
	}
	if singleDoc["dry_run"] != true || singleDoc["valid"] != true || singleDoc["mode"] != "single" || singleDoc["count"] != float64(1) {
		t.Fatalf("unexpected single dry-run output: %+v", singleDoc)
	}

	var batchOut bytes.Buffer
	if err := runPushWithOptions(&batchOut, strings.NewReader("{\"trace_id\":\"a\"}\n{\"trace_id\":\"b\"}\n"), false, "", false, false, true); err != nil {
		t.Fatalf("jsonl dry-run failed: %v", err)
	}
	if !strings.Contains(batchOut.String(), "Validated 2 trace payload(s) (jsonl, dry-run).") {
		t.Fatalf("unexpected jsonl dry-run text: %q", batchOut.String())
	}

	var otlpOut bytes.Buffer
	if err := runPushWithOptions(&otlpOut, strings.NewReader(`{"resourceSpans":[]}`), false, "", true, true, true); err != nil {
		t.Fatalf("otlp dry-run failed: %v", err)
	}
	if !strings.Contains(otlpOut.String(), `"mode": "otlp"`) {
		t.Fatalf("unexpected otlp dry-run JSON: %q", otlpOut.String())
	}

	var badOut bytes.Buffer
	if err := runPushWithOptions(&badOut, strings.NewReader(`{not json`), false, "", false, true, true); err == nil {
		t.Fatal("expected invalid JSON error during --dry-run")
	}
}

func TestTraceStatsP99AndSLOThresholds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total": 4,
			"traces": [
				{"id":"t1","agent_name":"planner","status":"completed","duration_ms":100,"total_cost_usd":0.10},
				{"id":"t2","agent_name":"planner","status":"error","duration_ms":200,"total_cost_usd":0.20},
				{"id":"t3","agent_name":"coder","status":"completed","duration_ms":400,"total_cost_usd":0.30},
				{"id":"t4","agent_name":"coder","status":"completed","duration_ms":1000,"total_cost_usd":0.40}
			]
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	// Invalid thresholds rejected offline before contacting server.
	badRate := 105.0
	var dummy bytes.Buffer
	if err := writeTraceStatsWithOptions(&dummy, traceStatsOptions{Limit: 10, MaxErrorRate: &badRate}); err == nil {
		t.Fatal("expected invalid --max-error-rate error")
	}
	badP95 := 0.0
	if err := writeTraceStatsWithOptions(&dummy, traceStatsOptions{Limit: 10, MaxP95Ms: &badP95}); err == nil {
		t.Fatal("expected invalid --max-p95-ms error")
	}

	// Passing SLO thresholds report P99 and return nil.
	maxErrPass := 25.0
	maxP95Pass := 1000.0
	maxCostPass := 1.0
	var passBuf bytes.Buffer
	if err := writeTraceStatsWithOptions(&passBuf, traceStatsOptions{
		Limit:        50,
		MaxErrorRate: &maxErrPass,
		MaxP95Ms:     &maxP95Pass,
		MaxCost:      &maxCostPass,
	}); err != nil {
		t.Fatalf("expected SLOs to pass, got %v", err)
	}
	if !strings.Contains(passBuf.String(), "P99=1000ms") {
		t.Fatalf("expected P99=1000ms in output:\n%s", passBuf.String())
	}

	// Breaching SLO thresholds still prints JSON output and returns error.
	maxErrFail := 10.0
	maxCostFail := 0.50
	var failJSON bytes.Buffer
	err := writeTraceStatsWithOptions(&failJSON, traceStatsOptions{
		Limit:        50,
		AsJSON:       true,
		MaxErrorRate: &maxErrFail,
		MaxCost:      &maxCostFail,
	})
	if err == nil || !strings.Contains(err.Error(), "error rate") || !strings.Contains(err.Error(), "total cost") {
		t.Fatalf("expected threshold breach error, got %v", err)
	}
	if !strings.Contains(failJSON.String(), `"p99_duration_ms": 1000`) {
		t.Fatalf("expected p99_duration_ms in JSON output:\n%s", failJSON.String())
	}
}

func TestTraceStatsAgentSortAndOnlyErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total": 3,
			"traces": [
				{"id":"t1","agent_name":"planner","status":"error","duration_ms":100,"total_cost_usd":0.10},
				{"id":"t2","agent_name":"planner","status":"completed","duration_ms":100,"total_cost_usd":0.10},
				{"id":"t3","agent_name":"coder","status":"completed","duration_ms":900,"total_cost_usd":0.85}
			]
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeTraceStatsWithOptions(&bytes.Buffer{}, traceStatsOptions{Limit: 10, Sort: "invalid"}); err == nil {
		t.Fatal("expected invalid --sort error")
	}

	var costJSON bytes.Buffer
	if err := writeTraceStatsWithOptions(&costJSON, traceStatsOptions{Limit: 50, Sort: "cost", AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var rep TraceStatsReport
	if err := json.Unmarshal(costJSON.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Agents) != 2 || rep.Agents[0].AgentName != "coder" {
		t.Fatalf("expected coder first when sorted by cost, got %+v", rep.Agents)
	}

	var errOnlyJSON bytes.Buffer
	if err := writeTraceStatsWithOptions(&errOnlyJSON, traceStatsOptions{Limit: 50, Sort: "duration", OnlyErrors: true, AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var errRep TraceStatsReport
	if err := json.Unmarshal(errOnlyJSON.Bytes(), &errRep); err != nil {
		t.Fatal(err)
	}
	if len(errRep.Agents) != 1 || errRep.Agents[0].AgentName != "planner" {
		t.Fatalf("expected only planner with --only-errors, got %+v", errRep.Agents)
	}

	if err := writeTraceStatsWithOptions(&bytes.Buffer{}, traceStatsOptions{Limit: 10, Order: "sideways"}); err == nil {
		t.Fatal("expected invalid --order error")
	}

	var costAscJSON bytes.Buffer
	if err := writeTraceStatsWithOptions(&costAscJSON, traceStatsOptions{Limit: 50, Sort: "cost", Order: "asc", AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var costAscRep TraceStatsReport
	if err := json.Unmarshal(costAscJSON.Bytes(), &costAscRep); err != nil {
		t.Fatal(err)
	}
	if len(costAscRep.Agents) != 2 || costAscRep.Agents[0].AgentName != "planner" {
		t.Fatalf("expected planner first for --sort cost --order asc, got %+v", costAscRep.Agents)
	}

	var nameDescJSON bytes.Buffer
	if err := writeTraceStatsWithOptions(&nameDescJSON, traceStatsOptions{Limit: 50, Sort: "name", Order: "desc", AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var nameDescRep TraceStatsReport
	if err := json.Unmarshal(nameDescJSON.Bytes(), &nameDescRep); err != nil {
		t.Fatal(err)
	}
	if len(nameDescRep.Agents) != 2 || nameDescRep.Agents[0].AgentName != "planner" {
		t.Fatalf("expected planner first for --sort name --order desc, got %+v", nameDescRep.Agents)
	}
}
