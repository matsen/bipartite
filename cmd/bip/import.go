package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/matsen/bipartite/internal/config"
	"github.com/matsen/bipartite/internal/importer"
	"github.com/matsen/bipartite/internal/reference"
	"github.com/matsen/bipartite/internal/s2"
	"github.com/matsen/bipartite/internal/storage"
	"github.com/spf13/cobra"
)

var (
	importFormat string
	importFrom   string
	importAll    bool
	importDryRun bool
	importStrict bool
)

func init() {
	importCmd.Flags().StringVar(&importFormat, "format", "", "Import file format (paperpile)")
	importCmd.Flags().StringVar(&importFrom, "from", "", "Import from a service instead of a file (paperpile-api)")
	importCmd.Flags().BoolVar(&importAll, "all", false, "With --from: fetch the whole library, not only the newest additions")
	importCmd.Flags().BoolVar(&importDryRun, "dry-run", false, "Show what would be imported without writing")
	importCmd.Flags().BoolVar(&importStrict, "strict", false, "Drop entries with missing required fields (title, author, year) instead of filling sentinels")
	rootCmd.AddCommand(importCmd)
}

var importCmd = &cobra.Command{
	Use:   "import [file]",
	Short: "Import references from Paperpile",
	Long: `Import references from Paperpile, through its API or from a JSON export.

Usage:
  bip import --from paperpile-api              # papers added since the last import
  bip import --from paperpile-api --all        # the whole library
  bip import --format paperpile export.json    # a Paperpile JSON export

--from paperpile-api reads the key from $BIP_PAPERPILE_API_KEY or
~/.config/bip/secrets.env. Without --all it reads the newest pages until one
holds only papers already imported. The API gives no Drive path for a PDF, so
for a new paper bip guesses Paperpile's file name and keeps it only if the file
exists under the PDF root.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runImport,
}

// ImportResult represents the result of an import operation.
type ImportResult struct {
	New      int                      `json:"new"`
	Updated  int                      `json:"updated"`
	Skipped  int                      `json:"skipped"`
	Warnings []importer.ImportWarning `json:"warnings,omitempty"`
	Errors   []string                 `json:"errors"`
}

// DryRunResult represents the result of a dry-run import.
type DryRunResult struct {
	WouldAdd    int                      `json:"would_add"`
	WouldUpdate int                      `json:"would_update"`
	WouldSkip   int                      `json:"would_skip"`
	Warnings    []importer.ImportWarning `json:"warnings,omitempty"`
	Errors      []string                 `json:"errors"`
	Details     []ImportDetail           `json:"details,omitempty"`
}

// ImportDetail describes a single import action.
type ImportDetail struct {
	ID     string `json:"id"`
	Action string `json:"action"` // new, update, skip
	Title  string `json:"title"`
	Reason string `json:"reason,omitempty"`
}

// importStats tracks import operation counts.
type importStats struct {
	newCount int
	updated  int
	skipped  int
}

func runImport(cmd *cobra.Command, args []string) error {
	repoRoot := mustFindRepository()

	// Load existing references
	refsPath := config.RefsPath(repoRoot)
	persistedRefs, err := storage.ReadAll(refsPath)
	if err != nil {
		exitWithError(ExitDataError, "reading existing refs: %v", err)
	}

	var newRefs []reference.Reference
	var warnings []importer.ImportWarning
	var parseErrors []error
	var apiRefs map[string]importer.APIReference
	switch {
	case importFrom != "":
		if importFrom != "paperpile-api" {
			exitWithError(ExitError, "unknown --from: %s (want paperpile-api)", importFrom)
		}
		if len(args) > 0 || importFormat != "" {
			exitWithError(ExitError, "--from takes no file and no --format")
		}
		newRefs, warnings, parseErrors, apiRefs = fetchPaperpileAPI(persistedRefs)
	case importFormat != "paperpile":
		exitWithError(ExitError, "give --from paperpile-api, or --format paperpile and a file")
	case len(args) != 1:
		exitWithError(ExitError, "--format paperpile needs a file")
	case importAll:
		exitWithError(ExitError, "--all needs --from paperpile-api")
	default:
		newRefs, warnings, parseErrors = parseImportFile(args[0])
	}

	// Process imports and classify each reference
	stats, details, resultRefs := processImports(newRefs, persistedRefs)
	if apiRefs != nil {
		locatePDFs(mustLoadConfig(repoRoot), apiRefs, persistedRefs, resultRefs)
	}

	// Add parse errors to skipped count
	errStrs := errorsToStrings(parseErrors)
	stats.skipped += len(parseErrors)

	// Report results (dry-run or actual)
	if importDryRun {
		reportDryRun(stats, details, warnings, errStrs)
		return nil
	}

	// Actually perform the import
	if err := persistImports(refsPath, persistedRefs, resultRefs); err != nil {
		exitWithError(ExitError, "writing refs: %v", err)
	}

	reportImportResults(stats, warnings, errStrs)
	return nil
}

// printWarnings writes a human-readable summary of fallback warnings to stderr.
// Stderr is used so the warnings are visible even when stdout is consumed by
// `jq` or similar; they're surfaced in both human and JSON modes.
func printWarnings(warnings []importer.ImportWarning, dryRun bool) {
	if len(warnings) == 0 {
		return
	}
	verb := "Imported"
	if dryRun {
		verb = "Would import"
	}
	fmt.Fprintf(os.Stderr, "\n%s %d entries with missing fields filled in (use --strict to drop them instead):\n", verb, len(warnings))
	for _, w := range warnings {
		fmt.Fprintf(os.Stderr, "  - %s\n", w.String())
	}
}

// parseImportFile reads and parses the import file.
func parseImportFile(path string) ([]reference.Reference, []importer.ImportWarning, []error) {
	data, err := os.ReadFile(path)
	if err != nil {
		exitWithError(ExitError, "reading file: %v", err)
	}

	newRefs, warnings, parseErrors := importer.ParsePaperpile(data, importStrict)
	if len(parseErrors) > 0 && len(newRefs) == 0 {
		exitWithError(ExitDataError, "failed to parse any references: %v", parseErrors[0])
	}

	return newRefs, warnings, parseErrors
}

// fetchPaperpileAPI reads references from the Paperpile API: the newest pages
// until one holds only papers already imported, or every page with --all. It
// also returns the fetched records by Paperpile ID, for locatePDFs.
func fetchPaperpileAPI(persistedRefs []reference.Reference) ([]reference.Reference, []importer.ImportWarning, []error, map[string]importer.APIReference) {
	key := config.GetPaperpileAPIKey()
	if key == "" {
		exitWithError(ExitConfigError, "no Paperpile API key: set BIP_PAPERPILE_API_KEY in ~/.config/bip/secrets.env (see /bip-lit-import)")
	}
	known := make(map[string]bool)
	for _, r := range persistedRefs {
		if r.Source.Type == "paperpile" {
			known[r.Source.ID] = true
		}
	}
	client := &http.Client{Timeout: importer.PaperpileAPITimeout}
	fetched, err := importer.FetchPaperpileAPI(client, importer.PaperpileAPIBaseURL, key, stopWhenAllKnown(known, importAll))
	if err != nil {
		exitWithError(ExitError, "%v", err)
	}
	byID := make(map[string]importer.APIReference, len(fetched))
	for _, r := range fetched {
		byID[r.ID] = r
	}
	refs, warnings, errs := importer.ParsePaperpileAPI(fetched, importStrict)
	return refs, warnings, errs, byID
}

// stopWhenAllKnown returns the paging stop rule: stop after a page that holds
// only papers already imported, or never with all.
func stopWhenAllKnown(known map[string]bool, all bool) func([]importer.APIReference) bool {
	return func(page []importer.APIReference) bool {
		if all {
			return false
		}
		for _, r := range page {
			if !known[r.ID] {
				return false
			}
		}
		return true
	}
}

// locatePDFs sets PDFPath on each imported reference that has no PDF path yet,
// new or stored, when the file Paperpile most likely wrote exists under the
// PDF root. Without a PDF root it does nothing.
func locatePDFs(cfg *config.Config, apiRefs map[string]importer.APIReference, persistedRefs []reference.Reference, actions []storage.RefWithAction) {
	root := cfg.ResolvedPDFRoot()
	if root == "" {
		return
	}
	root = config.ExpandPath(root)
	for i, a := range actions {
		if a.Ref.PDFPath != "" || (a.Action == "update" && persistedRefs[a.ExistingIdx].PDFPath != "") {
			continue
		}
		guess := importer.GuessPDFPath(apiRefs[a.Ref.Source.ID])
		if guess == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, guess)); err == nil {
			actions[i].Ref.PDFPath = guess
		}
	}
}

// processImports classifies each reference and builds the action list.
func processImports(newRefs, persistedRefs []reference.Reference) (importStats, []ImportDetail, []storage.RefWithAction) {
	// Build a working set that includes both persisted refs AND in-progress imports.
	// This enables deduplication within a single import batch.
	workingRefSet := make([]reference.Reference, len(persistedRefs))
	copy(workingRefSet, persistedRefs)

	var stats importStats
	var details []ImportDetail
	var resultRefs []storage.RefWithAction

	for _, newRef := range newRefs {
		action := classifyImport(workingRefSet, newRef)

		switch action.action {
		case "new":
			newRef.ID = storage.GenerateUniqueID(workingRefSet, newRef.ID)
			resultRefs = append(resultRefs, storage.RefWithAction{Ref: newRef, Action: "new"})
			workingRefSet = append(workingRefSet, newRef)
			stats.newCount++
		case "update":
			// If existingIdx is within persistedRefs bounds, it's a match against
			// an already-persisted reference. Otherwise, it matched something we
			// added earlier in this same import batch (workingRefSet grows as we go).
			if action.existingIdx < len(persistedRefs) {
				resultRefs = append(resultRefs, storage.RefWithAction{Ref: newRef, Action: "update", ExistingIdx: action.existingIdx})
				stats.updated++
				newRef.ID = persistedRefs[action.existingIdx].ID // the merge keeps the stored ID
			} else {
				// DOI/ID match within batch - skip as duplicate
				stats.skipped++
				action.action = "skip"
				action.reason = "duplicate_in_batch"
			}
		case "skip":
			stats.skipped++
		}

		details = append(details, ImportDetail{
			ID:     newRef.ID,
			Action: action.action,
			Title:  truncateString(newRef.Title, ImportTitleMaxLen),
			Reason: action.reason,
		})
	}

	return stats, details, resultRefs
}

// errorsToStrings converts a slice of errors to strings.
func errorsToStrings(errs []error) []string {
	strs := make([]string, len(errs))
	for i, e := range errs {
		strs[i] = e.Error()
	}
	return strs
}

// reportDryRun outputs the dry-run results.
func reportDryRun(stats importStats, details []ImportDetail, warnings []importer.ImportWarning, errStrs []string) {
	if humanOutput {
		fmt.Println("Dry run - would import from Paperpile export...")
		fmt.Printf("  Would add:    %d new references\n", stats.newCount)
		fmt.Printf("  Would update: %d existing references (matched by DOI or ID)\n", stats.updated)
		fmt.Printf("  Would skip:   %d (errors or duplicates)\n", stats.skipped)
		printWarnings(warnings, true)
		if len(errStrs) > 0 {
			fmt.Println("\nParse errors:")
			for _, e := range errStrs {
				fmt.Printf("  - %s\n", e)
			}
		}
	} else {
		// Emit warnings to stderr even in JSON mode so the user sees them at
		// the terminal. The JSON output also carries them for programmatic use.
		printWarnings(warnings, true)
		outputJSON(DryRunResult{
			WouldAdd:    stats.newCount,
			WouldUpdate: stats.updated,
			WouldSkip:   stats.skipped,
			Warnings:    warnings,
			Errors:      errStrs,
			Details:     details,
		})
	}
}

// reportImportResults outputs the actual import results.
func reportImportResults(stats importStats, warnings []importer.ImportWarning, errStrs []string) {
	if humanOutput {
		fmt.Println("Imported from Paperpile export:")
		fmt.Printf("  Added:   %d new references\n", stats.newCount)
		fmt.Printf("  Updated: %d existing references (matched by DOI or ID)\n", stats.updated)
		fmt.Printf("  Skipped: %d (errors or duplicates)\n", stats.skipped)
		printWarnings(warnings, false)
		if len(errStrs) > 0 {
			fmt.Println("\nErrors:")
			for _, e := range errStrs {
				fmt.Printf("  - %s\n", e)
			}
		}
		// Remind user to rebuild the search index
		if stats.newCount > 0 || stats.updated > 0 {
			fmt.Println("\nRun 'bip rebuild' to update the search index.")
		}
	} else {
		printWarnings(warnings, false)
		outputJSON(ImportResult{
			New:      stats.newCount,
			Updated:  stats.updated,
			Skipped:  stats.skipped,
			Warnings: warnings,
			Errors:   errStrs,
		})
	}
}

// findByNormalizedDOI searches for a reference whose DOI normalizes to
// normDOI. normDOI must already be normalized and non-empty.
func findByNormalizedDOI(refs []reference.Reference, normDOI string) (int, bool) {
	for i, ref := range refs {
		if s2.NormalizeDOI(ref.DOI) == normDOI {
			return i, true
		}
	}
	return -1, false
}

type importAction struct {
	action      string // new, update, skip
	reason      string
	existingIdx int
}

// classifyImport determines what to do with an incoming reference.
// Panics if newRef has an empty ID, as this indicates a bug in the parser.
func classifyImport(existing []reference.Reference, newRef reference.Reference) importAction {
	// Fail-fast validation: every reference must have an ID
	if newRef.ID == "" {
		panic("classifyImport called with empty ID - parser bug")
	}

	// Check for source ID match first (prevents duplicates from re-imports)
	if newRef.Source.ID != "" {
		if idx, found := storage.FindBySourceID(existing, newRef.Source.Type, newRef.Source.ID); found {
			return importAction{
				action:      "update",
				reason:      "source_id_match",
				existingIdx: idx,
			}
		}
	}

	// Check for DOI match (secondary deduplication). Normalized so a
	// re-import with different DOI casing/prefix updates the existing
	// record instead of minting a case-variant sibling.
	if normDOI := s2.NormalizeDOI(newRef.DOI); normDOI != "" {
		if idx, found := findByNormalizedDOI(existing, normDOI); found {
			return importAction{
				action:      "update",
				reason:      "doi_match",
				existingIdx: idx,
			}
		}
	}

	// Check for ID match (tertiary deduplication)
	if idx, found := storage.FindByID(existing, newRef.ID); found {
		return importAction{
			action:      "update",
			reason:      "id_match",
			existingIdx: idx,
		}
	}

	// No match - genuinely new
	return importAction{action: "new"}
}

// persistImports writes the import results to the refs file. Updates use
// importer.MergeImported to preserve fields the importer didn't populate
// (notably PMCID/PMID/ArXivID/S2ID from `bip ncbi backfill` and `bip s2`),
// rather than wholesale-replacing the existing entry.
func persistImports(path string, existing []reference.Reference, actions []storage.RefWithAction) error {
	newRefs := make([]reference.Reference, len(existing))
	copy(newRefs, existing)

	for _, a := range actions {
		if a.Action == "update" {
			newRefs[a.ExistingIdx] = importer.MergeImported(newRefs[a.ExistingIdx], a.Ref)
		}
	}

	for _, a := range actions {
		if a.Action == "new" {
			newRefs = append(newRefs, a.Ref)
		}
	}

	return storage.WriteAll(path, newRefs)
}
