# Reference Management

Bipartite replaces GUI reference managers with a CLI that both humans and agents can use. Your paper library lives in git-versionable JSONL, not a proprietary database.

## Getting Started

Start from the [nexus-template](https://github.com/matsen/nexus-template), then configure and import:

```bash
bip import --format paperpile ~/Downloads/export.json   # a Paperpile JSON export
bip import --from paperpile-api                         # or: papers added since the last import, via the API
bip rebuild
```

The API lags the Paperpile library by an hour or more, so import papers you just added from a JSON export. The API route needs a Paperpile API key with `read` scope, set as `BIP_PAPERPILE_API_KEY` in `~/.config/bip/secrets.env`; `/bip-lit-import` describes the setup. `--all` re-reads the whole library, which also brings in edits to older entries.

In a manuscript's directory, `bip paperpile folder` files every paper the manuscript cites into a Paperpile folder named after the directory without `-tex`, creating the folder if needed. It needs a key with write scope as `BIP_PAPERPILE_WRITE_API_KEY`.

### PDFs

`bip open` and the `/bip-lit` skills read PDFs from a local copy of the `Paperpile` folder in Google Drive, where Paperpile stores its PDFs. Make that folder visible on each machine:

- **Mac:** install Google Drive for desktop. The folder is at `~/Library/CloudStorage/GoogleDrive-<email>/My Drive/Paperpile`.
- **Linux:** mount Drive with [rclone](https://rclone.org/drive/). Run `rclone config` to add a remote named `gdrive`, then mount it, for example `rclone mount gdrive: ~/gdrive --vfs-cache-mode full`. A systemd user service keeps the mount up across logins. The folder is then `~/gdrive/Paperpile`.

Set the path per machine in your shell profile:

```bash
export BIP_PDF_ROOT="$HOME/gdrive/Paperpile"   # Linux example
```

`$BIP_PDF_ROOT` overrides `pdf_root` in the nexus's `.bipartite/config.yml`. `bip config pdf-root <path>` writes that file, which the nexus commits, so it holds one machine's path. Use the environment variable on every other machine. Check the result with `bip config pdf-root --human`.

Paperpile import preserves the `notes` field from your Paperpile library. Notes appear in `bip get` output and are searchable via `bip search`.

By default, entries missing required fields (`title`, `author`, `published.year`) are imported with sentinel placeholders (`[no title]`, `Unknown`, year `0`) and surfaced under `warnings` in the import output, so eLife reviewed preprints and similar entries with incomplete metadata aren't silently dropped. Entries with none of `{title, author, year, doi}` are still skipped to avoid importing Paperpile's web-page auto-stubs. Pass `--strict` to drop any entry with a missing required field instead.

Every reference whose import filled at least one sentinel is auto-tagged `paperpile:incomplete`, so the cleanup queue is queryable later without remembering the sentinel strings:

```bash
bip search --tag paperpile:incomplete
```

Fix the entry in Paperpile and re-import; the next update replaces the stored reference and the tag falls off automatically.

`bip rebuild` builds the SQLite query index from the JSONL source files. Run it after pulling changes or if the database gets corrupted.

## Searching

```bash
bip search "phylogenetics"
bip search "author:Matsen"
bip search "title:influenza" --limit 10
```

Keyword search queries title, abstract, authors, and notes. Use `author:` or `title:` prefixes to narrow scope.

## Working with Papers

```bash
bip get Smith2024-ab             # Fetch metadata as JSON (includes notes if present)
bip get Smith2024-ab --human     # Human-readable output
bip open Smith2024-ab            # Open PDF in configured viewer
bip open --recent 5              # Open the 5 most recently added papers
bip open --since HEAD~3          # Open papers added in last 3 commits
bip url Smith2024-ab             # Get DOI URL
bip url Smith2024-ab --copy      # Copy URL to clipboard
bip url Smith2024-ab --arxiv     # Get arXiv URL instead
```

`bip open` supports supplementary PDFs with `--supplement N`.

`bip url` can output DOI, PubMed, PubMed Central, arXiv, or Semantic Scholar URLs.

## Adding Papers via Semantic Scholar

The `bip s2` commands fetch metadata from Semantic Scholar's Academic Graph API:

```bash
bip s2 add DOI:10.1038/nature12373
bip s2 add ARXIV:2106.15928 --link ~/papers/paper.pdf
bip s2 lookup DOI:10.1093/sysbio/syy032   # Preview without adding
```

Supported ID formats: `DOI:`, `ARXIV:`, `PMID:`, `PMCID:`, `CorpusId:`, or a raw S2 paper ID.

Use `--link` to associate a local PDF path when adding. Use `--update` to refresh metadata for a paper already in the collection.

## Exploring Citations

```bash
bip s2 citations Zhang2018-vi              # Who cites this paper?
bip s2 citations Zhang2018-vi --local-only # Only show citing papers already in your collection
bip s2 references Zhang2018-vi             # What does this paper cite?
bip s2 references Zhang2018-vi --missing   # Only references NOT in your collection
bip s2 gaps                                # Highly-cited papers you're missing
bip s2 gaps --min-citations 3              # Require at least 3 local citations
```

`bip s2 gaps` is particularly useful: it finds papers cited by multiple papers in your collection that you haven't added yet — likely foundational work you should know about.

## Backfilling PMCIDs

Some workflows (notably NIH RPPR / public access compliance) require knowing the PMCID for each paper. Semantic Scholar returns PMCIDs opportunistically and patchily; NCBI's PMC ID Converter is the authoritative source. Use `bip ncbi backfill` to fill in missing PMCIDs from refs that have a DOI or PMID:

```bash
bip ncbi backfill --dry-run         # Report what would change without writing
bip ncbi backfill --tag immunology  # Restrict to a subset by tag (partial match)
bip ncbi backfill --limit 50        # Cap the number of NCBI queries
bip ncbi backfill --email you@example.com  # Identify yourself to NCBI (recommended)
```

The command is idempotent: refs that already have a PMCID are not re-queried. After backfill, run `bip rebuild` to refresh the search index.

For one-off lookups:

```bash
bip ncbi pmcid DOI:10.1038/s41586-020-2649-2
bip ncbi pmcid PMID:32939066
bip ncbi pmcid Smith2024-ab    # Resolves a bipartite ref to its DOI/PMID first
```

**Caveat**: NCBI only knows PMCIDs for papers actually deposited in PMC, a subset of even open-access literature. Absence of a PMCID after backfill is not a signal that the paper is missing — it likely just isn't in PMC.

## Exporting

```bash
bip export --bibtex                                    # Export all papers
bip export --bibtex Smith2024-ab Lee2024-cd            # Export specific papers
bip export --bibtex --append refs.bib Smith2024-ab     # Append with deduplication
bip export --bibtex --refresh refs.bib                 # Re-protect titles already in the file
```

Titles keep their capitals under styles that lowercase them. Words with inner capitals or digits (`{mRNA}`, `{SARS-CoV-2}`) and `$...$` math are braced. So are the words a sentence-case title capitalizes mid-title. In a Title Case title, only the proper nouns the library's sentence-case titles capitalize are braced (`{Bayesian}`, `{Markov}`). An all-caps title is left for the style to lowercase, with a warning on stderr.

## Collaboration

The library is designed for multi-user workflows via git:

```bash
git pull                  # Get collaborator changes
bip rebuild               # Rebuild index from updated JSONL
bip new --days 7          # What's been added recently?
bip new --since HEAD~3    # Papers added in last 3 commits
bip diff                  # Uncommitted additions/removals
```

When merges produce conflicts in `refs.jsonl`:

```bash
bip resolve --dry-run     # Preview resolution
bip resolve               # Auto-resolve using paper metadata
bip resolve --interactive # Prompt for true conflicts
```

`bip resolve` understands that DOI is a unique identifier, that longer author lists are better, and that more complete metadata should win.

## Maintenance

```bash
bip dedupe --dry-run      # Find duplicates by source ID, plus title-match groups for review
bip dedupe --merge        # Merge source-ID duplicates, keeping the first
bip check                 # Verify repository integrity (includes normalized duplicate-DOI detection)
```

## Agent Usage

All commands output JSON by default. Agents call them via bash — no MCP server needed:

```bash
bip search "variational inference" --limit 5
bip get Smith2024-ab
bip s2 add DOI:10.1038/s41586-024-07487-w
```

Add `--human` for human-readable output in any command.
