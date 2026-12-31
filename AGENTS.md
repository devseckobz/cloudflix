# Cloudflix — agent instructions

Self-hosted movie downloader. Go backend (`cmd/cloudflix`, `internal/`) with an
embedded Svelte 5 SPA (`frontend/` → `static/dist`). Linux-only at runtime;
development happens on Windows. Use Docker Desktop with Linux containers for
testing so test dependencies stay out of the host and WSL Debian.

## "commit it" means commit, push and release

When the owner says "commit it" or "commit and push", build and test locally,
commit the verified changes, push to `origin main` and publish the GitHub
release with all five verified assets to `devseckobz/cloudflix`. The request
authorizes all three steps without a separate publication prompt. A push
alone does not publish a release. For ordinary development or dry runs,
leave GitHub unchanged.

1. Check that local main matches origin/main and inspect existing tags. Bump
   exactly one patch version in both the `TAG="vX.Y.Z"` assignment and the
   dispatch input example in `.github/workflows/release.yml`. Always bump,
   even for docs-only commits. Never reuse a tag or bump twice for one release.
   The workflow literal is the sole release version. Leave package.json alone.
2. Review the diff, ensure `static/dist/.gitkeep` exists and stage the intended
   changes. Run `./scripts/release.ps1 -CommitMessage 'Release vX.Y.Z ...'`
   from PowerShell 7.4+ on Windows. Use the existing GitHub CLI login for
   github.com. The command checks access, builds the staged Git tree locally,
   runs the full Docker gates and packages the release. It commits only after
   those gates pass, pushes the exact tested commit, and publishes a draft
   only after all five uploaded assets match their local SHA-256 digests.
3. Report the tag, commit hash and release link after success. Stop there.
   Never poll GitHub Actions. Standard CI remains independent. The GitHub
   release workflow is a manual fallback only. Never dispatch it alongside
   the local publisher.

If a build fails before committing, fix it and reuse the staged version.
If a push or upload fails after committing, preserve the verified files in
`tmp/releases/` and use `./scripts/release.ps1 -Resume` on that same commit.
Never overwrite existing assets or silently advance a second version. Report
a partial publication precisely. Check GitHub Actions only when the owner
reports a particular failed release and only that run.

For a local rehearsal, `./scripts/build-release.ps1` builds the staged tree,
runs the gates, verifies both archives and smoke-tests the extracted binary.
It never commits, pushes or uploads. Run `./scripts/release.ps1` without
arguments for a read-only GitHub CLI permission check.

## Pre-commit gates

All must pass before committing. Use Docker for testing, including Go, Node,
media integration, race tests and installer fixtures. Install missing packages
in `scripts/test.Dockerfile`, never in the user's WSL distro. Run from the repo
root. Rebuild after edits so the image contains the current working tree.

```powershell
docker build -f scripts/test.Dockerfile -t cloudflix-test .
if ($LASTEXITCODE -eq 0) { docker run --rm cloudflix-test }
```

`scripts/test-container.sh` runs the frontend check (0 errors and 0 warnings),
tests (never shrink the suite, currently 145) and build, Go build, vet, uncached tests and
race tests, Bash syntax checks and the non-root updater rollback fixture.
The image builds the pinned release media tools so payload tests can run.
Use `docker run --rm cloudflix-test go test ./cmd/cloudflix -run TestName -count 1`
for a focused check. Keep the full gates before committing. Run browser checks
on the Windows host against the built bundle as described below.

## Repo conventions that bite

- **`static/dist/.gitkeep` must exist.** Vite's `emptyOutDir: true` deletes it on
  every build, so it shows as deleted after `npm run build`. Restore it before
  staging, or the embed target loses its placeholder.
- **`core.autocrlf=true` is set**, so `git status` flags many untouched Go files
  as modified (`i/lf w/crlf`). These are line-ending artifacts, not edits. Verify
  real content with `git diff --stat --ignore-cr-at-eol`, and never commit a
  whole-tree CRLF rewrite — it destroys `git blame`.
- **Do not modify existing `*_test.go` files** unless the assertion is genuinely
  about something you replaced. If you must, say exactly which assertion and why
  in the commit message. Adding new test files is fine.
- `tmp/` is gitignored scratch space (QA harnesses, generated media, benchmarks) —
  never treat its contents as shipped, and never reference it from production
  code. `docs/` **is** committed; put durable notes there.
- `internal/mediatools/payload/*` is gitignored except `README.txt` — the FFmpeg
  binaries are build artifacts injected by CI, not source.
- Match the existing Go style: compact, short names, minimal whitespace.
  Frontend: Svelte 5 runes only, no semicolons, single quotes, 1-space indent in
  `App.svelte`.

## Verification expectations

- **Never report a number you did not measure.** Performance claims need the
  command that produced them.
- Visual claims need real evidence: browser geometry numbers or screenshots of
  the real built bundle, not reasoning about the CSS.
