---
name: hos-code-grader
description: >-
  Run the HOS Code Grading & Manual-Review Gate Scorecard for a PR, branch,
  commit, or uncommitted diff. Use when the user invokes /hos-code-grader,
  asks to grade code, publish a scorecard with --write, or produce HTML/PDF/JSON
  gate reports for HumanifyOS / HumanifyOS-UI pull requests.
---

# hos-code-grader — Code Grading & Manual-Review Gate Scorecard

## USAGE (in Cursor chat via /hos-code-grader or skill invocation):
  /hos-code-grader [target-options] [jira-options] [output-options] [gate-options]

TARGET OPTIONS (default: auto-detect existing local/branch changes + open PR if present):
  (none)                  Auto-detect uncommitted changes, current branch diff vs main,
                          and any open PR on the current branch (no PR# required)
  --pr <number|url>       Grade a specific Pull Request by number or full GitHub URL
  --branch [name]         Grade committed changes on <name> (or current branch) vs base
  --base <branch>         Base branch for comparison (default: main)
  --uncommitted           Grade uncommitted working-tree changes only (git diff HEAD + untracked)
  --staged                Grade staged index changes only (git diff --cached)
  --commit <sha>          Grade a single commit
  --range <base..head>    Grade an explicit git revision range
  --repo <path|name>      Target repository (HumanifyOS, HumanifyOS-UI, or path)
  --both-repos            Grade matching changes across HumanifyOS and HumanifyOS-UI together

JIRA OPTIONS (default: auto-detect JIRA / HOSPACK ticket from branch, PR, commits, RESULT.json):
  --jira <KEY|URL>        Explicitly grade against JIRA issue/Story (+ child Subtasks)
  --no-jira               Disable JIRA scores; evaluate Core (+ conditional UI) scores only

COMPOSABLE OUTPUT OPTIONS (combine multiple options on one line):
  (none — default)        Chat Markdown + interactive Cursor Canvas ONLY
                          (never writes to JIRA, GitHub PR, HTML, PDF, or Slack unless passed)
  --write                 Write scorecard to GitHub PR comment (if PR exists) and/or JIRA (if JIRA exists)
  --html [path]           Produce standalone 8.5x11 (US Letter) HTML scorecard report (just HTML when alone)
  --pdf [path]            Produce standalone 8.5x11 (US Letter) PDF scorecard report (just PDF when alone)
  --chat                  Include full Markdown scorecard in chat (alias: --chat-only)
  --canvas                Include interactive Cursor Canvas scorecard (alias: --canvas-only)
  --chat-canvas           Include both Chat Markdown + Cursor Canvas (useful when combining with --write/--pdf)
  --json [path]           Produce structured JSON scorecard (to file and/or stdout/chat)
  --slack <channel>       Send concise gate summary + links to Slack channel (e.g. #eng-reviews)
  --slack-thread <ts>     Reply inside a specific Slack thread timestamp (use with --slack)
  --post-pr / --no-post-pr       Fine-grained override to force or suppress GitHub PR comment
  --post-jira / --no-post-jira   Fine-grained override to force or suppress JIRA issue comment

  Examples of combining flags:
    /hos-code-grader                          -> Chat + Canvas (default)
    /hos-code-grader --html                   -> 8.5x11 HTML report only
    /hos-code-grader --pdf                    -> 8.5x11 PDF report only
    /hos-code-grader --write                  -> Write to JIRA and/or PR only
    /hos-code-grader --html --pdf             -> Both 8.5x11 HTML and 8.5x11 PDF reports
    /hos-code-grader --pdf --write            -> 8.5x11 PDF report + write to JIRA and/or PR
    /hos-code-grader --chat --canvas --write  -> Chat + Canvas + write to JIRA and/or PR

VERIFICATION & GATE OPTIONS:
  (default)               Inspect diff, test files/assertions, AC-to-test coverage, CI logs,
                          and Bugbot checks without running full local test suites
  --run-tests             Opt-in: execute targeted local test/lint commands when logs do not exist
  --strict                Raise FAST_TRACK bar to Composite >= 90 (A-) and all scores >= 85 (B+)
  --help, -h              Show this options guide and active SPEC overview without grading
  --show-spec             Print the canonical 14-score SPEC from SPEC.md
  --validate-spec         Verify SPEC.md tables and embedded scorecard-spec JSON match

SCRIPT CLI SUBCOMMANDS (deterministic helper engine):
  python3 .cursor/skills/hos-code-grader/scripts/scorecard.py --help
  python3 .cursor/skills/hos-code-grader/scripts/scorecard.py --show-spec
  python3 .cursor/skills/hos-code-grader/scripts/scorecard.py --validate-spec
  python3 .cursor/skills/hos-code-grader/scripts/scorecard.py inspect [--pr N | --branch B | --uncommitted] [--write] [--html [out.html]] [--pdf [out.pdf]]
  python3 .cursor/skills/hos-code-grader/scripts/scorecard.py evaluate --input raw.json [--json out.json] [--html out.html] [--pdf out.pdf] [--canvas out.canvas.tsx] [--pr-comment pr.md] [--jira-comment jira.md] [--slack-text slack.txt]

**Script path:** prefer `./.cursor/skills/hos-code-grader/scripts/scorecard.py` when present in the workspace; otherwise run `scripts/scorecard.py` relative to this skill directory (and pass `--repo` to the target checkout).

## Agent workflow

Copy this checklist and track it:

```
Task Progress:
- [ ] 1. Parse flags (or --help / --show-spec / --validate-spec)
- [ ] 2. Resolve repo + target diff
- [ ] 3. Resolve JIRA (unless --no-jira)
- [ ] 4. Inspect (scorecard.py inspect → raw.json)
- [ ] 5. Grade 14 scores with cited evidence (SPEC.md)
- [ ] 6. Evaluate + render (scorecard.py evaluate)
- [ ] 7. Emit outputs per flags (default: chat + canvas only)
- [ ] 8. Publish with --write only when requested
```

### 1. Meta flags (no grading)

- `--help` / `-h`: print the USAGE section above + a short SPEC overview from `SPEC.md`.
- `--show-spec`: print `SPEC.md` (or run `scorecard.py --show-spec`).
- `--validate-spec`: run `python3 .cursor/skills/hos-code-grader/scripts/scorecard.py --validate-spec` and report pass/fail.

### 2. Resolve repository

- Default: current workspace git root.
- `--repo HumanifyOS` / `HumanifyOS-UI`: resolve sibling checkout or configured path; fail clearly if missing.
- `--repo <path>`: use that path.
- `--both-repos`: inspect both repos; merge file lists; grade as one scorecard with per-repo evidence tags.

### 3. Resolve target (diff source)

Priority when multiple flags appear: `--pr` > `--range` > `--commit` > `--staged` > `--uncommitted` > `--branch` > auto-detect.

**Auto-detect (no target flag):**

1. If uncommitted changes exist → include them.
2. Else grade `$(git merge-base HEAD <base>)...HEAD` (base default `main`, fallback `master`).
3. Detect open PR for the current branch via `gh pr view --json number,url,title,body,commits` (or Origin PR tools when the remote is Origin-hosted).

**PR:** `gh pr diff <n>` + `gh pr view` / Origin `pull_request_read`. Accept full GitHub URL; extract number.

### 4. Resolve JIRA

Unless `--no-jira`:

1. Prefer `--jira KEY|URL`.
2. Else scan branch name, PR title/body, recent commits, and any `RESULT.json` for `HOSPACK-\d+` / `[A-Z][A-Z0-9]+-\d+`.
3. If found, load Story + child Subtasks (Jira MCP/API if available; otherwise record key + AC text from PR body).
4. If none found, apply Core (+ UI if needed) only and note `jira: skipped`.

### 5. Inspect (deterministic)

Run from the skill root / repo:

```bash
python3 .cursor/skills/hos-code-grader/scripts/scorecard.py inspect \
  [--pr N | --branch B | --uncommitted | --staged | --commit SHA | --range A..B] \
  [--base main] [--repo PATH] [--strict] [--no-jira] \
  [--json /tmp/hos-raw.json]
```

Capture: file list, diffstat, UI-touch boolean, suspected JIRA keys, CI/Bugbot summary hooks, test-file hits.

Default verification is **read-only** (diff, tests present, CI/Bugbot status). Use `--run-tests` only when the user passed it and logs are missing.

### 6. Grade (LLM + evidence)

Read [SPEC.md](SPEC.md). Score every **applicable** id 0–100 with:

- numeric score
- 1–3 sentence rationale
- evidence citations (`path:line`, test name, check name, AC id)

Mark UI scores N/A when UI group inactive. Mark JIRA scores N/A when `--no-jira` or no ticket.

Do **not** invent green CI — say “not checked” if unavailable.

Write a `raw.json` object matching the evaluate schema (see script `--help`), then:

```bash
python3 .cursor/skills/hos-code-grader/scripts/scorecard.py evaluate \
  --input /tmp/hos-raw.json \
  [--strict] \
  [--json out.json] \
  [--html out.html] \
  [--pdf out.pdf] \
  [--canvas /Users/<user>/.cursor/projects/<workspace>/canvases/hos-scorecard.canvas.tsx] \
  [--pr-comment /tmp/hos-pr.md] \
  [--jira-comment /tmp/hos-jira.md] \
  [--slack-text /tmp/hos-slack.txt]
```

### 7. Output selection

| Flags | Behavior |
| --- | --- |
| (none) | Chat Markdown summary + Cursor Canvas. **No** PR/JIRA/HTML/PDF/Slack writes |
| `--chat` / `--canvas` / `--chat-canvas` | Explicit chat and/or canvas (combine with publish/report flags) |
| `--html` / `--pdf` / `--json` | Write report files (default paths under `./hos-scorecard/` if omitted) |
| `--write` | Post PR comment and/or JIRA comment when targets exist |
| `--post-pr` / `--no-post-pr` | Force/suppress GitHub PR comment |
| `--post-jira` / `--no-post-jira` | Force/suppress JIRA comment |
| `--slack` | Post gate summary to Slack when Slack tooling is available |

When only `--html` or only `--pdf` is set, skip chat+canvas unless `--chat`, `--canvas`, or `--chat-canvas` is also set.

**Canvas path:** write `.canvas.tsx` under the workspace `canvases/` directory; follow the canvas skill (`import` only from `cursor/canvas`). Prefer the file produced by `evaluate --canvas`.

### 8. Publishing (`--write`)

Only when `--write` (or forced `--post-pr` / `--post-jira`):

1. PR: `gh pr comment <n> --body-file <pr.md>` (or Origin review/comment tools). Upsert-style: if a prior `<!-- hos-code-grader -->` comment exists, update/replace when the API allows; otherwise post a new one.
2. JIRA: add comment from `jira.md` via available Jira connector; if unavailable, give the user the markdown to paste and do not pretend it posted.
3. Never publish on default (chat+canvas) runs.

### 9. Gate verdict language

Use exactly one of: `FAST_TRACK`, `MANUAL_REVIEW`, `BLOCK` — computed by `evaluate` from SPEC thresholds (`--strict` raises the bar).

## Additional resources

- Canonical rubric: [SPEC.md](SPEC.md)
- Helper engine: [scripts/scorecard.py](scripts/scorecard.py)
- Report chrome: [templates/](templates/)
