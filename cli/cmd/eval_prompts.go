// eval_prompts.go — eval (LLM-as-Judge) and prompts (template versioning) subcommands
package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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
	errPromptDiffDetected      = errors.New("prompt version differences detected")
	errEvalScoreBelowThreshold = errors.New("evaluation score below threshold")
)

// ---- eval -------------------------------------------------------------------

var evalCmd = &cobra.Command{
	Use:   "eval",
	Short: "Run and inspect LLM-as-Judge evaluations",
}

var (
	evalCriteriaAgent       string
	evalCriteriaSearch      string
	evalCriteriaScoreType   string
	evalCriteriaOnlyEnabled bool
	evalCriteriaSort        string
	evalCriteriaOrder       string
	evalCriteriaLimit       int
	evalCriteriaJSON        bool

	evalRunsCriteria  string
	evalRunsTrace     string
	evalRunsModel     string
	evalRunsSearch    string
	evalRunsMinScore  float64
	evalRunsMaxScore  float64
	evalRunsLimit     int
	evalRunsSort      string
	evalRunsOrder     string
	evalRunsFailBelow float64
	evalRunsJSON      bool

	evalScoresCriteria  string
	evalScoresSearch    string
	evalScoresMinAvg    float64
	evalScoresMaxAvg    float64
	evalScoresMinRuns   int
	evalScoresSort      string
	evalScoresOrder     string
	evalScoresLimit     int
	evalScoresFailBelow float64
	evalScoresJSON      bool

	evalRunCriteria string
	evalRunProvider string
	evalRunModel    string
	evalRunJSON     bool
)

var evalCriteriaCmd = &cobra.Command{
	Use:   "criteria",
	Short: "List configured evaluation criteria",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeEvalCriteriaWithFilter(os.Stdout, evalCriteriaOptions{
			Agent:       evalCriteriaAgent,
			Search:      evalCriteriaSearch,
			ScoreType:   evalCriteriaScoreType,
			OnlyEnabled: evalCriteriaOnlyEnabled,
			Sort:        evalCriteriaSort,
			Order:       evalCriteriaOrder,
			Limit:       evalCriteriaLimit,
			AsJSON:      evalCriteriaJSON,
		})
	},
}

var evalRunsCmd = &cobra.Command{
	Use:   "runs",
	Short: "List evaluation runs",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		opts := evalRunsOptions{
			CriteriaID: evalRunsCriteria,
			TraceID:    evalRunsTrace,
			Model:      evalRunsModel,
			Search:     evalRunsSearch,
			Limit:      evalRunsLimit,
			Sort:       evalRunsSort,
			Order:      evalRunsOrder,
			AsJSON:     evalRunsJSON,
		}
		if cmd.Flags().Changed("min-score") {
			v := evalRunsMinScore
			opts.MinScore = &v
		}
		if cmd.Flags().Changed("max-score") {
			v := evalRunsMaxScore
			opts.MaxScore = &v
		}
		if cmd.Flags().Changed("fail-below") {
			v := evalRunsFailBelow
			opts.FailBelow = &v
		}
		return writeEvalRunsWithOptions(os.Stdout, opts)
	},
}

var evalScoresCmd = &cobra.Command{
	Use:   "scores",
	Short: "Show aggregated average scores by criteria",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		opts := evalScoresOptions{
			CriteriaID: evalScoresCriteria,
			Search:     evalScoresSearch,
			MinRuns:    evalScoresMinRuns,
			Sort:       evalScoresSort,
			Order:      evalScoresOrder,
			Limit:      evalScoresLimit,
			AsJSON:     evalScoresJSON,
		}
		if cmd.Flags().Changed("min-avg") {
			v := evalScoresMinAvg
			opts.MinAvg = &v
		}
		if cmd.Flags().Changed("max-avg") {
			v := evalScoresMaxAvg
			opts.MaxAvg = &v
		}
		if cmd.Flags().Changed("fail-below") {
			v := evalScoresFailBelow
			opts.FailBelow = &v
		}
		return writeEvalScoresWithOptions(os.Stdout, opts)
	},
}

var evalRunCmd = &cobra.Command{
	Use:   "run <trace-id>...",
	Short: "Evaluate one or more traces against a rubric criteria",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeEvalRun(os.Stdout, evalRunCriteria, args, evalRunProvider, evalRunModel, evalRunJSON)
	},
}

// ---- prompts ----------------------------------------------------------------

var promptsCmd = &cobra.Command{
	Use:   "prompts",
	Short: "Inspect versioned prompt templates and diffs",
}

var (
	promptsListSearch string
	promptsListLimit  int
	promptsListSort   string
	promptsListOrder  string
	promptsListJSON   bool

	promptsShowVersion int
	promptsShowJSON    bool

	promptsDiffV1       int
	promptsDiffV2       int
	promptsDiffExitCode bool
	promptsDiffJSON     bool
)

var promptsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List prompt templates",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writePromptsListWithSortAndOrder(os.Stdout, promptsListOptions{
			Search: promptsListSearch,
			Limit:  promptsListLimit,
			Sort:   promptsListSort,
			Order:  promptsListOrder,
			AsJSON: promptsListJSON,
		})
	},
}

var promptsShowCmd = &cobra.Command{
	Use:   "show <prompt-id>",
	Short: "Show a prompt template and its versions (or one --version)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writePromptShow(os.Stdout, args[0], promptsShowVersion, promptsShowJSON)
	},
}

var promptsDiffCmd = &cobra.Command{
	Use:   "diff <prompt-id>",
	Short: "Show unified diff between two versions of a prompt",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writePromptDiffWithOptions(os.Stdout, args[0], promptsDiffV1, promptsDiffV2, promptsDiffJSON, promptsDiffExitCode)
	},
}

func init() {
	evalCriteriaCmd.Flags().StringVar(&evalCriteriaAgent, "agent", "", "Filter by agent name")
	evalCriteriaCmd.Flags().StringVarP(&evalCriteriaSearch, "search", "q", "", "Filter criteria by ID, name, or description substring")
	evalCriteriaCmd.Flags().StringVar(&evalCriteriaScoreType, "score-type", "", "Filter by score_type (e.g. numeric, boolean)")
	evalCriteriaCmd.Flags().BoolVar(&evalCriteriaOnlyEnabled, "only-enabled", false, "Show only enabled criteria")
	evalCriteriaCmd.Flags().StringVar(&evalCriteriaSort, "sort", "", "Sort criteria by field: id, name, agent, or type")
	evalCriteriaCmd.Flags().StringVar(&evalCriteriaOrder, "order", "", "Sort order when --sort is set: asc or desc")
	evalCriteriaCmd.Flags().IntVar(&evalCriteriaLimit, "limit", 0, "Maximum number of criteria to display (0 = unlimited)")
	evalCriteriaCmd.Flags().BoolVar(&evalCriteriaJSON, "json", false, "Output raw JSON")

	evalRunsCmd.Flags().StringVar(&evalRunsCriteria, "criteria", "", "Filter by criteria ID")
	evalRunsCmd.Flags().StringVar(&evalRunsTrace, "trace", "", "Filter by trace ID")
	evalRunsCmd.Flags().StringVar(&evalRunsModel, "model", "", "Filter by LLM judge model")
	evalRunsCmd.Flags().StringVarP(&evalRunsSearch, "search", "q", "", "Filter runs by keyword across id, trace, criteria, model, and reasoning")
	evalRunsCmd.Flags().Float64Var(&evalRunsMinScore, "min-score", 0, "Minimum score (inclusive)")
	evalRunsCmd.Flags().Float64Var(&evalRunsMaxScore, "max-score", 0, "Maximum score (inclusive)")
	evalRunsCmd.Flags().IntVar(&evalRunsLimit, "limit", 50, "Maximum number of runs")
	evalRunsCmd.Flags().StringVar(&evalRunsSort, "sort", "", "Sort runs by: score or created")
	evalRunsCmd.Flags().StringVar(&evalRunsOrder, "order", "", "Sort order when --sort is set: asc or desc")
	evalRunsCmd.Flags().Float64Var(&evalRunsFailBelow, "fail-below", 0, "Exit non-zero if any matching run score is below threshold")
	evalRunsCmd.Flags().BoolVar(&evalRunsJSON, "json", false, "Output raw JSON")

	evalScoresCmd.Flags().StringVar(&evalScoresCriteria, "criteria", "", "Filter by criteria ID")
	evalScoresCmd.Flags().StringVarP(&evalScoresSearch, "search", "q", "", "Filter rows by criteria ID substring")
	evalScoresCmd.Flags().Float64Var(&evalScoresMinAvg, "min-avg", 0, "Only include criteria with avg_score >= value")
	evalScoresCmd.Flags().Float64Var(&evalScoresMaxAvg, "max-avg", 0, "Only include criteria with avg_score <= value")
	evalScoresCmd.Flags().IntVar(&evalScoresMinRuns, "min-runs", 0, "Only include criteria with run_count >= N")
	evalScoresCmd.Flags().StringVar(&evalScoresSort, "sort", "", "Sort results by: score, runs, or id")
	evalScoresCmd.Flags().StringVar(&evalScoresOrder, "order", "", "Sort order when --sort is set: asc or desc")
	evalScoresCmd.Flags().IntVar(&evalScoresLimit, "limit", 0, "Maximum criteria rows to display (0 = all)")
	evalScoresCmd.Flags().Float64Var(&evalScoresFailBelow, "fail-below", 0, "Exit non-zero if any matching avg_score is below threshold")
	evalScoresCmd.Flags().BoolVar(&evalScoresJSON, "json", false, "Output raw JSON")

	evalRunCmd.Flags().StringVar(&evalRunCriteria, "criteria", "", "Criteria ID to evaluate against (required)")
	_ = evalRunCmd.MarkFlagRequired("criteria")
	evalRunCmd.Flags().StringVar(&evalRunProvider, "provider", "", "LLM provider override")
	evalRunCmd.Flags().StringVar(&evalRunModel, "model", "", "LLM model override")
	evalRunCmd.Flags().BoolVar(&evalRunJSON, "json", false, "Output raw JSON")

	evalCmd.AddCommand(evalCriteriaCmd)
	evalCmd.AddCommand(evalRunsCmd)
	evalCmd.AddCommand(evalScoresCmd)
	evalCmd.AddCommand(evalRunCmd)

	promptsListCmd.Flags().StringVarP(&promptsListSearch, "search", "q", "", "Filter prompt templates by ID, name, or description")
	promptsListCmd.Flags().IntVar(&promptsListLimit, "limit", 0, "Maximum prompt templates to display (0 = unlimited)")
	promptsListCmd.Flags().StringVar(&promptsListSort, "sort", "", "Sort prompt templates by: updated, version, name, or id")
	promptsListCmd.Flags().StringVar(&promptsListOrder, "order", "", "Sort order when --sort is set: asc or desc")
	promptsListCmd.Flags().BoolVar(&promptsListJSON, "json", false, "Output raw JSON")

	promptsShowCmd.Flags().IntVar(&promptsShowVersion, "version", 0, "Show a specific version number")
	promptsShowCmd.Flags().BoolVar(&promptsShowJSON, "json", false, "Output raw JSON")

	promptsDiffCmd.Flags().IntVar(&promptsDiffV1, "v1", 0, "First version number (required)")
	promptsDiffCmd.Flags().IntVar(&promptsDiffV2, "v2", 0, "Second version number (required)")
	_ = promptsDiffCmd.MarkFlagRequired("v1")
	_ = promptsDiffCmd.MarkFlagRequired("v2")
	promptsDiffCmd.Flags().BoolVar(&promptsDiffExitCode, "exit-code", false, "Exit non-zero when differences exist between v1 and v2")
	promptsDiffCmd.Flags().BoolVar(&promptsDiffJSON, "json", false, "Output raw JSON")

	promptsCmd.AddCommand(promptsListCmd)
	promptsCmd.AddCommand(promptsShowCmd)
	promptsCmd.AddCommand(promptsDiffCmd)
}

