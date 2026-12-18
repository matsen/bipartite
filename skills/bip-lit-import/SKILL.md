---
name: bip-lit-import
description: Import new Paperpile papers into the bip library from a JSON export (papers just added) or through the Paperpile API, which lags the library by an hour or more; rebuild the database and report.
---

# Import Paperpile Library

Import papers from Paperpile into the bip reference library, from a JSON export or through the Paperpile API.

The API lags the Paperpile library by an hour or more, so it lacks papers the user has just added.

## Usage

```bash
/bip-lit-import [~/path.json]  # a Paperpile JSON export, by default the newest in ~/Downloads: use it for papers just added
/bip-lit-import --api          # papers added since the last import, via the API
/bip-lit-import --all          # the whole library via the API: refreshes edited entries too
```

## Setup (once per machine)

The API route needs a Paperpile API key. If `bip import --from paperpile-api` exits with "no Paperpile API key", walk the user through this:

1. The account must be in Paperpile's API beta: https://paperpile.com/h/agent-plugins-mcp-beta/
2. The user creates an API key with `read` scope in https://paperpile.com/settings/my-account. A read key can import.
3. The user adds one line to `~/.config/bip/secrets.env`, in their own editor so the key stays out of the transcript:

   ```
   BIP_PAPERPILE_API_KEY=<key>
   ```

`bip paperpile folder` (see `/bip-ms`) writes to Paperpile, so it needs a second key with write scope, on a line `BIP_PAPERPILE_WRITE_API_KEY=<key>`.

Never print `secrets.env`. The API allows 200 requests a minute per account, shared by every key, session, and the Paperpile MCP server; a full import takes about 90.

## Workflow

### 0. Refuse a stale binary

A stale `bip` may replace refs instead of merging them, silently dropping fields such as `pmcid`, and nothing records which binary ran. Go only when the first command prints `vcs.revision=<SHA>` matching the second command's SHA, and also prints `vcs.modified=false`; a binary with no `vcs` lines counts as stale. If they differ, rebuild from main in the clone the binary links to (`readlink -f "$(command -v bip)"`), then re-run both.

```bash
go version -m "$(command -v bip)" | grep -E 'vcs\.(revision|modified)'
git ls-remote https://github.com/matsen/bipartite refs/heads/main | cut -f1
```

### 1. Dry-run import

Always dry-run first to show what will change:

```bash
bip import --from paperpile-api --dry-run --human           # or add --all
bip import --format paperpile "<file>" --dry-run --human    # export route
```

For the export route with no path given, take the newest `~/Downloads/Paperpile*.json` (else `~/Downloads/*.json`); if several match, ask the user which one; if none, ask the user for an export, or offer `--api` for papers added hours ago.

Report the counts (new, updated, skipped, warnings) to the user.
By default, entries missing required fields (title, author, published.year) are imported with sentinel placeholders (`[no title]`, `Unknown`, year `0`) and listed under `warnings` so they're not silently dropped — review the warning list and fix the affected Paperpile records when convenient. A sentinel never replaces a stored value on update.
The API sends every author of some records, often those with a consortium author, with no name; such an author list is ignored, so the warnings list these papers with "author" defaulted.
Entries with no useful metadata at all (no title, author, year, or DOI — typically Paperpile auto-stubs for unparsed web pages) are still skipped and counted under `skipped`.
Pass `--strict` to revert to the old behavior of dropping any entry with a missing required field.

If the API dry run does not list a paper the user expects, the API has not caught up: ask for a JSON export and use the export route.

### 2. Import

```bash
bip import --from paperpile-api --human                     # or add --all
bip import --format paperpile "<file>" --human              # export route
```

An update keeps the stored bip ID, so paper notes and `\cite` keys survive a citekey change in Paperpile. The API gives no Drive path for a PDF: for a new paper bip guesses Paperpile's file name and keeps it only if the file exists under the PDF root.

### 3. Rebuild database

```bash
bip rebuild --human
```

### 4. Delete the export file

Export route only:

```bash
rm "<file>"
```

### 5. Report

Summarize: new refs added (by ID), total count, and the deleted file on the export route.
Notes from Paperpile are preserved and searchable via `bip search`.

### 6. Recommend cleanup if warnings fired

If the import reported a non-zero `warnings` count, recommend the cleanup query so the user can fix the upstream Paperpile records when convenient:

```bash
bip search --tag paperpile:incomplete
```

Every reference imported with a sentinel field (`[no title]`, `Unknown`, year `0`) is auto-tagged `paperpile:incomplete`.
Once the user fixes the entry in Paperpile and re-imports, the next import replaces the stored reference and the tag disappears automatically, so the list shrinks until empty without any manual untagging step.
