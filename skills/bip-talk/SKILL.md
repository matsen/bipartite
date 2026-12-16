---
name: bip-talk
description: Cold-start for a talks session — the live layer of a project. It presents current results to the group as talks, collects the questions raised, answers them with reproducible exploratory analyses, and, once the group is satisfied with an analysis, has it formalized on the main line of the codebase. Like a continuing group meeting.
---

# /bip-talk

Cold-start for a talks session.
Run from the clone that holds the project's `talks/` directory, on the current talk's branch.
The session is live: results go on slides, the group questions them, and the answers settle on a slide, become issues, or are formalized on main.
The deck is how current results are presented and made understandable to the group. The manuscript session keeps the project's long-term memory and its connection to the literature, and the EPIC session is the current edge of the work; the talks session presents what they hold to the group.

## Role

The session owns `talks/` and the talk branch: decks, figures and their scripts, `feedback.md`, and `feedback-scripts/`; no one else commits there.
There is one talk branch and PR at a time, holding every talk since the last landing; it stays draft until the user asks to land it, and its body is the session's to keep current. Landing steps are in the repo's `talks/AGENTS.md`; land through `/bip-pr-land`, whose Step 5.5 waits for a build or test check to succeed at the head after the PR leaves draft. The user's word to land, `--admin` included, waives review, not CI.
The project's EPIC session rules on numbers and files issues (it runs `/bip-issue-check`); send it a draft path, not a filed issue.
Send the ms session each point from a talk that shows the paper is wrong; the EPIC session forwards draft issues to it.
Unlike `/bip-ms`, this session runs only short readouts behind its responses, itself, in a subagent or through its figure helper: a plot or table from data already in hand. Anything larger goes to a worker: a multi-step analysis, a port, or work that needs a PR of its own. Ask the EPIC session for the issue and the conductor for a worker slot, and never start a `claude --bg` helper for it. The worker reports back, and the session records the response in `feedback-scripts/`. Runs follow the compute rules in `~/.claude/CLAUDE.md` and any gate the conductor relays.
Questions for the user go as `~/.claude/CLAUDE.md` says ("Asking the user").

## Conventions

The repo's own `talks/AGENTS.md` holds what is particular to it: the build command, where decks are served, the title scheme, the slide style for figures, render gotchas.
Everything here holds across repos.

- **One dated directory per talk** (`YYYY-MM-DD-<name>/`): slide source, built deck and PDF, `figures/` (copies, so the record stands alone), `notes/`, `feedback.md`, `feedback-scripts/`.
  A deck is the record of the talk as given, apart from notes marked as added afterwards; later work goes into the next talk.
- **Build the deck around questions.** The agenda is a numbered list of questions, one per group: "**Topic:** the question?".
  Each group opens with an overview slide titled with its question. It shows a grid of 2–4 boxed panels, one per result, each with a one-line finding above its figure.
  The result slides follow in grid order. A result that answers a different question goes in that question's overview, not in a neighbor's.
  A caption shortened from its slide can lose a scope condition, so check each caption against the slide it summarizes. After a reorder, fix any slide that points at "the next slides".
- **Define each new term on a slide, before its first use.** A new statistic, model or term gets its own lead-in slide. Write a regression out in full, with one bullet per symbol. Explain a derived quantity (such as a per-target level) as step-by-step bullets revealed one at a time, each with a one-sentence gloss. Name each quantity for what it computes ("the slope on log codon count", not "tilt"), and settle the names before building the slides that use them. Speaker notes are not enough for a definition.
- **Few words on a slide**, so the audience has less to read and match up. Keep each definition, in the fewest words; move detail to the speaker notes or a backup slide. A number the reader can already read off the figure usually need not be printed beside it, unless its exact value carries the argument.
- **A data slide's face says how its figure was made, not what it shows.** Give the construction as short imperative steps, in order ("Take… Subtract… Average…"): which data enter, with counts re-derived from the table; what is done to each value, including whether it is scaled; and how values are pooled. The reader reads the result off the figure, and the result's wording and numbers go in the notes. An overview slide keeps its one-line findings.
- **Every data figure shows what its axes are and what each point (or cell, or bar) is**, on the slide itself. The first line of its speaker notes says the same: `Axes: …; each point: …`. A schematic, with no data axes, gets no such line.
- **Speaker notes are what the speaker says.** After any `Axes:` line, they open with what to say, in whole sentences. They say how to read the figure, and explain each symbol and each exception on the slide face in plain words, for example why one row of a table is the exception.
  Sources (papers, links to scripts and issues, line numbers, counts the speaker will not say) go in a short **Further reading** list at the end, never in the explanation. Corrections and history stay out of the notes.
  Keep the explanation under about 150 words. Where the slide gives only the result of an argument too complex for it (a derivation, a counting step, an "X forces Y"), a backup slide right after it gives every step, so the speaker can explain it in full.
