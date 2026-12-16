#!/usr/bin/env python3
"""HOS Code Grader — deterministic helper engine for the hos-code-grader skill."""

from __future__ import annotations

import argparse
import datetime as dt
import fnmatch
import json
import os
import re
import subprocess
import sys
import textwrap
from pathlib import Path
from typing import Any

SKILL_ROOT = Path(__file__).resolve().parents[1]
SPEC_PATH = SKILL_ROOT / "SPEC.md"
TEMPLATE_PATH = SKILL_ROOT / "templates" / "scorecard.html.j2"
DEFAULT_OUT_DIR = Path("hos-scorecard")

JSON_FENCE_RE = re.compile(r"```json\s*(\{.*?\})\s*```", re.DOTALL)
JIRA_KEY_RE = re.compile(r"\b([A-Z][A-Z0-9]+-\d+)\b")
PR_URL_RE = re.compile(r"github\.com/[^/]+/[^/]+/pull/(\d+)", re.I)


def die(msg: str, code: int = 1) -> None:
    print(f"error: {msg}", file=sys.stderr)
    raise SystemExit(code)


def run(cmd: list[str], cwd: Path | None = None, check: bool = False) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        cmd,
        cwd=str(cwd) if cwd else None,
        text=True,
        capture_output=True,
        check=check,
    )


def load_embedded_spec() -> dict[str, Any]:
    text = SPEC_PATH.read_text(encoding="utf-8")
    m = JSON_FENCE_RE.search(text)
    if not m:
        die(f"no embedded JSON SPEC found in {SPEC_PATH}")
    try:
        return json.loads(m.group(1))
    except json.JSONDecodeError as e:
        die(f"invalid embedded JSON in SPEC.md: {e}")


def parse_spec_table_ids(text: str) -> list[str]:
    ids: list[str] = []
    for line in text.splitlines():
        if not line.startswith("|"):
            continue
        cells = [c.strip() for c in line.strip("|").split("|")]
        if len(cells) < 3:
            continue
        if cells[0] in {"#", ":---", "---"} or cells[0].startswith(":"):
            continue
        if re.fullmatch(r"\d+", cells[0]) and re.fullmatch(r"`?[a-z_]+`?", cells[1]):
            ids.append(cells[1].strip("`"))
    return ids


def cmd_show_spec(_: argparse.Namespace) -> int:
    sys.stdout.write(SPEC_PATH.read_text(encoding="utf-8"))
    return 0


def cmd_validate_spec(_: argparse.Namespace) -> int:
    text = SPEC_PATH.read_text(encoding="utf-8")
    embedded = load_embedded_spec()
    table_ids = parse_spec_table_ids(text)
    json_ids = [s["id"] for s in embedded["scores"]]
    errors: list[str] = []
    if len(json_ids) != 14:
        errors.append(f"embedded JSON has {len(json_ids)} scores, expected 14")
    if len(table_ids) != 14:
        errors.append(f"SPEC.md tables have {len(table_ids)} score ids, expected 14: {table_ids}")
    if table_ids != json_ids:
        errors.append(f"table ids != json ids\n  table: {table_ids}\n  json:  {json_ids}")
    for i, s in enumerate(embedded["scores"], start=1):
        if s.get("index") != i:
            errors.append(f"score {s.get('id')} index={s.get('index')} expected {i}")
    if errors:
        print("SPEC validation FAILED:")
        for e in errors:
            print(f"  - {e}")
        return 1
    print("SPEC validation OK (14 scores; tables match embedded JSON)")
    return 0


def git_root(path: Path) -> Path:
    cp = run(["git", "rev-parse", "--show-toplevel"], cwd=path)
    if cp.returncode != 0:
        die(f"not a git repo: {path}\n{cp.stderr.strip()}")
    return Path(cp.stdout.strip())


def resolve_base(repo: Path, base: str) -> str:
    for candidate in (base, "main", "master"):
        cp = run(["git", "rev-parse", "--verify", candidate], cwd=repo)
        if cp.returncode == 0:
            return candidate
    die(f"could not resolve base branch (tried {base}, main, master)")