func evalFloatVal(m map[string]interface{}, key string) (float64, bool) {
	v, ok := m[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func isCriteriaEnabled(c map[string]interface{}) bool {
	v, exists := c["enabled"]
	if !exists || v == nil {
		return true
	}
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(strings.TrimSpace(b), "true")
	default:
		return true
	}
}

type evalCriteriaOptions struct {
	Agent       string
	Search      string
	ScoreType   string
	OnlyEnabled bool
	Sort        string
	Order       string
	Limit       int
	AsJSON      bool
}

func writeEvalCriteria(w io.Writer, agent string, asJSON bool) error {
	return writeEvalCriteriaWithFilter(w, evalCriteriaOptions{Agent: agent, AsJSON: asJSON})
}

func writeEvalCriteriaWithOptions(w io.Writer, agent string, onlyEnabled, asJSON bool) error {
	return writeEvalCriteriaWithFilter(w, evalCriteriaOptions{
		Agent:       agent,
		OnlyEnabled: onlyEnabled,
		AsJSON:      asJSON,
	})
}

func writeEvalCriteriaWithFilter(w io.Writer, opts evalCriteriaOptions) error {
	if opts.Limit < 0 {
		return fmt.Errorf("--limit must be non-negative, got %d", opts.Limit)
	}
	sortField, err := normalizeEvalSortField(opts.Sort, "id", "name", "agent", "type")
	if err != nil {
		return err
	}
	sortOrder, err := normalizeEvalSortOrder(opts.Order)
	if err != nil {
		return err
	}
	wantSearch := strings.ToLower(strings.TrimSpace(opts.Search))
	wantScoreType := strings.TrimSpace(opts.ScoreType)
	params := url.Values{}
	if opts.Agent != "" {
		params.Set("agent_name", opts.Agent)
	}
	if opts.OnlyEnabled {
		params.Set("enabled", "true")
	}
	body, err := doJSONRequest(http.MethodGet, "/api/eval/criteria", params, nil)
	if err != nil {
		return err
	}
	if opts.AsJSON && !opts.OnlyEnabled && wantSearch == "" && wantScoreType == "" && sortField == "" && sortOrder == "" && opts.Limit == 0 {
		return printRawJSON(w, body)
	}
	var payload struct {
		Criteria []map[string]interface{} `json:"criteria"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	criteria := make([]map[string]interface{}, 0, len(payload.Criteria))
	for _, c := range payload.Criteria {
		if opts.OnlyEnabled && !isCriteriaEnabled(c) {
			continue
		}
		if opts.Agent != "" {
			an := strVal(c, "agent_name")
			if an != "" && !strings.EqualFold(an, opts.Agent) {
				continue
			}
		}
		if wantScoreType != "" && !strings.EqualFold(strVal(c, "score_type"), wantScoreType) {
			continue
		}
		if wantSearch != "" {
			id := strings.ToLower(strVal(c, "id"))
			name := strings.ToLower(strVal(c, "name"))
			desc := strings.ToLower(strVal(c, "description"))
			if !strings.Contains(id, wantSearch) && !strings.Contains(name, wantSearch) && !strings.Contains(desc, wantSearch) {
				continue
			}
		}
		criteria = append(criteria, c)
	}
	if sortField != "" {
		sortKeys := map[string]string{
			"id":    "id",
			"name":  "name",
			"agent": "agent_name",
			"type":  "score_type",
		}
		jsonKey := sortKeys[sortField]
		sort.SliceStable(criteria, func(i, j int) bool {
			vi := strings.ToLower(strVal(criteria[i], jsonKey))
			vj := strings.ToLower(strVal(criteria[j], jsonKey))
			if vi != vj {
				if sortOrder == "desc" {
					return vi > vj
				}
				return vi < vj
			}
			return strings.ToLower(strVal(criteria[i], "id")) < strings.ToLower(strVal(criteria[j], "id"))
		})
	}
	if opts.Limit > 0 && len(criteria) > opts.Limit {
		criteria = criteria[:opts.Limit]
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		return out.PrintJSON(map[string]interface{}{
			"criteria": criteria,
			"total":    len(criteria),
		})
	}
	if len(criteria) == 0 {
		fmt.Fprintln(w, "No evaluation criteria configured.")
		return nil
	}
	rows := make([][]string, 0, len(criteria))
	for _, c := range criteria {
		rows = append(rows, []string{
			strVal(c, "id"),
			output.Truncate(strVal(c, "name"), 32),
			strVal(c, "score_type"),
			strVal(c, "agent_name"),
			strVal(c, "enabled"),
		})
	}
	out.PrintTable([]string{"ID", "NAME", "SCORE TYPE", "AGENT", "ENABLED"}, rows)
	return nil
}

type evalRunsOptions struct {
	CriteriaID string
	TraceID    string
	Model      string
	Search     string
	MinScore   *float64
	MaxScore   *float64
	Limit      int
	Sort       string
	Order      string
	FailBelow  *float64
	AsJSON     bool
}

func normalizeEvalSortField(raw string, allowed ...string) (string, error) {
	field := strings.ToLower(strings.TrimSpace(raw))
	if field == "" {
		return "", nil
	}
	for _, okVal := range allowed {
		if field == okVal {
			return field, nil
		}
	}
	return "", fmt.Errorf("invalid --sort %q (want %s)", raw, strings.Join(allowed, ", "))
}

func normalizeEvalSortOrder(raw string) (string, error) {
	order := strings.ToLower(strings.TrimSpace(raw))
	switch order {
	case "", "desc", "asc":
		return order, nil
	default:
		return "", fmt.Errorf("invalid --order %q (want asc or desc)", raw)
	}
}

func writeEvalRuns(w io.Writer, criteriaID, traceID string, limit int, asJSON bool) error {
	return writeEvalRunsWithOptions(w, evalRunsOptions{
		CriteriaID: criteriaID,
		TraceID:    traceID,
		Limit:      limit,
		AsJSON:     asJSON,
	})
}

func writeEvalRunsWithOptions(w io.Writer, opts evalRunsOptions) error {
	if opts.MinScore != nil && (math.IsNaN(*opts.MinScore) || math.IsInf(*opts.MinScore, 0)) {
		return fmt.Errorf("--min-score must be a finite number")
	}
	if opts.MaxScore != nil && (math.IsNaN(*opts.MaxScore) || math.IsInf(*opts.MaxScore, 0)) {
		return fmt.Errorf("--max-score must be a finite number")
	}
	if opts.FailBelow != nil && (math.IsNaN(*opts.FailBelow) || math.IsInf(*opts.FailBelow, 0)) {
		return fmt.Errorf("--fail-below must be a finite number")
	}
	if opts.MinScore != nil && opts.MaxScore != nil && *opts.MinScore > *opts.MaxScore {
		return fmt.Errorf("--min-score (%.2f) must be <= --max-score (%.2f)", *opts.MinScore, *opts.MaxScore)
	}
	sortField, err := normalizeEvalSortField(opts.Sort, "score", "created")
	if err != nil {
		return err
	}
	sortOrder, err := normalizeEvalSortOrder(opts.Order)
	if err != nil {
		return err
	}
	asc := sortOrder == "asc"

	params := url.Values{}
	if opts.CriteriaID != "" {
		params.Set("criteria_id", opts.CriteriaID)
	}
	if opts.TraceID != "" {
		params.Set("trace_id", opts.TraceID)
	}
	if opts.Model != "" {
		params.Set("model", opts.Model)
	}
	if opts.MinScore != nil {
		params.Set("min_score", strconv.FormatFloat(*opts.MinScore, 'f', -1, 64))
	}
	if opts.MaxScore != nil {
		params.Set("max_score", strconv.FormatFloat(*opts.MaxScore, 'f', -1, 64))
	}
	if opts.Limit > 0 {
		params.Set("limit", strconv.Itoa(opts.Limit))
	}
	body, err := doJSONRequest(http.MethodGet, "/api/eval/runs", params, nil)
	if err != nil {
		return err
	}
	var payload struct {
		Runs  []map[string]interface{} `json:"runs"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		if opts.AsJSON {
			return printRawJSON(w, body)
		}
		fmt.Fprintln(w, string(body))
		return nil
	}
	wantModel := strings.ToLower(strings.TrimSpace(opts.Model))
	wantSearch := strings.ToLower(strings.TrimSpace(opts.Search))
	runs := make([]map[string]interface{}, 0, len(payload.Runs))
	belowThreshold := false
	for _, r := range payload.Runs {
		if wantModel != "" {
			rm := strings.ToLower(strVal(r, "llm_model"))
			if rm == "" {
				rm = strings.ToLower(strVal(r, "model"))
			}
			if !strings.Contains(rm, wantModel) {
				continue
			}
		}
		if wantSearch != "" {
			hay := strings.ToLower(strings.Join([]string{
				strVal(r, "id"),
				strVal(r, "trace_id"),
				strVal(r, "criteria_id"),
				strVal(r, "llm_model"),
				strVal(r, "model"),
				strVal(r, "reasoning"),
			}, " "))
			if !strings.Contains(hay, wantSearch) {
				continue
			}
		}
		sc, hasScore := evalFloatVal(r, "score")
		if opts.MinScore != nil || opts.MaxScore != nil {
			if !hasScore {
				continue
			}
			if opts.MinScore != nil && sc < *opts.MinScore {
				continue
			}
			if opts.MaxScore != nil && sc > *opts.MaxScore {
				continue
			}
		}
		if opts.FailBelow != nil && hasScore && sc < *opts.FailBelow {
			belowThreshold = true
		}
		runs = append(runs, r)
	}
	if sortField != "" {
		sort.SliceStable(runs, func(i, j int) bool {
			idI := strVal(runs[i], "id")
			idJ := strVal(runs[j], "id")
			switch sortField {
			case "score":
				sI, _ := evalFloatVal(runs[i], "score")
				sJ, _ := evalFloatVal(runs[j], "score")
				if sI != sJ {
					if asc {
						return sI < sJ
					}
					return sI > sJ
				}
			case "created":
				cI := strVal(runs[i], "created_at")
				cJ := strVal(runs[j], "created_at")
				if cI != cJ {
					if asc {
						return cI < cJ
					}
					return cI > cJ
				}
			}
			return idI < idJ
		})
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		if err := out.PrintJSON(map[string]interface{}{"runs": runs, "total": len(runs)}); err != nil {
			return err
		}
	} else if len(runs) == 0 {
		fmt.Fprintln(w, "No evaluation runs found.")
	} else {
		rows := make([][]string, 0, len(runs))
		for _, r := range runs {
			rows = append(rows, []string{
				strVal(r, "id"),
				strVal(r, "criteria_id"),
				strVal(r, "trace_id"),
				strVal(r, "score"),
				strVal(r, "llm_model"),
				formatTime(strVal(r, "created_at")),
			})
		}
		out.PrintTable([]string{"ID", "CRITERIA", "TRACE", "SCORE", "MODEL", "CREATED"}, rows)
		fmt.Fprintf(w, "\nTotal: %d\n", payload.Total)
	}
	if belowThreshold {
		return errEvalScoreBelowThreshold
	}
	return nil
}

type evalScoresOptions struct {
	CriteriaID string
	Search     string
	MinAvg     *float64
	MaxAvg     *float64
	MinRuns    int
	Sort       string
	Order      string
	Limit      int
	FailBelow  *float64
	AsJSON     bool
}

func writeEvalScores(w io.Writer, criteriaID string, asJSON bool) error {
	return writeEvalScoresWithOptions(w, evalScoresOptions{
		CriteriaID: criteriaID,
		AsJSON:     asJSON,
	})
}

func normalizeEvalScoresSort(raw string) (string, error) {
	return normalizeEvalSortField(raw, "score", "runs", "id")
}

func writeEvalScoresWithOptions(w io.Writer, opts evalScoresOptions) error {
	if opts.MinRuns < 0 {
		return fmt.Errorf("--min-runs must be non-negative")
	}
	if opts.Limit < 0 {
		return fmt.Errorf("--limit must be non-negative")
	}
	if opts.MinAvg != nil && (math.IsNaN(*opts.MinAvg) || math.IsInf(*opts.MinAvg, 0)) {
		return fmt.Errorf("--min-avg must be a finite number")
	}
	if opts.MaxAvg != nil && (math.IsNaN(*opts.MaxAvg) || math.IsInf(*opts.MaxAvg, 0)) {
		return fmt.Errorf("--max-avg must be a finite number")
	}
	if opts.FailBelow != nil && (math.IsNaN(*opts.FailBelow) || math.IsInf(*opts.FailBelow, 0)) {
		return fmt.Errorf("--fail-below must be a finite number")
	}
	if opts.MinAvg != nil && opts.MaxAvg != nil && *opts.MinAvg > *opts.MaxAvg {
		return fmt.Errorf("--min-avg (%.2f) must be <= --max-avg (%.2f)", *opts.MinAvg, *opts.MaxAvg)
	}
	sortField, err := normalizeEvalScoresSort(opts.Sort)
	if err != nil {
		return err
	}
	sortOrder, err := normalizeEvalSortOrder(opts.Order)
	if err != nil {
		return err
	}
	asc := sortOrder == "asc"
	params := url.Values{}
	if opts.CriteriaID != "" {
		params.Set("criteria_id", opts.CriteriaID)
	}
	body, err := doJSONRequest(http.MethodGet, "/api/eval/scores", params, nil)
	if err != nil {
		return err
	}
	var payload struct {
		Scores []map[string]interface{} `json:"scores"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		if opts.AsJSON {
			return printRawJSON(w, body)
		}
		fmt.Fprintln(w, string(body))
		return nil
	}

	wantSearch := strings.ToLower(strings.TrimSpace(opts.Search))
	filtered := make([]map[string]interface{}, 0, len(payload.Scores))
	belowThreshold := false
	for _, s := range payload.Scores {
		if wantSearch != "" && !strings.Contains(strings.ToLower(strVal(s, "criteria_id")), wantSearch) {
			continue
		}
		avg, hasAvg := evalFloatVal(s, "avg_score")
		if opts.MinAvg != nil && (!hasAvg || avg < *opts.MinAvg) {
			continue
		}
		if opts.MaxAvg != nil && (!hasAvg || avg > *opts.MaxAvg) {
			continue
		}
		if opts.MinRuns > 0 {
			rc, ok := evalFloatVal(s, "run_count")
			if !ok || int(rc) < opts.MinRuns {
				continue
			}
		}
		if opts.FailBelow != nil && hasAvg && avg < *opts.FailBelow {
			belowThreshold = true
		}
		filtered = append(filtered, s)
	}

	if sortField != "" {
		sort.SliceStable(filtered, func(i, j int) bool {
			idI := strings.ToLower(strVal(filtered[i], "criteria_id"))
			idJ := strings.ToLower(strVal(filtered[j], "criteria_id"))
			switch sortField {
			case "score":
				sI, _ := evalFloatVal(filtered[i], "avg_score")
				sJ, _ := evalFloatVal(filtered[j], "avg_score")
				if sI != sJ {
					if asc {
						return sI < sJ
					}
					return sI > sJ
				}
			case "runs":
				rI, _ := evalFloatVal(filtered[i], "run_count")
				rJ, _ := evalFloatVal(filtered[j], "run_count")
				if rI != rJ {
					if asc {
						return rI < rJ
					}
					return rI > rJ
				}
			case "id":
				if idI != idJ && sortOrder == "desc" {
					return idI > idJ
				}
			}
			return idI < idJ
		})
	}
	if opts.Limit > 0 && len(filtered) > opts.Limit {
		filtered = filtered[:opts.Limit]
	}

	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		if err := out.PrintJSON(map[string]interface{}{"scores": filtered}); err != nil {
			return err
		}
	} else if len(filtered) == 0 {
		fmt.Fprintln(w, "No evaluation scores recorded.")
	} else {
		rows := make([][]string, 0, len(filtered))
		for _, s := range filtered {
			rows = append(rows, []string{
				strVal(s, "criteria_id"),
				strVal(s, "avg_score"),
				strVal(s, "run_count"),
			})
		}
		out.PrintTable([]string{"CRITERIA ID", "AVG SCORE", "RUNS"}, rows)
	}

	if belowThreshold {
		return errEvalScoreBelowThreshold
	}
	return nil
}

func writeEvalRun(w io.Writer, criteriaID string, traceIDs []string, provider, model string, asJSON bool) error {
	if criteriaID == "" {
		return fmt.Errorf("criteria ID must not be empty")
	}
	if len(traceIDs) == 0 {
		return fmt.Errorf("at least one trace ID is required")
	}
	reqBody := map[string]interface{}{
		"criteria_id": criteriaID,
		"trace_ids":   traceIDs,
	}
	if provider != "" {
		reqBody["provider"] = provider
	}
	if model != "" {
		reqBody["model"] = model
	}
	body, err := doJSONRequest(http.MethodPost, "/api/eval/run", nil, reqBody)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Runs   []map[string]interface{} `json:"runs"`
		Count  int                      `json:"count"`
		Errors []map[string]interface{} `json:"errors"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Runs) > 0 {
		out := &output.Writer{Out: w, Err: os.Stderr}
		rows := make([][]string, 0, len(payload.Runs))
		for _, r := range payload.Runs {
			rows = append(rows, []string{
				strVal(r, "id"),
				strVal(r, "trace_id"),
				strVal(r, "score"),
				output.Truncate(strVal(r, "reasoning"), 56),
			})
		}
		out.PrintTable([]string{"RUN ID", "TRACE", "SCORE", "REASONING"}, rows)
	}
	fmt.Fprintf(w, "Completed: %d\n", payload.Count)
	for _, e := range payload.Errors {
		fmt.Fprintf(w, "Error (%s): %s\n", strVal(e, "trace_id"), strVal(e, "error"))
	}
	return nil
}

func normalizePromptsSortField(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return "", nil
	case "updated", "version", "name", "id":
		return strings.ToLower(strings.TrimSpace(raw)), nil
	default:
		return "", fmt.Errorf("invalid --sort %q: must be updated, version, name, or id", raw)
	}
}

