# HOS Code Grader — Canonical 14-Score SPEC

**Version:** 1.0.0  
**Scale:** each score is an integer **0–100**  
**Unit:** Manual-review gate scorecard for HumanifyOS / HumanifyOS-UI (and sibling repos)

## Applicability

| Group | Scores | When applied |
| --- | --- | --- |
| **Core** | 1–8 | Always |
| **UI** | 9–11 | When the diff touches UI/frontend surfaces, `--repo HumanifyOS-UI`, or `--both-repos` |
| **JIRA** | 12–14 | When a JIRA / HOSPACK ticket is resolved (default). Disabled with `--no-jira` |

Scores marked N/A are excluded from the composite (they do not count as 0).

## Scores

### Core

| # | id | Name | What it measures |
| ---: | --- | --- | --- |
| 1 | `correctness` | Correctness | Logic matches intent; edge cases; no clear regressions in the diff |
| 2 | `security` | Security | AuthZ/AuthN, injection, secrets, unsafe deserialization, SSRF, XSS |
| 3 | `reliability` | Reliability | Error handling, retries/timeouts, idempotency, failure modes |
| 4 | `maintainability` | Maintainability | Clarity, cohesion, naming, avoidable complexity, dead code |
| 5 | `test_quality` | Test quality | Assertions exist for changed behavior; meaningful coverage of risk |
| 6 | `observability` | Observability | Logs/metrics/traces for new failure paths; actionable diagnostics |
| 7 | `performance` | Performance | Hot-path cost, N+1, unbounded work, obvious resource leaks |
| 8 | `diff_hygiene` | Diff hygiene | Scope control, no unrelated churn, commit/PR clarity |

### UI (conditional)

| # | id | Name | What it measures |
| ---: | --- | --- | --- |
| 9 | `accessibility` | Accessibility | Labels, focus, keyboard, contrast, semantic structure |
| 10 | `ui_consistency` | UI consistency | Design-system / existing patterns; no one-off styling debt |
| 11 | `frontend_tests` | Frontend tests | Component/integration/e2e coverage for UI behavior changes |

### JIRA (when enabled)

| # | id | Name | What it measures |
| ---: | --- | --- | --- |
| 12 | `ac_coverage` | AC coverage | Acceptance criteria mapped to code + tests (or explicit gaps) |
| 13 | `story_alignment` | Story alignment | Implementation matches Story scope; no silent scope cut / creep |
| 14 | `subtask_traceability` | Subtask traceability | Child Subtasks addressed or explicitly deferred with rationale |

## Composite

```
composite = round(average of applicable numeric scores)
```

Equal weights. N/A scores are omitted.

## Letter bands

| Band | Composite |
| --- | ---: |
| A | 93–100 |
| A- | 90–92 |
| B+ | 87–89 |
| B | 83–86 |
| B- | 80–82 |
| C+ | 77–79 |
| C | 73–76 |
| C- | 70–72 |
| D | 60–69 |
| F | 0–59 |

## Gates

### Default FAST_TRACK

All must hold:

1. `composite >= 85`
2. Every applicable score `>= 80`
3. No **blocker** findings (security Critical/High unresolved, or correctness blockers)
4. Required checks (CI / Bugbot when present) are green or explicitly waived with rationale

### `--strict` FAST_TRACK

1. `composite >= 90` (A-)
2. Every applicable score `>= 85` (B+)
3. Same blocker and checks rules as default

### MANUAL_REVIEW

Anything that fails FAST_TRACK but has no hard **BLOCK**.

### BLOCK

Any of:

- `security < 50` or unresolved Critical security finding
- `correctness < 50` with a demonstrated break
- Required CI red with no waiver

## Evidence rules

Every score **must** cite evidence: file path + line (or range), CI check URL/name, test name, or JIRA AC id.  
A score without evidence is invalid — treat as unscored and re-evaluate.

## Embedded machine SPEC

```json
{
  "version": "1.0.0",
  "scale": { "min": 0, "max": 100 },
  "scores": [
    {"id": "correctness", "name": "Correctness", "group": "core", "index": 1},
    {"id": "security", "name": "Security", "group": "core", "index": 2},
    {"id": "reliability", "name": "Reliability", "group": "core", "index": 3},
    {"id": "maintainability", "name": "Maintainability", "group": "core", "index": 4},
    {"id": "test_quality", "name": "Test quality", "group": "core", "index": 5},
    {"id": "observability", "name": "Observability", "group": "core", "index": 6},
    {"id": "performance", "name": "Performance", "group": "core", "index": 7},
    {"id": "diff_hygiene", "name": "Diff hygiene", "group": "core", "index": 8},
    {"id": "accessibility", "name": "Accessibility", "group": "ui", "index": 9},
    {"id": "ui_consistency", "name": "UI consistency", "group": "ui", "index": 10},
    {"id": "frontend_tests", "name": "Frontend tests", "group": "ui", "index": 11},
    {"id": "ac_coverage", "name": "AC coverage", "group": "jira", "index": 12},
    {"id": "story_alignment", "name": "Story alignment", "group": "jira", "index": 13},
    {"id": "subtask_traceability", "name": "Subtask traceability", "group": "jira", "index": 14}
  ],
  "gates": {
    "default": {"composite_min": 85, "score_min": 80},
    "strict": {"composite_min": 90, "score_min": 85},
    "block": {"security_min": 50, "correctness_min": 50}
  },
  "ui_path_globs": [
    "**/*.{tsx,ts,jsx,js,css,scss,sass,less,vue,svelte}",
    "**/components/**",
    "**/pages/**",
    "**/app/**",
    "**/ui/**",
    "**/frontend/**",
    "**/web/**"
  ]
}
```