def collect_diff(
    repo: Path,
    *,
    pr: str | None,
    branch: str | None,
    uncommitted: bool,
    staged: bool,
    commit: str | None,
    rev_range: str | None,
    base: str,
) -> dict[str, Any]:
    root = git_root(repo)
    base_ref = resolve_base(root, base)
    mode = "auto"
    diff_args: list[str] = []

    if pr:
        mode = "pr"
        cp = run(["gh", "pr", "diff", pr], cwd=root)
        if cp.returncode != 0:
            die(f"gh pr diff failed: {cp.stderr.strip() or cp.stdout.strip()}")
        diff_text = cp.stdout
        name_cp = run(["gh", "pr", "diff", pr, "--name-only"], cwd=root)
        files = [f for f in name_cp.stdout.splitlines() if f.strip()]
        return {
            "mode": mode,
            "repo": str(root),
            "base": base_ref,
            "pr": pr,
            "files": files,
            "diff": diff_text,
            "stat": summarize_files(files),
        }

    if rev_range:
        mode = "range"
        diff_args = [rev_range]
    elif commit:
        mode = "commit"
        diff_args = [f"{commit}^", commit]
    elif staged:
        mode = "staged"
        diff_args = ["--cached"]
    elif uncommitted:
        mode = "uncommitted"
        diff_args = ["HEAD"]
    elif branch:
        mode = "branch"
        ref = branch
        mb = run(["git", "merge-base", base_ref, ref], cwd=root)
        if mb.returncode != 0:
            die(mb.stderr.strip())
        diff_args = [f"{mb.stdout.strip()}...{ref}"]
    else:
        # auto: uncommitted if dirty, else branch vs base
        dirty = run(["git", "status", "--porcelain"], cwd=root)
        if dirty.stdout.strip():
            mode = "auto-uncommitted"
            diff_args = ["HEAD"]
        else:
            mode = "auto-branch"
            head = run(["git", "rev-parse", "--abbrev-ref", "HEAD"], cwd=root).stdout.strip()
            mb = run(["git", "merge-base", base_ref, "HEAD"], cwd=root)
            if mb.returncode != 0:
                die(mb.stderr.strip())
            diff_args = [f"{mb.stdout.strip()}...HEAD"]
            branch = head

    name_cmd = ["git", "diff", "--name-only", *diff_args]
    files = [f for f in run(name_cmd, cwd=root).stdout.splitlines() if f.strip()]
    if mode in {"uncommitted", "auto-uncommitted"}:
        untracked = run(["git", "ls-files", "--others", "--exclude-standard"], cwd=root)
        for f in untracked.stdout.splitlines():
            if f and f not in files:
                files.append(f)
    diff_text = run(["git", "diff", "--no-color", *diff_args], cwd=root).stdout
    if mode in {"uncommitted", "auto-uncommitted"}:
        # append untracked file contents as pseudo-diff headers
        for f in run(["git", "ls-files", "--others", "--exclude-standard"], cwd=root).stdout.splitlines():
            p = root / f
            if p.is_file() and p.stat().st_size < 200_000:
                try:
                    body = p.read_text(encoding="utf-8", errors="replace")
                except OSError:
                    continue
                diff_text += f"\n--- /dev/null\n+++ b/{f}\n" + "".join(
                    f"+{line}\n" for line in body.splitlines()
                )

    return {
        "mode": mode,
        "repo": str(root),
        "base": base_ref,
        "branch": branch,
        "commit": commit,
        "range": rev_range,
        "files": files,
        "diff": diff_text,
        "stat": summarize_files(files),
    }


def summarize_files(files: list[str]) -> dict[str, int]:
    return {
        "files": len(files),
        "tests": sum(1 for f in files if is_test_path(f)),
        "ui": sum(1 for f in files if is_ui_path(f, load_embedded_spec().get("ui_path_globs", []))),
    }


def is_test_path(path: str) -> bool:
    name = path.lower()
    return any(
        x in name
        for x in (
            "/test/",
            "/tests/",
            "/__tests__/",
            "_test.",
            ".test.",
            ".spec.",
            "test_",
            "/spec/",
        )
    )


def is_ui_path(path: str, globs: list[str]) -> bool:
    for g in globs:
        if fnmatch.fnmatch(path, g) or fnmatch.fnmatch(path.split("/")[-1], g):
            return True
    # basename extension fallback
    return Path(path).suffix.lower() in {
        ".tsx",
        ".jsx",
        ".vue",
        ".svelte",
        ".css",
        ".scss",
        ".sass",
        ".less",
    }


def detect_jira_keys(*texts: str) -> list[str]:
    found: list[str] = []
    for t in texts:
        for m in JIRA_KEY_RE.finditer(t or ""):
            key = m.group(1)
            if key not in found:
                found.append(key)
    return found


