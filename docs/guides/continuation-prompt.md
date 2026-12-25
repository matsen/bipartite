# Continuation prompt

Every `/bip-*-tuckin` ends by writing a continuation prompt to a role-keyed path under `_ignore/` and echoing it.
This guide owns that path, how the role is determined, the prompt's shape, and why the pattern exists; the tuckins and `/bip-continue` reference it.

## Why cycle instead of letting the window compact

Compaction summarizes the conversation. The summary looks backward, loses detail, and stays in the window, so what matters lives only in a summary that degrades with each pass.

A tuckin moves the session's state into its durable homes instead: the onboarding doc, the EPIC body, the manuscript's `%PROV`/`%TODO` markers, issue and PR bodies.
Then it writes a **short, forward-looking prompt** for the next session.
`/bip-cycle` does the tuckin, clears the window and resumes, in one command.

Two facts make this better than compaction:

- **The durable state is much larger than a window.** A fresh session cannot read all of it and does not need to: it reads the part its next step needs, by pointer and by grep.
- **Sessions often change direction.** A summary carries the old direction's context into the new one. A fresh start carries only what the new direction reads.

So the prompt is not a summary of what happened.
It is an orientation for what to do next, pointing at the durable state rather than restating it.
It is good for keeping the next steps front of mind, but it is handoff: knowledge that must outlive the next session goes in its durable home, such as the EPIC body, the paper, or an issue.

## Canonical location

`_ignore/CONTINUE-<role>.md`, where `<role>` is one of `ms`, `spawn`, `epic`, `conductor`, `staff`, or `generic`, in the directory the next session will start in.
For `generic`, key it by this session's `ListAgents` name as well — `_ignore/CONTINUE-generic-<name>.md` — because several ad-hoc sessions can share a directory.
The role suffix is not optional: an epic session and a conductor session routinely share one repo checkout, so a single `_ignore/CONTINUE.md` would let the second tuckin silently overwrite the first and the resume would pick up the wrong role.
For an epic, key it by EPIC number as well — `_ignore/CONTINUE-epic-<N>.md` — because one checkout can host several epic sessions for different EPICs, and a bare `CONTINUE-epic.md` recreates the collision between them.
It is gitignored (`_ignore/` is; add `_ignore/` to `.gitignore` if a repo lacks it).

## Determining the role

`/bip-tuckin` and `/bip-continue` pick the role the same way, and never from what the session has been discussing — an epic session talks about slots and spawns all day, so activity misclassifies it:

1. **This session's own name** — the "This session is `X`" row of `ListAgents`; in agy, what `skills/lib/agy-msg --name` prints — against two records: the `Session: X` line of an `_ignore/CONTINUE-epic-<N>.md` in the working directory, which `/bip-epic` writes at cold start, so this one file is state as well as handoff (role `epic`, EPIC `N`); and `$CLONE_ROOT/.conductor-session`, which the conductor rewrites every cycle (role `conductor`).
   A session named `staff` is the role `staff`.
   A session that two records name holds two roles, which `docs/guides/roles.md` forbids: stop and ask.
2. Else the **marker file** in the working directory: `.ms-config.json` → `ms`, but only when its `session` field is this session's name or is absent (a config `/bip-ms` hasn't stamped yet), since other sessions also run in manuscript trees; `.epic-status.json` → `spawn` (a worker slot).
3. Else **ask**, or fall back to `generic` — but when `.ms-config.json` names a different session, ask, naming both: a `/rename` leaves the ms session's stamp stale.

## Shape

Under a page — a longer prompt does not get read.
Stamp it with the commit SHA and the time it was written, so the resumer can see how stale it is.
It carries only:

- **Where to start**: `cd <dir>`.
- **The skill to run**: the cold-start or resume skill for this role.
- **A pointer to the durable state**, one line — the file(s) the tuckin committed (for an epic, the EPIC body), not their contents.
- **One to three things in flight**, each with its **falsifier inline**: a `FIRST CHECK:` command or condition that would show the item already done or moot.
  A background task or a `CronCreate` job can outlive `/clear`, so an item that says to restart or recreate something checks first that it isn't still running (`pgrep -af '<cmd>'`, or `CronList`).
  Not a general warning elsewhere — a resuming session runs the top imperative before it reads a caveat below it, so the check must sit on the item's own line.
- **Anything still pending with the user** — an open question the session was waiting on; a resume that drops these loses them silently.
  Write each user decision and open question from the user's latest words on it in this session, quoted, not from a note or comment written earlier: a later direction that answers an item, even with an option that was not offered, makes it a decision taken.
  Write the session's own plan as the session's, never under the user's quote.
  A durable note the tuckin finds behind the conversation gets corrected too.

```
# written at <sha> <iso-time>
Start in <dir>. Run /<skill>.
State: <durable file(s) / EPIC body>.
In flight:
- <item> — FIRST CHECK: <command or condition that proves it done/moot>
Pending with the user:
- <open question>
```

The prompt is stale by default.
Never record open/merged/closed status or a present-tense fleet claim ("X is running") as a fact: the durable sources — the EPIC body, issue and PR comments, `gh` — supersede the prompt wherever they disagree, and every number that will be cited is re-derived, not trusted (the resume side of `EVIDENCE-DISCIPLINE.md`).
Point at the check, not the answer.

## Resuming from it

In the next session, after `/clear`, run `/bip-continue`.
`/bip-cycle` does both steps itself, in tmux: it types `/clear`, and then `/bip-continue` into the fresh session.
It determines the role (above), reads the matching `_ignore/CONTINUE-<role>.md`, reports how stale the file is (its stamp against `git log -1` and the newest PR/issue activity), runs each in-flight item's inline check before acting, and hands off to the cold-start or resume skill the prompt names — which owns the role-specific work (re-registering `.conductor-session` or the EPIC's `Owner:` line, live-run and pooled-slot handling, surfacing standing traps).

`/bip-tuckin` is the matching entry point on the way out: it delegates to the right `/bip-*-tuckin` (or a generic fallback), each of which writes this prompt.
