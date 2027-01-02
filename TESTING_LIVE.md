# Live testing against GitHub

The unit and command tests in this repo run entirely against fakes: nothing in
them touches GitHub. This document is the procedure for exercising `gh cls`
against a **real, disposable** organization, both by hand and via the automated
test in [`live/live_test.go`](live/live_test.go).

You do **not** need a class of students or a second machine. One free GitHub
organization is enough; a single throwaway "student" account unlocks the parts a
sole owner cannot test (see *The freeze caveat* below).

## Prerequisites

1. **A disposable org you own.** Create a free organization (e.g.
   `gh-cls-sandbox`). You must be an *owner*; every command guards on it.
2. **Auth is inherited from `gh`, so there is no token to manage.** `gh cls` uses
   your existing `gh auth login`. You only need to ensure that login carries the
   scopes the test needs (the defaults omit `delete_repo`):
   ```
   gh auth refresh -s admin:org -s delete_repo
   ```
   `admin:org` is for org settings and teams; `delete_repo` is for cleanup.
   Every command except `collect` (`template` included) runs purely against the
   GitHub API, with no credential helper involved.
3. **`git` on your PATH.** The walkthrough below runs `collect`, which clones
   each repository; it is the one command that shells out to `git` (and to `gh
   repo clone`, which inherits the same auth).
4. **A "student" login.** A second throwaway GitHub account is the recommended
   path. For the `freeze` downgrade to be observable it should **accept
   membership** in the sandbox org once (invite it, then accept from that
   account). After that, repo grants to it take effect immediately.

## Install the extension under test

Both runs below invoke `gh cls`, which resolves to whatever `cls` extension is
installed, *not* automatically your working copy. Install the local checkout so
`gh cls` runs the code you are testing rather than the published release:

```
go build                # produces the ./gh-cls binary
gh extension remove cls # only if a published copy is already installed
gh extension install .  # registers this directory as `gh cls`
```

`gh` strips the `gh-` prefix, so the `gh-cls` binary becomes the `gh cls`
command. The install is a symlink to this directory, so a later `go build` is
picked up with no reinstall (plain `go build`, since only that rewrites the
`./gh-cls` binary the symlink runs; `go build ./...` compiles the packages and
leaves the binary untouched).

## The freeze caveat (why a second account matters)

`freeze` downgrades every *non-admin* direct collaborator from write to read and
**skips admins** ([`cmd/freeze.go`](cmd/freeze.go)). An organization owner is an
admin on every repo, so if you enroll *yourself* as the student, `freeze`
correctly skips you and reports `0` changes, so you can never watch the actual
write→read transition. Only a non-owner collaborator (the throwaway account)
shows the real behavior. Everything else (`setup`, `template`, `assign`) is fully
exercisable with a single account.

## Plan limits on a free org

- **Branch protection** (`assign --branch-protection`) creates a repository
  ruleset. On a free org, rulesets apply to **public** repos only, so pair it
  with `--public`. Private-repo rulesets need GitHub Team/Education.
- **Copilot** has no public toggle; `setup` only *reports* seats (the billing
  endpoint 404s on a free org, which the tool treats as "none present").

## Automated run

The test is double-gated: a `live` build tag keeps it out of `go test ./...`
entirely, and it skips unless `GH_CLS_LIVE_ORG` is set.

```
GH_CLS_LIVE_ORG=gh-cls-sandbox \
GH_CLS_STUDENT1=<throwaway-login> \
GH_CLS_STUDENT2=<optional-second-login> \
  go test -tags live -run TestLive -timeout 20m -v ./live/
```

The `activity` step is the one that can legitimately take time: GitHub documents
no ingestion latency for its ref-change record, so the test waits up to 90s for
the repo it just created to appear. Whichever way that goes it asserts something,
recording the current tip and collecting it if the record caught up, or requiring
`-s` to refuse if it did not. Either way the log line reporting how long it took
is the only measurement of that latency the suite produces, so it is worth
reading even on a pass.

It runs the full arc in-process against the real API: seed a source template →
`setup` → `template` (default branch, then `--all-branches`) → `assign`
(individual) → `freeze` → `thaw` → a group `assign --all-branches` → `assign --allow-unsquashed` → a drop and `audit --revoke` → `archive`, asserting each step via the API and re-running each command to check
idempotency. It needs no config file on disk: it writes a throwaway one into a
temp directory and points `GH_CLS_CONFIG` at it, so your real config is never
touched. It uses unique per-run repo names and deletes everything it creates in
`t.Cleanup` (the `staff` team is left behind by design, since there is no delete-team
primitive and `setup` is idempotent).

