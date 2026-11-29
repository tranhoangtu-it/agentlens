// traces.go — traces list / show / tail / diff subcommands
package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tranhoangtu-it/agentlens/cli/internal/output"
	"github.com/tranhoangtu-it/agentlens/cli/internal/stream"
)

// ---- parent command ---------------------------------------------------------

var tracesCmd = &cobra.Command{
	Use:   "traces",
	Short: "List, inspect, tail, and diff agent traces",
}

func init() {
	tracesCmd.AddCommand(tracesListCmd)
	tracesCmd.AddCommand(tracesShowCmd)
	tracesCmd.AddCommand(tracesTailCmd)
	tracesCmd.AddCommand(tracesDiffCmd)
	tracesCmd.AddCommand(tracesCriticalPathCmd)
	tracesCmd.AddCommand(tracesExportCmd)
}

// ---- traces list ------------------------------------------------------------

type tracesListOptions struct {
	Status      string
	Agent       string
	Query       string
	FromDate    string
	ToDate      string
	MinCost     *float64
	MaxCost     *float64
	MinDuration *float64
	MaxDuration *float64
	Sort        string
	Order       string
	Limit       int
	Offset      int
	OnlyErrors  bool
	AsJSON      bool
}

var (
	listStatus      string
	listAgent       string
	listQuery       string
	listFromDate    string
	listToDate      string
	listMinCost     float64
	listMaxCost     float64
	listMinDuration float64
	listMaxDuration float64
	listSort        string
	listOrder       string
	listLimit       int
	listOffset      int
	listOnlyErrors  bool
	listJSON        bool
)

var tracesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List traces",
	Args:  cobra.NoArgs,
	RunE:  runTracesList,
}

func init() {
	tracesListCmd.Flags().StringVar(&listStatus, "status", "", "Filter by status (e.g. error, success, completed)")
	tracesListCmd.Flags().StringVar(&listAgent, "agent", "", "Filter by agent name")
	tracesListCmd.Flags().StringVarP(&listQuery, "query", "q", "", "Search substring in agent name")
	tracesListCmd.Flags().StringVar(&listFromDate, "from", "", "ISO date lower bound on created_at")
	tracesListCmd.Flags().StringVar(&listToDate, "to", "", "ISO date upper bound on created_at")
	tracesListCmd.Flags().Float64Var(&listMinCost, "min-cost", 0, "Minimum trace total_cost_usd")
	tracesListCmd.Flags().Float64Var(&listMaxCost, "max-cost", 0, "Maximum trace total_cost_usd")
	tracesListCmd.Flags().Float64Var(&listMinDuration, "min-duration", 0, "Minimum trace duration_ms")
	tracesListCmd.Flags().Float64Var(&listMaxDuration, "max-duration", 0, "Maximum trace duration_ms")
	tracesListCmd.Flags().BoolVar(&listOnlyErrors, "only-errors", false, "Only show traces with status=error")
	tracesListCmd.Flags().StringVar(&listSort, "sort", "", "Sort field (created_at, duration_ms, total_cost_usd)")
	tracesListCmd.Flags().StringVar(&listOrder, "order", "", "Sort order (asc, desc)")
	tracesListCmd.Flags().IntVar(&listLimit, "limit", 20, "Maximum number of traces to return")
	tracesListCmd.Flags().IntVar(&listOffset, "offset", 0, "Offset into trace results")
	tracesListCmd.Flags().BoolVar(&listJSON, "json", false, "Output raw JSON")
}

func runTracesList(cmd *cobra.Command, args []string) error {
	var minCostPtr, maxCostPtr *float64
	if cmd != nil && cmd.Flags().Changed("min-cost") {
		v := listMinCost
		minCostPtr = &v
	}
	if cmd != nil && cmd.Flags().Changed("max-cost") {
		v := listMaxCost
		maxCostPtr = &v
	}
	var minDurPtr, maxDurPtr *float64
	if cmd != nil && cmd.Flags().Changed("min-duration") {
		v := listMinDuration
		minDurPtr = &v
	}
	if cmd != nil && cmd.Flags().Changed("max-duration") {
		v := listMaxDuration
		maxDurPtr = &v
	}
	return writeTracesList(os.Stdout, tracesListOptions{
		Status:      listStatus,
		Agent:       listAgent,
		Query:       listQuery,
		FromDate:    listFromDate,
		ToDate:      listToDate,
		MinCost:     minCostPtr,
		MaxCost:     maxCostPtr,
		MinDuration: minDurPtr,
		MaxDuration: maxDurPtr,
		Sort:        listSort,
		Order:       listOrder,
		Limit:       listLimit,
		Offset:      listOffset,
		OnlyErrors:  listOnlyErrors,
		AsJSON:      listJSON,
	})
}

