# CLAUDE.md: huginn

Context for working on this repo.

## What this is

A single weekly pipeline, not a multi-agent system: fetch security news and
CVEs for the past 7 days, draft a digest with DeepSeek, revise it against a
style checklist, generate a cover image, and open a pull request against the
separate [MALTOisHERE/blog](https://github.com/MALTOisHERE/blog) repo (Hugo
site at blog.malto.icu). Runs on a GitHub Actions weekly cron, no
orchestrator, no agent framework. A pentest-agents project is a separate,
later, separate repo; nothing of that scope belongs here.

## Layout

```
huginn/
├── main.go                      # orchestrates the run, the only entrypoint
├── feeds.yaml                   # sources, CVE thresholds, fetch window
├── data/seen.json                # ledger of already-published story IDs
├── internal/
│   ├── fetch/                   # RSS + NVD CVE fetching, full-text extraction, cleanup
│   ├── dedupe/                  # near-dup collapsing, per-kind ranking/capping
│   ├── ledger/                  # tracks what's already been published
│   ├── llm/                     # Provider interface; llm/deepseek is the implementation
│   ├── digest/                  # draft + critique/revise against the llm.Provider
│   ├── imagegen/                # AI cover image (fal.ai), best-effort
│   └── publish/                 # Content/Renderer model; BlogRenderer -> Hugo page bundle
└── .github/workflows/
    └── weekly-digest.yml        # the only trigger; also opens the PR via gh
```

`data/seen.json` is committed back to this repo's own `main` by the workflow,
not the blog repo. It's the only thing standing between this being safely
stateless week-to-week and the same CVE or article showing up in two
different posts. Don't remove it in the name of statelessness; that was the
whole reason it was added.

`main.go` doesn't touch git or GitHub. It writes (or doesn't write, if the
week was too thin) a file into a checked-out copy of the blog repo; the
workflow's last step handles the branch, commit, push and `gh pr create`.
Keep that split: credentials for the separate blog repo belong in the
workflow, not in the Go binary.

## Why Go, why no framework

Go: mainly ecosystem fit for this exact job (`gofeed`, `go-readability`) and
a single static binary that needs no venv in CI. Performance was never the
reason. There's no LLM/image-gen SDK dependency at all: DeepSeek has no
official Go SDK and fal.ai's image API is a handful of JSON fields, so
`internal/llm/deepseek` and `internal/imagegen` are plain `net/http`, not a
vendored client.

No agent framework (LangChain/CrewAI/Agent SDK loops/Eino/Genkit/etc.): the
pipeline is a fixed sequence known at write-time (fetch → dedupe/rank → one
LLM draft call → one LLM revise call → cover image → format → PR). Nothing
in it decides what to do next at runtime or calls tools dynamically, so a
framework would add dependency weight with nothing to orchestrate. The one
piece of conditional logic (if the week looks thin on CVEs, retry NVD with a
lower severity floor before giving up) is plain code, not an agentic loop.
This was revisited deliberately (model/provider swap, image generation,
eventual multi-platform publishing) and the answer was still no framework:
those needs are met by two narrow interfaces instead -
`llm.Provider` (`internal/llm`) so swapping models/providers is a new
implementation, not a pipeline change, and `publish.Renderer`
(`internal/publish`) so a future destination (LinkedIn, say) is a new
`Renderer` implementation alongside `BlogRenderer`, not a rewrite. Revisit
the no-framework decision again only if a step actually needs the model to
decide what to fetch or do next at runtime; swapping what serves a fixed
step isn't that.

## Quality bar for the digest

"Solid, not childish" is the standing instruction for post content:

- Full article text is fetched, not just RSS titles/snippets, so the model
  has real material.
- CVEs are ranked by CVSS score, articles by extracted text length, each
  pool capped separately (`internal/dedupe.Select`) before going to the
  model. Don't let the two kinds compete on raw text length; CVE write-ups
  are short but still outrank filler articles.
- The revise pass exists specifically to kill vague filler and demand
  specifics (CVE IDs, CVSS scores, affected versions, patch status). Don't
  cut it to save a fraction of a cent; the cost difference is negligible
  against the $5/month budget.
