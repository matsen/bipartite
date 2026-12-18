package main

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/matsen/bipartite/internal/config"
	"github.com/matsen/bipartite/internal/importer"
	"github.com/matsen/bipartite/internal/prov"
	"github.com/matsen/bipartite/internal/reference"
	"github.com/matsen/bipartite/internal/storage"
	"github.com/spf13/cobra"
)

var (
	paperpileFolderName   string
	paperpileFolderMain   string
	paperpileFolderDryRun bool
)

func init() {
	paperpileFolderCmd.Flags().StringVar(&paperpileFolderName, "name", "", "Folder name (default: the paper directory's name without -tex)")
	paperpileFolderCmd.Flags().StringVar(&paperpileFolderMain, "main", "main.tex", "Main TeX file, relative to the paper directory")
	paperpileFolderCmd.Flags().BoolVar(&paperpileFolderDryRun, "dry-run", false, "Show what would be filed without writing to Paperpile")
	paperpileCmd.AddCommand(paperpileFolderCmd)
	rootCmd.AddCommand(paperpileCmd)
}

var paperpileCmd = &cobra.Command{
	Use:   "paperpile",
	Short: "Write to the Paperpile library",
}

var paperpileFolderCmd = &cobra.Command{
	Use:   "folder [paper-dir]",
	Short: "File a paper's citations into its Paperpile folder",
	Long: `File every reference a paper cites into a Paperpile folder named after the
paper, creating the folder if it is missing.

The paper directory defaults to the current one. The folder name is its name
without a -tex suffix: larch3-tex files into larch3. Citations come from
main.tex and the files it \inputs, comments excluded. Each key is looked up in
the bip library, so a paper must be imported from Paperpile first. The command
only adds: it never removes a paper from the folder.

Writing needs a Paperpile API key with write scope in
$BIP_PAPERPILE_WRITE_API_KEY or ~/.config/bip/secrets.env; --dry-run can use
the read key.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runPaperpileFolder,
}

// FolderResult reports what bip paperpile folder did or would do.
type FolderResult struct {
	Folder             string   `json:"folder"`
	Created            bool     `json:"created"`
	Cited              int      `json:"cited"`
	Added              []string `json:"added"`
	AlreadyFiled       int      `json:"already_filed"`
	NotInLibrary       []string `json:"not_in_library,omitempty"`
	NotInPaperpile     []string `json:"not_in_paperpile,omitempty"`
	TrashedInPaperpile []string `json:"trashed_in_paperpile,omitempty"`
	DryRun             bool     `json:"dry_run,omitempty"`
}

func runPaperpileFolder(cmd *cobra.Command, args []string) error {
	dir := "."
	if len(args) == 1 {
		dir = args[0]
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		exitWithError(ExitError, "%v", err)
	}
	name := paperpileFolderName
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(dir), "-tex")
	}
	paper, err := prov.ScanPaper(dir, paperpileFolderMain)
	if err != nil {
		exitWithError(ExitDataError, "reading the paper: %v", err)
	}

	key := config.GetPaperpileWriteAPIKey()
	if key == "" && paperpileFolderDryRun {
		key = config.GetPaperpileAPIKey()
	}
	if key == "" {
		exitWithError(ExitConfigError, "no Paperpile write key: set BIP_PAPERPILE_WRITE_API_KEY in ~/.config/bip/secrets.env (see /bip-lit-import)")
	}

	refs, err := storage.ReadAll(config.RefsPath(mustFindRepository()))
	if err != nil {
		exitWithError(ExitDataError, "reading refs: %v", err)
	}
	byID := make(map[string]reference.Reference, len(refs))
	for _, r := range refs {
		byID[r.ID] = r
	}

	client := &http.Client{Timeout: importer.PaperpileAPITimeout}
	res, err := fileCitesInFolder(client, importer.PaperpileAPIBaseURL, key, name, paper.Cites, byID, paperpileFolderDryRun)
	if err != nil {
		exitWithError(ExitError, "%v", err)
	}

	if !humanOutput {
		return outputJSON(res)
	}
	verb, created := "Added", "Created"
	if res.DryRun {
		verb, created = "Would add", "Would create"
	}
	if res.Created {
		outputHuman("%s folder %s\n", created, res.Folder)
	}
	outputHuman("Folder %s: %d cited, %d already filed\n", res.Folder, res.Cited, res.AlreadyFiled)
	if len(res.Added) > 0 {
		outputHuman("%s %d: %s\n", verb, len(res.Added), strings.Join(res.Added, ", "))
	}
	for _, l := range []struct {
		label string
		keys  []string
	}{
		{"Not in the bip library", res.NotInLibrary},
		{"Not from Paperpile", res.NotInPaperpile},
		{"In the Paperpile trash", res.TrashedInPaperpile},
	} {
		if len(l.keys) > 0 {
			outputHuman("%s (%d): %s\n", l.label, len(l.keys), strings.Join(l.keys, ", "))
		}
	}
	return nil
}

// fileCitesInFolder adds each cited reference to the folder called name,
// creating it unless dryRun. A reference keeps its other folders.
func fileCitesInFolder(client *http.Client, baseURL, key, name string, cites []string, byID map[string]reference.Reference, dryRun bool) (FolderResult, error) {
	res := FolderResult{Folder: name, Cited: len(cites), Added: []string{}, DryRun: dryRun}
	folderID, err := findPaperpileFolder(client, baseURL, key, name)
	if err != nil {
		return res, err
	}
	if folderID == "" {
		res.Created = true
		if !dryRun {
			if err := importer.CreatePaperpileFolder(client, baseURL, key, name); err != nil {
				return res, err
			}
			if folderID, err = findPaperpileFolder(client, baseURL, key, name); err != nil {
				return res, err
			}
			if folderID == "" {
				return res, fmt.Errorf("created folder %q but cannot find it", name)
			}
		}
	}
	for _, citekey := range cites {
		ref, ok := byID[citekey]
		if !ok {
			res.NotInLibrary = append(res.NotInLibrary, citekey)
			continue
		}
		if ref.Source.Type != "paperpile" || ref.Source.ID == "" {
			res.NotInPaperpile = append(res.NotInPaperpile, citekey)
			continue
		}
		pp, err := importer.GetPaperpileReferenceFolders(client, baseURL, key, ref.Source.ID)
		if errors.Is(err, importer.ErrPaperpileNotFound) {
			res.NotInPaperpile = append(res.NotInPaperpile, citekey)
			continue
		}
		if err != nil {
			return res, fmt.Errorf("%s: %w", citekey, err)
		}
		if pp.Trashed {
			res.TrashedInPaperpile = append(res.TrashedInPaperpile, citekey)
			continue
		}
		if folderID != "" && slices.Contains(pp.Folders, folderID) {
			res.AlreadyFiled++
			continue
		}
		if !dryRun {
			if err := importer.SetPaperpileReferenceFolders(client, baseURL, key, ref.Source.ID, append(pp.Folders, folderID)); err != nil {
				return res, fmt.Errorf("%s: %w", citekey, err)
			}
		}
		res.Added = append(res.Added, citekey)
	}
	return res, nil
}

// findPaperpileFolder returns the ID of the folder called name, or "" if there
// is none. Two folders with that name are an error, since either could be meant.
func findPaperpileFolder(client *http.Client, baseURL, key, name string) (string, error) {
	folders, err := importer.ListPaperpileFolders(client, baseURL, key)
	if err != nil {
		return "", err
	}
	id := ""
	for _, f := range folders {
		if f.Name != name {
			continue
		}
		if id != "" {
			return "", fmt.Errorf("two Paperpile folders are named %q: rename one in Paperpile", name)
		}
		id = f.ID
	}
	return id, nil
}