def detect_open_pr(repo: Path) -> dict[str, Any] | None:
    cp = run(
        ["gh", "pr", "view", "--json", "number,url,title,body,headRefName"],
        cwd=repo,
    )
    if cp.returncode != 0:
        return None
    try:
        return json.loads(cp.stdout)
    except json.JSONDecodeError:
        return None


def cmd_inspect(args: argparse.Namespace) -> int:
    repo = Path(args.repo).resolve() if args.repo else Path.cwd()
    pr = normalize_pr(args.pr) if args.pr else None
    payload = collect_diff(
        repo,
        pr=pr,
        branch=args.branch,
        uncommitted=args.uncommitted,
        staged=args.staged,
        commit=args.commit,
        rev_range=args.range,
        base=args.base or "main",
    )
    spec = load_embedded_spec()
    ui_globs = spec.get("ui_path_globs", [])
    ui_touched = any(is_ui_path(f, ui_globs) for f in payload["files"])

    pr_meta = None
    if pr:
        view = run(
            ["gh", "pr", "view", pr, "--json", "number,url,title,body,headRefName"],
            cwd=repo,
        )
        if view.returncode == 0:
            pr_meta = json.loads(view.stdout)
    elif not any([args.uncommitted, args.staged, args.commit, args.range]):
        pr_meta = detect_open_pr(git_root(repo))

    branch_name = payload.get("branch") or (
        run(["git", "rev-parse", "--abbrev-ref", "HEAD"], cwd=repo).stdout.strip()
    )
    jira_texts = [branch_name or ""]
    if pr_meta:
        jira_texts.extend([pr_meta.get("title") or "", pr_meta.get("body") or ""])
    result_json = repo / "RESULT.json"
    if result_json.is_file():
        jira_texts.append(result_json.read_text(encoding="utf-8", errors="replace"))
    log_cp = run(["git", "log", "-20", "--pretty=%s%n%b"], cwd=repo)
    jira_texts.append(log_cp.stdout)

    jira_keys = [] if args.no_jira else detect_jira_keys(*jira_texts)
    if args.jira:
        jira_keys = [normalize_jira(args.jira)] + [k for k in jira_keys if k != normalize_jira(args.jira)]

    out = {
        "spec_version": spec["version"],
        "inspected_at": dt.datetime.now(dt.timezone.utc).isoformat(),
        "strict": bool(args.strict),
        "no_jira": bool(args.no_jira),
        "ui_applicable": ui_touched or bool(args.force_ui),
        "jira_keys": jira_keys,
        "pr": pr_meta,
        "target": {
            "mode": payload["mode"],
            "base": payload.get("base"),
            "branch": payload.get("branch"),
            "commit": payload.get("commit"),
            "range": payload.get("range"),
            "pr": payload.get("pr") or (str(pr_meta["number"]) if pr_meta else None),
        },
        "repo": payload["repo"],
        "files": payload["files"],
        "stat": payload["stat"],
        "diff": payload["diff"],
        "ci": {"status": "not_checked", "checks": []},
        "bugbot": {"status": "not_checked", "findings": []},
        "scores": [],  # filled by agent before evaluate
        "findings": [],
    }

    out_path = Path(args.json) if args.json else DEFAULT_OUT_DIR / "raw.json"
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(out, indent=2), encoding="utf-8")
    print(f"wrote inspect payload: {out_path}")
    print(
        f"mode={payload['mode']} files={payload['stat']['files']} "
        f"ui={out['ui_applicable']} jira={jira_keys or 'none'}"
    )

    # Optional empty renders for inspect-only scaffolding
    if args.html or args.pdf or args.write:
        stub = empty_score_stub(out, spec)
        rendered = render_all(stub, args)
        print_render_summary(rendered)
    return 0


def empty_score_stub(raw: dict[str, Any], spec: dict[str, Any]) -> dict[str, Any]:
    scores = []
    for s in spec["scores"]:
        applicable = True
        if s["group"] == "ui" and not raw.get("ui_applicable"):
            applicable = False
        if s["group"] == "jira" and (raw.get("no_jira") or not raw.get("jira_keys")):
            applicable = False
        scores.append(
            {
                "id": s["id"],
                "name": s["name"],
                "group": s["group"],
                "score": None if not applicable else 0,
                "na": not applicable,
                "rationale": "pending agent grading" if applicable else "N/A",
                "evidence": [],
            }
        )
    raw = dict(raw)
    raw["scores"] = scores
    raw["findings"] = raw.get("findings") or []
    return finalize_scorecard(raw, strict=bool(raw.get("strict")))


