"""OTLP JSON export and critical-path latency diagnostics routes."""

import hashlib
import json
from typing import Any

from fastapi import APIRouter, Depends, HTTPException

from auth_deps import get_current_user
from auth_models import User
from storage import get_trace

router = APIRouter(prefix="/api", tags=["export"])

# Inverse of otel_mapper._KIND_MAP so exported spans round-trip accurately
_TYPE_TO_OTEL_KIND: dict[str, int] = {
    "task": 0,
    "llm_call": 1,
    "agent_run": 2,
    "tool_call": 3,
}


def _to_hex_id(raw: str, length: int) -> str:
    """Return a deterministic lowercase hex ID of exact OTLP width."""
    cleaned = raw.replace("-", "").lower()
    if len(cleaned) == length and all(c in "0123456789abcdef" for c in cleaned):
        return cleaned
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()[:length]


def _attr(key: str, value: Any) -> dict[str, Any] | None:
    """Encode a Python scalar as an OTLP KeyValue entry."""
    if value is None:
        return None
    if isinstance(value, bool):
        return {"key": key, "value": {"boolValue": value}}
    if isinstance(value, int):
        return {"key": key, "value": {"intValue": value}}
    if isinstance(value, float):
        return {"key": key, "value": {"doubleValue": value}}
    return {"key": key, "value": {"stringValue": str(value)}}


def _merged_overlap_ms(intervals: list[tuple[int, int]]) -> int:
    """Compute union length of half-open intervals [start, end)."""
    valid = sorted((s, e) for s, e in intervals if e > s)
    if not valid:
        return 0
    total = 0
    cur_s, cur_e = valid[0]
    for s, e in valid[1:]:
        if s <= cur_e:
            cur_e = max(cur_e, e)
        else:
            total += cur_e - cur_s
            cur_s, cur_e = s, e
    return total + (cur_e - cur_s)


def _compute_critical_path(spans: list[Any], trace_duration_ms: int | None) -> dict[str, Any]:
    """Compute span self-times, bottlenecks, and the longest critical-path chain."""
    if not spans:
        return {
            "total_duration_ms": trace_duration_ms or 0,
            "critical_path": [],
            "bottlenecks": [],
        }

    children_by_parent: dict[str | None, list[Any]] = {}
    span_by_id: dict[str, Any] = {}
    for sp in spans:
        span_by_id[sp.id] = sp
        children_by_parent.setdefault(sp.parent_id, []).append(sp)

    total_cost = sum(sp.cost_usd or 0.0 for sp in spans)
    trace_starts = [sp.start_ms for sp in spans if sp.start_ms is not None]
    trace_ends = [sp.end_ms for sp in spans if sp.end_ms is not None]
    effective_total = trace_duration_ms
    if effective_total is None and trace_starts and trace_ends:
        effective_total = max(0, max(trace_ends) - min(trace_starts))
    effective_total = effective_total or 0

    bottlenecks: list[dict[str, Any]] = []
    memo_chain: dict[str, tuple[int, list[str]]] = {}

    def longest_chain(span_id: str) -> tuple[int, list[str]]:
        if span_id in memo_chain:
            return memo_chain[span_id]
        sp = span_by_id[span_id]
        dur = max(0, (sp.end_ms - sp.start_ms) if sp.end_ms is not None else 0)
        kids = children_by_parent.get(span_id, [])
        if not kids:
            res = (dur, [span_id])
        else:
            best_sub_dur, best_sub_path = max(
                (longest_chain(k.id) for k in kids),
                key=lambda item: item[0],
            )
            res = (max(dur, dur if best_sub_dur == 0 else best_sub_dur), [span_id, *best_sub_path])
        memo_chain[span_id] = res
        return res

    for sp in spans:
        end_ms = sp.end_ms if sp.end_ms is not None else sp.start_ms
        dur = max(0, end_ms - sp.start_ms)
        kid_intervals = [
            (
                max(sp.start_ms, k.start_ms),
                min(end_ms, k.end_ms if k.end_ms is not None else k.start_ms),
            )
            for k in children_by_parent.get(sp.id, [])
        ]
        child_ms = _merged_overlap_ms(kid_intervals)
        self_ms = max(0, dur - child_ms)
        cost = sp.cost_usd or 0.0
        bottlenecks.append({
            "span_id": sp.id,
            "parent_id": sp.parent_id,
            "name": sp.name,
            "type": sp.type,
            "duration_ms": dur,
            "self_ms": self_ms,
            "pct_of_trace": round((self_ms / effective_total) * 100, 2) if effective_total > 0 else 0.0,
            "cost_usd": cost,
            "cost_pct": round((cost / total_cost) * 100, 2) if total_cost > 0 else 0.0,
            "model": sp.cost_model,
        })

    bottlenecks.sort(key=lambda b: (-b["self_ms"], -b["cost_usd"], b["span_id"]))

    roots = [sp for sp in spans if not sp.parent_id or sp.parent_id not in span_by_id]
    critical_ids: list[str] = []
    if roots:
        _, critical_ids = max((longest_chain(r.id) for r in roots), key=lambda item: item[0])

    by_id_bn = {b["span_id"]: b for b in bottlenecks}
    critical_path = [by_id_bn[sid] for sid in critical_ids if sid in by_id_bn]

    return {
        "total_duration_ms": effective_total,
        "total_cost_usd": total_cost,
        "critical_path": critical_path,
        "bottlenecks": bottlenecks,
    }