- No em-dashes anywhere in generated content or in anything committed to
  this repo (commit messages included).
- DeepSeek's thinking mode is left on deliberately (the request simply
  omits the `thinking`/`reasoning_effort` fields, which defaults to
  enabled). Don't add code to disable it; that traded quality for a cost
  saving that isn't needed at this budget.
- Article full text goes through `internal/fetch.cleanArticleText` before it
  ever reaches the model: known boilerplate lines (newsletter/cookie/social
  nags) are stripped and blank-line runs collapsed, so fewer wasted tokens
  go in per item. It's a substring denylist, deliberately conservative
  (no length-based heuristics that could eat real short sentences); extend
  the list if a new boilerplate pattern shows up in a real fetch.

## Safety / scope

- Read-only against the internet: RSS feeds and the public NVD API. No
  scanning, no intrusive anything, nothing here touches a target.
- Never pushes directly to `MALTOisHERE/blog`'s `master`. Always a PR, always
  human-reviewed before merge.
- Secrets (`DEEPSEEK_API_KEY`, `FAL_KEY`, `BLOG_REPO_PAT`) live only in this
  repo's Actions secrets, never in code, `feeds.yaml`, or logs. `FAL_KEY` is
  optional: if unset, `generateCoverImage` in `main.go` skips the AI image
  and falls back to the free code-drawn banner, it never fails the run.
  `BLOG_REPO_PAT` must stay scoped to just the blog repo (Contents + Pull
  requests, read/write). Don't widen it.
- Budget ceiling is $5/month total LLM + image spend. Current design is
  well under that: deepseek-v4-pro at peak pricing plus a weekly fal.ai
  cover image comes to a fraction of a dollar a month. If a change would
  push real spend meaningfully past $5, flag it before merging, not after.

## Commands

```bash
go build ./...
go vet ./...
go test ./...
gofmt -l .                                  # should print nothing
go run . -feeds feeds.yaml -blog-path ./blog-checkout
```

`go test ./...` covers dedupe, selection and the ledger with pure unit
tests, no network needed. It will not catch everything though: two real
bugs (NVD timestamps with no timezone suffix silently failing to parse, and
reading the wrong entry out of a CVSS metric array) were only caught by
running against live feeds. When touching `internal/fetch`, run it against
real data at least once, don't trust tests alone there.

A quick check for em-dashes before committing, since bash's `grep $'\u2014'`
can give a false negative on this setup:

```bash
python -c "
import pathlib
for p in pathlib.Path('.').rglob('*'):
    if p.is_file() and p.suffix in ('.go', '.md', '.yaml', '.yml') and '.git' not in p.parts:
        text = p.read_text(encoding='utf-8', errors='ignore')
        if '\u2014' in text:
            print(p)
"
```

## Status

- [x] Fetch: RSS (4 feeds) + NVD CVEs, full-text extraction + cleanup, thin-week widen
- [x] Dedupe + per-kind ranking/capping
- [x] Ledger: cross-week dedup so no story appears in two posts
- [x] Digest: draft + critique/revise against style checklist, via llm.Provider
- [x] Provider swap: Anthropic Claude -> DeepSeek (deepseek-v4-pro, thinking on)
- [x] AI cover image (fal.ai FLUX schnell), falls back to the code-drawn banner
- [x] Publish: Content/Renderer model, BlogRenderer -> Hugo frontmatter formatting
- [x] Weekly Actions workflow, PR-only publish, skip-if-thin, run summary
- [x] Unit tests for dedupe, selection, ledger, digest, deepseek, imagegen, publish
- [ ] First real run with real DEEPSEEK_API_KEY/FAL_KEY secrets configured
      (code is tested against mocks only; no real DeepSeek or fal.ai call has
      been made yet)
- [ ] LinkedIn as a second `publish.Renderer` (interface is ready; no
      implementation yet, not even a stub)
- [ ] Reddit r/netsec as a source (dropped from v1: RSS endpoint redirects
      to a login wall for unauthenticated/scripted requests; would need
      proper API auth)
