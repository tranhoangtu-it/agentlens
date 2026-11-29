// eval_prompts.go — eval (LLM-as-Judge) and prompts (template versioning) subcommands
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

// ---- eval -------------------------------------------------------------------

var evalCmd = &cobra.Command{
	Use:   "eval",
	Short: "Run and inspect LLM-as-Judge evaluations",
}

var (
	evalCriteriaAgent string
	evalCriteriaJSON  bool

	evalRunsCriteria string
	evalRunsTrace    string
	evalRunsLimit    int
	evalRunsJSON     bool

	evalScoresCriteria string
	evalScoresJSON     bool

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
		return writeEvalCriteria(os.Stdout, evalCriteriaAgent, evalCriteriaJSON)
	},
}

var evalRunsCmd = &cobra.Command{
	Use:   "runs",
	Short: "List evaluation runs",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeEvalRuns(os.Stdout, evalRunsCriteria, evalRunsTrace, evalRunsLimit, evalRunsJSON)
	},
}

var evalScoresCmd = &cobra.Command{
	Use:   "scores",
	Short: "Show aggregated average scores by criteria",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeEvalScores(os.Stdout, evalScoresCriteria, evalScoresJSON)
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
	promptsListJSON bool

	promptsShowVersion int
	promptsShowJSON    bool

	promptsDiffV1   int
	promptsDiffV2   int
	promptsDiffJSON bool
)

var promptsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List prompt templates",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writePromptsList(os.Stdout, promptsListJSON)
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
		return writePromptDiff(os.Stdout, args[0], promptsDiffV1, promptsDiffV2, promptsDiffJSON)
	},
}

func init() {
	evalCriteriaCmd.Flags().StringVar(&evalCriteriaAgent, "agent", "", "Filter by agent name")
	evalCriteriaCmd.Flags().BoolVar(&evalCriteriaJSON, "json", false, "Output raw JSON")

	evalRunsCmd.Flags().StringVar(&evalRunsCriteria, "criteria", "", "Filter by criteria ID")
	evalRunsCmd.Flags().StringVar(&evalRunsTrace, "trace", "", "Filter by trace ID")
	evalRunsCmd.Flags().IntVar(&evalRunsLimit, "limit", 50, "Maximum number of runs")
	evalRunsCmd.Flags().BoolVar(&evalRunsJSON, "json", false, "Output raw JSON")

	evalScoresCmd.Flags().StringVar(&evalScoresCriteria, "criteria", "", "Filter by criteria ID")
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

	promptsListCmd.Flags().BoolVar(&promptsListJSON, "json", false, "Output raw JSON")

	promptsShowCmd.Flags().IntVar(&promptsShowVersion, "version", 0, "Show a specific version number")
	promptsShowCmd.Flags().BoolVar(&promptsShowJSON, "json", false, "Output raw JSON")

	promptsDiffCmd.Flags().IntVar(&promptsDiffV1, "v1", 0, "First version number (required)")
	promptsDiffCmd.Flags().IntVar(&promptsDiffV2, "v2", 0, "Second version number (required)")
	_ = promptsDiffCmd.MarkFlagRequired("v1")
	_ = promptsDiffCmd.MarkFlagRequired("v2")
	promptsDiffCmd.Flags().BoolVar(&promptsDiffJSON, "json", false, "Output raw JSON")

	promptsCmd.AddCommand(promptsListCmd)
	promptsCmd.AddCommand(promptsShowCmd)
	promptsCmd.AddCommand(promptsDiffCmd)
}

func writeEvalCriteria(w io.Writer, agent string, asJSON bool) error {
	params := url.Values{}
	if agent != "" {
		params.Set("agent_name", agent)
	}
	body, err := doJSONRequest(http.MethodGet, "/api/eval/criteria", params, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Criteria []map[string]interface{} `json:"criteria"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Criteria) == 0 {
		fmt.Fprintln(w, "No evaluation criteria configured.")
		return nil
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	rows := make([][]string, 0, len(payload.Criteria))
	for _, c := range payload.Criteria {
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

func writeEvalRuns(w io.Writer, criteriaID, traceID string, limit int, asJSON bool) error {
	params := url.Values{}
	if criteriaID != "" {
		params.Set("criteria_id", criteriaID)
	}
	if traceID != "" {
		params.Set("trace_id", traceID)
	}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	body, err := doJSONRequest(http.MethodGet, "/api/eval/runs", params, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Runs  []map[string]interface{} `json:"runs"`
		Total int                      `json:"total"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Runs) == 0 {
		fmt.Fprintln(w, "No evaluation runs found.")
		return nil
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	rows := make([][]string, 0, len(payload.Runs))
	for _, r := range payload.Runs {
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
	return nil
}

func writeEvalScores(w io.Writer, criteriaID string, asJSON bool) error {
	params := url.Values{}
	if criteriaID != "" {
		params.Set("criteria_id", criteriaID)
	}
	body, err := doJSONRequest(http.MethodGet, "/api/eval/scores", params, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Scores []map[string]interface{} `json:"scores"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Scores) == 0 {
		fmt.Fprintln(w, "No evaluation scores recorded.")
		return nil
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	rows := make([][]string, 0, len(payload.Scores))
	for _, s := range payload.Scores {
		rows = append(rows, []string{
			strVal(s, "criteria_id"),
			strVal(s, "avg_score"),
			strVal(s, "run_count"),
		})
	}
	out.PrintTable([]string{"CRITERIA ID", "AVG SCORE", "RUNS"}, rows)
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

func writePromptsList(w io.Writer, asJSON bool) error {
	body, err := doJSONRequest(http.MethodGet, "/api/prompts", nil, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		Prompts []map[string]interface{} `json:"prompts"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	if len(payload.Prompts) == 0 {
		fmt.Fprintln(w, "No prompt templates found.")
		return nil
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	rows := make([][]string, 0, len(payload.Prompts))
	for _, p := range payload.Prompts {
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
	if asJSON {
		return printRawJSON(w, body)
	}
	var payload struct {
		V1   int    `json:"v1"`
		V2   int    `json:"v2"`
		Diff string `json:"diff"`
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
	return nil
}