@router.get("/traces/{trace_id}/export/otlp")
def export_trace_otlp(trace_id: str, user: User = Depends(get_current_user)):
    """Export an AgentLens trace and its spans in OpenTelemetry OTLP/JSON format."""
    data = get_trace(trace_id, user_id=user.id)
    if not data:
        raise HTTPException(status_code=404, detail="Trace not found")

    trace = data["trace"]
    spans = data["spans"]
    otlp_trace_id = _to_hex_id(trace.id, 32)
    span_id_map = {sp.id: _to_hex_id(sp.id, 16) for sp in spans}

    otlp_spans: list[dict[str, Any]] = []
    for sp in spans:
        attrs = [
            _attr("agentlens.span.type", sp.type),
            _attr("agentlens.span.id", sp.id),
            _attr("gen_ai.request.model", sp.cost_model),
            _attr("gen_ai.usage.input_tokens", sp.cost_input_tokens),
            _attr("gen_ai.usage.output_tokens", sp.cost_output_tokens),
            _attr("agentlens.cost.usd", sp.cost_usd),
            _attr("input", sp.input),
            _attr("output", sp.output),
        ]
        if sp.metadata_json:
            try:
                meta = json.loads(sp.metadata_json)
                if isinstance(meta, dict):
                    for k, v in meta.items():
                        attrs.append(_attr(str(k), v))
            except json.JSONDecodeError:
                pass

        otlp_span: dict[str, Any] = {
            "traceId": otlp_trace_id,
            "spanId": span_id_map[sp.id],
            "name": sp.name,
            "kind": _TYPE_TO_OTEL_KIND.get(sp.type, 0),
            "startTimeUnixNano": str(int(sp.start_ms) * 1_000_000),
            "endTimeUnixNano": str(int(sp.end_ms if sp.end_ms is not None else sp.start_ms) * 1_000_000),
            "attributes": [a for a in attrs if a is not None],
        }
        if sp.parent_id:
            otlp_span["parentSpanId"] = span_id_map.get(sp.parent_id, _to_hex_id(sp.parent_id, 16))
        otlp_spans.append(otlp_span)

    return {
        "resourceSpans": [
            {
                "resource": {
                    "attributes": [
                        a
                        for a in [
                            _attr("service.name", trace.agent_name),
                            _attr("agentlens.trace.id", trace.id),
                            _attr("agentlens.trace.status", trace.status),
                        ]
                        if a is not None
                    ],
                },
                "scopeSpans": [
                    {
                        "scope": {"name": "agentlens", "version": "0.6.0"},
                        "spans": otlp_spans,
                    }
                ],
            }
        ]
    }


@router.get("/traces/{trace_id}/critical-path")
def trace_critical_path(trace_id: str, user: User = Depends(get_current_user)):
    """Return span self-times, bottlenecks, and critical path for a trace."""
    data = get_trace(trace_id, user_id=user.id)
    if not data:
        raise HTTPException(status_code=404, detail="Trace not found")

    trace = data["trace"]
    analysis = _compute_critical_path(data["spans"], trace.duration_ms)
    return {
        "trace_id": trace.id,
        "agent_name": trace.agent_name,
        **analysis,
    }
