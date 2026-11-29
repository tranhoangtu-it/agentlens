// ops.go — health, agents, alerts, and autopsy subcommands
package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/tranhoangtu-it/agentlens/cli/internal/output"
)

func doJSONRequest(method, path string, params url.Values, body interface{}) ([]byte, error) {
	client, err := newClient()
	if err != nil {
		return nil, err
	}
	var resp *http.Response
	switch method {
	case http.MethodGet:
		resp, err = client.Get(path, params)
	case http.MethodPost:
		resp, err = client.Post(path, body)
	case http.MethodPut:
		resp, err = client.Put(path, body)
	case http.MethodPatch:
		resp, err = client.Patch(path, body)
	case http.MethodDelete:
		resp, err = client.Delete(path)
	default:
		return nil, fmt.Errorf("unsupported method: %s", method)
	}
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading response: %w", err)
	}
	return data, nil
}

func printRawJSON(w io.Writer, body []byte) error {
	out := &output.Writer{Out: w, Err: os.Stderr}
	var v interface{}
	if err := json.Unmarshal(body, &v); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	return out.PrintJSON(v)
}

// ---- health -----------------------------------------------------------------

var healthJSON bool

var healthCmd = &cobra.Command{
	Use:   "health",
	Short: "Check AgentLens server and database health",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeHealth(os.Stdout, healthJSON)
	},
}

func init() {
	healthCmd.Flags().BoolVar(&healthJSON, "json", false, "Output raw JSON")
}

func writeHealth(w io.Writer, asJSON bool) error {
	body, err := doJSONRequest(http.MethodGet, "/api/health", nil, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	fmt.Fprintf(w, "Status   : %s\n", strVal(payload, "status"))
	fmt.Fprintf(w, "Database : %s\n", strVal(payload, "db"))
	return nil
}

// ---- agents -----------------------------------------------------------------

var agentsJSON bool

var agentsCmd = &cobra.Command{
	Use:   "agents",
	Short: "List distinct registered agent names",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAgents(os.Stdout, agentsJSON)
	},
}

func init() {
	agentsCmd.Flags().BoolVar(&agentsJSON, "json", false, "Output raw JSON")
}

