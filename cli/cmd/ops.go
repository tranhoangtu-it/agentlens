// ops.go — health, agents, alerts, and autopsy subcommands
package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tranhoangtu-it/agentlens/cli/internal/output"
)

var (
	errServerUnhealthy          = errors.New("agentlens server is unhealthy")
	errUnresolvedAlertsExceeded = errors.New("unresolved alerts exceeded threshold")
	errTriggeredAlertsFound     = errors.New("matching alerts found")
	errAutopsySeverityExceeded  = errors.New("autopsy severity threshold exceeded")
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

var (
	healthJSON     bool
	healthExitCode bool
)

var healthCmd = &cobra.Command{
	Use:   "health",
	Short: "Check AgentLens server and database health",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeHealthWithOptions(os.Stdout, healthJSON, healthExitCode)
	},
}

func init() {
	healthCmd.Flags().BoolVar(&healthJSON, "json", false, "Output raw JSON")
	healthCmd.Flags().BoolVar(&healthExitCode, "exit-code", false, "Exit non-zero when server or DB status is unhealthy")
}

func isHealthyStatus(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ok", "healthy", "connected", "up":
		return true
	default:
		return false
	}
}

func writeHealth(w io.Writer, asJSON bool) error {
	return writeHealthWithOptions(w, asJSON, false)
}

func writeHealthWithOptions(w io.Writer, asJSON, exitCode bool) error {
	body, err := doJSONRequest(http.MethodGet, "/api/health", nil, nil)
	if err != nil {
		return err
	}
	var payload map[string]interface{}
	parsedErr := json.Unmarshal(body, &payload)
	if asJSON {
		if err := printRawJSON(w, body); err != nil {
			return err
		}
		if exitCode {
			if parsedErr != nil {
				return fmt.Errorf("%w: invalid health payload", errServerUnhealthy)
			}
			st, db := strVal(payload, "status"), strVal(payload, "db")
			if !isHealthyStatus(st) || (db != "" && !isHealthyStatus(db)) {
				return fmt.Errorf("%w (status=%s db=%s)", errServerUnhealthy, st, db)
			}
		}
		return nil
	}
	if parsedErr != nil {
		fmt.Fprintln(w, string(body))
		if exitCode {
			return fmt.Errorf("%w: invalid health payload", errServerUnhealthy)
		}
		return nil
	}
	st := strVal(payload, "status")
	db := strVal(payload, "db")
	fmt.Fprintf(w, "Status   : %s\n", st)
	fmt.Fprintf(w, "Database : %s\n", db)
	if exitCode && (!isHealthyStatus(st) || (db != "" && !isHealthyStatus(db))) {
		return fmt.Errorf("%w (status=%s db=%s)", errServerUnhealthy, st, db)
	}
	return nil
}

// ---- agents -----------------------------------------------------------------

var (
	agentsStats      bool
	agentsSearch     string
	agentsLimit      int
	agentsSort       string
	agentsOrder      string
	agentsOnlyErrors bool
	agentsJSON       bool
)

var agentsCmd = &cobra.Command{
	Use:   "agents",
	Short: "List distinct registered agent names and optional rolled-up metrics",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAgentsWithFilterAndOrder(os.Stdout, agentsStats, agentsSearch, agentsLimit, agentsSort, agentsOrder, agentsOnlyErrors, agentsJSON)
	},
}

func init() {
	agentsCmd.Flags().BoolVar(&agentsStats, "stats", false, "Include trace count, error count, cost, and average duration per agent")
	agentsCmd.Flags().StringVarP(&agentsSearch, "search", "q", "", "Filter agent names by case-insensitive substring")
	agentsCmd.Flags().IntVar(&agentsLimit, "limit", 0, "Maximum number of agents to display")
	agentsCmd.Flags().StringVar(&agentsSort, "sort", "traces", "Sort agent stats by: traces, errors, cost, duration, name")
	agentsCmd.Flags().StringVar(&agentsOrder, "order", "", "Sort order: asc or desc (default: asc for name, desc for metrics)")
	agentsCmd.Flags().BoolVar(&agentsOnlyErrors, "only-errors", false, "With --stats, include only agents with at least one error")
	agentsCmd.Flags().BoolVar(&agentsJSON, "json", false, "Output raw JSON")
}

