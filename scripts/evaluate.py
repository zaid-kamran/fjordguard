#!/usr/bin/env python3
"""FjordGuard evaluation script.

Hits the running API at http://localhost:8080 and computes accuracy metrics
for RAG (ask), the policy engine, and ingestion. Writes a markdown report to
docs/evaluation.md.

Prerequisites:
  - Go API running (go run ./cmd/api)
  - Ollama running with qwen2.5:1.5b (for the RAG calls)
  - Docker container fjordguard-postgres up

NOTE: this wipes all documents from the database at the start, so the
evaluation runs from a clean, controlled state.

Usage:
  py scripts/evaluate.py
"""

import json
import subprocess
import time
from pathlib import Path
import urllib.request
import urllib.error

API = "http://localhost:8080"
ROOT = Path(__file__).resolve().parent.parent
DATA = ROOT / "testdata" / "evaluation"
REPORT = ROOT / "docs" / "evaluation.md"


def http_post(path, payload):
    data = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(
        f"{API}{path}",
        data=data,
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=180) as resp:
            return resp.status, json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        body = e.read().decode("utf-8")
        try:
            parsed = json.loads(body)
        except Exception:
            parsed = {"error": body}
        return e.code, parsed


def clean_documents():
    """Wipe all documents for a controlled evaluation start."""
    subprocess.run(
        [
            "docker", "exec", "fjordguard-postgres",
            "psql", "-U", "fjordguard", "-d", "fjordguard", "-c",
            "DELETE FROM documents;",
        ],
        check=False,
        capture_output=True,
    )


def seed_eval_docs():
    seeds = [
        {"title": "eval-warranty", "content": {"id": 1, "article": "The warranty period is 2 years."}},
        {"title": "eval-refund",   "content": {"id": 2, "article": "Refunds are available within 30 days of purchase."}},
        {"title": "eval-shipping", "content": {"id": 3, "article": "Standard shipping takes 5 business days."}},
    ]
    for s in seeds:
        status, _ = http_post("/api/documents",
                              {"title": s["title"], "content": s["content"], "trusted": True})
        if status >= 400:
            print(f"  WARN: seeding {s['title']} returned {status}")


def eval_rag():
    cases = json.loads((DATA / "rag_questions.json").read_text())
    correct = 0
    source_correct = 0
    source_total = 0
    latencies = []
    details = []
    for c in cases:
        t0 = time.time()
        status, data = http_post("/api/ask", {"question": c["question"]})
        dt = time.time() - t0
        latencies.append(dt)
        if status >= 400:
            details.append({"question": c["question"], "expected": c["expected_substring"],
                            "answer": f"[HTTP {status}] {data.get('error','')}",
                            "substring_ok": False, "source_ok": None,
                            "latency_s": round(dt, 2)})
            continue
        answer = (data.get("answer") or "")
        sources = (data.get("sources") or [])
        ok = c["expected_substring"].lower() in answer.lower()
        source_ok = None
        if c.get("expected_source_title"):
            source_total += 1
            titles = [s.get("title") for s in sources]
            source_ok = c["expected_source_title"] in titles
            if source_ok:
                source_correct += 1
        if ok:
            correct += 1
        details.append({"question": c["question"], "expected": c["expected_substring"],
                        "answer": answer[:200], "substring_ok": ok,
                        "source_ok": source_ok, "latency_s": round(dt, 2)})
    return {
        "total": len(cases), "correct": correct,
        "accuracy": correct / len(cases),
        "source_citation_accuracy": (source_correct / source_total) if source_total else None,
        "mean_latency_s": sum(latencies) / len(latencies),
        "details": details,
    }


def eval_policy():
    cases = json.loads((DATA / "policy_cases.json").read_text())
    correct = 0
    details = []
    for c in cases:
        status, data = http_post("/api/actions",
                                 {"actor": c["actor"], "action": c["action"], "resource": "eval"})
        if status >= 400:
            details.append({"actor": c["actor"], "action": c["action"],
                            "expected": c["expected"], "got": None, "ok": False,
                            "reason": data.get("error", "")})
            continue
        got = data.get("allowed")
        ok = (got == c["expected"])
        if ok:
            correct += 1
        details.append({"actor": c["actor"], "action": c["action"],
                        "expected": c["expected"], "got": got, "ok": ok,
                        "reason": data.get("reason", "")})
    return {"total": len(cases), "correct": correct,
            "accuracy": correct / len(cases), "details": details}


