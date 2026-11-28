"""Tests for OTLP JSON export and critical-path diagnostics routes."""

import uuid

from otel_mapper import map_otlp_request


def _ingest_sample_trace(client, auth_headers):
    trace_id = str(uuid.uuid4())
    root_id = str(uuid.uuid4())
    fast_child = str(uuid.uuid4())
    slow_child = str(uuid.uuid4())

    payload = {
        "trace_id": trace_id,
        "agent_name": "planner-agent",
        "spans": [
            {
                "span_id": root_id,
                "name": "run_planner",
                "type": "agent_run",
                "start_ms": 1000,
                "end_ms": 2000,
                "cost": {"model": "gpt-4o", "input_tokens": 100, "output_tokens": 20, "usd": 0.01},
                "metadata": {"env": "ci"},
            },
            {
                "span_id": fast_child,
                "parent_id": root_id,
                "name": "search_docs",
                "type": "tool_call",
                "start_ms": 1050,
                "end_ms": 1250,
            },
            {
                "span_id": slow_child,
                "parent_id": root_id,
                "name": "synthesize_plan",
                "type": "llm_call",
                "start_ms": 1200,
                "end_ms": 1900,
                "input": "summarize context",
                "output": "step 1, step 2",
                "cost": {"model": "gpt-4o", "input_tokens": 500, "output_tokens": 150, "usd": 0.04},
            },
        ],
    }
    res = client.post("/api/traces", json=payload, headers=auth_headers)
    assert res.status_code == 201
    return trace_id, root_id, fast_child, slow_child


def test_export_otlp_roundtrip_and_isolation(client, auth_headers, second_auth_headers):
    trace_id, root_id, fast_child, slow_child = _ingest_sample_trace(client, auth_headers)

    # Tenant isolation: second user must get 404
    denied = client.get(f"/api/traces/{trace_id}/export/otlp", headers=second_auth_headers)
    assert denied.status_code == 404

    res = client.get(f"/api/traces/{trace_id}/export/otlp", headers=auth_headers)
    assert res.status_code == 200
    otlp = res.json()

    assert len(otlp["resourceSpans"]) == 1
    spans = otlp["resourceSpans"][0]["scopeSpans"][0]["spans"]
    assert len(spans) == 3

    # Exported OTLP traceId is 32-char hex and spanIds are 16-char hex
    assert all(len(s["traceId"]) == 32 and len(s["spanId"]) == 16 for s in spans)

    by_name = {s["name"]: s for s in spans}
    assert by_name["synthesize_plan"]["parentSpanId"] == by_name["run_planner"]["spanId"]
    attr_keys = {a["key"] for a in by_name["synthesize_plan"]["attributes"]}
    assert {"gen_ai.request.model", "gen_ai.usage.input_tokens", "agentlens.cost.usd"} <= attr_keys

    # Exported payload is consumable by AgentLens's own OTLP mapper
    groups = map_otlp_request(otlp)
    assert len(groups) == 1
    mapped_trace_id, service_name, mapped_spans = groups[0]
    assert service_name == "planner-agent"
    assert len(mapped_trace_id) == 32
    assert len(mapped_spans) == 3
    mapped_by_name = {s["name"]: s for s in mapped_spans}
    assert mapped_by_name["run_planner"]["type"] == "agent_run"
    assert mapped_by_name["synthesize_plan"]["type"] == "llm_call"
    assert mapped_by_name["search_docs"]["type"] == "tool_call"


def test_critical_path_diagnostics(client, auth_headers):
    trace_id, root_id, fast_child, slow_child = _ingest_sample_trace(client, auth_headers)

    res = client.get(f"/api/traces/{trace_id}/critical-path", headers=auth_headers)
    assert res.status_code == 200
    data = res.json()

    assert data["trace_id"] == trace_id
    assert data["total_duration_ms"] == 1000
    assert abs(data["total_cost_usd"] - 0.05) < 1e-9

    # Children cover [1050, 1250) U [1200, 1900) = [1050, 1900) = 850ms overlap → root self_ms = 150ms
    by_id = {b["span_id"]: b for b in data["bottlenecks"]}
    assert by_id[slow_child]["self_ms"] == 700
    assert by_id[fast_child]["self_ms"] == 200
    assert by_id[root_id]["self_ms"] == 150

    # Ranked by self_ms descending: synthesize_plan (700) first
    assert data["bottlenecks"][0]["span_id"] == slow_child
    # Critical path goes root → slow_child
    assert [s["span_id"] for s in data["critical_path"]] == [root_id, slow_child]

    missing = client.get("/api/traces/does-not-exist/critical-path", headers=auth_headers)
    assert missing.status_code == 404
