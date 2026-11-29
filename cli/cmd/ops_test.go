package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthAndAgentsCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			t.Fatalf("missing X-API-Key")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"status":"ok","db":"connected"}`))
		case "/api/agents":
			_, _ = w.Write([]byte(`{"agents":["planner","coder"]}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var healthBuf bytes.Buffer
	if err := writeHealth(&healthBuf, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(healthBuf.String(), "ok") || !strings.Contains(healthBuf.String(), "connected") {
		t.Fatalf("unexpected health output:\n%s", healthBuf.String())
	}

	var agentsBuf bytes.Buffer
	if err := writeAgents(&agentsBuf, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(agentsBuf.String(), "planner") || !strings.Contains(agentsBuf.String(), "coder") {
		t.Fatalf("unexpected agents output:\n%s", agentsBuf.String())
	}

	var agentsJSONBuf bytes.Buffer
	if err := writeAgents(&agentsJSONBuf, true); err != nil {
		t.Fatal(err)
	}
	var parsed map[string][]string
	if err := json.Unmarshal(agentsJSONBuf.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed["agents"]) != 2 {
		t.Fatalf("expected 2 agents, got %#v", parsed)
	}
}

func TestAlertsAndAutopsyCommands(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/alerts":
			if r.URL.Query().Get("resolved") != "false" {
				t.Fatalf("expected resolved=false filter, got %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"alerts":[{"id":"al-1","agent_name":"coder","metric":"latency","severity":"high","resolved":false,"message":"Slow tool"}],"total":1}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/alerts/summary":
			_, _ = w.Write([]byte(`{"unresolved_count":3}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/alerts/al-1/resolve":
			_, _ = w.Write([]byte(`{"id":"al-1","resolved":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/traces/tr-9/autopsy":
			_, _ = w.Write([]byte(`{"severity":"high","root_cause":"Rate limit 429","summary":"Upstream throttled","suggested_fix":"Add backoff","llm_provider":"anthropic","llm_model":"claude-sonnet-4-5"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/traces/tr-9/autopsy":
			_, _ = w.Write([]byte(`{"severity":"medium","root_cause":"Fresh run","summary":"Rechecked","suggested_fix":"Retry once","llm_provider":"openai","llm_model":"o4-mini"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/traces/tr-9/autopsy":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var listBuf bytes.Buffer
	if err := writeAlertsList(&listBuf, "", true, 10, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listBuf.String(), "al-1") || !strings.Contains(listBuf.String(), "Slow tool") {
		t.Fatalf("unexpected alerts list:\n%s", listBuf.String())
	}

	var sumBuf bytes.Buffer
	if err := writeAlertsSummary(&sumBuf, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sumBuf.String(), "3") {
		t.Fatalf("unexpected summary:\n%s", sumBuf.String())
	}

	var resBuf bytes.Buffer
	if err := writeAlertResolve(&resBuf, "al-1", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resBuf.String(), "Resolved alert al-1") {
		t.Fatalf("unexpected resolve output:\n%s", resBuf.String())
	}

	var getAutoBuf bytes.Buffer
	if err := writeAutopsy(&getAutoBuf, "tr-9", false, false, "", "", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(getAutoBuf.String(), "Rate limit 429") {
		t.Fatalf("unexpected autopsy GET output:\n%s", getAutoBuf.String())
	}

	var postAutoBuf bytes.Buffer
	if err := writeAutopsy(&postAutoBuf, "tr-9", true, false, "openai", "o4-mini", false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(postAutoBuf.String(), "Fresh run") || !strings.Contains(postAutoBuf.String(), "o4-mini") {
		t.Fatalf("unexpected autopsy POST output:\n%s", postAutoBuf.String())
	}

	var delAutoBuf bytes.Buffer
	if err := writeAutopsy(&delAutoBuf, "tr-9", false, true, "", "", true); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(delAutoBuf.String(), `"deleted":true`) {
		t.Fatalf("unexpected autopsy DELETE output:\n%s", delAutoBuf.String())
	}
}
