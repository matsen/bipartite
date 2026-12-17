---
name: bip-lit
description: Unified guidance for using the bipartite reference library CLI. Use when searching for papers, reading or summarizing one (shared notes in nexus papers/), managing the library, or exploring literature via S2/ASTA.
---

# Bip Reference Library

The library (~6000 papers) lives in the nexus repo (`nexus_path` in `~/.config/bip/config.yml`); most relevant papers are already there.
`bip <cmd> --help` is the reference for flags, ID formats, and output modes; this skill carries only what the help can't.
An argument (`/bip-lit <query>`, or `/bip-lit find <query>` with `find` dropped) is the query for the steps below.

## Find a paper, answer a question about one

1. **Search locally first**, always with `--human` (the default JSON is easy to mis-scan):
   ```bash
   bip search "BME Felsenstein likelihood" -a "Gascuel" --human
   ```
   If it errors (e.g. `no such column`), run `bip rebuild` and retry; the SQLite layer is rebuilt from JSONL.
2. **Found it → read the PDF**, not the abstract or S2/ASTA metadata.
   The path is `bip config pdf-root --human` (per machine; `$BIP_PDF_ROOT` overrides) plus the `PDF:` field of `bip get <id> --human`.
   An entry with a `URL:` and no `PDF:` is a web page (an essay or blog post with no DOI): read it at that URL.
   Read the `Supplements:` it lists too: methods numbers (data size, training budget, per-condition tables) are often only there.
   On Linux, a listed PDF missing from disk is usually a fresh import that the rclone mount has not listed yet, and no cache setting lists it soon enough: copy it straight from the remote instead of waiting.
   A PDF replaced in Paperpile (a revised version) can still read as the old file through the mount. If `rclone lsl "<remote path>"` (below) shows a different size or time from `ls -l` on the mounted file, copy it from the remote the same way.
   `findmnt -no SOURCE,TARGET -T <pdf-root>` gives the remote and its mount point (on pax, `gdrive:` and `~/gdrive`). The remote path is the remote, then pdf-root below the mount point, then the `PDF:` field (on pax, `gdrive:Paperpile/<PDF:>`). Run `rclone copyto "<remote path>" "<scratchpad>/<file>"` and read that copy, which is the journal version.
   If `rclone copyto` doesn't find a library paper's PDF either, read a legal open-access copy: `bip s2 lookup <id> --fields openAccessPdf` (the library key, or `DOI:`/`ARXIV:`) gives its URL and status, and an arXiv preprint is at `https://arxiv.org/pdf/<id>`.
   Put each download in its own new directory (`mktemp -d -p <scratchpad>`), and never clear one: to redo a fetch, make a new directory. Never chain `cd X; rm`: when `cd` fails, `rm` runs in the current directory, usually a repo root.
   Note which version you read (published, author manuscript, preprint) and cite its sections rather than journal pages; this is for reading only, and Paperpile stays the library of record.
   For a library paper with neither a PDF nor an open-access copy, fall back to the abstract, say the note is abstract-only, and give the user the DOI link to attach the PDF in Paperpile.
   - Text: pdf-navigator MCP — `search_pdf_text` to find the page, then `read_pdf_text`. Keeps column order and inline math, and is searchable; `pdftotext` interleaves two-column text, so a correct quote can fail to match.
     To check a quote and its page, search a phrase of five words or fewer from within one line of it: an exact search misses across a line-break hyphen ("se- quence").
   - Figures, panels, rendered equations, tables: built-in `Read` on the 1–3 pages that hold them. It renders pages as images, so never the whole paper.
   If `bip get` shows `Paper notes:`, read that shared nexus file first and go to the PDF only for what it doesn't answer.
   The group's in-progress manuscripts are not in the library; each has a summary at `nexus/papers/ms-<owner>-<repo>.md`, kept by its ms session. Read it before the TeX.
   Whatever you learn from a library paper goes into `nexus/papers/<id>.md` (create it if absent; format in `papers/README.md` there), not only into your project's notes; commit and push nexus.
   Write a note on Opus or in an agy session, never on Sonnet. To hand the reading to a Claude agent, start a `general-purpose` agent with `model: opus`, not `pdf-question-answerer`, which runs on Sonnet.
3. **Before concluding it's absent**, run an exact-match check (`-a "LastName"` with one distinctive title word) rather than another keyword permutation.
   A `--doi` miss proves nothing: a DOI from ASTA or S2 often names a different version (preprint or journal) from the one the library stores.
   No truncation notice (`showing M`) means you saw every match for those tokens, not that the paper is absent.
4. **Not found, or the search needs to be wider → ASTA**, without asking: `bip asta search` or `mcp__asta__*`.
   Broaden by dropping terms and trying synonyms, then trace citations of a related paper (`bip asta citations <id>`).
   A paper that is not in the library gets no nexus note and no reading agent: ask the user to add it, give its `https://doi.org/<doi>` link, and wait. Before then, an open-access copy (step 2) may answer a one-off question the user asks, labeled as not from the library.

### Writing queries

`bip search` is exact-token AND matching, unstemmed, so one inflected or half-remembered word zeroes out a query.
Keep queries short and use distinctive method names (`"WEIGHBOR"`, `"FASTME"`), not descriptions.
In `bip search`, put people in `-a`, not the query: `"Tim Yu Bloom"` matches those tokens in any field, while `-a "Yu" -a "Bloom"` matches last names.

## S2, ASTA, NCBI

- `bip asta` for exploration: read-only, 10 req/s, and the only one with snippet search.
- `bip s2` for lookups and `bip s2 gaps` (papers your collection cites but lacks); 1 req/s with the key, ~0.33 without.
- `bip ncbi` for PMCIDs (e.g. NIH RPPR); S2 and ASTA don't return them reliably. NCBI only knows papers in PMC, so a missing PMCID doesn't mean a missing paper.

`bip asta snippet` often times out ("context deadline exceeded"): use `--limit 5`, or `mcp__asta__snippet_search` with a small limit, retry once, then fall back to `bip asta search`.

## Adding to the library

Give the user the DOI (`externalIds.DOI` from `bip asta paper`) as a `https://doi.org/<doi>` link, never bare, and ask them to add it to Paperpile.
Every message that asks the user for a paper or supplement, or reports one missing, carries its link, even when the DOI appeared earlier in the session.
"Import" or "add these" from the user means this Paperpile route. `bip s2 add` writes a metadata-only entry with no PDF, so run it only when the user names `bip s2 add`.
Once they've imported it, `git pull --ff-only` in the nexus repo and `bip rebuild`.
Before you call a Paperpile DOI bad, check `curl -sI https://doi.org/<doi>`: doi.org redirects an alias DOI to its canonical one, while `api.crossref.org` answers an alias with a 301, not the record.
To import a Paperpile export, run `/bip-lit-import`.
To confirm each paper arrived, run `bip search --doi <doi> --human` with the DOI Paperpile stored; `bip get` takes only ids and has no `--doi`. A miss can be an alias DOI, so check by title as in step 3.

## Opening an S2 paper page in a browser

Resolve the ID to the 40-char S2 paper ID and open the website URL.
The `api.semanticscholar.org` redirect often gives the browser JSON, and `semanticscholar.org/paper/CorpusID:...` 404s.

```bash
pid=$(curl -s "https://api.semanticscholar.org/graph/v1/paper/DOI:10.1093/sysbio/syy032?fields=title" \
  | sed -n 's/.*"paperId": *"\([^"]*\)".*/\1/p')   # or CorpusId:236964352
xdg-open "https://www.semanticscholar.org/paper/$pid"   # macOS: open
```