**`GH_CLS_STUDENT1` is required**: the test skips entirely if it is unset (just
as the whole run skips when `GH_CLS_LIVE_ORG` is unset). **`GH_CLS_STUDENT2` is
optional**: it only adds a second member to the group in the final step, for
extra coverage. With a single student account, leave it unset, and the group flow
still runs with the one member.

**Set `GH_CLS_STUDENT1` to a throwaway account, not your own login.** As org owner
you are an admin on every repo, and `freeze` skips admins (see *The freeze caveat*
above), so it would never downgrade you. The run still passes with your own login,
but it skips the write→read and read→write checks of `freeze` and `thaw`, and
asserts only that `audit --revoke` refuses to touch an admin. The log says so
wherever it happens.

For the *collaborator* freeze assertions to run, `GH_CLS_STUDENT1` must also be an
*accepted* org member. If it is set but only a pending invite, the run instead
asserts the **invitation** downgrade (freeze drops the pending invitation from
write to read and `thaw` restores it), which is the same deadline lock along
the path that student is actually on. Either way one of the two transitions is
checked; enrolling an accepted member exercises both.

The freeze also records each repo's state in the `gh-cls-frozen` organization
property, which `setup` declares. The run exercises `setup` first, so the
property is in place by the time it freezes; if you freeze by hand against an org
that has never run `setup`, the command refuses to start.

Afterward, confirm the org has no `ghclslive*` / `ghclssrc*` repos left, since that
verifies cleanup ran.

## Manual run

Useful for eyeballing behavior in the GitHub UI. Work in a scratch directory and
point `GH_CLS_CONFIG` at a throwaway config so your real config is never touched
(the name is arbitrary; every command needs `-c` or `GH_CLS_CONFIG` to find it):

```
export GH_CLS_CONFIG=./gh-cls-test.yml
ORG=gh-cls-sandbox
STU=<throwaway-login>
```

There is **no `gh-cls-test.yml` to copy**: you author it (the config is
per-course; the format is documented in [README.md](README.md)). The tool only
reads it, never writes it. Create it now with the org and staff team (you add the
`assignments:` entry before step 5); the `export` above points every command at
it, or pass `-c gh-cls-test.yml` to each:

```yaml
org: gh-cls-sandbox
staff_team: staff
```

Run each step **with `--dry-run` first**, then for real.

1. **setup**: `gh cls setup`. It reads the org and staff team from the config.
   Re-run; the second run should report `already` for each setting. In the UI
   verify: base permission *None*, member repo/Pages creation off, forking of
   private repositories off, Actions disabled, a `staff` team exists.

   **1b. staff (optional)**: write a `tas.csv` (`identifier,username` with a TA
   login, e.g. `ta-1,<TA>`) and run `gh cls staff --tas tas.csv`. Verify `<TA>` is
   added to the `staff` team (or invited, if not yet an org member). Re-run → it
   reports `already in sync`. Replace `<TA>` with a different login → the run adds
   the new one and **warns** that `<TA>` is still on the team (not removed); re-run
   with `--prune` → `<TA>` is removed and named in the output.

2. **Seed a source.** Create a repo with at least one commit to squash from,
   e.g. a new repo initialized with a README named `hw1-src`.

3. **`gh cls template hw1-template -S $ORG/hw1-src --mark-source`**: verify
   `hw1-template` exists, is marked a *template repository*, is private, and has a
   single commit on its default branch. `--mark-source` flags the source `hw1-src`
   a template repository (the pre-req to generate from it); without the flag the
   command fails telling you to set it. Re-run without `-F` → it should error that
   `hw1-template` already exists; with `-F` → it recreates it. Add a second branch
   to `hw1-src` and re-run with `-F --all-branches` → `hw1-template` has both
   branches, each a single commit. Re-run with `-F --staff-read` → the `staff` team
   has **Read** on `hw1-template` (Settings → Collaborators and teams) and no
   access to `hw1-src`.

4. **Add the assignment to the config** so `assign` can resolve it (`assign`
   errors with *"assignment not found in config"* otherwise). Its `template` is the
   repo assign clones, `hw1-template`, built in step 3:
   ```yaml
   org: gh-cls-sandbox
   staff_team: staff
   assignments:
     hw1:
       type: individual
       template: hw1-template
   ```
   Also create a `roster.csv` (kept out of git by `.gitignore`):
   ```csv
   identifier,username
   <STU>,<STU>
   ```