def normalize_pr(value: str) -> str:
    m = PR_URL_RE.search(value)
    if m:
        return m.group(1)
    if value.isdigit():
        return value
    die(f"invalid --pr value: {value}")


def normalize_jira(value: str) -> str:
    m = JIRA_KEY_RE.search(value.upper())
    if not m:
        die(f"invalid --jira value: {value}")
    return m.group(1)


def letter_for(composite: int | None) -> str:
    if composite is None:
        return "n/a"
    bands = [
        (93, "A"),
        (90, "A-"),
        (87, "B+"),
        (83, "B"),
        (80, "B-"),
        (77, "C+"),
        (73, "C"),
        (70, "C-"),
        (60, "D"),
        (0, "F"),
    ]
    for lo, letter in bands:
        if composite >= lo:
            return letter
    return "F"


def finalize_scorecard(raw: dict[str, Any], *, strict: bool) -> dict[str, Any]:
    spec = load_embedded_spec()
    gate = spec["gates"]["strict" if strict else "default"]
    block = spec["gates"]["block"]

    by_id = {s["id"]: s for s in raw.get("scores") or []}
    # ensure all 14 present
    scores_out = []
    for meta in spec["scores"]:
        s = by_id.get(meta["id"]) or {
            "id": meta["id"],
            "name": meta["name"],
            "group": meta["group"],
            "score": None,
            "na": True,
            "rationale": "missing",
            "evidence": [],
        }
        s["name"] = meta["name"]
        s["group"] = meta["group"]
        if s.get("na"):
            s["score"] = None
        elif s.get("score") is None:
            s["na"] = True
        else:
            try:
                s["score"] = int(s["score"])
            except (TypeError, ValueError):
                die(f"score {s['id']} must be int 0-100 or na")
            if not 0 <= s["score"] <= 100:
                die(f"score {s['id']} out of range: {s['score']}")
        scores_out.append(s)

    numeric = [s["score"] for s in scores_out if not s.get("na") and s["score"] is not None]
    composite = round(sum(numeric) / len(numeric)) if numeric else None

    blockers = []
    for f in raw.get("findings") or []:
        sev = str(f.get("severity", "")).lower()
        if sev in {"blocker", "critical"} or f.get("blocker"):
            blockers.append(f)

    sec = next((s for s in scores_out if s["id"] == "security"), None)
    cor = next((s for s in scores_out if s["id"] == "correctness"), None)

    verdict = "FAST_TRACK"
    reasons: list[str] = []
    if sec and not sec.get("na") and sec["score"] is not None and sec["score"] < block["security_min"]:
        verdict = "BLOCK"
        reasons.append(f"security {sec['score']} < {block['security_min']}")
    if cor and not cor.get("na") and cor["score"] is not None and cor["score"] < block["correctness_min"]:
        verdict = "BLOCK"
        reasons.append(f"correctness {cor['score']} < {block['correctness_min']}")
    if blockers and verdict != "BLOCK":
        verdict = "BLOCK"
        reasons.append(f"{len(blockers)} blocker finding(s)")

    if verdict != "BLOCK":
        if composite is None:
            verdict = "MANUAL_REVIEW"
            reasons.append("no applicable scores")
        elif composite < gate["composite_min"]:
            verdict = "MANUAL_REVIEW"
            reasons.append(f"composite {composite} < {gate['composite_min']}")
        else:
            low = [
                s
                for s in scores_out
                if not s.get("na") and s["score"] is not None and s["score"] < gate["score_min"]
            ]
            if low:
                verdict = "MANUAL_REVIEW"
                reasons.append(
                    "scores below floor: "
                    + ", ".join(f"{s['id']}={s['score']}" for s in low)
                )

    if verdict == "FAST_TRACK" and not reasons:
        reasons.append(
            f"composite {composite} >= {gate['composite_min']} and all scores >= {gate['score_min']}"
        )

    out = dict(raw)
    out["spec_version"] = spec["version"]
    out["strict"] = strict
    out["scores"] = scores_out
    out["composite"] = composite
    out["letter"] = letter_for(composite)
    out["verdict"] = verdict
    out["verdict_reasons"] = reasons
    out["evaluated_at"] = dt.datetime.now(dt.timezone.utc).isoformat()
    return out