func writeAgents(w io.Writer, asJSON bool) error {
	body, err := doJSONRequest(http.MethodGet, "/api/agents", nil, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Agents []string `json:"agents"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Agents) == 0 {
		fmt.Fprintln(w, "No agents recorded.")
		return nil
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	rows := make([][]string, 0, len(payload.Agents))
	for i, name := range payload.Agents {
		rows = append(rows, []string{strconv.Itoa(i + 1), name})
	}
	out.PrintTable([]string{"#", "AGENT"}, rows)
	return nil
}

// ---- alerts -----------------------------------------------------------------

var alertsCmd = &cobra.Command{
	Use:   "alerts",
	Short: "Inspect and resolve AgentLens alerts and alert rules",
}

var (
	alertsListAgent      string
	alertsListUnresolved bool
	alertsListLimit      int
	alertsListJSON       bool
	alertsRulesJSON      bool
	alertsSummaryJSON    bool
	alertsResolveJSON    bool
)

var alertsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List triggered alert events",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAlertsList(os.Stdout, alertsListAgent, alertsListUnresolved, alertsListLimit, alertsListJSON)
	},
}

var alertsRulesCmd = &cobra.Command{
	Use:   "rules",
	Short: "List configured alert rules",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAlertRules(os.Stdout, alertsRulesJSON)
	},
}

var alertsSummaryCmd = &cobra.Command{
	Use:   "summary",
	Short: "Show unresolved alert count",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAlertsSummary(os.Stdout, alertsSummaryJSON)
	},
}

var alertsResolveCmd = &cobra.Command{
	Use:   "resolve <alert-id>",
	Short: "Mark an alert event resolved",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAlertResolve(os.Stdout, args[0], alertsResolveJSON)
	},
}

func init() {
	alertsListCmd.Flags().StringVar(&alertsListAgent, "agent", "", "Filter by agent name")
	alertsListCmd.Flags().BoolVar(&alertsListUnresolved, "unresolved", false, "Only show unresolved alerts")
	alertsListCmd.Flags().IntVar(&alertsListLimit, "limit", 50, "Maximum number of alerts")
	alertsListCmd.Flags().BoolVar(&alertsListJSON, "json", false, "Output raw JSON")

	alertsRulesCmd.Flags().BoolVar(&alertsRulesJSON, "json", false, "Output raw JSON")
	alertsSummaryCmd.Flags().BoolVar(&alertsSummaryJSON, "json", false, "Output raw JSON")
	alertsResolveCmd.Flags().BoolVar(&alertsResolveJSON, "json", false, "Output raw JSON")

	alertsCmd.AddCommand(alertsListCmd)
	alertsCmd.AddCommand(alertsRulesCmd)
	alertsCmd.AddCommand(alertsSummaryCmd)
	alertsCmd.AddCommand(alertsResolveCmd)
}

func writeAlertsList(w io.Writer, agent string, unresolvedOnly bool, limit int, asJSON bool) error {
	params := url.Values{}
	if agent != "" {
		params.Set("agent_name", agent)
	}
	if unresolvedOnly {
		params.Set("resolved", "false")
	}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	body, err := doJSONRequest(http.MethodGet, "/api/alerts", params, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Alerts []map[string]interface{} `json:"alerts"`
		Total  int                      `json:"total"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Alerts) == 0 {
		fmt.Fprintln(w, "No alerts found.")
		return nil
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	rows := make([][]string, 0, len(payload.Alerts))
	for _, a := range payload.Alerts {
		rows = append(rows, []string{
			strVal(a, "id"),
			strVal(a, "agent_name"),
			strVal(a, "metric"),
			strVal(a, "severity"),
			strVal(a, "resolved"),
			output.Truncate(strVal(a, "message"), 48),
		})
	}
	out.PrintTable([]string{"ID", "AGENT", "METRIC", "SEVERITY", "RESOLVED", "MESSAGE"}, rows)
	return nil
}

func writeAlertRules(w io.Writer, asJSON bool) error {
	body, err := doJSONRequest(http.MethodGet, "/api/alert-rules", nil, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Rules []map[string]interface{} `json:"rules"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Rules) == 0 {
		fmt.Fprintln(w, "No alert rules configured.")
		return nil
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	rows := make([][]string, 0, len(payload.Rules))
	for _, r := range payload.Rules {
		rows = append(rows, []string{
			strVal(r, "id"),
			strVal(r, "name"),
			strVal(r, "metric"),
			strVal(r, "operator"),
			strVal(r, "threshold"),
			strVal(r, "enabled"),
		})
	}
	out.PrintTable([]string{"ID", "NAME", "METRIC", "OP", "THRESHOLD", "ENABLED"}, rows)
	return nil
}

func writeAlertsSummary(w io.Writer, asJSON bool) error {
	body, err := doJSONRequest(http.MethodGet, "/api/alerts/summary", nil, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	fmt.Fprintf(w, "Unresolved Alerts : %s\n", strVal(payload, "unresolved_count"))
	return nil
}

func writeAlertResolve(w io.Writer, alertID string, asJSON bool) error {
	if alertID == "" {
		return fmt.Errorf("alert-id must not be empty")
	}
	body, err := doJSONRequest(http.MethodPatch, "/api/alerts/"+url.PathEscape(alertID)+"/resolve", nil, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	fmt.Fprintf(w, "Resolved alert %s\n", alertID)
	return nil
}

// ---- autopsy ----------------------------------------------------------------

var (
	autopsyRun      bool
	autopsyProvider string
	autopsyModel    string
	autopsyDelete   bool
	autopsyJSON     bool
)

var autopsyCmd = &cobra.Command{
	Use:   "autopsy <trace-id>",
	Short: "Fetch, run, or clear AI failure autopsy for a trace",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAutopsy(os.Stdout, args[0], autopsyRun, autopsyDelete, autopsyProvider, autopsyModel, autopsyJSON)
	},
}

func init() {
	autopsyCmd.Flags().BoolVar(&autopsyRun, "run", false, "Trigger AI autopsy analysis (POST)")
	autopsyCmd.Flags().StringVar(&autopsyProvider, "provider", "", "LLM provider override for --run")
	autopsyCmd.Flags().StringVar(&autopsyModel, "model", "", "LLM model override for --run")
	autopsyCmd.Flags().BoolVar(&autopsyDelete, "delete", false, "Delete cached autopsy (DELETE)")
	autopsyCmd.Flags().BoolVar(&autopsyJSON, "json", false, "Output raw JSON")
}

func writeAutopsy(w io.Writer, traceID string, run, del bool, provider, model string, asJSON bool) error {
	if traceID == "" {
		return fmt.Errorf("trace-id must not be empty")
	}
	if run && del {
		return fmt.Errorf("--run and --delete cannot be combined")
	}
	path := "/api/traces/" + url.PathEscape(traceID) + "/autopsy"
	if del {
		_, err := doJSONRequest(http.MethodDelete, path, nil, nil)
		if err != nil {
			return err
		}
		if asJSON {
			fmt.Fprintln(w, `{"deleted":true}`)
		} else {
			fmt.Fprintf(w, "Deleted cached autopsy for %s\n", traceID)
		}
		return nil
	}

	var body []byte
	var err error
	if run {
		reqBody := map[string]string{}
		if provider != "" {
			reqBody["provider"] = provider
		}
		if model != "" {
			reqBody["model"] = model
		}
		body, err = doJSONRequest(http.MethodPost, path, nil, reqBody)
	} else {
		body, err = doJSONRequest(http.MethodGet, path, nil, nil)
	}
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	fmt.Fprintf(w, "Trace ID      : %s\n", traceID)
	fmt.Fprintf(w, "Severity      : %s\n", strVal(payload, "severity"))
	fmt.Fprintf(w, "Root Cause    : %s\n", strVal(payload, "root_cause"))
	fmt.Fprintf(w, "Summary       : %s\n", strVal(payload, "summary"))
	fmt.Fprintf(w, "Suggested Fix : %s\n", strVal(payload, "suggested_fix"))
	fmt.Fprintf(w, "Model         : %s (%s)\n", strVal(payload, "llm_model"), strVal(payload, "llm_provider"))
	return nil
}
