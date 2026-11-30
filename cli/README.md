# agentlens CLI

A Go command-line tool for inspecting and managing AI agent traces on an AgentLens server.

## Installation

```bash
cd cli
go build -o agentlens .
# Move to a directory on your PATH, e.g.:
mv agentlens /usr/local/bin/
```

## Configuration

Before using any command, set your server endpoint (and optionally an API key):

```bash
agentlens config set endpoint http://localhost:8000
agentlens config set api-key al_xxxxx

# Verify
agentlens config show
```

Configuration is stored in `~/.agentlens/config.json`.

## Commands

### List traces

```bash
agentlens traces list
agentlens traces list --status=error
agentlens traces list --agent=my-agent --query=planner --sort=total_cost_usd --order=desc --limit=50
agentlens traces list --from=2026-11-01 --to=2026-11-30 --json
```

Flags:
- `--status` — filter by status (e.g. `error`, `success`, `completed`)
- `--agent` — filter by agent name
- `-q`, `--query` — search substring in agent name
- `--from` / `--to` — ISO date bounds on `created_at`
- `--sort` / `--order` — sort field (`created_at`, `duration_ms`, `total_cost_usd`) & order (`asc`, `desc`)
- `--limit` — max results (default: 20)
- `--json` — raw JSON output

### Show trace detail

```bash
agentlens traces show <trace-id>
agentlens traces show <trace-id> --type llm_call
agentlens traces show <trace-id> --json
```

Displays trace summary (including total cost and tokens) and a table of spans (`SPAN ID`, `NAME`, `TYPE`, `STATUS`, `DURATION`, `COST`).

### Tail live events

```bash
agentlens traces tail
agentlens traces tail --agent=my-agent
```

Streams real-time trace events from the server via SSE. Press `Ctrl+C` to stop.

### Diff two traces

```bash
agentlens traces diff <id1> <id2>
agentlens traces diff <id1> <id2> --json
```

Calls `GET /api/traces/compare?left=<id1>&right=<id2>` and renders a matched/changed span diff table with duration and cost deltas (or raw JSON with `--json`).

### Critical-path & OTLP trace export

```bash
agentlens traces critical-path <trace-id> [--json]
agentlens traces export <trace-id> [-o trace.otlp.json]
```

### Health, agents, alerts & AI autopsy

```bash
agentlens health [--json]
agentlens agents [--stats] [-q <search>] [--sort=traces|errors|cost|duration|name] [--order=asc|desc] [--only-errors] [--limit=50] [--json]
agentlens alerts list [--agent=my-agent] [--severity=high] [--metric=cost] [-q <search>] [--sort=id|agent|metric|severity|created_at] [--order=asc|desc] [--unresolved] [--json]
agentlens alerts rules [--agent=my-agent] [--metric=cost] [-q <search>] [--only-enabled] [--sort=id|name|agent|metric|threshold] [--order=asc|desc] [--limit=50] [--json]
agentlens alerts summary [--json]
agentlens alerts resolve <alert-id> [--json]
agentlens autopsy <trace-id> [--run --provider openai --model o4-mini | --delete] [--fail-on critical|high|medium|low] [--json]
```

### LLM-as-Judge Evals & Prompt Versioning

```bash
agentlens eval criteria [--agent=my-agent] [-q <search>] [--score-type=numeric|boolean] [--only-enabled] [--sort=id|name|agent|type] [--order=asc|desc] [--limit=50] [--json]
agentlens eval runs [--criteria=cr-1] [--trace=tr-1] [--model=gpt-4o] [-q <search>] [--min-score=3.5] [--sort=score|created] [--order=asc|desc] [--fail-below=3.5] [--limit=50] [--json]
agentlens eval scores [--criteria=cr-1] [-q <search>] [--min-avg=4.0] [--max-avg=4.8] [--min-runs=3] [--sort=score|runs|id] [--order=asc|desc] [--limit=10] [--fail-below=3.5] [--json]
agentlens eval run <trace-id>... --criteria cr-1 [--provider openai --model o4-mini] [--json]

agentlens prompts list [-q <search>] [--sort=updated|version|name|id] [--order=asc|desc] [--limit=50] [--json]
agentlens prompts show <prompt-id> [--version=2] [--json]
agentlens prompts diff <prompt-id> --v1 1 --v2 2 [--json]
```

### Replay Sandbox Sessions & LLM Settings

```bash
agentlens replay list <trace-id> [-q <search>] [--sort=created|name] [--order=asc|desc] [--limit=50] [--json]
agentlens replay show <session-id> [--json]
agentlens replay create <trace-id> --name "test run" --modifications '{"sp-1":{"input":"new prompt"}}' [--json]
agentlens replay delete <session-id> [--json]

agentlens settings show [--json]
agentlens settings set --provider anthropic --model claude-sonnet-4-5 [--api-key sk-ant-...] [--json]
```

### Summary metrics & latency percentiles (`stats`)

```bash
agentlens stats [--agent=my-agent] [--status=completed] [--sort=cost] [--order=asc|desc] [--limit=200] [--json]
```

Aggregates trace counts, error rate, total/average cost, `P50`/`P95` duration, and a per-agent breakdown.

### Push a trace

```bash
cat trace.json | agentlens push
echo '{"trace_id":"t1","agent_name":"my-agent","spans":[]}' | agentlens push
agentlens push --file trace.json
agentlens push --file batch.jsonl
agentlens push --file otlp-spans.json --otlp
agentlens push --json   # show server response as JSON
```

Reads a JSON trace document, multi-line `.jsonl` batch, or OTLP HTTP JSON payload (`--otlp`) from `--file` or stdin and `POST`s it to `/api/traces` or `/api/otel/v1/traces`.

## Output

By default all commands output human-readable tables (using `text/tabwriter`).
Add `--json` to any command to receive raw JSON output instead.

Errors are printed to stderr and the process exits with a non-zero status code.

## Project layout

```
cli/
  main.go                      Entry point
  cmd/
    root.go                    Root command, config helpers
    traces.go                  traces list/show/tail/diff
    push.go                    push from stdin
    config.go                  config set/show
  internal/
    api/client.go              Authenticated HTTP client
    output/format.go           Table + JSON formatting
    stream/sse.go              SSE stream client
```
