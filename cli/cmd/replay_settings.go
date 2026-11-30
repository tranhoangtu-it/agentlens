// replay_settings.go — replay sandbox sessions and LLM settings subcommands
package cmd

import (
	"encoding/json"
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

// ---- replay -----------------------------------------------------------------

var replayCmd = &cobra.Command{
	Use:   "replay",
	Short: "Manage replay sandbox sessions for agent traces",
}

var (
	replayListSearch string
	replayListLimit  int
	replayListSort   string
	replayListOrder  string
	replayListJSON   bool

	replayShowJSON bool

	replayCreateName     string
	replayCreateMods     string
	replayCreateModsFile string
	replayCreateNotes    string
	replayCreateJSON     bool

	replayDeleteJSON bool
)

var replayListCmd = &cobra.Command{
	Use:   "list <trace-id>",
	Short: "List replay sessions for a trace",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeReplayListWithSortAndOrder(os.Stdout, args[0], replayListSearch, replayListLimit, replayListSort, replayListOrder, replayListJSON)
	},
}

var replayShowCmd = &cobra.Command{
	Use:   "show <session-id>",
	Short: "Inspect a replay session",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeReplayShow(os.Stdout, args[0], replayShowJSON)
	},
}

var replayCreateCmd = &cobra.Command{
	Use:   "create <trace-id>",
	Short: "Create a replay session with modified span inputs",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeReplayCreateWithFile(os.Stdout, args[0], replayCreateName, replayCreateMods, replayCreateModsFile, replayCreateNotes, replayCreateJSON)
	},
}

var replayDeleteCmd = &cobra.Command{
	Use:   "delete <session-id>",
	Short: "Delete a replay session",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeReplayDelete(os.Stdout, args[0], replayDeleteJSON)
	},
}

// ---- settings ---------------------------------------------------------------

var settingsCmd = &cobra.Command{
	Use:   "settings",
	Short: "Inspect or update AgentLens LLM evaluation/autopsy settings",
}

var (
	settingsShowJSON bool

	settingsProvider string
	settingsModel    string
	settingsAPIKey   string
	settingsSetJSON  bool
)

var settingsShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show current LLM provider settings",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeSettingsShow(os.Stdout, settingsShowJSON)
	},
}

var settingsSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Update LLM provider settings",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return writeSettingsSet(os.Stdout, settingsProvider, settingsModel, settingsAPIKey, settingsSetJSON)
	},
}

func init() {
	replayListCmd.Flags().StringVarP(&replayListSearch, "search", "q", "", "Filter replay sessions by ID, name, or notes")
	replayListCmd.Flags().IntVar(&replayListLimit, "limit", 0, "Maximum number of replay sessions to display")
	replayListCmd.Flags().StringVar(&replayListSort, "sort", "created", "Sort replay sessions by field (created|name)")
	replayListCmd.Flags().StringVar(&replayListOrder, "order", "", "Sort direction (asc|desc)")
	replayListCmd.Flags().BoolVar(&replayListJSON, "json", false, "Output JSON (honors --search, --limit, --sort, and --order)")
	replayShowCmd.Flags().BoolVar(&replayShowJSON, "json", false, "Output raw JSON")

	replayCreateCmd.Flags().StringVar(&replayCreateName, "name", "Untitled replay", "Replay session name")
	replayCreateCmd.Flags().StringVar(&replayCreateMods, "modifications", "{}", "JSON object mapping span_id to modified fields")
	replayCreateCmd.Flags().StringVar(&replayCreateModsFile, "modifications-file", "", "Path to JSON file containing span_id modifications")
	replayCreateCmd.Flags().StringVar(&replayCreateNotes, "notes", "", "Optional notes for this replay session")
	replayCreateCmd.Flags().BoolVar(&replayCreateJSON, "json", false, "Output raw JSON")

	replayDeleteCmd.Flags().BoolVar(&replayDeleteJSON, "json", false, "Output JSON status")

	replayCmd.AddCommand(replayListCmd)
	replayCmd.AddCommand(replayShowCmd)
	replayCmd.AddCommand(replayCreateCmd)
	replayCmd.AddCommand(replayDeleteCmd)

	settingsShowCmd.Flags().BoolVar(&settingsShowJSON, "json", false, "Output raw JSON")

	settingsSetCmd.Flags().StringVar(&settingsProvider, "provider", "openai", "LLM provider (openai|anthropic|gemini)")
	settingsSetCmd.Flags().StringVar(&settingsModel, "model", "gpt-4o-mini", "LLM model ID")
	settingsSetCmd.Flags().StringVar(&settingsAPIKey, "api-key", "", "Optional plaintext API key (encrypted server-side)")
	settingsSetCmd.Flags().BoolVar(&settingsSetJSON, "json", false, "Output raw JSON")

	settingsCmd.AddCommand(settingsShowCmd)
	settingsCmd.AddCommand(settingsSetCmd)
}

