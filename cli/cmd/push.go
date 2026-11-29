// push.go — agentlens push: send trace JSON / JSONL or OTLP payloads to server
package cmd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tranhoangtu-it/agentlens/cli/internal/api"
	"github.com/tranhoangtu-it/agentlens/cli/internal/output"
)

var pushCmd = &cobra.Command{
	Use:   "push",
	Short: "Push trace JSON, JSONL, or OTLP payloads from a file or stdin to AgentLens server",
	Long: `Read trace data from --file or stdin and send it to the AgentLens server.

Examples:
  cat trace.json | agentlens push
  agentlens push --file trace.json
  agentlens push --file batch.jsonl
  agentlens push --file otlp-spans.json --otlp
  echo '{"trace_id":"t1","agent_name":"a","spans":[]}' | agentlens push`,
	Args: cobra.NoArgs,
	RunE: runPush,
}

var (
	pushFileFlag   string
	pushOTLPFlag   bool
	pushJSONFlag   bool
	pushDryRunFlag bool
)

func init() {
	pushCmd.Flags().StringVarP(&pushFileFlag, "file", "f", "", "Read payload from a JSON or JSONL file instead of stdin")
	pushCmd.Flags().BoolVar(&pushOTLPFlag, "otlp", false, "Send payload as OTLP HTTP JSON to /api/otel/v1/traces")
	pushCmd.Flags().BoolVar(&pushJSONFlag, "json", false, "Output response as JSON")
	pushCmd.Flags().BoolVar(&pushDryRunFlag, "dry-run", false, "Validate trace JSON/JSONL/OTLP input locally without sending to server")
}

func runPush(cmd *cobra.Command, args []string) error {
	stat, _ := os.Stdin.Stat()
	stdinTTY := (stat.Mode() & os.ModeCharDevice) != 0
	return runPushWithOptions(os.Stdout, os.Stdin, stdinTTY, pushFileFlag, pushOTLPFlag, pushJSONFlag, pushDryRunFlag)
}

func runPushWithStreams(w io.Writer, r io.Reader, stdinTTY bool, filePath string, otlp, asJSON bool) error {
	return runPushWithOptions(w, r, stdinTTY, filePath, otlp, asJSON, false)
}

func runPushWithOptions(w io.Writer, r io.Reader, stdinTTY bool, filePath string, otlp, asJSON, dryRun bool) error {
	var data []byte
	var err error
	if filePath != "" {
		data, err = os.ReadFile(filePath)
		if err != nil {
			return fmt.Errorf("reading %s: %w", filePath, err)
		}
	} else {
		if stdinTTY {
			return fmt.Errorf("no input detected — pass --file <path> or pipe JSON to stdin")
		}
		data, err = io.ReadAll(r)
		if err != nil {
			return fmt.Errorf("reading stdin: %w", err)
		}
	}

	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty input payload")
	}

	out := &output.Writer{Out: w, Err: os.Stderr}
	endpoint := "/api/traces"
	mode := "single"
	if otlp {
		endpoint = "/api/otel/v1/traces"
		mode = "otlp"
	}

	var single json.RawMessage
	var payloads []json.RawMessage
	isSingle := json.Unmarshal(trimmed, &single) == nil
	if !isSingle {
		if otlp {
			return fmt.Errorf("invalid OTLP JSON input")
		}
		payloads, err = parseJSONLLines(trimmed)
		if err != nil {
			return err
		}
		mode = "jsonl"
	}

	if dryRun {
		count := len(payloads)
		if isSingle {
			count = 1
		}
		if asJSON {
			return out.PrintJSON(map[string]interface{}{
				"dry_run": true,
				"valid":   true,
				"mode":    mode,
				"count":   count,
			})
		}
		fmt.Fprintf(w, "Validated %d trace payload(s) (%s, dry-run).\n", count, mode)
		return nil
	}

	client, err := newClient()
	if err != nil {
		return err
	}

	if isSingle {
		return postSinglePush(out, w, client, endpoint, single, otlp, asJSON)
	}

	results := make([]interface{}, 0, len(payloads))
	for i, item := range payloads {
		resp, err := client.Post(endpoint, item)
		if err != nil {
			return fmt.Errorf("push failed on trace %d: %w", i+1, err)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("reading response for trace %d: %w", i+1, readErr)
		}
		var decoded interface{}
		if json.Unmarshal(body, &decoded) == nil {
			results = append(results, decoded)
		} else {
			results = append(results, strings.TrimSpace(string(body)))
		}
	}

	if asJSON {
		return out.PrintJSON(map[string]interface{}{
			"pushed":  len(results),
			"results": results,
		})
	}
	fmt.Fprintf(w, "Pushed %d traces successfully.\n", len(results))
	return nil
}

func parseJSONLLines(trimmed []byte) ([]json.RawMessage, error) {
	var payloads []json.RawMessage
	scanner := bufio.NewScanner(bytes.NewReader(trimmed))
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item json.RawMessage
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, fmt.Errorf("invalid JSON on line %d: %w", lineNum, err)
		}
		payloads = append(payloads, item)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanning JSONL input: %w", err)
	}
	if len(payloads) == 0 {
		return nil, fmt.Errorf("no valid JSON traces found in input")
	}
	return payloads, nil
}

func postSinglePush(out *output.Writer, w io.Writer, client *api.Client, endpoint string, raw json.RawMessage, otlp, asJSON bool) error {
	resp, err := client.Post(endpoint, raw)
	if err != nil {
		return fmt.Errorf("push failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}

	if asJSON {
		var v interface{}
		if err := json.Unmarshal(body, &v); err != nil {
			fmt.Fprintln(w, string(body))
			return nil
		}
		return out.PrintJSON(v)
	}

	var result map[string]interface{}
	if err := json.Unmarshal(body, &result); err == nil {
		if otlp {
			if n, ok := result["traces_received"]; ok {
				fmt.Fprintf(w, "OTLP traces pushed successfully. traces_received=%v\n", n)
				return nil
			}
		}
		if id, ok := result["trace_id"].(string); ok {
			fmt.Fprintf(w, "Trace pushed successfully. trace_id=%s\n", id)
			return nil
		}
	}

	fmt.Fprintln(w, "Trace pushed successfully.")
	return nil
}
