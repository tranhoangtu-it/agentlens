// stats.go — agentlens stats: trace summary metrics, latency percentiles, and per-agent breakdown
package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tranhoangtu-it/agentlens/cli/internal/output"
)

var errStatsThresholdExceeded = errors.New("trace stats threshold exceeded")

type traceRecord struct {
	ID           string   `json:"id"`
	TraceID      string   `json:"trace_id"`
	AgentName    string   `json:"agent_name"`
	Status       string   `json:"status"`
	DurationMs   *float64 `json:"duration_ms"`
	TotalCostUSD float64  `json:"total_cost_usd"`
	SpanCount    int      `json:"span_count"`
}

// AgentStats holds rolled-up metrics for one agent.
type AgentStats struct {
	AgentName     string  `json:"agent_name"`
	Traces        int     `json:"traces"`
	Errors        int     `json:"errors"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
	AvgDurationMs float64 `json:"avg_duration_ms"`
}

// TraceStatsReport summarizes fetched traces across statuses, cost, latency, and agents.
type TraceStatsReport struct {
	TotalMatching int          `json:"total_matching"`
	TotalFetched  int          `json:"total_fetched"`
	Completed     int          `json:"completed"`
	Error         int          `json:"error"`
	Running       int          `json:"running"`
	ErrorRatePct  float64      `json:"error_rate_pct"`
	TotalCostUSD  float64      `json:"total_cost_usd"`
	AvgCostUSD    float64      `json:"avg_cost_usd"`
	P50DurationMs float64      `json:"p50_duration_ms"`
	P95DurationMs float64      `json:"p95_duration_ms"`
	P99DurationMs float64      `json:"p99_duration_ms"`
	Agents        []AgentStats `json:"agents"`
}

type traceStatsOptions struct {
	Agent        string
	Status       string
	FromDate     string
	ToDate       string
	Limit        int
	Sort         string
	Order        string
	OnlyErrors   bool
	AsJSON       bool
	MaxErrorRate *float64
	MaxP95Ms     *float64
	MaxCost      *float64
}

var (
	statsAgent        string
	statsStatus       string
	statsFrom         string
	statsTo           string
	statsLimit        int
	statsSort         string
	statsOrder        string
	statsOnlyErrors   bool
	statsJSON         bool
	statsMaxErrorRate float64
	statsMaxP95Ms     float64
	statsMaxCost      float64
)

var statsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Summarize trace counts, error rate, cost, and P50/P95/P99 latency",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		opts := traceStatsOptions{
			Agent:      statsAgent,
			Status:     statsStatus,
			FromDate:   statsFrom,
			ToDate:     statsTo,
			Limit:      statsLimit,
			Sort:       statsSort,
			Order:      statsOrder,
			OnlyErrors: statsOnlyErrors,
			AsJSON:     statsJSON,
		}
		if cmd.Flags().Changed("max-error-rate") {
			v := statsMaxErrorRate
			opts.MaxErrorRate = &v
		}
		if cmd.Flags().Changed("max-p95-ms") {
			v := statsMaxP95Ms
			opts.MaxP95Ms = &v
		}
		if cmd.Flags().Changed("max-cost") {
			v := statsMaxCost
			opts.MaxCost = &v
		}
		return writeTraceStatsWithOptions(os.Stdout, opts)
	},
}

func init() {
	statsCmd.Flags().StringVar(&statsAgent, "agent", "", "Filter by agent name")
	statsCmd.Flags().StringVar(&statsStatus, "status", "", "Filter by trace status (completed, running, error)")
	statsCmd.Flags().StringVar(&statsFrom, "from", "", "ISO date lower bound on created_at")
	statsCmd.Flags().StringVar(&statsTo, "to", "", "ISO date upper bound on created_at")
	statsCmd.Flags().IntVar(&statsLimit, "limit", 200, "Maximum traces to sample (1..200)")
	statsCmd.Flags().StringVar(&statsSort, "sort", "traces", "Sort per-agent breakdown (traces|errors|cost|duration|name)")
	statsCmd.Flags().StringVar(&statsOrder, "order", "", "Sort direction for per-agent breakdown (asc|desc)")
	statsCmd.Flags().BoolVar(&statsOnlyErrors, "only-errors", false, "Only show agents with errors > 0 in breakdown")
	statsCmd.Flags().Float64Var(&statsMaxErrorRate, "max-error-rate", 0, "Exit non-zero if error rate (%) exceeds this threshold (0..100)")
	statsCmd.Flags().Float64Var(&statsMaxP95Ms, "max-p95-ms", 0, "Exit non-zero if P95 latency (ms) exceeds this threshold (> 0)")
	statsCmd.Flags().Float64Var(&statsMaxCost, "max-cost", 0, "Exit non-zero if total cost (USD) exceeds this threshold (>= 0)")
	statsCmd.Flags().BoolVar(&statsJSON, "json", false, "Output JSON report")
}

func writeTraceStats(w io.Writer, agent, status string, limit int, asJSON bool) error {
	return writeTraceStatsWithOptions(w, traceStatsOptions{
		Agent:  agent,
		Status: status,
		Limit:  limit,
		AsJSON: asJSON,
	})
}

func validateStatsSort(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "traces":
		return "traces", nil
	case "errors", "cost", "duration", "name":
		return strings.ToLower(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("invalid --sort %q (must be traces, errors, cost, duration, or name)", raw)
	}
}

func validateStatsOrder(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "asc", "desc":
		return strings.ToLower(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("invalid --order %q (must be asc or desc)", raw)
	}
}

func sortAndFilterAgentStats(agents []AgentStats, sortBy, order string, onlyErrors bool) []AgentStats {
	out := make([]AgentStats, 0, len(agents))
	for _, a := range agents {
		if onlyErrors && a.Errors == 0 {
			continue
		}
		out = append(out, a)
	}
	norm := strings.ToLower(strings.TrimSpace(sortBy))
	normOrder := strings.ToLower(strings.TrimSpace(order))
	asc := norm == "name"
	if normOrder != "" {
		asc = normOrder == "asc"
	}
	sort.Slice(out, func(i, j int) bool {
		var equal, less bool
		switch norm {
		case "errors":
			equal = out[i].Errors == out[j].Errors
			less = out[i].Errors < out[j].Errors
		case "cost":
			equal = out[i].TotalCostUSD == out[j].TotalCostUSD
			less = out[i].TotalCostUSD < out[j].TotalCostUSD
		case "duration":
			equal = out[i].AvgDurationMs == out[j].AvgDurationMs
			less = out[i].AvgDurationMs < out[j].AvgDurationMs
		case "name":
			aName := strings.ToLower(out[i].AgentName)
			bName := strings.ToLower(out[j].AgentName)
			equal = aName == bName
			less = aName < bName
		default:
			equal = out[i].Traces == out[j].Traces
			less = out[i].Traces < out[j].Traces
		}
		if !equal {
			if asc {
				return less
			}
			return !less
		}
		return out[i].AgentName < out[j].AgentName
	})
	return out
}

func validateStatsThresholds(opts traceStatsOptions) error {
	if _, err := validateStatsSort(opts.Sort); err != nil {
		return err
	}
	if _, err := validateStatsOrder(opts.Order); err != nil {
		return err
	}
	if opts.MaxErrorRate != nil && (math.IsNaN(*opts.MaxErrorRate) || *opts.MaxErrorRate < 0 || *opts.MaxErrorRate > 100) {
		return fmt.Errorf("--max-error-rate must be between 0 and 100")
	}
	if opts.MaxP95Ms != nil && (math.IsNaN(*opts.MaxP95Ms) || *opts.MaxP95Ms <= 0) {
		return fmt.Errorf("--max-p95-ms must be positive")
	}
	if opts.MaxCost != nil && (math.IsNaN(*opts.MaxCost) || *opts.MaxCost < 0) {
		return fmt.Errorf("--max-cost must be non-negative")
	}
	return nil
}

func checkStatsThresholds(report TraceStatsReport, opts traceStatsOptions) error {
	var breaches []string
	if opts.MaxErrorRate != nil && report.ErrorRatePct > *opts.MaxErrorRate {
		breaches = append(breaches, fmt.Sprintf("error rate %.1f%% > %.1f%%", report.ErrorRatePct, *opts.MaxErrorRate))
	}
	if opts.MaxP95Ms != nil && report.P95DurationMs > *opts.MaxP95Ms {
		breaches = append(breaches, fmt.Sprintf("P95 latency %.0fms > %.0fms", report.P95DurationMs, *opts.MaxP95Ms))
	}
	if opts.MaxCost != nil && report.TotalCostUSD > *opts.MaxCost {
		breaches = append(breaches, fmt.Sprintf("total cost $%.6f > $%.6f", report.TotalCostUSD, *opts.MaxCost))
	}
	if len(breaches) > 0 {
		return fmt.Errorf("%w: %s", errStatsThresholdExceeded, strings.Join(breaches, "; "))
	}
	return nil
}

func writeTraceStatsWithOptions(w io.Writer, opts traceStatsOptions) error {
	if opts.Limit < 1 || opts.Limit > 200 {
		return fmt.Errorf("--limit must be between 1 and 200")
	}
	if err := validateStatsThresholds(opts); err != nil {
		return err
	}
	client, err := newClient()
	if err != nil {
		return err
	}

	params := url.Values{}
	params.Set("limit", strconv.Itoa(opts.Limit))
	if opts.Agent != "" {
		params.Set("agent_name", opts.Agent)
	}
	if opts.Status != "" {
		params.Set("status", opts.Status)
	}
	if opts.FromDate != "" {
		params.Set("from_date", opts.FromDate)
	}
	if opts.ToDate != "" {
		params.Set("to_date", opts.ToDate)
	}

	resp, err := client.Get("/api/traces", params)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	records, total, err := decodeTraceList(body)
	if err != nil {
		return err
	}
	report := computeTraceStats(records, total)
	report.Agents = sortAndFilterAgentStats(report.Agents, opts.Sort, opts.Order, opts.OnlyErrors)

	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		if err := out.PrintJSON(report); err != nil {
			return err
		}
		return checkStatsThresholds(report, opts)
	}

	fmt.Fprintf(w, "Traces   : %d fetched (total matching: %d)\n", report.TotalFetched, report.TotalMatching)
	fmt.Fprintf(w, "Status   : %d completed, %d error (%.1f%%), %d running\n",
		report.Completed, report.Error, report.ErrorRatePct, report.Running)
	fmt.Fprintf(w, "Cost     : $%.6f total ($%.6f avg/trace)\n", report.TotalCostUSD, report.AvgCostUSD)
	fmt.Fprintf(w, "Latency  : P50=%.0fms  P95=%.0fms  P99=%.0fms\n\n", report.P50DurationMs, report.P95DurationMs, report.P99DurationMs)

	if len(report.Agents) == 0 {
		fmt.Fprintln(w, "No agent traces found.")
		return checkStatsThresholds(report, opts)
	}

	headers := []string{"AGENT", "TRACES", "ERRORS", "TOTAL COST", "AVG DURATION"}
	rows := make([][]string, 0, len(report.Agents))
	for _, a := range report.Agents {
		rows = append(rows, []string{
			output.Truncate(a.AgentName, 28),
			strconv.Itoa(a.Traces),
			strconv.Itoa(a.Errors),
			fmt.Sprintf("$%.6f", a.TotalCostUSD),
			fmt.Sprintf("%.0fms", a.AvgDurationMs),
		})
	}
	out.PrintTable(headers, rows)
	return checkStatsThresholds(report, opts)
}

func decodeTraceList(body []byte) ([]traceRecord, int, error) {
	var wrapped struct {
		Traces []traceRecord `json:"traces"`
		Data   []traceRecord `json:"data"`
		Total  int           `json:"total"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil {
		records := wrapped.Traces
		if len(records) == 0 && len(wrapped.Data) > 0 {
			records = wrapped.Data
		}
		total := wrapped.Total
		if total == 0 {
			total = len(records)
		}
		return records, total, nil
	}
	var direct []traceRecord
	if err := json.Unmarshal(body, &direct); err != nil {
		return nil, 0, fmt.Errorf("decoding trace list: %w", err)
	}
	return direct, len(direct), nil
}