func writeAgents(w io.Writer, withStats bool, asJSON bool) error {
	return writeAgentsSorted(w, withStats, "", 0, "traces", asJSON)
}

func writeAgentsWithOptions(w io.Writer, withStats bool, search string, limit int, asJSON bool) error {
	return writeAgentsSorted(w, withStats, search, limit, "traces", asJSON)
}

func validateAgentsSort(raw string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" {
		return "traces", nil
	}
	switch norm {
	case "traces", "errors", "cost", "duration", "name":
		return norm, nil
	default:
		return "", fmt.Errorf("invalid --sort %q: expected traces, errors, cost, duration, or name", raw)
	}
}

func writeAgentsSorted(w io.Writer, withStats bool, search string, limit int, sortBy string, asJSON bool) error {
	return writeAgentsWithFilter(w, withStats, search, limit, sortBy, false, asJSON)
}

func writeAgentsWithFilter(w io.Writer, withStats bool, search string, limit int, sortBy string, onlyErrors bool, asJSON bool) error {
	return writeAgentsWithFilterAndOrder(w, withStats, search, limit, sortBy, "", onlyErrors, asJSON)
}

func writeAgentsWithFilterAndOrder(w io.Writer, withStats bool, search string, limit int, sortBy string, order string, onlyErrors bool, asJSON bool) error {
	if onlyErrors && !withStats {
		return errors.New("--only-errors requires --stats")
	}
	if limit < 0 {
		return fmt.Errorf("--limit must be non-negative, got %d", limit)
	}
	wantSort, err := validateAgentsSort(sortBy)
	if err != nil {
		return err
	}
	normOrder, err := normalizeEvalSortOrder(order)
	if err != nil {
		return err
	}
	wantSearch := strings.ToLower(strings.TrimSpace(search))

	body, err := doJSONRequest(http.MethodGet, "/api/agents", nil, nil)
	if err != nil {
		return err
	}
	if !withStats && asJSON && wantSearch == "" && limit == 0 && wantSort != "name" && normOrder == "" {
		return printRawJSON(w, body)
	}
	var payload struct {
		Agents []string `json:"agents"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if !withStats {
		filtered := make([]string, 0, len(payload.Agents))
		for _, name := range payload.Agents {
			if wantSearch != "" && !strings.Contains(strings.ToLower(name), wantSearch) {
				continue
			}
			filtered = append(filtered, name)
		}
		if wantSort == "name" || normOrder != "" {
			sort.Strings(filtered)
			if normOrder == "desc" {
				sort.Sort(sort.Reverse(sort.StringSlice(filtered)))
			}
		}
		if limit > 0 && len(filtered) > limit {
			filtered = filtered[:limit]
		}
		out := &output.Writer{Out: w, Err: os.Stderr}
		if asJSON {
			return out.PrintJSON(map[string]interface{}{"agents": filtered})
		}
		if len(filtered) == 0 {
			fmt.Fprintln(w, "No agents recorded.")
			return nil
		}
		rows := make([][]string, 0, len(filtered))
		for i, name := range filtered {
			rows = append(rows, []string{strconv.Itoa(i + 1), name})
		}
		out.PrintTable([]string{"#", "AGENT"}, rows)
		return nil
	}

	params := url.Values{}
	params.Set("limit", "200")
	traceBody, err := doJSONRequest(http.MethodGet, "/api/traces", params, nil)
	if err != nil {
		return err
	}
	records, total, err := decodeTraceList(traceBody)
	if err != nil {
		return err
	}
	stats := computeTraceStats(records, total)
	byName := make(map[string]AgentStats, len(stats.Agents)+len(payload.Agents))
	for _, a := range stats.Agents {
		byName[a.AgentName] = a
	}
	for _, name := range payload.Agents {
		if _, exists := byName[name]; !exists {
			byName[name] = AgentStats{AgentName: name}
		}
	}

	merged := make([]AgentStats, 0, len(byName))
	for _, entry := range byName {
		if wantSearch != "" && !strings.Contains(strings.ToLower(entry.AgentName), wantSearch) {
			continue
		}
		if onlyErrors && entry.Errors == 0 {
			continue
		}
		merged = append(merged, entry)
	}
	asc := wantSort == "name"
	if normOrder == "asc" {
		asc = true
	} else if normOrder == "desc" {
		asc = false
	}
	sort.Slice(merged, func(i, j int) bool {
		switch wantSort {
		case "errors":
			if merged[i].Errors != merged[j].Errors {
				if asc {
					return merged[i].Errors < merged[j].Errors
				}
				return merged[i].Errors > merged[j].Errors
			}
		case "cost":
			if merged[i].TotalCostUSD != merged[j].TotalCostUSD {
				if asc {
					return merged[i].TotalCostUSD < merged[j].TotalCostUSD
				}
				return merged[i].TotalCostUSD > merged[j].TotalCostUSD
			}
		case "duration":
			if merged[i].AvgDurationMs != merged[j].AvgDurationMs {
				if asc {
					return merged[i].AvgDurationMs < merged[j].AvgDurationMs
				}
				return merged[i].AvgDurationMs > merged[j].AvgDurationMs
			}
		case "name":
			if asc {
				return merged[i].AgentName < merged[j].AgentName
			}
			return merged[i].AgentName > merged[j].AgentName
		default:
			if merged[i].Traces != merged[j].Traces {
				if asc {
					return merged[i].Traces < merged[j].Traces
				}
				return merged[i].Traces > merged[j].Traces
			}
		}
		return merged[i].AgentName < merged[j].AgentName
	})
	if limit > 0 && len(merged) > limit {
		merged = merged[:limit]
	}

	out := &output.Writer{Out: w, Err: os.Stderr}
	if asJSON {
		return out.PrintJSON(map[string]interface{}{"agents": merged})
	}
	if len(merged) == 0 {
		fmt.Fprintln(w, "No agents recorded.")
		return nil
	}
	rows := make([][]string, 0, len(merged))
	for i, a := range merged {
		rows = append(rows, []string{
			strconv.Itoa(i + 1),
			output.Truncate(a.AgentName, 28),
			strconv.Itoa(a.Traces),
			strconv.Itoa(a.Errors),
			fmt.Sprintf("$%.6f", a.TotalCostUSD),
			fmt.Sprintf("%.0fms", a.AvgDurationMs),
		})
	}
	out.PrintTable([]string{"#", "AGENT", "TRACES", "ERRORS", "TOTAL COST", "AVG DURATION"}, rows)
	return nil
}

// ---- alerts -----------------------------------------------------------------

var alertsCmd = &cobra.Command{
	Use:   "alerts",
	Short: "Inspect and resolve AgentLens alerts and alert rules",
}

var (
	alertsListAgent            string
	alertsListSeverity         string
	alertsListMetric           string
	alertsListSearch           string
	alertsListSort             string
	alertsListOrder            string
	alertsListUnresolved       bool
	alertsListLimit            int
	alertsListOffset           int
	alertsListJSON             bool
	alertsListExitCode         bool
	alertsRulesAgent           string
	alertsRulesMetric          string
	alertsRulesSearch          string
	alertsRulesOnlyEnabled     bool
	alertsRulesSort            string
	alertsRulesOrder           string
	alertsRulesLimit           int
	alertsRulesJSON            bool
	alertsSummaryJSON          bool
	alertsSummaryMaxUnresolved int
	alertsResolveJSON          bool
)

var alertsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List triggered alert events",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAlertsListWithFilter(os.Stdout, alertsListOptions{
			Agent:          alertsListAgent,
			Severity:       alertsListSeverity,
			Metric:         alertsListMetric,
			Search:         alertsListSearch,
			Sort:           alertsListSort,
			Order:          alertsListOrder,
			UnresolvedOnly: alertsListUnresolved,
			Limit:          alertsListLimit,
			Offset:         alertsListOffset,
			AsJSON:         alertsListJSON,
			ExitCode:       alertsListExitCode,
		})
	},
}

var alertsRulesCmd = &cobra.Command{
	Use:   "rules",
	Short: "List configured alert rules",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAlertRulesWithOptions(os.Stdout, alertRulesOptions{
			Agent:       alertsRulesAgent,
			Metric:      alertsRulesMetric,
			Search:      alertsRulesSearch,
			OnlyEnabled: alertsRulesOnlyEnabled,
			Sort:        alertsRulesSort,
			Order:       alertsRulesOrder,
			Limit:       alertsRulesLimit,
			AsJSON:      alertsRulesJSON,
		})
	},
}

var alertsSummaryCmd = &cobra.Command{
	Use:   "summary",
	Short: "Show unresolved alert count",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		var maxPtr *int
		if cmd.Flags().Changed("max-unresolved") || alertsSummaryMaxUnresolved >= 0 {
			val := alertsSummaryMaxUnresolved
			maxPtr = &val
		}
		return writeAlertsSummaryWithOptions(os.Stdout, maxPtr, alertsSummaryJSON)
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
	alertsListCmd.Flags().StringVar(&alertsListSeverity, "severity", "", "Filter alerts by severity (case-insensitive)")
	alertsListCmd.Flags().StringVar(&alertsListMetric, "metric", "", "Filter alerts by metric (case-insensitive)")
	alertsListCmd.Flags().StringVarP(&alertsListSearch, "search", "q", "", "Filter alerts by keyword across id, agent, metric, severity, or message")
	alertsListCmd.Flags().StringVar(&alertsListSort, "sort", "", "Sort alerts by field: id, agent, metric, severity, or created_at")
	alertsListCmd.Flags().StringVar(&alertsListOrder, "order", "", "Sort direction: asc or desc")
	alertsListCmd.Flags().BoolVar(&alertsListUnresolved, "unresolved", false, "Only show unresolved alerts")
	alertsListCmd.Flags().IntVar(&alertsListLimit, "limit", 50, "Maximum number of alerts")
	alertsListCmd.Flags().IntVar(&alertsListOffset, "offset", 0, "Offset into alert results")
	alertsListCmd.Flags().BoolVar(&alertsListJSON, "json", false, "Output raw JSON")
	alertsListCmd.Flags().BoolVar(&alertsListExitCode, "exit-code", false, "Exit non-zero if one or more matching alerts exist")

	alertsRulesCmd.Flags().StringVar(&alertsRulesAgent, "agent", "", "Filter rules by agent name")
	alertsRulesCmd.Flags().StringVar(&alertsRulesMetric, "metric", "", "Filter rules by metric (cost, error_rate, latency, missing_span)")
	alertsRulesCmd.Flags().StringVarP(&alertsRulesSearch, "search", "q", "", "Filter alert rules by ID, name, or metric substring")
	alertsRulesCmd.Flags().BoolVar(&alertsRulesOnlyEnabled, "only-enabled", false, "Only show enabled alert rules")
	alertsRulesCmd.Flags().StringVar(&alertsRulesSort, "sort", "", "Sort alert rules by field: id, name, agent, metric, or threshold")
	alertsRulesCmd.Flags().StringVar(&alertsRulesOrder, "order", "", "Sort direction: asc or desc (default: asc)")
	alertsRulesCmd.Flags().IntVar(&alertsRulesLimit, "limit", 0, "Maximum number of alert rules to display (0 = all)")
	alertsRulesCmd.Flags().BoolVar(&alertsRulesJSON, "json", false, "Output raw JSON")
	alertsSummaryCmd.Flags().BoolVar(&alertsSummaryJSON, "json", false, "Output raw JSON")
	alertsSummaryCmd.Flags().IntVar(&alertsSummaryMaxUnresolved, "max-unresolved", -1, "Fail with exit code 1 if unresolved alerts exceed threshold (-1 disables)")
	alertsResolveCmd.Flags().BoolVar(&alertsResolveJSON, "json", false, "Output raw JSON")

	alertsCmd.AddCommand(alertsListCmd)
	alertsCmd.AddCommand(alertsRulesCmd)
	alertsCmd.AddCommand(alertsSummaryCmd)
	alertsCmd.AddCommand(alertsResolveCmd)
}

type alertsListOptions struct {
	Agent          string
	Severity       string
	Metric         string
	Search         string
	Sort           string
	Order          string
	UnresolvedOnly bool
	Limit          int
	Offset         int
	AsJSON         bool
	ExitCode       bool
}

func writeAlertsList(w io.Writer, agent, severity string, unresolvedOnly bool, limit, offset int, asJSON bool) error {
	return writeAlertsListWithOptions(w, agent, severity, unresolvedOnly, limit, offset, asJSON, false)
}

func writeAlertsListWithOptions(w io.Writer, agent, severity string, unresolvedOnly bool, limit, offset int, asJSON, exitCode bool) error {
	return writeAlertsListWithFilter(w, alertsListOptions{
		Agent:          agent,
		Severity:       severity,
		UnresolvedOnly: unresolvedOnly,
		Limit:          limit,
		Offset:         offset,
		AsJSON:         asJSON,
		ExitCode:       exitCode,
	})
}

func alertMatchesSearch(a map[string]interface{}, needle string) bool {
	for _, field := range []string{"id", "agent_name", "metric", "severity", "message"} {
		if strings.Contains(strings.ToLower(strVal(a, field)), needle) {
			return true
		}
	}
	return false
}

func alertSeverityRank(raw string) int {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "critical":
		return 4
	case "high":
		return 3
	case "warning", "medium":
		return 2
	case "info", "low":
		return 1
	default:
		return 0
	}
}

func writeAlertsListWithFilter(w io.Writer, opts alertsListOptions) error {
	sortField, err := normalizeEvalSortField(opts.Sort, "id", "agent", "metric", "severity", "created_at")
	if err != nil {
		return err
	}
	normOrder, err := normalizeEvalSortOrder(opts.Order)
	if err != nil {
		return err
	}
	params := url.Values{}
	if opts.Agent != "" {
		params.Set("agent_name", opts.Agent)
	}
	if opts.UnresolvedOnly {
		params.Set("resolved", "false")
	}
	if opts.Limit > 0 {
		params.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Offset > 0 {
		params.Set("offset", strconv.Itoa(opts.Offset))
	}
	body, err := doJSONRequest(http.MethodGet, "/api/alerts", params, nil)
	if err != nil {
		return err
	}
	severityFilter := strings.TrimSpace(opts.Severity)
	metricFilter := strings.TrimSpace(opts.Metric)
	searchFilter := strings.ToLower(strings.TrimSpace(opts.Search))
	hasSort := sortField != "" || normOrder != ""
	hasClientFilter := severityFilter != "" || metricFilter != "" || searchFilter != "" || hasSort
	if opts.AsJSON && !hasClientFilter && !opts.ExitCode {
		return printRawJSON(w, body)
	}
	var payload struct {
		Alerts []map[string]interface{} `json:"alerts"`
		Total  int                      `json:"total"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		if opts.ExitCode {
			return fmt.Errorf("%w: invalid alerts payload", errTriggeredAlertsFound)
		}
		return nil
	}
	filtered := payload.Alerts
	if severityFilter != "" || metricFilter != "" || searchFilter != "" {
		filtered = make([]map[string]interface{}, 0, len(payload.Alerts))
		for _, a := range payload.Alerts {
			if severityFilter != "" && !strings.EqualFold(strVal(a, "severity"), severityFilter) {
				continue
			}
			if metricFilter != "" && !strings.EqualFold(strVal(a, "metric"), metricFilter) {
				continue
			}
			if searchFilter != "" && !alertMatchesSearch(a, searchFilter) {
				continue
			}
			filtered = append(filtered, a)
		}
	} else {
		filtered = append([]map[string]interface{}(nil), payload.Alerts...)
	}
	if hasSort {
		if sortField == "" {
			sortField = "id"
		}
		asc := normOrder != "desc"
		if normOrder == "" && (sortField == "severity" || sortField == "created_at") {
			asc = false
		}
		sortKeys := map[string]string{
			"id":         "id",
			"agent":      "agent_name",
			"metric":     "metric",
			"created_at": "created_at",
		}
		sort.SliceStable(filtered, func(i, j int) bool {
			if sortField == "severity" {
				ri, rj := alertSeverityRank(strVal(filtered[i], "severity")), alertSeverityRank(strVal(filtered[j], "severity"))
				if ri != rj {
					if asc {
						return ri < rj
					}
					return ri > rj
				}
			} else {
				key := sortKeys[sortField]
				vi := strings.ToLower(strVal(filtered[i], key))
				vj := strings.ToLower(strVal(filtered[j], key))
				if vi != vj {
					if asc {
						return vi < vj
					}
					return vi > vj
				}
			}
			idi := strings.ToLower(strVal(filtered[i], "id"))
			idj := strings.ToLower(strVal(filtered[j], "id"))
			if asc {
				return idi < idj
			}
			return idi > idj
		})
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		if !hasClientFilter {
			if err := printRawJSON(w, body); err != nil {
				return err
			}
		} else {
			if err := out.PrintJSON(map[string]interface{}{
				"alerts": filtered,
				"total":  len(filtered),
			}); err != nil {
				return err
			}
		}
		if opts.ExitCode && len(filtered) > 0 {
			return fmt.Errorf("%w (%d alert(s))", errTriggeredAlertsFound, len(filtered))
		}
		return nil
	}
	if len(filtered) == 0 {
		fmt.Fprintln(w, "No alerts found.")
		return nil
	}
	rows := make([][]string, 0, len(filtered))
	for _, a := range filtered {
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
	if opts.ExitCode {
		return fmt.Errorf("%w (%d alert(s))", errTriggeredAlertsFound, len(filtered))
	}
	return nil
}

type alertRulesOptions struct {
	Agent       string
	Metric      string
	Search      string
	OnlyEnabled bool
	Sort        string
	Order       string
	Limit       int
	AsJSON      bool
}

func writeAlertRules(w io.Writer, agent, metric string, onlyEnabled bool, asJSON bool) error {
	return writeAlertRulesWithLimit(w, agent, metric, onlyEnabled, 0, asJSON)
}

func writeAlertRulesWithLimit(w io.Writer, agent, metric string, onlyEnabled bool, limit int, asJSON bool) error {
	return writeAlertRulesWithOptions(w, alertRulesOptions{
		Agent:       agent,
		Metric:      metric,
		OnlyEnabled: onlyEnabled,
		Limit:       limit,
		AsJSON:      asJSON,
	})
}

func writeAlertRulesWithOptions(w io.Writer, opts alertRulesOptions) error {
	if opts.Limit < 0 {
		return fmt.Errorf("--limit must be non-negative, got %d", opts.Limit)
	}
	sortField, err := normalizeEvalSortField(opts.Sort, "id", "name", "agent", "metric", "threshold")
	if err != nil {
		return err
	}
	normOrder, err := normalizeEvalSortOrder(opts.Order)
	if err != nil {
		return err
	}
	wantSearch := strings.ToLower(strings.TrimSpace(opts.Search))
	params := url.Values{}
	if opts.Agent != "" {
		params.Set("agent_name", opts.Agent)
	}
	if opts.Metric != "" {
		params.Set("metric", opts.Metric)
	}
	if opts.OnlyEnabled {
		params.Set("enabled", "true")
	}
	body, err := doJSONRequest(http.MethodGet, "/api/alert-rules", params, nil)
	if err != nil {
		return err
	}
	if opts.AsJSON && !opts.OnlyEnabled && wantSearch == "" && sortField == "" && normOrder == "" && opts.Limit == 0 {
		return printRawJSON(w, body)
	}
	var payload struct {
		Rules []map[string]interface{} `json:"rules"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	rulesSlice := make([]map[string]interface{}, 0, len(payload.Rules))
	for _, r := range payload.Rules {
		if wantSearch != "" {
			id := strings.ToLower(strVal(r, "id"))
			name := strings.ToLower(strVal(r, "name"))
			metricVal := strings.ToLower(strVal(r, "metric"))
			if !strings.Contains(id, wantSearch) && !strings.Contains(name, wantSearch) && !strings.Contains(metricVal, wantSearch) {
				continue
			}
		}
		rulesSlice = append(rulesSlice, r)
	}
	if sortField != "" || normOrder != "" {
		if sortField == "" {
			sortField = "id"
		}
		asc := normOrder != "desc"
		sortKeys := map[string]string{
			"id":     "id",
			"name":   "name",
			"agent":  "agent_name",
			"metric": "metric",
		}
		sort.SliceStable(rulesSlice, func(i, j int) bool {
			if sortField == "threshold" {
				ti, erri := strconv.ParseFloat(strVal(rulesSlice[i], "threshold"), 64)
				tj, errj := strconv.ParseFloat(strVal(rulesSlice[j], "threshold"), 64)
				if erri == nil && errj == nil && ti != tj {
					if asc {
						return ti < tj
					}
					return ti > tj
				}
			} else {
				key := sortKeys[sortField]
				vi := strings.ToLower(strVal(rulesSlice[i], key))
				vj := strings.ToLower(strVal(rulesSlice[j], key))
				if vi != vj {
					if asc {
						return vi < vj
					}
					return vi > vj
				}
			}
			idi := strings.ToLower(strVal(rulesSlice[i], "id"))
			idj := strings.ToLower(strVal(rulesSlice[j], "id"))
			if asc {
				return idi < idj
			}
			return idi > idj
		})
	}
	if opts.Limit > 0 && len(rulesSlice) > opts.Limit {
		rulesSlice = rulesSlice[:opts.Limit]
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		return out.PrintJSON(map[string]interface{}{
			"rules": rulesSlice,
			"total": len(rulesSlice),
		})
	}
	if len(rulesSlice) == 0 {
		fmt.Fprintln(w, "No alert rules configured.")
		return nil
	}
	rows := make([][]string, 0, len(rulesSlice))
	for _, r := range rulesSlice {
		agentCol := strVal(r, "agent_name")
		if agentCol == "" {
			agentCol = "*"
		}
		rows = append(rows, []string{
			strVal(r, "id"),
			strVal(r, "name"),
			agentCol,
			strVal(r, "metric"),
			strVal(r, "operator"),
			strVal(r, "threshold"),
			strVal(r, "mode"),
			strVal(r, "enabled"),
		})
	}
	out.PrintTable([]string{"ID", "NAME", "AGENT", "METRIC", "OP", "THRESHOLD", "MODE", "ENABLED"}, rows)
	return nil
}

func writeAlertsSummary(w io.Writer, asJSON bool) error {
	return writeAlertsSummaryWithOptions(w, nil, asJSON)
}

func writeAlertsSummaryWithOptions(w io.Writer, maxUnresolved *int, asJSON bool) error {
	if maxUnresolved != nil && *maxUnresolved < 0 {
		return fmt.Errorf("--max-unresolved must be non-negative, got %d", *maxUnresolved)
	}
	body, err := doJSONRequest(http.MethodGet, "/api/alerts/summary", nil, nil)
	if err != nil {
		return err
	}
	var parsed struct {
		UnresolvedCount int `json:"unresolved_count"`
	}
	parseErr := json.Unmarshal(body, &parsed)
	if asJSON {
		if err := printRawJSON(w, body); err != nil {
			return err
		}
	} else if parseErr != nil {
		fmt.Fprintln(w, string(body))
	} else {
		fmt.Fprintf(w, "Unresolved Alerts : %d\n", parsed.UnresolvedCount)
	}
	if maxUnresolved != nil {
		if parseErr != nil {
			return fmt.Errorf("parsing alerts summary: %w", parseErr)
		}
		if parsed.UnresolvedCount > *maxUnresolved {
			return fmt.Errorf(
				"%w: unresolved_count=%d exceeds max_unresolved=%d",
				errUnresolvedAlertsExceeded,
				parsed.UnresolvedCount,
				*maxUnresolved,
			)
		}
	}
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
	autopsyFailOn   string
)

var autopsyCmd = &cobra.Command{
	Use:   "autopsy <trace-id>",
	Short: "Fetch, run, or clear AI failure autopsy for a trace",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeAutopsyWithOptions(os.Stdout, args[0], autopsyRun, autopsyDelete, autopsyProvider, autopsyModel, autopsyJSON, autopsyFailOn)
	},
}

func init() {
	autopsyCmd.Flags().BoolVar(&autopsyRun, "run", false, "Trigger AI autopsy analysis (POST)")
	autopsyCmd.Flags().StringVar(&autopsyProvider, "provider", "", "LLM provider override for --run")
	autopsyCmd.Flags().StringVar(&autopsyModel, "model", "", "LLM model override for --run")
	autopsyCmd.Flags().BoolVar(&autopsyDelete, "delete", false, "Delete cached autopsy (DELETE)")
	autopsyCmd.Flags().BoolVar(&autopsyJSON, "json", false, "Output raw JSON")
	autopsyCmd.Flags().StringVar(&autopsyFailOn, "fail-on", "", "Exit non-zero if autopsy severity >= threshold (critical|high|medium|low)")
}

func autopsySeverityRank(severity string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "low":
		return 1, true
	case "medium":
		return 2, true
	case "high":
		return 3, true
	case "critical":
		return 4, true
	default:
		return 0, false
	}
}

func writeAutopsy(w io.Writer, traceID string, run, del bool, provider, model string, asJSON bool) error {
	return writeAutopsyWithOptions(w, traceID, run, del, provider, model, asJSON, "")
}

func writeAutopsyWithOptions(w io.Writer, traceID string, run, del bool, provider, model string, asJSON bool, failOn string) error {
	if traceID == "" {
		return fmt.Errorf("trace-id must not be empty")
	}
	if run && del {
		return fmt.Errorf("--run and --delete cannot be combined")
	}
	failRank := 0
	failNorm := strings.ToLower(strings.TrimSpace(failOn))
	if failNorm != "" {
		if del {
			return fmt.Errorf("--fail-on and --delete cannot be combined")
		}
		var ok bool
		failRank, ok = autopsySeverityRank(failNorm)
		if !ok {
			return fmt.Errorf("invalid --fail-on %q (expected critical, high, medium, or low)", failOn)
		}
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

	var payload map[string]interface{}
	unmarshalErr := json.Unmarshal(body, &payload)

	if asJSON {
		if err := printRawJSON(w, body); err != nil {
			return err
		}
	} else if unmarshalErr != nil {
		fmt.Fprintln(w, string(body))
		if failRank == 0 {
			return nil
		}
	} else {
		fmt.Fprintf(w, "Trace ID      : %s\n", traceID)
		fmt.Fprintf(w, "Severity      : %s\n", strVal(payload, "severity"))
		fmt.Fprintf(w, "Root Cause    : %s\n", strVal(payload, "root_cause"))
		fmt.Fprintf(w, "Summary       : %s\n", strVal(payload, "summary"))
		fmt.Fprintf(w, "Suggested Fix : %s\n", strVal(payload, "suggested_fix"))
		fmt.Fprintf(w, "Model         : %s (%s)\n", strVal(payload, "llm_model"), strVal(payload, "llm_provider"))
	}

	if failRank > 0 && unmarshalErr == nil {
		sev := strVal(payload, "severity")
		if gotRank, ok := autopsySeverityRank(sev); ok && gotRank >= failRank {
			return fmt.Errorf("%w: autopsy severity %q meets or exceeds --fail-on %q", errAutopsySeverityExceeded, sev, failNorm)
		}
	}
	return nil
}