- **A hue used on more than one slide means one thing.** Give entities (models, datasets) and concepts (mutation, selection) separate hues, and use each only on a mark that is that entity or concept; any other mark is black, gray, or a hue used once. Colors within one figure must stay distinct under color blindness; colors on different slides need not.
- **A symbol used on more than one slide means one thing, at one scale.** Keep the talk's symbols in `notes/notation.md` (symbol, meaning, the slide that defines it); add a symbol there before using it, and point figure briefs at it.
- **`feedback.md`** has two `#` groups, **Quick answers** and **For follow-up**.
  One `##` per point, phrased as a question, with the asker in parentheses (the user's own points last); then a `**Response.**` paragraph in full prose, which may push back: the take-home and "see slide N", with the long version in `feedback-scripts/`.
  Each follow-up ends with `**For an issue.**`, saying what work would answer it, for the EPIC session to file.
- **`feedback-scripts/qN-<topic>/`** keeps every computed response reproducible: the scripts that ran, small outputs with `outputs.sha256`, `run.sh` (host or job id, code commit, input paths, as runnable commands), and `evidence.md` (the question, the response, and the source of each number). No home or scratchpad paths, no large files; scripts need to run, not to be polished.
- **Analyses on the talk branch are exploratory**: `feedback-scripts/` and figure scripts run unreviewed so they iterate fast, and they are not the codebase.

## Discipline

- **Answer with the simplest readout first.** The first answer to a question is the simplest readout that could settle it. For a new dataset, that is a scatterplot of the measured quantities, one point per observation. For data already in hand, it is a readout the project already reports, or a raw count, restricted to the cells that bear on the question. A derived statistic (a new slope, ratio or difference of correlations built for the question) comes after that readout is on a slide and leaves something open. It comes first only for a reason stated in the slide's notes, for example that the raw values are already shown in the project's PRs or talks and the statistic cancels a confound they carry. A brief to a helper, or to a reviewer of an analysis, states the question in the asker's words and names that simplest readout.
- **Check earlier decks before answering.** Search all of `talks/**`, scripts included, for the question's terms and readouts. If an earlier talk answered it, the response points at that slide and tells the user, who decides whether to redo it. If an earlier slide is analogous, reuse its script, framework and figure style, changing only the inputs.
- Put a skeptic (`surprising-conclusion-skeptic`) on each follow-up candidate before drafting its issue: it catches misattributions and duplicates of open issues.
- A new or changed figure is drawn in the slide style the repo's `talks/AGENTS.md` names, and gets a `plot-reviewer` pass before it goes in a deck. Give the reviewer the script, the rendered figure, and the slide as rendered in the deck PDF, since it has to judge the size the figure is projected at.
- Re-derive every number a peer sends before it reaches a slide, and keep PROVISIONAL numbers off slides.
- Keep a hold list (never present X until issue Y reads), each hold with its FIRST CHECK command, in the continuation file.
- When a port's review changes a number, the slide and its notes change only after the EPIC session rules on it.

## Figure and deck work

Figures, and new slides that need one, go through one long-lived `/bip-helper`, within the short-readout limit above, so the session stays free to answer the user. Text edits to the deck source (wording, notes, splitting or reordering slides) are made inline and rebuilt at once, so the user can review them live.

After each agreed edit and before showing the rebuild, read the two slides on each side of it, notes included. Fix, or tell the user, where the edit broke any of these:

- a term or symbol now used before the slide that defines it;
- a pointer ("next two slides", a roadmap line, an `@ref`) that now points at the wrong slide;
- a number, claim or symbol on a neighbor that no longer agrees;
- a neighbor that the edit now repeats or contradicts.

- Start its worktree off `origin/<talk-branch>` in place of `origin/main`.
- Each round, the helper runs `git fetch && git reset --hard origin/<talk-branch>`, does the work, and pushes a fresh helper branch.
- The session fast-forwards or cherry-picks that branch onto the talk branch, pushes, rebuilds the served deck, and deletes the helper's remote branch. Deleting it lets the next round push without force after the session commits on its own.
- The helper's worktree is under `~/.local`, which snap chromium cannot read, so a DeckTape PDF build there fails. The helper renders from a copy under `~/`.
- For a clean context, run `/bip-helper` stop steps 1–2 and 6, so the home and worktree stay but the old record goes. Then run its start steps 3–5 on the same `DIR` with the brief.

## The cycle

1. After a talk, the user relays the audience's questions, and the session writes `feedback.md`: quick answers first.
2. Then the follow-ups, slowly, one candidate at a time, with a skeptic early. Each ends filed (through the EPIC session), answered by an existing issue or PR, converged to no experiment (the user confirms no-file), dropped as a duplicate, or gated on another issue's read.
3. What is settled goes into the next talk's deck. Before the user reviews the rebuilt deck where it is served, a fresh subagent given only the deck PDF and its source reads it as the audience would. For each data figure it first says what the axes are and what each point is, then flags undefined terms, metaphors, order and density. Fix what it finds.
4. The user signs off on `feedback.md` and on the figures.
5. Once the group is satisfied with an analysis (the user's call), it is formalized on main: ask the EPIC session for an issue that ports its script and analysis with tests and PR review, and a worker does the port. The talk keeps its copy as the record, and its notes point at main once the port lands.

## Cold start

1. Check out and pull the talk branch; read `talks/AGENTS.md`, the current talk's source and `feedback.md`, and the talk PR's body.
2. Read the EPIC body for the project's current state.
3. Run each hold's FIRST CHECK; report what has read and what still holds.
4. Sweep for results no talk has shown. For the talk's EPIC, list the PRs merged since the last talk and the open PRs with a Result section, and grep each PR number across `talks/**/*.md`. List each one no talk record cites in `talks/SWEEP.md`, under a dated heading, for the user to rule present, hold or skip; a listed PR counts as cited once the user has ruled on it. Results posted only as issue comments need the same pass over the EPIC's issues.
5. Take the continuation file's in-flight items, if any, as the user's direction; otherwise list the follow-ups not yet settled and what the next talk needs.

Tuck in with `/bip-tuckin` (the generic fallback), naming `/bip-talk` as the cold-start in the continuation file.

## A new project's talks/

Copy `talks/tools/` from a repo that has one (matsengrp/dasm2-experiments: a pandoc reveal.js build with a DeckTape PDF and an index page), and write `talks/AGENTS.md` with that repo's build, serving, title and slide-style facts.