5. **`gh cls assign hw1 -r roster.csv --public --branch-protection --feedback issue`**
   clones `hw1-template` into `hw1-<STU>`; verify `<STU>` is a direct collaborator
   with **push**, the staff team has push, a protection ruleset is present (public
   repo), and a *Feedback* issue is open. Re-run → it should report the repo
   `skipped`.

6. **`gh cls freeze hw1`**: `<STU>` drops to **read** (the `hw1-template` repo is
   skipped: freeze ignores template repositories). If `<STU>` has not accepted
   their invite yet, the output instead reports a pending invitation downgraded to
   read; check it under **Settings → Collaborators and teams → Pending
   invitations**, which should now read *Read* rather than *Write*. Either way the
   repo is recorded frozen: check **Settings → Custom properties** on the repo, or
   run `gh api /orgs/$ORG/properties/values`. (Single-account
   fallback: reports `0` changed because you are admin-skipped, but the repo is
   still recorded.)

7. **`gh cls thaw hw1 -r roster.csv`**: push restored, any pending invitation
   goes back to *Write*, and `gh-cls-frozen` becomes `false` rather than being
   cleared. Re-run → `0` changes. To see thaw go by the roster, add a second
   collaborator to `hw1-<STU>` by hand at *Read* before thawing: it stays at
   *Read*.

7b. **`gh cls audit hw1 -r roster.csv --renew` while frozen**: reports nothing to
   re-issue, since a student on a frozen repo is a settled state. Re-freeze, then
   remove `<STU>`'s access by hand in the web UI and re-run: the renew should
   restore **read**, not write, because the repo is recorded frozen.

7c. **Drop `<STU>`**: copy `roster.csv` to `roster-dropped.csv`, add `access`
   to the header and `own` to `<STU>`'s row. `gh cls audit hw1 -r
   roster-dropped.csv` should list them as *DROPPED (holds write, allowed read)*.
   `--revoke -n` prints the plan and changes nothing; `--revoke` downgrades them to
   *Read* (or their pending invitation to read), and a second audit reports them
   as *dropped (read)*. Re-running `assign` with that roster skips their repo and
   leaves them at read. Use the original `roster.csv` for the steps below.

7d. **`gh cls activity hw1`**: a per-repo summary of what `<STU>` pushed. Repos
   with no activity are counted, not listed, so a quiet class shows one line
   rather than a wall of zeroes. Then `gh cls activity hw1 --all` for a per-actor
   breakdown, and `-w` for force pushes and branch deletions (both should be
   zero unless you made some; force-push to test, since a free org cannot block
   them on private repos).

7e. **`gh cls activity hw1 -s --to <a time after your last push> -o snapshot.yml`**:
   writes `key: sha` for each repo and prints the same mapping. Check the SHA
   matches `git rev-parse` on the student's branch. Then feed it forward:
   `gh cls collect hw1 -r roster.csv --out ./hw1-pinned --snapshot snapshot.yml`, and
   confirm the clone is at exactly that commit. Re-running `-s` with a `--to`
   *before* any push should report the repo as having no activity in the window
   rather than recording something arbitrary.

   `-s` refuses to write if GitHub's record has not caught up with the branch's
   current tip. That is worth provoking once: push, then immediately run `-s`. If
   it errors saying the record is behind, retry a few seconds later; the delay
   before it succeeds is this endpoint's ingestion latency, which GitHub does not
   document.

8. **Group assignment (optional)**: build a group template
   (`gh cls template proj-template -S $ORG/hw1-src --all-branches`), add a `group` assignment with
   `template: proj-template`, write a `groups.yml` (`alpha: [<STU>]`), and
   `gh cls assign proj -r roster.csv --groups groups.yml --public --all-branches`.
   Verify `proj-alpha` is created with every branch of `proj-template` and the
   group's members granted push.

9. **`gh cls archive --all -n`**, then **`gh cls archive --all`**: every `hw1-*`
   (and `proj-*`) student repo shows *archived* on GitHub, the templates do not,
   and a re-run reports nothing to archive. `gh cls archive` alone is refused.

10. **Cleanup**: delete `hw1-template`, every `hw1-*`, `hw1-src`, and any group
   repos. (Leaving the `staff` team is fine. Archived repos can be deleted.)