def html_escape(s: str) -> str:
    return (
        s.replace("&", "&amp;")
        .replace("<", "&lt;")
        .replace(">", "&gt;")
        .replace('"', "&quot;")
    )


def render_html(card: dict[str, Any]) -> str:
    tmpl = TEMPLATE_PATH.read_text(encoding="utf-8")
    rows = []
    for i, s in enumerate(card["scores"], start=1):
        if s.get("na"):
            pts = '<span class="na">N/A</span>'
        else:
            pts = str(s.get("score"))
        evid = "; ".join(s.get("evidence") or []) or "—"
        rationale = s.get("rationale") or ""
        rows.append(
            "<tr>"
            f"<td>{i}</td>"
            f"<td>{html_escape(s.get('name') or s['id'])}</td>"
            f'<td class="score">{pts}</td>'
            f"<td>{html_escape(rationale)}<br/><small>{html_escape(evid)}</small></td>"
            "</tr>"
        )
    findings = card.get("findings") or []
    if findings:
        finding_items = "\n".join(
            (
                f"<li><strong>{html_escape(str(f.get('severity', 'info')))}</strong>: "
                f"{html_escape(str(f.get('summary') or f.get('message') or f))}"
                + (
                    f" <small>({html_escape(str(f.get('evidence')))})</small>"
                    if f.get("evidence")
                    else ""
                )
                + "</li>"
            )
            for f in findings
        )
    else:
        finding_items = "<li>None recorded</li>"

    target = card.get("target") or {}
    target_s = (
        f"PR #{target['pr']}"
        if target.get("pr")
        else target.get("range")
        or target.get("commit")
        or target.get("branch")
        or target.get("mode")
        or "unknown"
    )
    jira = ", ".join(card.get("jira_keys") or []) or ("disabled" if card.get("no_jira") else "none")
    return (
        tmpl.replace("{{TARGET}}", html_escape(str(target_s)))
        .replace("{{REPO}}", html_escape(str(card.get("repo") or "")))
        .replace("{{JIRA}}", html_escape(jira))
        .replace("{{COMPOSITE}}", html_escape(str(card.get("composite"))))
        .replace("{{LETTER}}", html_escape(str(card.get("letter"))))
        .replace("{{SPEC_VERSION}}", html_escape(str(card.get("spec_version"))))
        .replace("{{GENERATED_AT}}", html_escape(str(card.get("evaluated_at") or "")))
        .replace("{{VERDICT}}", html_escape(str(card.get("verdict"))))
        .replace("{{SCORE_ROWS}}", "\n".join(rows))
        .replace("{{FINDING_ITEMS}}", finding_items)
    )


def render_markdown(card: dict[str, Any], *, kind: str = "chat") -> str:
    target = card.get("target") or {}
    lines = [
        "<!-- hos-code-grader -->",
        f"# HOS Code Grader — {card.get('verdict')}",
        "",
        f"- **Composite:** {card.get('composite')} ({card.get('letter')})",
        f"- **Verdict:** `{card.get('verdict')}`",
        f"- **Reasons:** {'; '.join(card.get('verdict_reasons') or [])}",
        f"- **Repo:** `{card.get('repo')}`",
        f"- **Target:** `{json.dumps(target, sort_keys=True)}`",
        f"- **JIRA:** {', '.join(card.get('jira_keys') or []) or 'none'}",
        f"- **SPEC:** {card.get('spec_version')}{' (strict)' if card.get('strict') else ''}",
        "",
        "## Scores",
        "",
        "| # | Score | Pts | Notes |",
        "| ---: | --- | ---: | --- |",
    ]
    for i, s in enumerate(card.get("scores") or [], start=1):
        pts = "N/A" if s.get("na") else s.get("score")
        note = (s.get("rationale") or "").replace("|", "/")
        lines.append(f"| {i} | {s.get('name') or s['id']} | {pts} | {note} |")
    lines += ["", "## Findings", ""]
    findings = card.get("findings") or []
    if not findings:
        lines.append("_None recorded._")
    else:
        for f in findings:
            lines.append(
                f"- **{f.get('severity', 'info')}**: {f.get('summary') or f.get('message') or f}"
            )
    if kind == "jira":
        lines.insert(2, f"Gate scorecard for related change ({target.get('pr') or target.get('mode')}).")
    if kind == "pr":
        lines.append("")
        lines.append("_Posted by hos-code-grader. Re-run `/hos-code-grader --write` to refresh._")
    return "\n".join(lines) + "\n"


