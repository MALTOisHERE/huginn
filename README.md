# huginn

A weekly security news digest, generated and opened as a pull request against
[blog.malto.icu](https://blog.malto.icu)'s repo.

## What it does

Every Sunday at 18:00 UTC, a GitHub Actions workflow:

1. Fetches the past 7 days from a handful of RSS feeds (The Hacker News,
   BleepingComputer, Krebs on Security, Dark Reading) plus high/critical
   severity CVEs from the NVD API, pulling full article text where possible.
2. Dedupes near-identical stories, drops anything already published in a
   previous week (tracked in `data/seen.json`, this repo's own ledger, so the
   same story never appears in two different posts), and ranks what's left:
   CVEs by CVSS score, articles by how substantive they are.
3. If the week looks thin, widens the CVE search before giving up.
4. Drafts the digest with Claude, then runs a second pass that checks the
   draft against a style checklist (no filler, no em-dashes, specifics over
   generalities, no meta-commentary about the model's own drafting process)
   and rewrites anything that fails it.
5. Generates a free, deterministic code-drawn cover banner: a per-post
   background color, the site logo bleeding off the right edge, and the
   title auto-sized to fit two lines without truncating real content.
6. Formats the result as a Hugo page bundle and opens a pull request against
   [MALTOisHERE/blog](https://github.com/MALTOisHERE/blog) for manual review.
   It never pushes directly to that repo's `master`, and if there's nothing
   new and substantive that week, it skips opening a PR entirely.
7. Writes a short summary of the run (items fetched, whether it widened,
   whether a post went out) to the Actions run page.

## Local development

```bash
go build ./...
go test ./...
go run . -feeds feeds.yaml -blog-path ./blog-checkout
```

Requires `ANTHROPIC_API_KEY` in your environment (see `.env.example`) to run
the digest/revise steps; fetching and dedupe work without it.

## Configuration

Sources, CVE thresholds and the fetch window live in `feeds.yaml`, no code
changes needed to add or remove a feed.

## Secrets (Actions)

- `ANTHROPIC_API_KEY`
- `BLOG_REPO_PAT`: a fine-grained GitHub PAT scoped only to
  `MALTOisHERE/blog`, with Contents and Pull requests set to Read and write.

## License

This project is licensed under the MIT License, see the [LICENSE](LICENSE)
file for details.
