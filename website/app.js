const TRACE_SPANS = [
  {
    id: "sp_01",
    name: "agent.run(checkout-debugger)",
    depth: 0,
    startMs: 0,
    durationMs: 1840,
    status: "OK (recovered)",
    isErr: false,
    tokens: "3,420 in / 480 out",
    cost: "$0.0084",
    payload: { input: "Investigate failed Stripe webhook retry on order #4821", eval_score: 0.94 },
    autopsy: null,
  },
  {
    id: "sp_02",
    name: "llm.chat(gpt-4.1)",
    depth: 1,
    startMs: 40,
    durationMs: 520,
    status: "OK",
    isErr: false,
    tokens: "1,180 in / 140 out",
    cost: "$0.0031",
    payload: { tool_choice: "postgres_query", sql: "SELECT status, attempts FROM webhooks WHERE order_id = 4821" },
    autopsy: null,
  },
  {
    id: "sp_03",
    name: "mcp.tools/call(postgres_query)",
    depth: 2,
    startMs: 580,
    durationMs: 490,
    status: "ERROR",
    isErr: true,
    tokens: "n/a",
    cost: "$0.0000",
    payload: { error: "column \"attempts\" does not exist in table \"webhooks\"" },
    autopsy: "AI Autopsy: Schema mismatch on column 'attempts' -> column is named 'retry_count'. Agent self-corrected on next turn.",
  },
  {
    id: "sp_04",
    name: "mcp.tools/call(postgres_query retry)",
    depth: 2,
    startMs: 1110,
    durationMs: 310,
    status: "OK",
    isErr: false,
    tokens: "n/a",
    cost: "$0.0000",
    payload: { sql: "SELECT status, retry_count FROM webhooks WHERE order_id = 4821", rows: [{ status: "502_bad_gateway", retry_count: 3 }] },
    autopsy: null,
  },
  {
    id: "sp_05",
    name: "eval.judge(correctness_rubric)",
    depth: 1,
    startMs: 1450,
    durationMs: 390,
    status: "PASS (0.94)",
    isErr: false,
    tokens: "2,240 in / 340 out",
    cost: "$0.0053",
    payload: { criteria: "correctness", score: 0.94, verdict: "Accurate root-cause summary after 1 schema retry." },
    autopsy: null,
  },
];

const TOTAL_MS = 1840;
const listEl = document.getElementById("spanList");
const detailEl = document.getElementById("spanDetail");
const badgeEl = document.getElementById("spanStatusBadge");

function selectSpan(span) {
  for (const btn of document.querySelectorAll(".span-row")) {
    btn.classList.toggle("active", btn.getAttribute("data-id") === span.id);
  }
  badgeEl.textContent = `${span.status} · ${span.durationMs}ms · ${span.cost}`;
  detailEl.replaceChildren();

  const meta = document.createElement("div");
  meta.className = "muted";
  meta.textContent = `Span ${span.id} · Tokens: ${span.tokens}`;
  detailEl.appendChild(meta);

  if (span.autopsy) {
    const box = document.createElement("div");
    box.className = "autopsy";
    box.textContent = span.autopsy;
    detailEl.appendChild(box);
  }

  const pre = document.createElement("pre");
  pre.textContent = JSON.stringify(span.payload, null, 2);
  detailEl.appendChild(pre);
}

for (const s of TRACE_SPANS) {
  const row = document.createElement("button");
  row.type = "button";
  row.className = "span-row";
  row.setAttribute("data-id", s.id);
  row.style.paddingLeft = `${10 + s.depth * 18}px`;

  const top = document.createElement("div");
  top.className = "span-top";
  const name = document.createElement("strong");
  name.textContent = s.name;
  const dur = document.createElement("span");
  dur.textContent = `${s.durationMs} ms · ${s.status}`;
  top.append(name, dur);

  const barBg = document.createElement("div");
  barBg.className = "bar-bg";
  const barFill = document.createElement("div");
  barFill.className = `bar-fill ${s.isErr ? "err" : "ok"}`;
  barFill.style.left = `${(s.startMs / TOTAL_MS) * 100}%`;
  barFill.style.width = `${Math.max(4, (s.durationMs / TOTAL_MS) * 100)}%`;
  barBg.appendChild(barFill);

  row.append(top, barBg);
  row.addEventListener("click", () => selectSpan(s));
  listEl.appendChild(row);
}

document.getElementById("copyBtn").addEventListener("click", async () => {
  await navigator.clipboard.writeText("pip install agentlens-observe && docker compose up");
  const b = document.getElementById("copyBtn");
  b.textContent = "Copied!";
  setTimeout(() => { b.textContent = "Copy"; }, 1200);
});

selectSpan(TRACE_SPANS[2]);