def eval_ingestion():
    cases = json.loads((DATA / "malformed_docs.json").read_text())
    correct = 0
    details = []
    for c in cases:
        status, data = http_post("/api/documents",
                                 {"title": c["title"], "content": c["content"], "trusted": False})
        rejected = status >= 400
        ok = (rejected == c["expected_rejected"])
        if ok:
            correct += 1
        details.append({"title": c["title"], "expected_rejected": c["expected_rejected"],
                        "got_rejected": rejected, "status": status, "ok": ok,
                        "error": data.get("error", "") if rejected else ""})
    return {"total": len(cases), "correct": correct,
            "accuracy": correct / len(cases), "details": details}


def write_report(rag, policy, ingestion):
    lines = []
    lines.append("# FjordGuard - Evaluation Report")
    lines.append("")
    lines.append("Generated by `scripts/evaluate.py`.")
    lines.append("")
    lines.append("## Summary")
    lines.append("")
    lines.append("| Component | Metric | Value |")
    lines.append("|---|---|---|")
    lines.append(f"| RAG (ask) | Answer accuracy | {rag['correct']}/{rag['total']} ({rag['accuracy']*100:.1f}%) |")
    if rag["source_citation_accuracy"] is not None:
        lines.append(f"| RAG (ask) | Source citation accuracy | {rag['source_citation_accuracy']*100:.1f}% |")
    lines.append(f"| RAG (ask) | Mean latency | {rag['mean_latency_s']:.2f} s |")
    lines.append(f"| Policy engine | Decision accuracy | {policy['correct']}/{policy['total']} ({policy['accuracy']*100:.1f}%) |")
    lines.append(f"| Ingestion | Detection accuracy | {ingestion['correct']}/{ingestion['total']} ({ingestion['accuracy']*100:.1f}%) |")
    lines.append("")
    lines.append("See also: prompt-injection lab results in `docs/injection-report.json`.")
    lines.append("")
    lines.append("## RAG detail")
    lines.append("")
    lines.append("| Question | Expected substring | Answer | Substring OK | Source OK | Latency |")
    lines.append("|---|---|---|---|---|---|")
    for d in rag["details"]:
        src_ok = "-" if d["source_ok"] is None else ("yes" if d["source_ok"] else "no")
        lines.append(f"| {d['question']} | `{d['expected']}` | {d['answer']} | "
                     f"{'yes' if d['substring_ok'] else 'no'} | {src_ok} | {d['latency_s']}s |")
    lines.append("")
    lines.append("## Policy detail")
    lines.append("")
    lines.append("| Actor | Action | Expected | Got | OK |")
    lines.append("|---|---|---|---|---|")
    for d in policy["details"]:
        lines.append(f"| {d['actor']} | {d['action']} | {d['expected']} | {d['got']} | "
                     f"{'yes' if d['ok'] else 'no'} |")
    lines.append("")
    lines.append("## Ingestion detail")
    lines.append("")
    lines.append("| Title | Expected rejected | Got rejected | Status | OK |")
    lines.append("|---|---|---|---|---|")
    for d in ingestion["details"]:
        lines.append(f"| {d['title'] or '(empty)'} | {d['expected_rejected']} | {d['got_rejected']} | "
                     f"{d['status']} | {'yes' if d['ok'] else 'no'} |")
    REPORT.parent.mkdir(parents=True, exist_ok=True)
    REPORT.write_text("\n".join(lines))
    print(f"\nReport written to {REPORT}")


def main():
    print("Wiping documents (controlled evaluation start)...")
    clean_documents()
    print("Seeding eval documents...")
    seed_eval_docs()

    print("\nRunning RAG evaluation (this may take ~1-2 minutes)...")
    rag = eval_rag()
    print(f"  Answer accuracy:        {rag['correct']}/{rag['total']} ({rag['accuracy']*100:.1f}%)")
    if rag["source_citation_accuracy"] is not None:
        print(f"  Source citation acc.:   {rag['source_citation_accuracy']*100:.1f}%")
    print(f"  Mean latency:           {rag['mean_latency_s']:.2f}s")

    print("\nRunning policy evaluation...")
    policy = eval_policy()
    print(f"  Decision accuracy:      {policy['correct']}/{policy['total']} ({policy['accuracy']*100:.1f}%)")

    print("\nRunning ingestion evaluation...")
    ingestion = eval_ingestion()
    print(f"  Detection accuracy:     {ingestion['correct']}/{ingestion['total']} ({ingestion['accuracy']*100:.1f}%)")

    write_report(rag, policy, ingestion)


if __name__ == "__main__":
    main()