def render_slack(card: dict[str, Any]) -> str:
    target = card.get("target") or {}
    pr = target.get("pr")
    jira = ", ".join(card.get("jira_keys") or []) or "none"
    return (
        f"*HOS Code Grader* `{card.get('verdict')}` — "
        f"composite {card.get('composite')} ({card.get('letter')})\n"
        f"PR: {pr or 'n/a'} · JIRA: {jira}\n"
        f"{'; '.join(card.get('verdict_reasons') or [])}"
    )


def render_canvas_tsx(card: dict[str, Any]) -> str:
    data = json.dumps(
        {
            "verdict": card.get("verdict"),
            "composite": card.get("composite"),
            "letter": card.get("letter"),
            "reasons": card.get("verdict_reasons") or [],
            "jira": card.get("jira_keys") or [],
            "repo": card.get("repo"),
            "scores": [
                {
                    "id": s["id"],
                    "name": s.get("name") or s["id"],
                    "group": s.get("group"),
                    "score": s.get("score"),
                    "na": bool(s.get("na")),
                    "rationale": s.get("rationale") or "",
                }
                for s in card.get("scores") or []
            ],
            "findings": card.get("findings") or [],
        },
        indent=2,
    )
    return (
        'import { Card, CardBody, CardHeader, H1, H2, Stack, Table, Text } from "cursor/canvas";\n\n'
        f"const data = {data} as const;\n\n"
        "export default function HosScorecard() {\n"
        "  const scoreRows = data.scores.map((s) => [\n"
        "    s.name,\n"
        '    s.na ? "N/A" : String(s.score),\n'
        "    s.group,\n"
        "    s.rationale,\n"
        "  ]);\n"
        "  return (\n"
        "    <Stack gap={16}>\n"
        "      <H1>HOS Code Grader</H1>\n"
        "      <Text>\n"
        '        Verdict <Text weight="semibold">{data.verdict}</Text>\n'
        "        {\" · \"}Composite {data.composite} ({data.letter})\n"
        "      </Text>\n"
        '      <Text tone="secondary">{data.reasons.join(" · ")}</Text>\n'
        "      <Card>\n"
        "        <CardHeader>Scores</CardHeader>\n"
        "        <CardBody>\n"
        "          <Table\n"
        '            headers={["Score", "Pts", "Group", "Rationale"]}\n'
        "            rows={scoreRows}\n"
        "          />\n"
        "        </CardBody>\n"
        "      </Card>\n"
        "      <H2>Findings</H2>\n"
        "      <Stack gap={8}>\n"
        "        {data.findings.length === 0 ? (\n"
        '          <Text tone="secondary">None recorded</Text>\n'
        "        ) : (\n"
        "          data.findings.map((f: any, i: number) => (\n"
        "            <Text key={i}>\n"
        '              <Text weight="semibold">{String(f.severity ?? "info")}</Text>\n'
        "              : {String(f.summary ?? f.message ?? f)}\n"
        "            </Text>\n"
        "          ))\n"
        "        )}\n"
        "      </Stack>\n"
        "    </Stack>\n"
        "  );\n"
        "}\n"
    )


def write_pdf_from_html(html: str, pdf_path: Path) -> None:
    """Best-effort PDF: try weasyprint, else write .html sibling and a text PDF."""
    pdf_path.parent.mkdir(parents=True, exist_ok=True)
    try:
        from weasyprint import HTML  # type: ignore

        HTML(string=html).write_pdf(str(pdf_path))
        return
    except Exception:
        pass
    # fallback: minimal text PDF
    text = re.sub(r"<[^>]+>", " ", html)
    text = re.sub(r"\s+", " ", text).strip()
    write_simple_pdf(text, pdf_path)
    sibling = pdf_path.with_suffix(".pdf.html")
    sibling.write_text(html, encoding="utf-8")
    print(f"note: weasyprint unavailable; wrote text PDF + HTML sibling {sibling}", file=sys.stderr)


