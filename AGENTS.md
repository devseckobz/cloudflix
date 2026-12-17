# Cloudflix — agent instructions

Self-hosted movie downloader. Go backend (`cmd/cloudflix`, `internal/`) with an
embedded Svelte 5 SPA (`frontend/` → `static/dist`). Linux-only at runtime;
development happens on Windows. Use Docker Desktop with Linux containers for
testing so test dependencies stay out of the host and WSL Debian.

## "commit it" means: bump the version, commit, and push

When the user says "commit it" (or "commit and push"), do **exactly these
three** steps and then stop:

1. **Bump the release version** in `.github/workflows/release.yml`:
   - `TAG="vX.Y.Z"` inside the "Choose release version" step.
   - The `tag:` input `description:` example string in the same file.
   - That literal is the project's only source of truth for the version. There
     is no `VERSION` file and `frontend/package.json`'s version is **not** used
     for releases — do not "helpfully" bump it instead.
2. **Run the gates** (see below) and require them green.
3. **Push** to `origin main`. Report the tag and commit hash, and stop.

**Do not watch, poll or verify the GitHub run.** The build and publish jobs
belong to GitHub, not to this session. Once the push succeeds, the job is
GitHub's to run; polling it burns minutes and thousands of tokens per release
while adding nothing the user cannot see in their browser. Local gates are our
responsibility and must be green *before* the push; what happens on the runner
afterwards is not.

### The trap this rule exists to prevent

`release.yml` triggers on every push to `main` and computes `TAG` from that
hardcoded literal. If the literal still names a version that already has a
GitHub release, the job sets `ALREADY_RELEASED=true` and **skips every build and
publish step while reporting success**. The push lands, nothing ships, and the
green checkmark is misleading.

This has happened twice. A push to `main` is only a release if the literal was
bumped in that same push — which is exactly why the bump is unconditional.

### Always bump. There is no exception.

**"Commit it" always bumps the version**, including docs-only, comment-only or
one-line changes. The user stated this explicitly after a docs-only commit was
pushed without a bump, and repeated it: *"always bump the version when we
'commit it'"*.

So: every "commit it" bumps `TAG` in `release.yml`, runs the gates, commits and
pushes. Do not reason about whether a change is "worth" a release — that
judgement is not ours to make.

Bumping `TAG` is what makes the release real: if the literal matches an
already-published version, every build and publish step skips while the run
reports success. That is precisely why the bump is unconditional — it removes
the "did we remember to bump?" question rather than leaving it to be judged.

The only things to still avoid: **never bump by two versions in one commit**,
and never reuse a tag that already exists.

### Confirming the release landed (not the same as watching CI)

Polling the run is still forbidden. But the silent-skip trap above means a green
checkmark is **not** proof that anything shipped, so one cheap call after the
push is worth it — it reads the release, never the run:

```
GET https://api.github.com/repos/devseckobz/cloudflix/releases/tags/<tag>
```

- **200** with the five assets = shipped.
- **404** = not shipped *yet*, or a silent skip. Immediately after the push a
  404 is normal: `media-tools` compiles FFmpeg and x264 from source, so the
  release does not exist for several minutes. Do not loop, sleep or retry-poll
  on it — a 404 seconds after the push proves nothing.
- Only treat it as a real failure when the user reports the release broken, or
  when checking at least ~20 minutes after the push, and then read that one run.

### If a release is ever reported as broken

The user watches GitHub themselves; the agent does not poll it. Only look at a
run when the user says a specific release failed, and then read that one run —
not the whole list.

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
tests (never shrink the suite, currently 123) and build, Go build, vet, uncached tests and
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

- `release.yml` builds static FFmpeg/x264 per architecture in the `media-tools`
  matrix job, then publishes. Both architectures must succeed or nothing ships.
- `scripts/build-media-tools.sh` downloads pinned upstream sources and verifies
  SHA-256. `ffmpeg.org` intermittently resets TLS (curl exit 35); the fetch
  already retries all error classes and falls back to `www.ffmpeg.org`. If a
  release fails there, check whether a new mirror is needed rather than assuming
  the code broke.
- The web updater installed on VPS targets `/var/lib/cloudflix/update.request`
  and a root-owned `systemd.path` unit. CI greps for those exact strings; do not
  rename them.
