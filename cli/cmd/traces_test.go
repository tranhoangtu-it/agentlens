package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupTestConfig(t *testing.T, serverURL string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfgDir := filepath.Join(home, ".agentlens")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(Config{Endpoint: serverURL, APIKey: "test-key"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTracesCriticalPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/traces/trace-123/critical-path" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		if got := r.Header.Get("X-API-Key"); got != "test-key" {
			t.Fatalf("missing X-API-Key header, got %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total_duration_ms": 1450,
			"total_cost_usd": 0.0025,
			"critical_path": [
				{
					"span_id": "sp-1",
					"name": "planner.step",
					"type": "llm_call",
					"self_ms": 1200,
					"pct_of_trace": 82.76,
					"cost_usd": 0.0025
				}
			]
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var tableBuf bytes.Buffer
	if err := writeCriticalPath(&tableBuf, "trace-123", false); err != nil {
		t.Fatal(err)
	}
	out := tableBuf.String()
	for _, want := range []string{"Total Duration : 1450ms", "planner.step", "82.76%"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in critical-path table:\n%s", want, out)
		}
	}

	var jsonBuf bytes.Buffer
	if err := writeCriticalPath(&jsonBuf, "trace-123", true); err != nil {
		t.Fatal(err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(jsonBuf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid json output: %v\n%s", err, jsonBuf.String())
	}
}

func TestTracesExportOTLP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/traces/trace-xyz/export/otlp" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"resourceSpans":[{"scopeSpans":[]}]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var stdoutBuf bytes.Buffer
	if err := writeTraceExport(&stdoutBuf, "trace-xyz", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdoutBuf.String(), `"resourceSpans"`) {
		t.Fatalf("unexpected stdout OTLP output:\n%s", stdoutBuf.String())
	}

	outFile := filepath.Join(t.TempDir(), "trace.otlp.json")
	var msgBuf bytes.Buffer
	if err := writeTraceExport(&msgBuf, "trace-xyz", outFile); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]interface{}
	if err := json.Unmarshal(written, &doc); err != nil {
		t.Fatalf("invalid OTLP file JSON: %v", err)
	}
}

func TestTracesShowFilterAndColumns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/traces/tr-show" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"trace_id": "tr-show",
			"agent_name": "planner",
			"status": "completed",
			"started_at": "2026-11-29T04:00:00Z",
			"duration_ms": 950,
			"total_cost_usd": 0.0042,
			"total_tokens": 310,
			"spans": [
				{
					"span_id": "sp-1",
					"name": "gpt-call",
					"type": "llm_call",
					"status": "ok",
					"start_ms": 100,
					"end_ms": 800,
					"cost_usd": 0.0042
				},
				{
					"span_id": "sp-2",
					"name": "web-search",
					"type": "tool_call",
					"status": "ok",
					"duration_ms": 150
				}
			]
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var allBuf bytes.Buffer
	if err := writeTraceShow(&allBuf, "tr-show", "", false); err != nil {
		t.Fatal(err)
	}
	allOut := allBuf.String()
	for _, want := range []string{"Cost      : $0.0042", "Tokens    : 310", "TYPE", "COST", "llm_call", "tool_call", "700ms", "$0.0042"} {
		if !strings.Contains(allOut, want) {
			t.Fatalf("missing %q in traces show output:\n%s", want, allOut)
		}
	}

	var filteredBuf bytes.Buffer
	if err := writeTraceShow(&filteredBuf, "tr-show", "llm_call", false); err != nil {
		t.Fatal(err)
	}
	filteredOut := filteredBuf.String()
	if !strings.Contains(filteredOut, "gpt-call") || strings.Contains(filteredOut, "web-search") {
		t.Fatalf("unexpected --type=llm_call filtered output:\n%s", filteredOut)
	}
}

func TestTracesDiffFormattedAndJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/traces/compare" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		if r.URL.Query().Get("left") != "tr-left" || r.URL.Query().Get("right") != "tr-right" {
			t.Fatalf("unexpected query params: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"left": {"id": "tr-left"},
			"right": {"id": "tr-right"},
			"diff": {
				"matched": [
					{
						"left_span_id": "sp-l1",
						"right_span_id": "sp-r1",
						"status": "identical",
						"duration_delta_ms": 0,
						"cost_delta_usd": 0
					},
					{
						"left_span_id": "sp-l2",
						"right_span_id": "sp-r2",
						"status": "changed",
						"duration_delta_ms": 120,
						"cost_delta_usd": -0.0015
					}
				],
				"left_only": ["sp-l3"],
				"right_only": ["sp-r3", "sp-r4"]
			}
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var tableBuf bytes.Buffer
	if err := writeTracesDiff(&tableBuf, "tr-left", "tr-right", false); err != nil {
		t.Fatal(err)
	}
	out := tableBuf.String()
	for _, want := range []string{
		"Matched     : 2 (1 identical, 1 changed)",
		"Left Only   : 1",
		"Right Only  : 2",
		"DURATION DELTA",
		"+120ms",
		"-$0.0015",
		"Left-only spans  : sp-l3",
		"Right-only spans : sp-r3, sp-r4",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in traces diff output:\n%s", want, out)
		}
	}

	var jsonBuf bytes.Buffer
	if err := writeTracesDiff(&jsonBuf, "tr-left", "tr-right", true); err != nil {
		t.Fatal(err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(jsonBuf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid json output: %v\n%s", err, jsonBuf.String())
	}
}

func TestTracesListFiltersAndServerEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/traces" {
			t.Fatalf("unexpected path %q", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("q") != "planner" || q.Get("from_date") != "2026-11-01" || q.Get("sort") != "total_cost_usd" || q.Get("order") != "desc" {
			t.Fatalf("unexpected query parameters: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"traces": [
				{
					"id": "tr-1",
					"agent_name": "planner-bot",
					"status": "completed",
					"created_at": "2026-11-29T04:00:00Z",
					"duration_ms": 820,
					"total_cost_usd": 0.0135
				}
			],
			"total": 4
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var buf bytes.Buffer
	err := writeTracesList(&buf, tracesListOptions{
		Query:    "planner",
		FromDate: "2026-11-01",
		Sort:     "total_cost_usd",
		Order:    "desc",
		Limit:    10,
	})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"COST", "tr-1", "planner-bot", "820ms", "$0.0135", "Showing 1 of 4 trace(s)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in traces list output:\n%s", want, out)
		}
	}
}

func TestTracesListCostAndOffsetFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("min_cost") != "0.01" || q.Get("max_cost") != "1.5" || q.Get("offset") != "5" {
			t.Fatalf("unexpected query params: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"traces":[],"total":0}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	neg := -0.1
	posHigh := 2.0
	posLow := 0.5
	if err := writeTracesList(&bytes.Buffer{}, tracesListOptions{MinCost: &neg}); err == nil {
		t.Fatal("expected error for negative --min-cost")
	}
	if err := writeTracesList(&bytes.Buffer{}, tracesListOptions{MinCost: &posHigh, MaxCost: &posLow}); err == nil {
		t.Fatal("expected error when --min-cost > --max-cost")
	}
	if err := writeTracesList(&bytes.Buffer{}, tracesListOptions{Offset: -1}); err == nil {
		t.Fatal("expected error for negative --offset")
	}

	minC, maxC := 0.01, 1.5
	var out bytes.Buffer
	if err := writeTracesList(&out, tracesListOptions{MinCost: &minC, MaxCost: &maxC, Offset: 5}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "No traces found.") {
		t.Fatalf("unexpected empty traces output: %q", out.String())
	}
}

func TestTraceShowSpanFiltersAndDiffOptions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/traces/tr-show-2":
			_, _ = w.Write([]byte(`{
				"trace_id": "tr-show-2",
				"agent_name": "planner",
				"status": "error",
				"spans": [
					{"span_id": "s1", "name": "gpt-plan", "type": "llm_call", "status": "ok", "duration_ms": 100},
					{"span_id": "s2", "name": "sql-query", "type": "tool_call", "status": "error", "duration_ms": 250},
					{"span_id": "s3", "name": "web-fetch", "type": "tool_call", "status": "ok", "duration_ms": 90}
				]
			}`))
		case "/api/traces/compare":
			_, _ = w.Write([]byte(`{
				"left": {"id": "a"},
				"right": {"id": "b"},
				"diff": {
					"matched": [
						{"left_span_id": "s1", "right_span_id": "s1", "status": "identical", "duration_delta_ms": 0, "cost_delta_usd": 0},
						{"left_span_id": "s2", "right_span_id": "s2", "status": "changed", "duration_delta_ms": 40, "cost_delta_usd": 0.001}
					],
					"left_only": [],
					"right_only": []
				}
			}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var showJSONBuf bytes.Buffer
	if err := writeTraceShowWithOptions(&showJSONBuf, "tr-show-2", "tool_call", "ERROR", "SQL", true); err != nil {
		t.Fatal(err)
	}
	var traceDoc struct {
		Spans []map[string]interface{} `json:"spans"`
	}
	if err := json.Unmarshal(showJSONBuf.Bytes(), &traceDoc); err != nil {
		t.Fatal(err)
	}
	if len(traceDoc.Spans) != 1 || traceDoc.Spans[0]["span_id"] != "s2" {
		t.Fatalf("unexpected filtered show JSON spans: %+v", traceDoc.Spans)
	}

	var diffTable bytes.Buffer
	err := writeTracesDiffWithOptions(&diffTable, "a", "b", true, true, false)
	if !errors.Is(err, errTraceDiffDetected) {
		t.Fatalf("expected errTraceDiffDetected, got %v", err)
	}
	if strings.Contains(diffTable.String(), "s1") || !strings.Contains(diffTable.String(), "s2") {
		t.Fatalf("expected --only-changed to keep s2 and omit s1, got:\n%s", diffTable.String())
	}

	var diffJSONBuf bytes.Buffer
	err = writeTracesDiffWithOptions(&diffJSONBuf, "a", "b", true, true, true)
	if !errors.Is(err, errTraceDiffDetected) {
		t.Fatalf("expected errTraceDiffDetected in json mode, got %v", err)
	}
	var diffDoc comparePayload
	if err := json.Unmarshal(diffJSONBuf.Bytes(), &diffDoc); err != nil {
		t.Fatal(err)
	}
	if diffDoc.Diff == nil || len(diffDoc.Diff.Matched) != 1 || diffDoc.Diff.Matched[0].LeftSpanID != "s2" {
		t.Fatalf("unexpected filtered diff JSON: %+v", diffDoc.Diff)
	}
}

func TestTracesListOnlyErrorsAndDurationFilters(t *testing.T) {
	negDur := -5.0
	hiDur := 500.0
	loDur := 100.0
	if err := writeTracesList(&bytes.Buffer{}, tracesListOptions{OnlyErrors: true, Status: "completed"}); err == nil {
		t.Fatal("expected error combining --only-errors with --status completed")
	}
	if err := writeTracesList(&bytes.Buffer{}, tracesListOptions{MinDuration: &negDur}); err == nil {
		t.Fatal("expected error for negative --min-duration")
	}
	if err := writeTracesList(&bytes.Buffer{}, tracesListOptions{MaxDuration: &negDur}); err == nil {
		t.Fatal("expected error for negative --max-duration")
	}
	if err := writeTracesList(&bytes.Buffer{}, tracesListOptions{MinDuration: &hiDur, MaxDuration: &loDur}); err == nil {
		t.Fatal("expected error when --min-duration > --max-duration")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("status") != "error" || q.Get("min_duration") != "150" || q.Get("max_duration") != "600" {
			t.Fatalf("unexpected query params: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"traces": [
				{"trace_id": "tr-fast", "agent_name": "a1", "status": "error", "duration_ms": 80},
				{"trace_id": "tr-mid", "agent_name": "a2", "status": "error", "duration_ms": 320},
				{"trace_id": "tr-slow", "agent_name": "a3", "status": "error", "duration_ms": 950}
			]
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	minD, maxD := 150.0, 600.0
	var tableBuf bytes.Buffer
	if err := writeTracesList(&tableBuf, tracesListOptions{
		OnlyErrors:  true,
		MinDuration: &minD,
		MaxDuration: &maxD,
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tableBuf.String(), "tr-mid") || strings.Contains(tableBuf.String(), "tr-fast") || strings.Contains(tableBuf.String(), "tr-slow") {
		t.Fatalf("unexpected filtered traces table:\n%s", tableBuf.String())
	}

	var jsonBuf bytes.Buffer
	if err := writeTracesList(&jsonBuf, tracesListOptions{
		Status:      "error",
		OnlyErrors:  true,
		MinDuration: &minD,
		MaxDuration: &maxD,
		AsJSON:      true,
	}); err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Traces []map[string]interface{} `json:"traces"`
	}
	if err := json.Unmarshal(jsonBuf.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Traces) != 1 || parsed.Traces[0]["trace_id"] != "tr-mid" {
		t.Fatalf("unexpected filtered traces JSON: %+v", parsed.Traces)
	}
}