def write_simple_pdf(text: str, path: Path) -> None:
    # Very small PDF with Helvetica, wrapped lines
    lines = []
    for para in textwrap.wrap(text, width=90)[:60]:
        safe = para.replace("\\", "\\\\").replace("(", "\\(").replace(")", "\\)")
        lines.append(safe)
    content_lines = ["BT", "/F1 10 Tf", "50 750 Td", "14 TL"]
    for i, line in enumerate(lines):
        if i == 0:
            content_lines.append(f"({line}) Tj")
        else:
            content_lines.append("T*")
            content_lines.append(f"({line}) Tj")
    content_lines.append("ET")
    stream = "\n".join(content_lines).encode("latin-1", errors="replace")

    objs: list[bytes] = []
    objs.append(b"1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj\n")
    objs.append(b"2 0 obj<< /Type /Pages /Kids [3 0 R] /Count 1 >>endobj\n")
    objs.append(
        b"3 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] "
        b"/Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>endobj\n"
    )
    objs.append(
        f"4 0 obj<< /Length {len(stream)} >>stream\n".encode("ascii")
        + stream
        + b"\nendstream endobj\n"
    )
    objs.append(b"5 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>endobj\n")

    out = bytearray(b"%PDF-1.4\n")
    offsets = [0]
    for obj in objs:
        offsets.append(len(out))
        out.extend(obj)
    xref_pos = len(out)
    out.extend(f"xref\n0 {len(objs) + 1}\n".encode("ascii"))
    out.extend(b"0000000000 65535 f \n")
    for off in offsets[1:]:
        out.extend(f"{off:010d} 00000 n \n".encode("ascii"))
    out.extend(
        f"trailer<< /Size {len(objs) + 1} /Root 1 0 R >>\nstartxref\n{xref_pos}\n%%EOF\n".encode(
            "ascii"
        )
    )
    path.write_bytes(out)


def render_all(card: dict[str, Any], args: argparse.Namespace) -> dict[str, Path]:
    written: dict[str, Path] = {}
    if getattr(args, "json", None):
        p = Path(args.json)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(json.dumps(card, indent=2), encoding="utf-8")
        written["json"] = p
    if getattr(args, "html", None) is not None:
        p = Path(args.html) if args.html else DEFAULT_OUT_DIR / "scorecard.html"
        if str(p) == "True":  # nargs='?' const handling edge
            p = DEFAULT_OUT_DIR / "scorecard.html"
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(render_html(card), encoding="utf-8")
        written["html"] = p
    if getattr(args, "pdf", None) is not None:
        p = Path(args.pdf) if args.pdf else DEFAULT_OUT_DIR / "scorecard.pdf"
        if str(p) == "True":
            p = DEFAULT_OUT_DIR / "scorecard.pdf"
        write_pdf_from_html(render_html(card), p)
        written["pdf"] = p
    if getattr(args, "canvas", None):
        p = Path(args.canvas)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(render_canvas_tsx(card), encoding="utf-8")
        written["canvas"] = p
    if getattr(args, "pr_comment", None):
        p = Path(args.pr_comment)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(render_markdown(card, kind="pr"), encoding="utf-8")
        written["pr_comment"] = p
    if getattr(args, "jira_comment", None):
        p = Path(args.jira_comment)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(render_markdown(card, kind="jira"), encoding="utf-8")
        written["jira_comment"] = p
    if getattr(args, "slack_text", None):
        p = Path(args.slack_text)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(render_slack(card) + "\n", encoding="utf-8")
        written["slack_text"] = p
    if getattr(args, "write", False):
        # Materialize default publish artifacts under hos-scorecard/
        DEFAULT_OUT_DIR.mkdir(parents=True, exist_ok=True)
        pr_p = DEFAULT_OUT_DIR / "pr-comment.md"
        jira_p = DEFAULT_OUT_DIR / "jira-comment.md"
        pr_p.write_text(render_markdown(card, kind="pr"), encoding="utf-8")
        jira_p.write_text(render_markdown(card, kind="jira"), encoding="utf-8")
        written.setdefault("pr_comment", pr_p)
        written.setdefault("jira_comment", jira_p)
    return written


def print_render_summary(written: dict[str, Path]) -> None:
    if not written:
        return
    print("artifacts:")
    for k, p in written.items():
        print(f"  {k}: {p}")