func validateReplaySort(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "created":
		return "created", nil
	case "name":
		return "name", nil
	default:
		return "", fmt.Errorf("invalid --sort %q (must be created or name)", raw)
	}
}

func writeReplayList(w io.Writer, traceID string, asJSON bool) error {
	return writeReplayListWithSort(w, traceID, "", 0, "created", asJSON)
}

func writeReplayListWithOptions(w io.Writer, traceID, search string, limit int, asJSON bool) error {
	return writeReplayListWithSort(w, traceID, search, limit, "created", asJSON)
}

func writeReplayListWithSort(w io.Writer, traceID, search string, limit int, sortBy string, asJSON bool) error {
	return writeReplayListWithSortAndOrder(w, traceID, search, limit, sortBy, "", asJSON)
}

func writeReplayListWithSortAndOrder(w io.Writer, traceID, search string, limit int, sortBy, orderBy string, asJSON bool) error {
	if strings.TrimSpace(traceID) == "" {
		return fmt.Errorf("trace-id must not be empty")
	}
	if limit < 0 {
		return fmt.Errorf("--limit must be non-negative, got %d", limit)
	}
	normSort, err := validateReplaySort(sortBy)
	if err != nil {
		return err
	}
	normOrder, err := normalizeEvalSortOrder(orderBy)
	if err != nil {
		return err
	}
	params := url.Values{}
	wantSearch := strings.ToLower(strings.TrimSpace(search))
	if wantSearch != "" {
		params.Set("q", strings.TrimSpace(search))
	}
	if limit > 0 {
		params.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/traces/" + url.PathEscape(traceID) + "/replay-sessions"
	body, err := doJSONRequest(http.MethodGet, path, params, nil)
	if err != nil {
		return err
	}
	if asJSON && wantSearch == "" && limit == 0 && normSort == "created" && normOrder == "" {
		return printRawJSON(w, body)
	}
	var payload struct {
		Sessions []map[string]interface{} `json:"sessions"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	sessions := make([]map[string]interface{}, 0, len(payload.Sessions))
	for _, s := range payload.Sessions {
		if wantSearch != "" {
			id := strings.ToLower(strVal(s, "id"))
			name := strings.ToLower(strVal(s, "name"))
			notes := strings.ToLower(strVal(s, "notes"))
			if !strings.Contains(id, wantSearch) && !strings.Contains(name, wantSearch) && !strings.Contains(notes, wantSearch) {
				continue
			}
		}
		sessions = append(sessions, s)
	}
	asc := normOrder == "asc" || (normOrder == "" && normSort == "name")
	sort.SliceStable(sessions, func(i, j int) bool {
		if normSort == "name" {
			na := strings.ToLower(strVal(sessions[i], "name"))
			nb := strings.ToLower(strVal(sessions[j], "name"))
			if na != nb {
				if asc {
					return na < nb
				}
				return na > nb
			}
			return strVal(sessions[i], "id") < strVal(sessions[j], "id")
		}
		ca := strVal(sessions[i], "created_at")
		cb := strVal(sessions[j], "created_at")
		if ca != cb {
			if asc {
				return ca < cb
			}
			return ca > cb
		}
		return strVal(sessions[i], "id") < strVal(sessions[j], "id")
	})
	if limit > 0 && len(sessions) > limit {
		sessions = sessions[:limit]
	}
	out := &output.Writer{Out: w, Err: os.Stderr}
	if asJSON {
		return out.PrintJSON(map[string]interface{}{
			"sessions": sessions,
			"total":    len(sessions),
		})
	}
	if len(sessions) == 0 {
		fmt.Fprintln(w, "No replay sessions found for this trace.")
		return nil
	}
	rows := make([][]string, 0, len(sessions))
	for _, s := range sessions {
		rows = append(rows, []string{
			strVal(s, "id"),
			output.Truncate(strVal(s, "name"), 36),
			strVal(s, "trace_id"),
			formatTime(strVal(s, "created_at")),
		})
	}
	out.PrintTable([]string{"SESSION ID", "NAME", "TRACE", "CREATED"}, rows)
	return nil
}

func writeReplayShow(w io.Writer, sessionID string, asJSON bool) error {
	if strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("session-id must not be empty")
	}
	path := "/api/replay-sessions/" + url.PathEscape(sessionID)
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
	fmt.Fprintf(w, "ID       : %s\n", strVal(payload, "id"))
	fmt.Fprintf(w, "Trace    : %s\n", strVal(payload, "trace_id"))
	fmt.Fprintf(w, "Name     : %s\n", strVal(payload, "name"))
	fmt.Fprintf(w, "Created  : %s\n", formatTime(strVal(payload, "created_at")))
	if notes := strVal(payload, "notes"); notes != "" {
		fmt.Fprintf(w, "Notes    : %s\n", notes)
	}
	if mods, ok := payload["modifications"].(map[string]interface{}); ok && len(mods) > 0 {
		keys := make([]string, 0, len(mods))
		for k := range mods {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fmt.Fprintln(w, "Modifications:")
		for _, k := range keys {
			raw, _ := json.Marshal(mods[k])
			fmt.Fprintf(w, "  %s -> %s\n", k, string(raw))
		}
	}
	return nil
}

func writeReplayCreateWithFile(w io.Writer, traceID, name, modificationsJSON, modificationsFile, notes string, asJSON bool) error {
	effectiveMods := modificationsJSON
	if strings.TrimSpace(modificationsFile) != "" {
		trimmedInline := strings.TrimSpace(modificationsJSON)
		if trimmedInline != "" && trimmedInline != "{}" {
			return fmt.Errorf("use either --modifications or --modifications-file, not both")
		}
		raw, err := os.ReadFile(strings.TrimSpace(modificationsFile))
		if err != nil {
			return fmt.Errorf("read --modifications-file %q: %w", modificationsFile, err)
		}
		effectiveMods = string(raw)
	}
	return writeReplayCreate(w, traceID, name, effectiveMods, notes, asJSON)
}

func writeReplayCreate(w io.Writer, traceID, name, modificationsJSON, notes string, asJSON bool) error {
	if strings.TrimSpace(traceID) == "" {
		return fmt.Errorf("trace-id must not be empty")
	}
	mods := map[string]interface{}{}
	if strings.TrimSpace(modificationsJSON) != "" {
		if err := json.Unmarshal([]byte(modificationsJSON), &mods); err != nil || mods == nil {
			return fmt.Errorf("--modifications must be a JSON object: %w", err)
		}
	}
	reqBody := map[string]interface{}{
		"trace_id":      traceID,
		"name":          name,
		"modifications": mods,
		"notes":         notes,
	}
	body, err := doJSONRequest(http.MethodPost, "/api/replay-sessions", nil, reqBody)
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
	fmt.Fprintf(w, "Created replay session %s for trace %s (%s)\n",
		strVal(payload, "id"), strVal(payload, "trace_id"), strVal(payload, "name"))
	return nil
}

func writeReplayDelete(w io.Writer, sessionID string, asJSON bool) error {
	if strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("session-id must not be empty")
	}
	path := "/api/replay-sessions/" + url.PathEscape(sessionID)
	if _, err := doJSONRequest(http.MethodDelete, path, nil, nil); err != nil {
		return err
	}
	if asJSON {
		out := &output.Writer{Out: w, Err: os.Stderr}
		return out.PrintJSON(map[string]interface{}{"deleted": sessionID})
	}
	fmt.Fprintf(w, "Deleted replay session %s\n", sessionID)
	return nil
}

func writeSettingsShow(w io.Writer, asJSON bool) error {
	body, err := doJSONRequest(http.MethodGet, "/api/settings", nil, nil)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	return printSettingsSummary(w, body)
}

func writeSettingsSet(w io.Writer, provider, model, apiKey string, asJSON bool) error {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "openai", "anthropic", "gemini":
	default:
		return fmt.Errorf("invalid --provider %q (must be openai, anthropic, or gemini)", provider)
	}
	if strings.TrimSpace(model) == "" {
		return fmt.Errorf("--model must not be empty")
	}
	reqBody := map[string]interface{}{
		"llm_provider": strings.ToLower(strings.TrimSpace(provider)),
		"llm_model":    strings.TrimSpace(model),
	}
	if strings.TrimSpace(apiKey) != "" {
		reqBody["llm_api_key"] = apiKey
	}
	body, err := doJSONRequest(http.MethodPut, "/api/settings", nil, reqBody)
	if err != nil {
		return err
	}
	if asJSON {
		return printRawJSON(w, body)
	}
	return printSettingsSummary(w, body)
}

func printSettingsSummary(w io.Writer, body []byte) error {
	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		fmt.Fprintln(w, string(body))
		return nil
	}
	fmt.Fprintf(w, "Provider   : %s\n", strVal(payload, "llm_provider"))
	fmt.Fprintf(w, "Model      : %s\n", strVal(payload, "llm_model"))
	fmt.Fprintf(w, "API Key Set: %s\n", strVal(payload, "llm_api_key_set"))
	return nil
}