func computeTraceStats(records []traceRecord, totalMatching int) TraceStatsReport {
	report := TraceStatsReport{
		TotalMatching: totalMatching,
		TotalFetched:  len(records),
	}
	type agg struct {
		traces   int
		errors   int
		cost     float64
		durSum   float64
		durCount int
	}
	byAgent := map[string]*agg{}
	var durations []float64

	for _, r := range records {
		switch r.Status {
		case "completed", "success":
			report.Completed++
		case "error", "failed":
			report.Error++
		default:
			report.Running++
		}
		report.TotalCostUSD += r.TotalCostUSD
		if r.DurationMs != nil && *r.DurationMs >= 0 {
			durations = append(durations, *r.DurationMs)
		}

		name := r.AgentName
		if name == "" {
			name = "(unknown)"
		}
		entry := byAgent[name]
		if entry == nil {
			entry = &agg{}
			byAgent[name] = entry
		}
		entry.traces++
		if r.Status == "error" || r.Status == "failed" {
			entry.errors++
		}
		entry.cost += r.TotalCostUSD
		if r.DurationMs != nil && *r.DurationMs >= 0 {
			entry.durSum += *r.DurationMs
			entry.durCount++
		}
	}

	if report.TotalFetched > 0 {
		report.ErrorRatePct = (float64(report.Error) / float64(report.TotalFetched)) * 100
		report.AvgCostUSD = report.TotalCostUSD / float64(report.TotalFetched)
	}
	report.P50DurationMs = percentileNearestRank(durations, 0.50)
	report.P95DurationMs = percentileNearestRank(durations, 0.95)
	report.P99DurationMs = percentileNearestRank(durations, 0.99)

	agents := make([]AgentStats, 0, len(byAgent))
	for name, a := range byAgent {
		avgDur := 0.0
		if a.durCount > 0 {
			avgDur = a.durSum / float64(a.durCount)
		}
		agents = append(agents, AgentStats{
			AgentName:     name,
			Traces:        a.traces,
			Errors:        a.errors,
			TotalCostUSD:  a.cost,
			AvgDurationMs: avgDur,
		})
	}
	sort.Slice(agents, func(i, j int) bool {
		if agents[i].Traces != agents[j].Traces {
			return agents[i].Traces > agents[j].Traces
		}
		return agents[i].AgentName < agents[j].AgentName
	})
	report.Agents = agents
	return report
}

func percentileNearestRank(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