def cmd_evaluate(args: argparse.Namespace) -> int:
    inp = Path(args.input)
    if not inp.is_file():
        die(f"input not found: {inp}")
    raw = json.loads(inp.read_text(encoding="utf-8"))
    if not raw.get("scores"):
        die("input raw.json has empty scores[]; agent must grade before evaluate")
    card = finalize_scorecard(raw, strict=bool(args.strict or raw.get("strict")))
    # default json out
    if args.json is None and not any(
        [
            args.html is not None,
            args.pdf is not None,
            args.canvas,
            args.pr_comment,
            args.jira_comment,
            args.slack_text,
            args.write,
        ]
    ):
        args.json = str(DEFAULT_OUT_DIR / "scorecard.json")
    written = render_all(card, args)
    if "json" not in written and args.json:
        p = Path(args.json)
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(json.dumps(card, indent=2), encoding="utf-8")
        written["json"] = p
    elif "json" not in written:
        p = DEFAULT_OUT_DIR / "scorecard.json"
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(json.dumps(card, indent=2), encoding="utf-8")
        written["json"] = p
    print(
        f"verdict={card['verdict']} composite={card['composite']} ({card['letter']})"
    )
    print_render_summary(written)
    return 0


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(
        prog="scorecard.py",
        description="HOS Code Grader deterministic helper engine",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog=textwrap.dedent(
            """
            raw.json scores[] item schema:
              {"id": "correctness", "score": 88, "na": false,
               "rationale": "...", "evidence": ["path:line", "test:Name"]}
            Use "na": true (and score null) for non-applicable UI/JIRA scores.
            """
        ),
    )
    p.add_argument("--show-spec", action="store_true", help="Print SPEC.md")
    p.add_argument("--validate-spec", action="store_true", help="Validate SPEC.md vs embedded JSON")

    sub = p.add_subparsers(dest="command")

    common = argparse.ArgumentParser(add_help=False)
    common.add_argument("--repo", help="Repository path")
    common.add_argument("--base", default="main", help="Base branch (default: main)")
    common.add_argument("--strict", action="store_true")
    common.add_argument("--no-jira", action="store_true")
    common.add_argument("--jira", help="JIRA key or URL")
    common.add_argument("--force-ui", action="store_true", help="Force UI scores applicable")
    common.add_argument("--json", help="JSON output path")
    common.add_argument("--html", nargs="?", const="", help="HTML output path")
    common.add_argument("--pdf", nargs="?", const="", help="PDF output path")
    common.add_argument("--write", action="store_true", help="Materialize PR/JIRA comment files")

    insp = sub.add_parser("inspect", parents=[common], help="Collect diff + metadata raw.json")
    tgt = insp.add_mutually_exclusive_group()
    tgt.add_argument("--pr")
    tgt.add_argument("--branch", nargs="?", const="")
    tgt.add_argument("--uncommitted", action="store_true")
    tgt.add_argument("--staged", action="store_true")
    tgt.add_argument("--commit")
    tgt.add_argument("--range", dest="range")
    insp.set_defaults(func=cmd_inspect)

    ev = sub.add_parser("evaluate", help="Compute gate + render artifacts from graded raw.json")
    ev.add_argument("--input", required=True, help="Graded raw.json from agent")
    ev.add_argument("--strict", action="store_true")
    ev.add_argument("--json", help="Write scorecard JSON")
    ev.add_argument("--html", nargs="?", const="", help="Write HTML report")
    ev.add_argument("--pdf", nargs="?", const="", help="Write PDF report")
    ev.add_argument("--canvas", help="Write .canvas.tsx path")
    ev.add_argument("--pr-comment", help="Write PR markdown comment")
    ev.add_argument("--jira-comment", help="Write JIRA markdown comment")
    ev.add_argument("--slack-text", help="Write Slack summary text")
    ev.add_argument("--write", action="store_true", help="Write default PR/JIRA comment files")
    ev.set_defaults(func=cmd_evaluate)

    return p


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    if args.show_spec:
        return cmd_show_spec(args)
    if args.validate_spec:
        return cmd_validate_spec(args)
    if not getattr(args, "command", None):
        parser.print_help()
        return 0
    # normalize branch const ""
    if getattr(args, "branch", None) == "":
        args.branch = (
            run(["git", "rev-parse", "--abbrev-ref", "HEAD"], cwd=Path(args.repo) if args.repo else Path.cwd())
            .stdout.strip()
        )
    # normalize html/pdf const ""
    for attr in ("html", "pdf"):
        if getattr(args, attr, None) == "":
            setattr(args, attr, str(DEFAULT_OUT_DIR / f"scorecard.{attr}"))
    return args.func(args)


if __name__ == "__main__":
    raise SystemExit(main())