- When a fix is said to resolve a defect, demonstrate the defect is gone at the
  boundary conditions (e.g. narrowest and widest viewport), not just the happy path.
- Report honest gaps. An unmeasured risk stated plainly is more useful than a
  confident guess.

### Browser checks: one script file per task, not per step

`ego-browser` is available on the Windows host (`ego-browser --version`). Use it
when a claim needs real browser evidence, and follow its `ego-browser skill`
guide. One rule matters most for keeping the working tree clean:

**Reuse ONE task space and ONE script file per browser task, and delete both when done.**

`taskSpace(name)` **creates** a space when the name is new — it does not look one
up. Calling it with a slightly different name per step (`"dropdown bug"`, then
`"dropdown live"`) opens a separate browser window each time and leaves them
all running. Call it once with one stable name (`"cloudflix-ui"`), reuse the
numeric id it prints, and end it.

**Always close the space in the last script of the reply:**

```js
const task = await taskSpace(<id>); // the id printed earlier in this reply
await task.finish({ keep: [] });    // close it and every tab in it
```

Closing individual Pages is not enough — `page.close()` can leave the space
itself alive, so the window stays in the spaces list. `finish({ keep: [] })` is
the only call that ends the space. `keep` is a rare exception for a Page the
user asked to keep. Verify with `taskSpace(<id>)` afterwards: it must fail with
"task space not found".

Do not write `round-01.mjs`, `round-02.mjs`, `round-03.mjs`… The guide suggests
a new file per round to avoid replaying old steps, and taking that literally
left **34 throwaway scripts and 10 screenshots (1.9 MB)** behind in a single
session for one cloudflix page check. Prefer, in order:

1. **`-e` with a one-liner** for a single measurement — no file at all:
   `ego-browser nodejs -e "await import('file:///C:/Users/<name>/ego/<task>/t.mjs')"`
   only when a file is genuinely needed.
2. **One `t.mjs`** rewritten with `write` for each new round of the same task,
   in one task directory named for the goal (`C:/Users/<name>/ego/<task>/`).
3. **Screenshots into that same task directory**, and only when the visual
   result is the deliverable. Do not screenshot what a geometry number already
   proves.

Delete the task directory when the check is finished. On Windows write files
with the `write` tool, never `Set-Content`/`>` (PowerShell 5.1 writes ANSI or
UTF-16 and corrupts non-ASCII), and never pipe a script through `Get-Content`.

Indent scripts with **exactly one space**, matching `App.svelte`: no tabs, no
two-space or four-space blocks. The same applies to any scratch shell or Go
file written under `tmp/`.

## Context discipline — keep requests under the payload limit

A long session can hit HTTP 413 `Request Entity Too Large` from the model API.
The error body is the OpenAI-compatible nested form
`{"error":{"code":"413","message":"Request Entity Too Large"}}`, which looks
nothing like this repo's own `{"error":"..."}` shape — so do not go hunting in
`cmd/cloudflix` for it.

Measured on a real 8.9 MB / 5,155-line Cloudflix session:

| Contributor | Share of bytes |
|---|---|
| assistant messages (740 msgs, median 3.8 KB, max 96 KB) | **54 %** |
| tool results (884 calls, avg 2.6 KB) | 25 % |
| user messages | 2 % |

The agent's own prose is the single largest term, so the fix is behavioural:

- **Keep prose tight.** No restating the plan, no re-explaining a fix in three
  places, no long recap of what a command already showed. Say the result once.
- **Never paste large file contents.** Quote the few relevant lines and cite
  `path:line`. A `read` of a 700-line file costs more than the fix does.
- **Bound command output.** Prefer `Select-Object -Last N`, `tail`, `head`,
  `Select-String` over dumping whole logs and directory listings.
- **Do not re-run a passing gate to "confirm".** Each full suite run is
  thousands of tokens of output. Run it when it can fail, not to feel safe.
- If a session is already large, say so rather than loading more bulk into it.

The 413 is a request-size ceiling, not a context-length one: the whole
conversation is resent every turn, so cost compounds with each reply.

## Task tracking

- Update the todo list to its final truthful state **before** delivering the
  answer, not after. The tracker must never disagree with what was delivered.
- If a teammate dies mid-task and you finish their work, close their shared task
  at the moment you verify it, so nothing is left looking still in progress.

## Release pipeline notes

- The Docker media stage caches static FFmpeg/x264 and the corresponding
  sources. Local and manual releases use the same Linux amd64 package script.
  Keep installer, updater and release targets in sync.
- `scripts/build-media-tools.sh` downloads pinned upstream sources and verifies
  SHA-256. `ffmpeg.org` intermittently resets TLS (curl exit 35); the fetch
  already retries all error classes and falls back to `www.ffmpeg.org`. If a
  release fails there, check whether a new mirror is needed rather than assuming
  the code broke.
- The web updater installed on VPS targets `/var/lib/cloudflix/update.request`
  and a root-owned `systemd.path` unit. CI greps for those exact strings; do not
  rename them.