func writeTracesList(w io.Writer, opts tracesListOptions) error {
	if opts.OnlyErrors && strings.TrimSpace(opts.Status) != "" && !strings.EqualFold(strings.TrimSpace(opts.Status), "error") {
		return fmt.Errorf("--only-errors cannot be combined with --status %q", opts.Status)
	}
	if opts.MinCost != nil && *opts.MinCost < 0 {
		return fmt.Errorf("--min-cost must be non-negative")
	}
	if opts.MaxCost != nil && *opts.MaxCost < 0 {
		return fmt.Errorf("--max-cost must be non-negative")
	}
	if opts.MinCost != nil && opts.MaxCost != nil && *opts.MinCost > *opts.MaxCost {
		return fmt.Errorf("--min-cost (%.6f) cannot exceed --max-cost (%.6f)", *opts.MinCost, *opts.MaxCost)
	}
	if opts.MinDuration != nil && *opts.MinDuration < 0 {
		return fmt.Errorf("--min-duration must be non-negative")
	}
	if opts.MaxDuration != nil && *opts.MaxDuration < 0 {
		return fmt.Errorf("--max-duration must be non-negative")
	}
	if opts.MinDuration != nil && opts.MaxDuration != nil && *opts.MinDuration > *opts.MaxDuration {
		return fmt.Errorf("--min-duration (%.2f) cannot exceed --max-duration (%.2f)", *opts.MinDuration, *opts.MaxDuration)
	}
	if opts.Offset < 0 {
		return fmt.Errorf("--offset must be non-negative")
	}

	client, err := newClient()
	if err != nil {
		return err
	}

	params := url.Values{}
	if opts.Status != "" {
		params.Set("status", opts.Status)
	} else if opts.OnlyErrors {
		params.Set("status", "error")
	}
	if opts.Agent != "" {
		params.Set("agent_name", opts.Agent)
	}
	if opts.Query != "" {
		params.Set("q", opts.Query)
	}
	if opts.FromDate != "" {
		params.Set("from_date", opts.FromDate)
	}
	if opts.ToDate != "" {
		params.Set("to_date", opts.ToDate)
	}
	if opts.MinCost != nil {
		params.Set("min_cost", strconv.FormatFloat(*opts.MinCost, 'f', -1, 64))
	}
	if opts.MaxCost != nil {
		params.Set("max_cost", strconv.FormatFloat(*opts.MaxCost, 'f', -1, 64))
	}
	if opts.MinDuration != nil {
		params.Set("min_duration", strconv.FormatFloat(*opts.MinDuration, 'f', -1, 64))
	}
	if opts.MaxDuration != nil {
		params.Set("max_duration", strconv.FormatFloat(*opts.MaxDuration, 'f', -1, 64))
	}
	if opts.Sort != "" {
		params.Set("sort", opts.Sort)
	}
	if opts.Order != "" {
		params.Set("order", opts.Order)
	}
	if opts.Limit > 0 {
		params.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Offset > 0 {
		params.Set("offset", strconv.Itoa(opts.Offset))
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

	hasDurationFilter := opts.MinDuration != nil || opts.MaxDuration != nil
	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		var v interface{}
		if err := json.Unmarshal(body, &v); err != nil {
			fmt.Fprintln(w, string(body))
			return nil
		}
		if hasDurationFilter {
			v = filterTracesJSONPayload(v, opts.MinDuration, opts.MaxDuration)
		}
		return out.PrintJSON(v)
	}

	// Parse raw slice OR server wrapper {traces:[...], total:N} OR {data:[...]}.
	var traces []map[string]interface{}
	var totalCount *int
	if err := json.Unmarshal(body, &traces); err != nil {
		var wrapper struct {
			Traces []map[string]interface{} `json:"traces"`
			Data   []map[string]interface{} `json:"data"`
			Total  *int                     `json:"total"`
		}
		if err2 := json.Unmarshal(body, &wrapper); err2 != nil {
			fmt.Fprintln(w, string(body))
			return nil
		}
		if wrapper.Traces != nil {
			traces = wrapper.Traces
		} else {
			traces = wrapper.Data
		}
		totalCount = wrapper.Total
	}

	if hasDurationFilter {
		traces = filterTracesByDuration(traces, opts.MinDuration, opts.MaxDuration)
	}

	if len(traces) == 0 {
		fmt.Fprintln(w, "No traces found.")
		return nil
	}

	headers := []string{"TRACE ID", "AGENT", "STATUS", "STARTED", "DURATION", "COST"}
	rows := make([][]string, 0, len(traces))
	for _, t := range traces {
		tid := strVal(t, "trace_id")
		if tid == "" {
			tid = strVal(t, "id")
		}
		started := strVal(t, "started_at")
		if started == "" {
			started = strVal(t, "created_at")
		}
		dur := strVal(t, "duration_ms")
		if dur != "" {
			dur += "ms"
		} else {
			dur = "-"
		}
		rows = append(rows, []string{
			tid,
			output.Truncate(strVal(t, "agent_name"), 24),
			strVal(t, "status"),
			formatTime(started),
			dur,
			traceCostVal(t),
		})
	}

	out.PrintTable(headers, rows)
	if totalCount != nil && *totalCount > len(traces) {
		fmt.Fprintf(w, "\nShowing %d of %d trace(s)\n", len(traces), *totalCount)
	}
	return nil
}

// ---- traces show ------------------------------------------------------------

var (
	showJSON       bool
	showSpanType   string
	showSpanStatus string
	showSpanName   string
)

var tracesShowCmd = &cobra.Command{
	Use:   "show <trace-id>",
	Short: "Show full detail of a trace including spans",
	Args:  cobra.ExactArgs(1),
	RunE:  runTracesShow,
}

func init() {
	tracesShowCmd.Flags().BoolVar(&showJSON, "json", false, "Output raw JSON")
	tracesShowCmd.Flags().StringVar(&showSpanType, "type", "", "Filter spans by span type (e.g. llm_call, tool_call)")
	tracesShowCmd.Flags().StringVar(&showSpanStatus, "status", "", "Filter spans by status (e.g. error, ok)")
	tracesShowCmd.Flags().StringVar(&showSpanName, "name", "", "Filter spans by case-insensitive name substring")
}

func runTracesShow(cmd *cobra.Command, args []string) error {
	return writeTraceShowWithOptions(os.Stdout, args[0], showSpanType, showSpanStatus, showSpanName, showJSON)
}

func writeTraceShow(w io.Writer, traceID, spanTypeFilter string, asJSON bool) error {
	return writeTraceShowWithOptions(w, traceID, spanTypeFilter, "", "", asJSON)
}

func filterTraceSpans(spans []interface{}, typeFilter, statusFilter, nameFilter string) []interface{} {
	wantType := strings.ToLower(strings.TrimSpace(typeFilter))
	wantStatus := strings.ToLower(strings.TrimSpace(statusFilter))
	wantName := strings.ToLower(strings.TrimSpace(nameFilter))
	filtered := make([]interface{}, 0, len(spans))
	for _, s := range spans {
		span, _ := s.(map[string]interface{})
		if wantType != "" && strings.ToLower(strVal(span, "type")) != wantType {
			continue
		}
		if wantStatus != "" && strings.ToLower(strVal(span, "status")) != wantStatus {
			continue
		}
		if wantName != "" && !strings.Contains(strings.ToLower(strVal(span, "name")), wantName) {
			continue
		}
		filtered = append(filtered, s)
	}
	return filtered
}

func writeTraceShowWithOptions(w io.Writer, traceID, spanTypeFilter, spanStatusFilter, spanNameFilter string, asJSON bool) error {
	if traceID == "" {
		return fmt.Errorf("trace-id must not be empty")
	}

	client, err := newClient()
	if err != nil {
		return err
	}

	resp, err := client.Get("/api/traces/"+url.PathEscape(traceID), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	hasSpanFilters := strings.TrimSpace(spanTypeFilter) != "" ||
		strings.TrimSpace(spanStatusFilter) != "" ||
		strings.TrimSpace(spanNameFilter) != ""

	out := &output.Writer{Out: w, Err: os.Stderr}
	if asJSON && !hasSpanFilters {
		var v interface{}
		if err := json.Unmarshal(body, &v); err != nil {
			fmt.Fprintln(w, string(body))
			return nil
		}
		return out.PrintJSON(v)
	}

	var trace map[string]interface{}
	if err := json.Unmarshal(body, &trace); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}

	if asJSON {
		if spansRaw, ok := trace["spans"]; ok {
			if spans, ok := spansRaw.([]interface{}); ok {
				trace["spans"] = filterTraceSpans(spans, spanTypeFilter, spanStatusFilter, spanNameFilter)
			}
		}
		return out.PrintJSON(trace)
	}

	tid := strVal(trace, "trace_id")
	if tid == "" {
		tid = strVal(trace, "id")
	}
	started := strVal(trace, "started_at")
	if started == "" {
		started = strVal(trace, "created_at")
	}

	// Print trace summary.
	fmt.Fprintf(w, "Trace ID  : %s\n", tid)
	fmt.Fprintf(w, "Agent     : %s\n", strVal(trace, "agent_name"))
	fmt.Fprintf(w, "Status    : %s\n", strVal(trace, "status"))
	fmt.Fprintf(w, "Started   : %s\n", formatTime(started))
	fmt.Fprintf(w, "Duration  : %sms\n", strVal(trace, "duration_ms"))
	if cost := strVal(trace, "total_cost_usd"); cost != "" {
		fmt.Fprintf(w, "Cost      : $%s\n", cost)
	}
	if tokens := strVal(trace, "total_tokens"); tokens != "" {
		fmt.Fprintf(w, "Tokens    : %s\n", tokens)
	}
	fmt.Fprintln(w)

	// Print spans table if present.
	spansRaw, ok := trace["spans"]
	if !ok {
		return nil
	}
	spans, ok := spansRaw.([]interface{})
	if !ok || len(spans) == 0 {
		fmt.Fprintln(w, "No spans recorded.")
		return nil
	}

	filtered := filterTraceSpans(spans, spanTypeFilter, spanStatusFilter, spanNameFilter)
	headers := []string{"SPAN ID", "NAME", "TYPE", "STATUS", "DURATION", "COST"}
	rows := make([][]string, 0, len(filtered))
	for _, s := range filtered {
		span, _ := s.(map[string]interface{})
		rows = append(rows, []string{
			spanIDVal(span),
			output.Truncate(strVal(span, "name"), 32),
			strVal(span, "type"),
			strVal(span, "status"),
			spanDurationVal(span),
			spanCostVal(span),
		})
	}
	if len(rows) == 0 {
		fmt.Fprintln(w, "No spans matched the requested filters.")
		return nil
	}
	out.PrintTable(headers, rows)
	return nil
}

// ---- traces tail ------------------------------------------------------------

var tailAgent string

var tracesTailCmd = &cobra.Command{
	Use:   "tail",
	Short: "Stream live trace events via SSE",
	Args:  cobra.NoArgs,
	RunE:  runTracesTail,
}

func init() {
	tracesTailCmd.Flags().StringVar(&tailAgent, "agent", "", "Filter events by agent name")
}

func runTracesTail(cmd *cobra.Command, args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if cfg.Endpoint == "" {
		return fmt.Errorf("no endpoint configured — run: agentlens config set endpoint <url>")
	}

	streamURL := cfg.Endpoint + "/api/traces/stream"
	if tailAgent != "" {
		streamURL += "?agent_name=" + url.QueryEscape(tailAgent)
	}

	fmt.Fprintf(os.Stdout, "Tailing traces from %s (Ctrl+C to stop)...\n\n", cfg.Endpoint)

	httpClient := &http.Client{Timeout: 0} // No timeout for long-lived SSE.

	return stream.Listen(httpClient, streamURL, cfg.APIKey, func(e stream.Event) error {
		ts := time.Now().Format("15:04:05")
		eventType := e.Event
		if eventType == "" {
			eventType = "message"
		}
		fmt.Fprintf(os.Stdout, "[%s] (%s) %s\n", ts, eventType, output.Truncate(e.Data, 120))
		return nil
	})
}

// ---- traces diff ------------------------------------------------------------

var (
	diffOnlyChanged bool
	diffExitCode    bool
	diffJSON        bool
)

var errTraceDiffDetected = fmt.Errorf("trace differences detected")

var tracesDiffCmd = &cobra.Command{
	Use:   "diff <id1> <id2>",
	Short: "Compare two traces side by side",
	Args:  cobra.ExactArgs(2),
	RunE:  runTracesDiff,
}

func init() {
	tracesDiffCmd.Flags().BoolVar(&diffOnlyChanged, "only-changed", false, "Only display spans that changed, were added, or were removed")
	tracesDiffCmd.Flags().BoolVar(&diffExitCode, "exit-code", false, "Exit with non-zero status when any span differs")
	tracesDiffCmd.Flags().BoolVar(&diffJSON, "json", false, "Output raw JSON")
}

func runTracesDiff(cmd *cobra.Command, args []string) error {
	return writeTracesDiffWithOptions(os.Stdout, args[0], args[1], diffOnlyChanged, diffExitCode, diffJSON)
}

type compareMatchedSpan struct {
	LeftSpanID      string   `json:"left_span_id"`
	RightSpanID     string   `json:"right_span_id"`
	Status          string   `json:"status"`
	DurationDeltaMs *float64 `json:"duration_delta_ms"`
	CostDeltaUSD    *float64 `json:"cost_delta_usd"`
}

type comparePayload struct {
	Left  map[string]interface{} `json:"left"`
	Right map[string]interface{} `json:"right"`
	Diff  *struct {
		Matched   []compareMatchedSpan `json:"matched"`
		LeftOnly  []string             `json:"left_only"`
		RightOnly []string             `json:"right_only"`
	} `json:"diff"`
}

func hasTraceDiff(cmp *comparePayload) bool {
	if cmp == nil || cmp.Diff == nil {
		return false
	}
	if len(cmp.Diff.LeftOnly) > 0 || len(cmp.Diff.RightOnly) > 0 {
		return true
	}
	for _, m := range cmp.Diff.Matched {
		if m.Status != "identical" {
			return true
		}
	}
	return false
}

func writeTracesDiff(w io.Writer, id1, id2 string, asJSON bool) error {
	return writeTracesDiffWithOptions(w, id1, id2, false, false, asJSON)
}

func writeTracesDiffWithOptions(w io.Writer, id1, id2 string, onlyChanged, exitOnDiff, asJSON bool) error {
	client, err := newClient()
	if err != nil {
		return err
	}

	params := url.Values{}
	params.Set("left", id1)
	params.Set("right", id2)

	resp, err := client.Get("/api/traces/compare", params)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	var cmp comparePayload
	parsedOK := json.Unmarshal(body, &cmp) == nil
	diffFound := parsedOK && hasTraceDiff(&cmp)

	out := &output.Writer{Out: w, Err: os.Stderr}
	if asJSON {
		if onlyChanged && parsedOK && cmp.Diff != nil {
			changedOnly := make([]compareMatchedSpan, 0, len(cmp.Diff.Matched))
			for _, m := range cmp.Diff.Matched {
				if m.Status != "identical" {
					changedOnly = append(changedOnly, m)
				}
			}
			cmp.Diff.Matched = changedOnly
			if err := out.PrintJSON(cmp); err != nil {
				return err
			}
		} else {
			var v interface{}
			if err := json.Unmarshal(body, &v); err != nil {
				fmt.Fprintln(w, string(body))
			} else if err := out.PrintJSON(v); err != nil {
				return err
			}
		}
		if exitOnDiff && diffFound {
			return errTraceDiffDetected
		}
		return nil
	}

	if !parsedOK || cmp.Diff == nil {
		var v interface{}
		if jErr := json.Unmarshal(body, &v); jErr != nil {
			fmt.Fprintln(w, string(body))
			return nil
		}
		return out.PrintJSON(v)
	}

	identical, changed := 0, 0
	displayMatched := make([]compareMatchedSpan, 0, len(cmp.Diff.Matched))
	for _, m := range cmp.Diff.Matched {
		if m.Status == "identical" {
			identical++
			if !onlyChanged {
				displayMatched = append(displayMatched, m)
			}
		} else {
			changed++
			displayMatched = append(displayMatched, m)
		}
	}

	fmt.Fprintf(w, "Left Trace  : %s\n", id1)
	fmt.Fprintf(w, "Right Trace : %s\n", id2)
	fmt.Fprintf(w, "Matched     : %d (%d identical, %d changed)\n", len(cmp.Diff.Matched), identical, changed)
	fmt.Fprintf(w, "Left Only   : %d\n", len(cmp.Diff.LeftOnly))
	fmt.Fprintf(w, "Right Only  : %d\n\n", len(cmp.Diff.RightOnly))

	if len(displayMatched) > 0 {
		headers := []string{"LEFT SPAN", "RIGHT SPAN", "STATUS", "DURATION DELTA", "COST DELTA"}
		rows := make([][]string, 0, len(displayMatched))
		for _, m := range displayMatched {
			rows = append(rows, []string{
				m.LeftSpanID,
				m.RightSpanID,
				m.Status,
				formatSignedMs(m.DurationDeltaMs),
				formatSignedUSD(m.CostDeltaUSD),
			})
		}
		out.PrintTable(headers, rows)
	}

	if len(cmp.Diff.LeftOnly) > 0 {
		fmt.Fprintf(w, "\nLeft-only spans  : %s\n", strings.Join(cmp.Diff.LeftOnly, ", "))
	}
	if len(cmp.Diff.RightOnly) > 0 {
		fmt.Fprintf(w, "Right-only spans : %s\n", strings.Join(cmp.Diff.RightOnly, ", "))
	}
	if exitOnDiff && diffFound {
		return errTraceDiffDetected
	}
	return nil
}

// ---- traces critical-path ---------------------------------------------------

var criticalPathJSON bool

var tracesCriticalPathCmd = &cobra.Command{
	Use:   "critical-path <trace-id>",
	Short: "Show critical-path latency and bottleneck spans for a trace",
	Args:  cobra.ExactArgs(1),
	RunE:  runTracesCriticalPath,
}

func init() {
	tracesCriticalPathCmd.Flags().BoolVar(&criticalPathJSON, "json", false, "Output raw JSON")
}

func runTracesCriticalPath(cmd *cobra.Command, args []string) error {
	return writeCriticalPath(os.Stdout, args[0], criticalPathJSON)
}

func writeCriticalPath(w io.Writer, traceID string, asJSON bool) error {
	if traceID == "" {
		return fmt.Errorf("trace-id must not be empty")
	}
	client, err := newClient()
	if err != nil {
		return err
	}
	resp, err := client.Get("/api/traces/"+url.PathEscape(traceID)+"/critical-path", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	out := &output.Writer{Out: w, Err: os.Stderr}
	if asJSON {
		var v interface{}
		if err := json.Unmarshal(body, &v); err != nil {
			fmt.Fprintln(w, string(body))
			return nil
		}
		return out.PrintJSON(v)
	}

	var report struct {
		TotalDurationMs float64                  `json:"total_duration_ms"`
		TotalCostUSD    float64                  `json:"total_cost_usd"`
		CriticalPath    []map[string]interface{} `json:"critical_path"`
	}
	if err := json.Unmarshal(body, &report); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}

	fmt.Fprintf(w, "Trace ID       : %s\n", traceID)
	fmt.Fprintf(w, "Total Duration : %.0fms\n", report.TotalDurationMs)
	fmt.Fprintf(w, "Total Cost     : $%.6f\n\n", report.TotalCostUSD)

	if len(report.CriticalPath) == 0 {
		fmt.Fprintln(w, "No critical-path spans recorded.")
		return nil
	}

	headers := []string{"SPAN ID", "NAME", "TYPE", "SELF (ms)", "% TRACE", "COST"}
	rows := make([][]string, 0, len(report.CriticalPath))
	for _, s := range report.CriticalPath {
		rows = append(rows, []string{
			strVal(s, "span_id"),
			output.Truncate(strVal(s, "name"), 30),
			strVal(s, "type"),
			strVal(s, "self_ms"),
			strVal(s, "pct_of_trace") + "%",
			"$" + strVal(s, "cost_usd"),
		})
	}
	out.PrintTable(headers, rows)
	return nil
}

// ---- traces export ----------------------------------------------------------

var exportOutputPath string

var tracesExportCmd = &cobra.Command{
	Use:   "export <trace-id>",
	Short: "Export a trace in OpenTelemetry OTLP/JSON format",
	Args:  cobra.ExactArgs(1),
	RunE:  runTracesExport,
}

func init() {
	tracesExportCmd.Flags().StringVarP(&exportOutputPath, "output", "o", "", "Write OTLP JSON output to file")
}

func runTracesExport(cmd *cobra.Command, args []string) error {
	return writeTraceExport(os.Stdout, args[0], exportOutputPath)
}

func writeTraceExport(w io.Writer, traceID, outPath string) error {
	if traceID == "" {
		return fmt.Errorf("trace-id must not be empty")
	}
	client, err := newClient()
	if err != nil {
		return err
	}
	resp, err := client.Get("/api/traces/"+url.PathEscape(traceID)+"/export/otlp", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	formatted := body
	var v interface{}
	if err := json.Unmarshal(body, &v); err == nil {
		if pretty, err := json.MarshalIndent(v, "", "  "); err == nil {
			formatted = append(pretty, '\n')
		}
	}

	if outPath != "" {
		if err := os.WriteFile(outPath, formatted, 0o600); err != nil {
			return fmt.Errorf("writing %s: %w", outPath, err)
		}
		fmt.Fprintf(w, "Exported OTLP trace to %s\n", outPath)
		return nil
	}
	_, err = w.Write(formatted)
	return err
}

// ---- helpers ----------------------------------------------------------------

// strVal safely extracts a string field from an untyped map.
func strVal(m map[string]interface{}, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// formatTime parses an ISO-8601 timestamp and returns HH:MM:SS date string.
func formatTime(s string) string {
	if s == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s // return raw if unparseable
	}
	return t.Format("2006-01-02 15:04:05")
}

func spanIDVal(span map[string]interface{}) string {
	if v := strVal(span, "span_id"); v != "" {
		return v
	}
	return strVal(span, "id")
}

func spanDurationVal(span map[string]interface{}) string {
	if d := strVal(span, "duration_ms"); d != "" {
		return d + "ms"
	}
	start, okS := span["start_ms"].(float64)
	end, okE := span["end_ms"].(float64)
	if okS && okE {
		return fmt.Sprintf("%.0fms", end-start)
	}
	return "-"
}

func spanCostVal(span map[string]interface{}) string {
	if c, ok := span["cost_usd"].(float64); ok {
		return fmt.Sprintf("$%.4f", c)
	}
	if costMap, ok := span["cost"].(map[string]interface{}); ok {
		if c, ok := costMap["usd"].(float64); ok {
			return fmt.Sprintf("$%.4f", c)
		}
	}
	return "-"
}

func traceCostVal(trace map[string]interface{}) string {
	for _, key := range []string{"total_cost_usd", "cost_usd"} {
		if c, ok := trace[key].(float64); ok {
			return fmt.Sprintf("$%.4f", c)
		}
	}
	return "-"
}

func filterTracesByDuration(traces []map[string]interface{}, minDur, maxDur *float64) []map[string]interface{} {
	if minDur == nil && maxDur == nil {
		return traces
	}
	out := make([]map[string]interface{}, 0, len(traces))
	for _, t := range traces {
		if matchesDurationBounds(t, minDur, maxDur) {
			out = append(out, t)
		}
	}
	return out
}

func filterTraceInterfaceSlice(items []interface{}, minDur, maxDur *float64) []interface{} {
	filtered := make([]interface{}, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]interface{}); ok && matchesDurationBounds(m, minDur, maxDur) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func filterTracesJSONPayload(v interface{}, minDur, maxDur *float64) interface{} {
	switch payload := v.(type) {
	case []interface{}:
		return filterTraceInterfaceSlice(payload, minDur, maxDur)
	case map[string]interface{}:
		for _, key := range []string{"traces", "data"} {
			if raw, ok := payload[key]; ok {
				if arr, ok := raw.([]interface{}); ok {
					payload[key] = filterTraceInterfaceSlice(arr, minDur, maxDur)
				}
			}
		}
		return payload
	default:
		return v
	}
}

func matchesDurationBounds(trace map[string]interface{}, minDur, maxDur *float64) bool {
	if minDur == nil && maxDur == nil {
		return true
	}
	dur, ok := traceDurationMs(trace)
	if !ok {
		return false
	}
	if minDur != nil && dur < *minDur {
		return false
	}
	if maxDur != nil && dur > *maxDur {
		return false
	}
	return true
}

func traceDurationMs(trace map[string]interface{}) (float64, bool) {
	if trace == nil {
		return 0, false
	}
	v, ok := trace["duration_ms"]
	if !ok || v == nil {
		return 0, false
	}
	switch d := v.(type) {
	case float64:
		return d, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(d), 64)
		return f, err == nil
	default:
		return 0, false
	}
}

func formatSignedMs(v *float64) string {
	if v == nil {
		return "-"
	}
	return fmt.Sprintf("%+.0fms", *v)
}

func formatSignedUSD(v *float64) string {
	if v == nil {
		return "-"
	}
	if *v < 0 {
		return fmt.Sprintf("-$%.4f", -*v)
	}
	return fmt.Sprintf("+$%.4f", *v)
}
