# CLAUDE.md: huginn

Context for working on this repo.

## What this is

A single weekly pipeline, not a multi-agent system: fetch security news and
CVEs for the past 7 days, draft a digest with DeepSeek, revise it against a
style checklist, generate a cover image, optionally propose a bounded set of
blog admin actions, and open a pull request against the separate
[MALTOisHERE/blog](https://github.com/MALTOisHERE/blog) repo (Hugo site at
blog.malto.icu). Runs on a GitHub Actions weekly cron, no orchestrator, no
agent framework in the LangChain/CrewAI sense (see "Why Go, why no
framework" for what that means now that one step does let the model decide
something at runtime). A pentest-agents project is a separate, later,
separate repo; nothing of that scope belongs here.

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
│   ├── blogadmin/                # safelisted taxonomy/metadata/config actions, off by default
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
LLM draft call → one LLM revise call → cover image → optional admin pass →
format → PR). A framework would add dependency weight with nothing real to
orchestrate: the sequence of steps never branches at runtime. This was
revisited deliberately more than once (model/provider swap, image
generation, eventual multi-platform publishing, and the admin actions
below) and the answer stayed no framework: those needs are met by narrow
interfaces instead - `llm.Provider` (`internal/llm`) so swapping
models/providers is a new implementation, not a pipeline change, and
`publish.Renderer` (`internal/publish`) so a future destination (LinkedIn,
say) is a new `Renderer` implementation alongside `BlogRenderer`, not a
rewrite.

`internal/blogadmin` is the one place the model actually does decide
something at runtime (whether to propose a taxonomy/metadata/config
change), so it's worth being explicit about why that still isn't "add an
agent framework": it's one single-shot call (propose, don't loop), against
a fixed, safelisted action set (`Action.Type` has exactly four cases, see
`blogadmin.Execute`), with every action re-validated in Go before it
touches a file. There's no dynamic tool discovery and no multi-turn
back-and-forth with the model to orchestrate, so the narrow-interface
pattern still fits; a framework would still be solving a problem this
doesn't have. Revisit that if this ever needs the model to decide across
multiple turns, or to pick from a tool set that isn't fixed at write-time.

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

## Admin actions (internal/blogadmin)

Off by default: gated behind `ADMIN_ACTIONS_ENABLED` (a repo Variable, not
a secret), read in `main.go`. Unset or anything other than `"true"` means
the step doesn't run at all, zero behavior change, zero added cost.

When it is on, `main.go` asks the model (one extra `llm.Provider.Complete`
call, same provider as the digest) whether any admin action is warranted
this week, alongside the digest post. "Full control of the blog repo" is
handled as a safelist, not open file access, on purpose: the pipeline
reads untrusted public content (RSS feeds, NVD CVE descriptions) every
run, and that content is now feeding a model that can write files, not
just generate text for a human to read. A prompt-injected article trying
to talk the model into an action can, at worst, get a `blogadmin.Action`
proposed; `blogadmin.Validate` still has to accept it, and there is no
`Action.Type` for anything outside the four cases in `blogadmin.Execute`
(`set_post_categories`, `rename_category`, `update_post_metadata`,
`update_site_param`). There is no action type for editing workflows, repo
settings, collaborators, or arbitrary files, and there won't be one added
casually: widening this safelist is a security-relevant change, not a
routine feature add.

Same PR gate as everything else: actions land as file edits in the same
blog checkout as the digest post, so they ride in the same PR instead of
pushing anywhere directly. The PR body includes a plain log of what ran
(or what got rejected by `Validate` and why), via `admin-actions.txt`,
specifically so a human reviewing the PR sees the admin actions, not just
the post, before merging. Don't make this quieter; the review is the
actual safety net here, same as the digest post.

`update_site_param`'s key safelist
(`sidebar.subtitle`, `sidebar.emoji`, `footer.customText` as of this
writing) is checked against the blog's real `params.toml` structure, not
guessed; if the blog's config changes shape, update the safelist to match,
don't assume the old keys still apply.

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
- [x] Admin actions (blogadmin): taxonomy/metadata/config safelist, off by
      default via ADMIN_ACTIONS_ENABLED, still PR-gated
- [x] Unit tests for dedupe, selection, ledger, digest, deepseek, imagegen,
      publish, blogadmin
- [ ] First real run with real DEEPSEEK_API_KEY/FAL_KEY secrets configured
      (code is tested against mocks only; real DeepSeek/fal.ai calls so far
      both failed on insufficient balance, not a code problem, pending a
      top-up)
- [ ] First real run with ADMIN_ACTIONS_ENABLED=true (also untested against
      a live model; the safelist/Validate logic has unit tests but no run
      has actually exercised the model proposing a real action yet)
- [ ] LinkedIn as a second `publish.Renderer` (interface is ready; no
      implementation yet, not even a stub)
- [ ] Reddit r/netsec as a source (dropped from v1: RSS endpoint redirects
      to a login wall for unauthenticated/scripted requests; would need
      proper API auth)
