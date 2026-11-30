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
	if err := writeAgents(&agentsBuf, false, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(agentsBuf.String(), "planner") || !strings.Contains(agentsBuf.String(), "coder") {
		t.Fatalf("unexpected agents output:\n%s", agentsBuf.String())
	}

	var agentsJSONBuf bytes.Buffer
	if err := writeAgents(&agentsJSONBuf, false, true); err != nil {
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
	if err := writeAlertsList(&listBuf, "", "", true, 10, 0, false); err != nil {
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

func TestAlertRulesFiltersAndAgentsStats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/alert-rules":
			if r.URL.Query().Get("agent_name") != "coder" ||
				r.URL.Query().Get("metric") != "latency" ||
				r.URL.Query().Get("enabled") != "true" {
				t.Fatalf("unexpected alert-rules query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"rules":[{"id":"rule-1","name":"High Latency","agent_name":"coder","metric":"latency","operator":"gt","threshold":2500,"mode":"absolute","enabled":true}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/alerts":
			if r.URL.Query().Get("offset") != "2" {
				t.Fatalf("expected offset=2, got %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"alerts":[{"id":"al-1","agent_name":"coder","metric":"latency","severity":"HIGH","resolved":false,"message":"Critical spike"},{"id":"al-2","agent_name":"coder","metric":"cost","severity":"low","resolved":false,"message":"Minor cost"}],"total":2}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/agents":
			_, _ = w.Write([]byte(`{"agents":["coder","idle-bot"]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/traces":
			_, _ = w.Write([]byte(`{"traces":[{"id":"t1","agent_name":"coder","status":"error","duration_ms":300,"total_cost_usd":0.012}],"total":1}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var rulesBuf bytes.Buffer
	if err := writeAlertRules(&rulesBuf, "coder", "latency", true, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rule-1", "High Latency", "coder", "2500", "absolute"} {
		if !strings.Contains(rulesBuf.String(), want) {
			t.Fatalf("missing %q in alert rules output:\n%s", want, rulesBuf.String())
		}
	}

	var sevJSON bytes.Buffer
	if err := writeAlertsList(&sevJSON, "", "high", false, 20, 2, true); err != nil {
		t.Fatal(err)
	}
	var alertParsed struct {
		Alerts []map[string]interface{} `json:"alerts"`
		Total  int                      `json:"total"`
	}
	if err := json.Unmarshal(sevJSON.Bytes(), &alertParsed); err != nil {
		t.Fatal(err)
	}
	if alertParsed.Total != 1 || len(alertParsed.Alerts) != 1 || alertParsed.Alerts[0]["id"] != "al-1" {
		t.Fatalf("unexpected severity-filtered alerts JSON: %+v", alertParsed)
	}

	var statsTable bytes.Buffer
	if err := writeAgents(&statsTable, true, false); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"coder", "idle-bot", "$0.012000", "300ms"} {
		if !strings.Contains(statsTable.String(), want) {
			t.Fatalf("missing %q in agents --stats table:\n%s", want, statsTable.String())
		}
	}

	var statsJSON bytes.Buffer
	if err := writeAgents(&statsJSON, true, true); err != nil {
		t.Fatal(err)
	}
	var agentsParsed struct {
		Agents []AgentStats `json:"agents"`
	}
	if err := json.Unmarshal(statsJSON.Bytes(), &agentsParsed); err != nil {
		t.Fatal(err)
	}
	if len(agentsParsed.Agents) != 2 || agentsParsed.Agents[0].AgentName != "coder" || agentsParsed.Agents[1].AgentName != "idle-bot" || agentsParsed.Agents[1].Traces != 0 {
		t.Fatalf("unexpected agents --stats JSON: %+v", agentsParsed)
	}

	var filteredNamesJSON bytes.Buffer
	if err := writeAgentsWithOptions(&filteredNamesJSON, false, "COD", 1, true); err != nil {
		t.Fatal(err)
	}
	var namesOnly struct {
		Agents []string `json:"agents"`
	}
	if err := json.Unmarshal(filteredNamesJSON.Bytes(), &namesOnly); err != nil {
		t.Fatal(err)
	}
	if len(namesOnly.Agents) != 1 || namesOnly.Agents[0] != "coder" {
		t.Fatalf("unexpected filtered agents JSON: %+v", namesOnly)
	}

	var filteredStats bytes.Buffer
	if err := writeAgentsWithOptions(&filteredStats, true, "idle", 1, true); err != nil {
		t.Fatal(err)
	}
	var statsFiltered struct {
		Agents []AgentStats `json:"agents"`
	}
	if err := json.Unmarshal(filteredStats.Bytes(), &statsFiltered); err != nil {
		t.Fatal(err)
	}
	if len(statsFiltered.Agents) != 1 || statsFiltered.Agents[0].AgentName != "idle-bot" {
		t.Fatalf("unexpected filtered agents --stats JSON: %+v", statsFiltered)
	}

	if err := writeAgentsWithOptions(&filteredStats, false, "", -1, false); err == nil {
		t.Fatal("expected error for negative --limit")
	}
}

func TestHealthAlertsThresholdAndAgentsSort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"status":"degraded","db":"error"}`))
		case "/api/alerts/summary":
			_, _ = w.Write([]byte(`{"unresolved_count":4}`))
		case "/api/agents":
			_, _ = w.Write([]byte(`{"agents":["alpha","zeta","beta"]}`))
		case "/api/traces":
			_, _ = w.Write([]byte(`{"traces":[
				{"id":"t1","agent_name":"alpha","status":"completed","duration_ms":100,"total_cost_usd":0.01},
				{"id":"t2","agent_name":"alpha","status":"completed","duration_ms":120,"total_cost_usd":0.01},
				{"id":"t3","agent_name":"beta","status":"error","duration_ms":900,"total_cost_usd":0.50}
			],"total":3}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var healthErrBuf bytes.Buffer
	if err := writeHealthWithOptions(&healthErrBuf, true, true); err == nil {
		t.Fatal("expected unhealthy error when --exit-code is set")
	}
	if !strings.Contains(healthErrBuf.String(), `"degraded"`) {
		t.Fatalf("expected health JSON written before returning error:\n%s", healthErrBuf.String())
	}

	var negMax bytes.Buffer
	negVal := -1
	if err := writeAlertsSummaryWithOptions(&negMax, &negVal, false); err == nil {
		t.Fatal("expected error for negative --max-unresolved")
	}

	okMax := 4
	var sumPass bytes.Buffer
	if err := writeAlertsSummaryWithOptions(&sumPass, &okMax, true); err != nil {
		t.Fatalf("expected max-unresolved=4 to pass when count==4: %v", err)
	}

	failMax := 2
	var sumFail bytes.Buffer
	if err := writeAlertsSummaryWithOptions(&sumFail, &failMax, true); err == nil {
		t.Fatal("expected error when unresolved count (4) > 2")
	}
	if !strings.Contains(sumFail.String(), `"unresolved_count": 4`) {
		t.Fatalf("expected summary JSON written before threshold error:\n%s", sumFail.String())
	}

	var badSort bytes.Buffer
	if err := writeAgentsSorted(&badSort, true, "", 0, "invalid", false); err == nil {
		t.Fatal("expected error for invalid --sort")
	}

	var costSorted bytes.Buffer
	if err := writeAgentsSorted(&costSorted, true, "", 0, "cost", true); err != nil {
		t.Fatalf("agents --stats --sort cost failed: %v", err)
	}
	var parsed struct {
		Agents []AgentStats `json:"agents"`
	}
	if err := json.Unmarshal(costSorted.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Agents) != 3 || parsed.Agents[0].AgentName != "beta" {
		t.Fatalf("expected beta first when sorted by cost, got %+v", parsed.Agents)
	}

	var badOnlyErr bytes.Buffer
	if err := writeAgentsWithFilter(&badOnlyErr, false, "", 0, "traces", true, false); err == nil {
		t.Fatal("expected error when --only-errors is used without --stats")
	}

	var onlyErrBuf bytes.Buffer
	if err := writeAgentsWithFilter(&onlyErrBuf, true, "", 0, "errors", true, true); err != nil {
		t.Fatalf("agents --stats --only-errors failed: %v", err)
	}
	var errParsed struct {
		Agents []AgentStats `json:"agents"`
	}
	if err := json.Unmarshal(onlyErrBuf.Bytes(), &errParsed); err != nil {
		t.Fatal(err)
	}
	if len(errParsed.Agents) != 1 || errParsed.Agents[0].AgentName != "beta" || errParsed.Agents[0].Errors != 1 {
		t.Fatalf("expected only beta with errors=1, got %+v", errParsed.Agents)
	}
}

func TestAgentsOrderAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/agents":
			_, _ = w.Write([]byte(`{"agents":["alpha","zeta","beta"]}`))
		case "/api/traces":
			_, _ = w.Write([]byte(`{"traces":[{"id":"t1","agent_name":"alpha","status":"completed","duration_ms":100,"total_cost_usd":0.01},{"id":"t2","agent_name":"beta","status":"error","duration_ms":300,"total_cost_usd":0.09},{"id":"t3","agent_name":"zeta","status":"completed","duration_ms":200,"total_cost_usd":0.04}],"total":3}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var badOrder bytes.Buffer
	if err := writeAgentsWithFilterAndOrder(&badOrder, true, "", 0, "cost", "sideways", false, true); err == nil {
		t.Fatal("expected invalid --order error")
	}

	var costAscBuf bytes.Buffer
	if err := writeAgentsWithFilterAndOrder(&costAscBuf, true, "", 0, "cost", "ASC", false, true); err != nil {
		t.Fatalf("agents --stats --sort cost --order asc failed: %v", err)
	}
	var costAsc struct {
		Agents []AgentStats `json:"agents"`
	}
	if err := json.Unmarshal(costAscBuf.Bytes(), &costAsc); err != nil {
		t.Fatal(err)
	}
	if len(costAsc.Agents) != 3 || costAsc.Agents[0].AgentName != "alpha" || costAsc.Agents[2].AgentName != "beta" {
		t.Fatalf("expected [alpha zeta beta] for cost asc, got %+v", costAsc.Agents)
	}

	var nameDescStatsBuf bytes.Buffer
	if err := writeAgentsWithFilterAndOrder(&nameDescStatsBuf, true, "", 0, "name", "desc", false, true); err != nil {
		t.Fatalf("agents --stats --sort name --order desc failed: %v", err)
	}
	var nameDescStats struct {
		Agents []AgentStats `json:"agents"`
	}
	if err := json.Unmarshal(nameDescStatsBuf.Bytes(), &nameDescStats); err != nil {
		t.Fatal(err)
	}
	if len(nameDescStats.Agents) != 3 || nameDescStats.Agents[0].AgentName != "zeta" || nameDescStats.Agents[2].AgentName != "alpha" {
		t.Fatalf("expected [zeta beta alpha] for name desc stats, got %+v", nameDescStats.Agents)
	}

	var namesDescBuf bytes.Buffer
	if err := writeAgentsWithFilterAndOrder(&namesDescBuf, false, "", 0, "name", "desc", false, true); err != nil {
		t.Fatalf("agents --sort name --order desc failed: %v", err)
	}
	var namesDesc struct {
		Agents []string `json:"agents"`
	}
	if err := json.Unmarshal(namesDescBuf.Bytes(), &namesDesc); err != nil {
		t.Fatal(err)
	}
	if len(namesDesc.Agents) != 3 || namesDesc.Agents[0] != "zeta" || namesDesc.Agents[1] != "beta" || namesDesc.Agents[2] != "alpha" {
		t.Fatalf("expected [zeta beta alpha] for names desc, got %+v", namesDesc.Agents)
	}
}

func TestAlertsListExitCodeAndRulesLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/alerts":
			_, _ = w.Write([]byte(`{"alerts":[{"id":"al-9","agent_name":"coder","metric":"latency","severity":"high","resolved":false,"message":"Slow tool"}],"total":1}`))
		case "/api/alert-rules":
			_, _ = w.Write([]byte(`{"rules":[{"id":"r1","name":"Rule 1","agent_name":"a","metric":"cost","operator":"gt","threshold":1,"mode":"abs","enabled":true},{"id":"r2","name":"Rule 2","agent_name":"b","metric":"latency","operator":"gt","threshold":2,"mode":"abs","enabled":true}]}`))
		default:
			t.Fatalf("unexpected %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var passBuf bytes.Buffer
	if err := writeAlertsListWithOptions(&passBuf, "", "critical", false, 50, 0, true, true); err != nil {
		t.Fatalf("expected 0 matching critical alerts to pass with exit-code: %v", err)
	}

	var failBuf bytes.Buffer
	err := writeAlertsListWithOptions(&failBuf, "", "high", false, 50, 0, true, true)
	if err == nil {
		t.Fatal("expected error when --exit-code is set and alerts match")
	}
	if !strings.Contains(failBuf.String(), `"al-9"`) {
		t.Fatalf("expected matching alert JSON printed before returning error:\n%s", failBuf.String())
	}

	var negLimit bytes.Buffer
	if err := writeAlertRulesWithLimit(&negLimit, "", "", false, -1, false); err == nil {
		t.Fatal("expected error for negative --limit")
	}

	var limitedBuf bytes.Buffer
	if err := writeAlertRulesWithLimit(&limitedBuf, "", "", false, 1, true); err != nil {
		t.Fatalf("alerts rules --limit 1 failed: %v", err)
	}
	var rulesParsed struct {
		Rules []map[string]interface{} `json:"rules"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(limitedBuf.Bytes(), &rulesParsed); err != nil {
		t.Fatal(err)
	}
	if rulesParsed.Total != 1 || len(rulesParsed.Rules) != 1 || rulesParsed.Rules[0]["id"] != "r1" {
		t.Fatalf("unexpected rules --limit 1 payload: %+v", rulesParsed)
	}
}

func TestAutopsyFailOnSeverityGate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/api/traces/tr-gate/autopsy" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"severity":"high","root_cause":"timeout","summary":"Upstream call hung","suggested_fix":"Add deadline","llm_model":"gpt-4o","llm_provider":"openai"}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var invalidBuf bytes.Buffer
	if err := writeAutopsyWithOptions(&invalidBuf, "tr-gate", false, false, "", "", false, "bogus"); err == nil {
		t.Fatal("expected error for invalid --fail-on severity")
	}

	var passBuf bytes.Buffer
	if err := writeAutopsyWithOptions(&passBuf, "tr-gate", false, false, "", "", false, "critical"); err != nil {
		t.Fatalf("expected high severity below critical threshold to pass: %v", err)
	}
	if !strings.Contains(passBuf.String(), "Severity      : high") {
		t.Fatalf("unexpected human output:\n%s", passBuf.String())
	}

	var failHuman bytes.Buffer
	err := writeAutopsyWithOptions(&failHuman, "tr-gate", true, false, "openai", "gpt-4o", false, "MEDIUM")
	if !errors.Is(err, errAutopsySeverityExceeded) {
		t.Fatalf("expected errAutopsySeverityExceeded in human mode, got %v", err)
	}
	if !strings.Contains(failHuman.String(), "Root Cause    : timeout") {
		t.Fatalf("expected autopsy report printed before error:\n%s", failHuman.String())
	}

	var failJSON bytes.Buffer
	err = writeAutopsyWithOptions(&failJSON, "tr-gate", false, false, "", "", true, "high")
	if !errors.Is(err, errAutopsySeverityExceeded) {
		t.Fatalf("expected errAutopsySeverityExceeded in json mode, got %v", err)
	}
	if !strings.Contains(failJSON.String(), `"severity": "high"`) {
		t.Fatalf("expected JSON printed before error:\n%s", failJSON.String())
	}
}

func TestAlertRulesSearchAndSort(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/alert-rules" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rules":[
			{"id":"ar-3","name":"Zeta Latency","agent_name":"reviewer","metric":"latency","operator":"gt","threshold":2500,"mode":"webhook","enabled":true},
			{"id":"ar-1","name":"Alpha Cost Cap","agent_name":"coder","metric":"cost","operator":"gt","threshold":1.5,"mode":"log","enabled":true},
			{"id":"ar-2","name":"Beta Latency P95","agent_name":"planner","metric":"latency","operator":"gt","threshold":400,"mode":"log","enabled":true}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeAlertRulesWithOptions(&bytes.Buffer{}, alertRulesOptions{Sort: "invalid"}); err == nil {
		t.Fatal("expected error for invalid --sort")
	}

	var buf bytes.Buffer
	if err := writeAlertRulesWithOptions(&buf, alertRulesOptions{
		Search: "latency",
		Sort:   "threshold",
		Limit:  2,
		AsJSON: true,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var doc struct {
		Rules []map[string]interface{} `json:"rules"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 2 || len(doc.Rules) != 2 {
		t.Fatalf("expected 2 latency rules, got %+v", doc)
	}
	if doc.Rules[0]["id"] != "ar-2" || doc.Rules[1]["id"] != "ar-3" {
		t.Fatalf("expected threshold ascending [ar-2, ar-3], got %+v", doc.Rules)
	}

	var nameBuf bytes.Buffer
	if err := writeAlertRulesWithOptions(&nameBuf, alertRulesOptions{
		Sort:   "agent",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("unexpected agent sort error: %v", err)
	}
	if err := json.Unmarshal(nameBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 3 || doc.Rules[0]["id"] != "ar-1" || doc.Rules[1]["id"] != "ar-2" || doc.Rules[2]["id"] != "ar-3" {
		t.Fatalf("expected agent order [ar-1, ar-2, ar-3], got %+v", doc.Rules)
	}
}

func TestAlertRulesOrderDescAndValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rules":[
			{"id":"ar-1","name":"Alpha Cost Cap","agent_name":"coder","metric":"cost","operator":"gt","threshold":1.5,"mode":"log","enabled":true},
			{"id":"ar-2","name":"Beta Latency P95","agent_name":"planner","metric":"latency","operator":"gt","threshold":400,"mode":"log","enabled":true},
			{"id":"ar-3","name":"Zeta Latency","agent_name":"reviewer","metric":"latency","operator":"gt","threshold":2500,"mode":"webhook","enabled":true}
		]}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	if err := writeAlertRulesWithOptions(&bytes.Buffer{}, alertRulesOptions{Order: "sideways"}); err == nil {
		t.Fatal("expected error for invalid --order")
	}

	var descBuf bytes.Buffer
	if err := writeAlertRulesWithOptions(&descBuf, alertRulesOptions{
		Sort:   "threshold",
		Order:  "DESC",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("alerts rules --sort threshold --order desc failed: %v", err)
	}
	var doc struct {
		Rules []map[string]interface{} `json:"rules"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(descBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 3 || doc.Rules[0]["id"] != "ar-3" || doc.Rules[2]["id"] != "ar-1" {
		t.Fatalf("expected descending threshold [ar-3, ar-1, ar-2], got %+v", doc.Rules)
	}

	var idDescBuf bytes.Buffer
	if err := writeAlertRulesWithOptions(&idDescBuf, alertRulesOptions{
		Order:  "desc",
		AsJSON: true,
	}); err != nil {
		t.Fatalf("alerts rules --order desc failed: %v", err)
	}
	if err := json.Unmarshal(idDescBuf.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Total != 3 || doc.Rules[0]["id"] != "ar-3" || doc.Rules[1]["id"] != "ar-2" || doc.Rules[2]["id"] != "ar-1" {
		t.Fatalf("expected descending ID [ar-3, ar-2, ar-1], got %+v", doc.Rules)
	}
}

func TestAlertsListMetricAndSearchFilters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total": 3,
			"alerts": [
				{"id":"al-1","agent_name":"planner","metric":"cost","severity":"high","resolved":false,"message":"Budget spike on loop"},
				{"id":"al-2","agent_name":"coder","metric":"latency","severity":"medium","resolved":false,"message":"Slow tool timeout"},
				{"id":"al-3","agent_name":"planner","metric":"cost","severity":"low","resolved":true,"message":"Nominal check"}
			]
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var metricBuf bytes.Buffer
	if err := writeAlertsListWithFilter(&metricBuf, alertsListOptions{Metric: "COST", AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var metricDoc struct {
		Total  int                      `json:"total"`
		Alerts []map[string]interface{} `json:"alerts"`
	}
	if err := json.Unmarshal(metricBuf.Bytes(), &metricDoc); err != nil {
		t.Fatal(err)
	}
	if metricDoc.Total != 2 || metricDoc.Alerts[0]["id"] != "al-1" || metricDoc.Alerts[1]["id"] != "al-3" {
		t.Fatalf("unexpected metric-filtered alerts: %+v", metricDoc)
	}

	var searchBuf bytes.Buffer
	if err := writeAlertsListWithFilter(&searchBuf, alertsListOptions{Metric: "cost", Search: "SPIKE", AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var searchDoc struct {
		Total  int                      `json:"total"`
		Alerts []map[string]interface{} `json:"alerts"`
	}
	if err := json.Unmarshal(searchBuf.Bytes(), &searchDoc); err != nil {
		t.Fatal(err)
	}
	if searchDoc.Total != 1 || searchDoc.Alerts[0]["id"] != "al-1" {
		t.Fatalf("unexpected search-filtered alerts: %+v", searchDoc)
	}
}

func TestAlertsListSortAndOrder(t *testing.T) {
	if err := writeAlertsListWithFilter(&bytes.Buffer{}, alertsListOptions{Sort: "bogus"}); err == nil {
		t.Fatal("expected error for invalid alerts list --sort")
	}
	if err := writeAlertsListWithFilter(&bytes.Buffer{}, alertsListOptions{Order: "sideways"}); err == nil {
		t.Fatal("expected error for invalid alerts list --order")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"total": 3,
			"alerts": [
				{"id":"al-1","agent_name":"zeta","metric":"cost","severity":"low","created_at":"2026-11-30T10:00:00Z","resolved":false,"message":"Low spike"},
				{"id":"al-2","agent_name":"alpha","metric":"latency","severity":"critical","created_at":"2026-11-30T11:00:00Z","resolved":false,"message":"Critical timeout"},
				{"id":"al-3","agent_name":"mid","metric":"error_rate","severity":"high","created_at":"2026-11-30T09:00:00Z","resolved":false,"message":"High errors"}
			]
		}`))
	}))
	defer srv.Close()
	setupTestConfig(t, srv.URL)

	var sevBuf bytes.Buffer
	if err := writeAlertsListWithFilter(&sevBuf, alertsListOptions{Sort: "severity", Order: "desc", AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var sevDoc struct {
		Total  int                      `json:"total"`
		Alerts []map[string]interface{} `json:"alerts"`
	}
	if err := json.Unmarshal(sevBuf.Bytes(), &sevDoc); err != nil {
		t.Fatal(err)
	}
	if sevDoc.Total != 3 || sevDoc.Alerts[0]["id"] != "al-2" || sevDoc.Alerts[1]["id"] != "al-3" || sevDoc.Alerts[2]["id"] != "al-1" {
		t.Fatalf("unexpected severity-sorted alerts: %+v", sevDoc.Alerts)
	}

	var agentBuf bytes.Buffer
	if err := writeAlertsListWithFilter(&agentBuf, alertsListOptions{Sort: "agent", Order: "asc", AsJSON: true}); err != nil {
		t.Fatal(err)
	}
	var agentDoc struct {
		Alerts []map[string]interface{} `json:"alerts"`
	}
	if err := json.Unmarshal(agentBuf.Bytes(), &agentDoc); err != nil {
		t.Fatal(err)
	}
	if agentDoc.Alerts[0]["id"] != "al-2" || agentDoc.Alerts[1]["id"] != "al-3" || agentDoc.Alerts[2]["id"] != "al-1" {
		t.Fatalf("unexpected agent-sorted alerts: %+v", agentDoc.Alerts)
	}
}
