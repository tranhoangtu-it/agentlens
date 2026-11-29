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