type promptsListOptions struct {
	Search string
	Limit  int
	Sort   string
	Order  string
	AsJSON bool
}

func writePromptsList(w io.Writer, asJSON bool) error {
	return writePromptsListWithSortAndOrder(w, promptsListOptions{AsJSON: asJSON})
}

func writePromptsListWithOptions(w io.Writer, search string, limit int, asJSON bool) error {
	return writePromptsListWithSortAndOrder(w, promptsListOptions{Search: search, Limit: limit, AsJSON: asJSON})
}

func writePromptsListWithSort(w io.Writer, search string, limit int, sortBy string, asJSON bool) error {
	return writePromptsListWithSortAndOrder(w, promptsListOptions{
		Search: search,
		Limit:  limit,
		Sort:   sortBy,
		AsJSON: asJSON,
	})
}

func writePromptsListWithSortAndOrder(w io.Writer, opts promptsListOptions) error {
	if opts.Limit < 0 {
		return fmt.Errorf("--limit must be non-negative, got %d", opts.Limit)
	}
	sortKey, err := normalizePromptsSortField(opts.Sort)
	if err != nil {
		return err
	}
	sortOrder, err := normalizeEvalSortOrder(opts.Order)
	if err != nil {
		return err
	}
	params := url.Values{}
	wantSearch := strings.ToLower(strings.TrimSpace(opts.Search))
	if opts.Search != "" {
		params.Set("q", opts.Search)
	}
	if opts.Limit > 0 {
		params.Set("limit", strconv.Itoa(opts.Limit))
	}
	body, err := doJSONRequest(http.MethodGet, "/api/prompts", params, nil)
	if err != nil {
		return err
	}
	if opts.AsJSON && wantSearch == "" && opts.Limit == 0 && sortKey == "" {
		return printRawJSON(w, body)
	}
	var payload struct {
		Prompts []map[string]interface{} `json:"prompts"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	prompts := make([]map[string]interface{}, 0, len(payload.Prompts))
	for _, p := range payload.Prompts {
		if wantSearch != "" {
			id := strings.ToLower(strVal(p, "id"))
			name := strings.ToLower(strVal(p, "name"))
			desc := strings.ToLower(strVal(p, "description"))
			if !strings.Contains(id, wantSearch) && !strings.Contains(name, wantSearch) && !strings.Contains(desc, wantSearch) {
				continue
			}
		}
		prompts = append(prompts, p)
	}
	if sortKey != "" {
		sort.SliceStable(prompts, func(i, j int) bool {
			idI, idJ := strVal(prompts[i], "id"), strVal(prompts[j], "id")
			asc := sortOrder == "asc"
			if sortOrder == "" {
				asc = sortKey == "name" || sortKey == "id"
			}
			switch sortKey {
			case "updated":
				ui, uj := strVal(prompts[i], "updated_at"), strVal(prompts[j], "updated_at")
				if ui != uj {
					if asc {
						return ui < uj
					}
					return ui > uj
				}
			case "version":
				vi, _ := evalFloatVal(prompts[i], "latest_version")
				vj, _ := evalFloatVal(prompts[j], "latest_version")
				if vi != vj {
					if asc {
						return vi < vj
					}
					return vi > vj
				}
			case "name":
				ni, nj := strings.ToLower(strVal(prompts[i], "name")), strings.ToLower(strVal(prompts[j], "name"))
				if ni != nj {
					if asc {
						return ni < nj
					}
					return ni > nj
				}
			case "id":
				if asc {
					return strings.ToLower(idI) < strings.ToLower(idJ)
				}
				return strings.ToLower(idI) > strings.ToLower(idJ)
			}
			return idI < idJ
		})
	}
	if opts.Limit > 0 && len(prompts) > opts.Limit {
		prompts = prompts[:opts.Limit]
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	if opts.AsJSON {
		return out.PrintJSON(map[string]interface{}{
			"prompts": prompts,
			"total":   len(prompts),
		})
	}
	if len(prompts) == 0 {
		fmt.Fprintln(w, "No prompt templates found.")
		return nil
	}
	rows := make([][]string, 0, len(prompts))
	for _, p := range prompts {
		rows = append(rows, []string{
			strVal(p, "id"),
			output.Truncate(strVal(p, "name"), 36),
			strVal(p, "latest_version"),
			formatTime(strVal(p, "updated_at")),
		})
	}
	out.PrintTable([]string{"ID", "NAME", "LATEST VERSION", "UPDATED"}, rows)
	return nil
}

func writePromptShow(w io.Writer, promptID string, version int, asJSON bool) error {
	if promptID == "" {
		return fmt.Errorf("prompt-id must not be empty")
	}
	if version < 0 {
		return fmt.Errorf("--version must be positive, got %d", version)
	}
	path := "/api/prompts/" + url.PathEscape(promptID)
	if version > 0 {
		path += "/versions/" + strconv.Itoa(version)
	}
	body, err := doJSONRequest(http.MethodGet, path, nil, nil)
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
	if version > 0 {
		fmt.Fprintf(w, "Prompt ID : %s\n", strVal(payload, "prompt_id"))
		fmt.Fprintf(w, "Version   : v%s\n", strVal(payload, "version"))
		fmt.Fprintf(w, "Created   : %s\n\n%s\n", formatTime(strVal(payload, "created_at")), strVal(payload, "content"))
		return nil
	}
	fmt.Fprintf(w, "ID             : %s\n", strVal(payload, "id"))
	fmt.Fprintf(w, "Name           : %s\n", strVal(payload, "name"))
	fmt.Fprintf(w, "Latest Version : v%s\n", strVal(payload, "latest_version"))
	if versions, ok := payload["versions"].([]interface{}); ok {
		for _, item := range versions {
			v, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			fmt.Fprintf(w, "\n--- v%s (%s) ---\n%s\n",
				strVal(v, "version"),
				formatTime(strVal(v, "created_at")),
				strVal(v, "content"),
			)
		}
	}
	return nil
}

func writePromptDiff(w io.Writer, promptID string, v1, v2 int, asJSON bool) error {
	return writePromptDiffWithOptions(w, promptID, v1, v2, asJSON, false)
}

func writePromptDiffWithOptions(w io.Writer, promptID string, v1, v2 int, asJSON, exitCode bool) error {
	if promptID == "" {
		return fmt.Errorf("prompt-id must not be empty")
	}
	if v1 <= 0 || v2 <= 0 {
		return fmt.Errorf("--v1 and --v2 must be positive version numbers")
	}
	if v1 == v2 {
		return fmt.Errorf("--v1 and --v2 must be different version numbers")
	}
	params := url.Values{}
	params.Set("v1", strconv.Itoa(v1))
	params.Set("v2", strconv.Itoa(v2))
	path := "/api/prompts/" + url.PathEscape(promptID) + "/diff"
	body, err := doJSONRequest(http.MethodGet, path, params, nil)
	if err != nil {
		return err
	}
	var payload struct {
		V1   int    `json:"v1"`
		V2   int    `json:"v2"`
		Diff string `json:"diff"`
	}
	hasDiff := false
	if uerr := json.Unmarshal(body, &payload); uerr == nil {
		hasDiff = strings.TrimSpace(payload.Diff) != ""
	}
	if asJSON {
		if err := printRawJSON(w, body); err != nil {
			return err
		}
		if exitCode && hasDiff {
			return errPromptDiffDetected
		}
		return nil
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if payload.Diff == "" {
		fmt.Fprintf(w, "(no differences between v%d and v%d)\n", payload.V1, payload.V2)
		return nil
	}
	fmt.Fprint(w, payload.Diff)
	if payload.Diff[len(payload.Diff)-1] != '\n' {
		fmt.Fprintln(w)
	}
	if exitCode && hasDiff {
		return errPromptDiffDetected
	}
	return nil
}
