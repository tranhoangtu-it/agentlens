package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplayCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			t.Fatalf("missing X-API-Key")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/traces/tr-1/replay-sessions":
			_, _ = w.Write([]byte(`{"sessions":[{"id":"rs-1","trace_id":"tr-1","name":"Try warmer prompt","created_at":"2026-11-29T00:00:00Z"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/replay-sessions/rs-1":
			_, _ = w.Write([]byte(`{"id":"rs-1","trace_id":"tr-1","name":"Try warmer prompt","modifications":{"sp-1":{"input":"override"}},"notes":"check latency","created_at":"2026-11-29T00:00:00Z"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/replay-sessions":
			var req struct {
				TraceID       string                 `json:"trace_id"`
				Name          string                 `json:"name"`
				Modifications map[string]interface{} `json:"modifications"`
				Notes         string                 `json:"notes"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.TraceID != "tr-1" || req.Name != "What-if" || req.Modifications["sp-1"] == nil {
				t.Fatalf("unexpected POST body: %+v", req)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"rs-2","trace_id":"tr-1","name":"What-if","modifications":{"sp-1":{"input":"new"}},"notes":"ci","created_at":"2026-11-29T01:00:00Z"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/replay-sessions/rs-1":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var listBuf bytes.Buffer
	if err := writeReplayList(&listBuf, "tr-1", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listBuf.String(), "rs-1") || !strings.Contains(listBuf.String(), "Try warmer prompt") {
		t.Fatalf("unexpected replay list output:\n%s", listBuf.String())
	}

	var showBuf bytes.Buffer
	if err := writeReplayShow(&showBuf, "rs-1", false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rs-1", "check latency", "sp-1 ->"} {
		if !strings.Contains(showBuf.String(), want) {
			t.Fatalf("replay show output missing %q:\n%s", want, showBuf.String())
		}
	}

	var createBuf bytes.Buffer
	if err := writeReplayCreate(&createBuf, "tr-1", "What-if", `{"sp-1":{"input":"new"}}`, "ci", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(createBuf.String(), "rs-2") {
		t.Fatalf("unexpected replay create output:\n%s", createBuf.String())
	}

	if err := writeReplayCreate(&bytes.Buffer{}, "tr-1", "Bad", `{bad json`, "", false); err == nil {
		t.Fatal("expected invalid modifications JSON error")
	}

	var delBuf bytes.Buffer
	if err := writeReplayDelete(&delBuf, "rs-1", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(delBuf.String(), `"deleted": "rs-1"`) {
		t.Fatalf("unexpected replay delete JSON:\n%s", delBuf.String())
	}
}

func TestSettingsCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/settings":
			_, _ = w.Write([]byte(`{"llm_provider":"openai","llm_api_key_set":false,"llm_model":"gpt-4o-mini"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/settings":
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req["llm_provider"] != "anthropic" || req["llm_model"] != "claude-sonnet-4-5" || req["llm_api_key"] != "sk-ant-test" {
				t.Fatalf("unexpected PUT body: %+v", req)
			}
			_, _ = w.Write([]byte(`{"llm_provider":"anthropic","llm_api_key_set":true,"llm_model":"claude-sonnet-4-5"}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var showBuf bytes.Buffer
	if err := writeSettingsShow(&showBuf, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(showBuf.String(), "gpt-4o-mini") || !strings.Contains(showBuf.String(), "false") {
		t.Fatalf("unexpected settings show output:\n%s", showBuf.String())
	}

	var setBuf bytes.Buffer
	if err := writeSettingsSet(&setBuf, "anthropic", "claude-sonnet-4-5", "sk-ant-test", true); err != nil {
		t.Fatal(err)
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal(setBuf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid settings JSON: %v", err)
	}
	if parsed["llm_provider"] != "anthropic" || parsed["llm_api_key_set"] != true {
		t.Fatalf("unexpected settings response: %+v", parsed)
	}

	if err := writeSettingsSet(&bytes.Buffer{}, "invalid", "m", "", false); err == nil {
		t.Fatal("expected invalid provider error")
	}
}

func TestConfigShowAndReplayListFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/traces/tr-1/replay-sessions" {
			if r.URL.Query().Get("q") != "warmer" || r.URL.Query().Get("limit") != "1" {
				t.Fatalf("unexpected replay query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"sessions":[{"id":"rs-1","trace_id":"tr-1","name":"Try warmer prompt","notes":"temp=0.8","created_at":"2026-11-29T00:00:00Z"},{"id":"rs-2","trace_id":"tr-1","name":"Baseline","notes":"temp=0.2","created_at":"2026-11-29T00:00:00Z"}]}`))
			return
		}
		t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var cfgJSON bytes.Buffer
	if err := writeConfigShow(&cfgJSON, true); err != nil {
		t.Fatal(err)
	}
	var cfgMap map[string]interface{}
	if err := json.Unmarshal(cfgJSON.Bytes(), &cfgMap); err != nil {
		t.Fatalf("invalid config JSON: %v\n%s", err, cfgJSON.String())
	}
	if cfgMap["endpoint"] != srv.URL || cfgMap["api_key_set"] != true || cfgMap["api_key_masked"] != "****" {
		t.Fatalf("unexpected config show JSON: %+v", cfgMap)
	}

	var listBuf bytes.Buffer
	if err := writeReplayListWithOptions(&listBuf, "tr-1", "warmer", 1, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listBuf.String(), "rs-1") || strings.Contains(listBuf.String(), "rs-2") {
		t.Fatalf("unexpected filtered replay list:\n%s", listBuf.String())
	}

	if err := writeReplayListWithOptions(&bytes.Buffer{}, "tr-1", "", -1, false); err == nil {
		t.Fatal("expected negative --limit error")
	}
}

func TestReplayListSortJSONAndModificationsFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/traces/tr-1/replay-sessions":
			_, _ = w.Write([]byte(`{"sessions":[{"id":"rs-2","trace_id":"tr-1","name":"Zeta run","notes":"alpha check","created_at":"2026-11-29T01:00:00Z"},{"id":"rs-1","trace_id":"tr-1","name":"Alpha run","notes":"alpha check","created_at":"2026-11-29T00:00:00Z"},{"id":"rs-3","trace_id":"tr-1","name":"Gamma other","notes":"skip","created_at":"2026-11-29T02:00:00Z"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/replay-sessions":
			var req struct {
				Name          string                 `json:"name"`
				Modifications map[string]interface{} `json:"modifications"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.Name != "FromFile" || req.Modifications["sp-9"] == nil {
				t.Fatalf("unexpected POST payload: %+v", req)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"rs-9","trace_id":"tr-1","name":"FromFile","modifications":{"sp-9":{"temp":0}},"notes":"","created_at":"2026-11-29T03:00:00Z"}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var filteredJSON bytes.Buffer
	if err := writeReplayListWithSort(&filteredJSON, "tr-1", "alpha", 1, "name", true); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Sessions []map[string]interface{} `json:"sessions"`
		Total    int                      `json:"total"`
	}
	if err := json.Unmarshal(filteredJSON.Bytes(), &out); err != nil {
		t.Fatalf("invalid filtered JSON: %v\n%s", err, filteredJSON.String())
	}
	if out.Total != 1 || len(out.Sessions) != 1 || out.Sessions[0]["id"] != "rs-1" {
		t.Fatalf("expected rs-1 first after name sort + limit, got %+v", out)
	}

	if err := writeReplayListWithSort(&bytes.Buffer{}, "tr-1", "", 0, "bogus", false); err == nil {
		t.Fatal("expected error for invalid --sort")
	}

	modsPath := filepath.Join(t.TempDir(), "mods.json")
	if err := os.WriteFile(modsPath, []byte(`{"sp-9":{"temp":0}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var createBuf bytes.Buffer
	if err := writeReplayCreateWithFile(&createBuf, "tr-1", "FromFile", "{}", modsPath, "", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(createBuf.String(), `"id": "rs-9"`) {
		t.Fatalf("unexpected create response: %s", createBuf.String())
	}

	if err := writeReplayCreateWithFile(&bytes.Buffer{}, "tr-1", "Conflict", `{"sp-1":{}}`, modsPath, "", false); err == nil {
		t.Fatal("expected conflict error when both --modifications and --modifications-file are set")
	}
	if err := writeReplayCreateWithFile(&bytes.Buffer{}, "tr-1", "Missing", "{}", filepath.Join(t.TempDir(), "nope.json"), "", false); err == nil {
		t.Fatal("expected error when --modifications-file does not exist")
	}
}

func TestReplayListOrderAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/api/traces/tr-1/replay-sessions" {
			_, _ = w.Write([]byte(`{"sessions":[{"id":"rs-2","trace_id":"tr-1","name":"Beta run","created_at":"2026-11-29T01:00:00Z"},{"id":"rs-1","trace_id":"tr-1","name":"Alpha run","created_at":"2026-11-29T00:00:00Z"},{"id":"rs-3","trace_id":"tr-1","name":"Zeta run","created_at":"2026-11-29T02:00:00Z"}]}`))
			return
		}
		t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var nameDescBuf bytes.Buffer
	if err := writeReplayListWithSortAndOrder(&nameDescBuf, "tr-1", "", 0, "name", "desc", true); err != nil {
		t.Fatal(err)
	}
	var nameDesc struct {
		Sessions []map[string]interface{} `json:"sessions"`
	}
	if err := json.Unmarshal(nameDescBuf.Bytes(), &nameDesc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, nameDescBuf.String())
	}
	if len(nameDesc.Sessions) != 3 || nameDesc.Sessions[0]["id"] != "rs-3" || nameDesc.Sessions[2]["id"] != "rs-1" {
		t.Fatalf("expected Zeta -> Beta -> Alpha for --sort name --order desc, got %+v", nameDesc.Sessions)
	}

	var createdAscBuf bytes.Buffer
	if err := writeReplayListWithSortAndOrder(&createdAscBuf, "tr-1", "", 0, "created", "ASC", true); err != nil {
		t.Fatal(err)
	}
	var createdAsc struct {
		Sessions []map[string]interface{} `json:"sessions"`
	}
	if err := json.Unmarshal(createdAscBuf.Bytes(), &createdAsc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, createdAscBuf.String())
	}
	if len(createdAsc.Sessions) != 3 || createdAsc.Sessions[0]["id"] != "rs-1" || createdAsc.Sessions[2]["id"] != "rs-3" {
		t.Fatalf("expected oldest rs-1 first for --sort created --order ASC, got %+v", createdAsc.Sessions)
	}

	if err := writeReplayListWithSortAndOrder(&bytes.Buffer{}, "tr-1", "", 0, "created", "sideways", false); err == nil {
		t.Fatal("expected error for invalid --order")
	}
}
