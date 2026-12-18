package importer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/matsen/bipartite/internal/reference"
)

// ErrPaperpileNotFound is returned when the API answers 404.
var ErrPaperpileNotFound = errors.New("paperpile API: not found")

// PaperpileAPIBaseURL is the Paperpile REST API root.
const PaperpileAPIBaseURL = "https://api.paperpile.com/v1"

// PaperpileAPITimeout bounds each API request, so a stalled connection fails.
const PaperpileAPITimeout = 60 * time.Second

// paperpileAPIPageSize is the largest page the API accepts.
const paperpileAPIPageSize = 100

// APIReference is one reference as the Paperpile REST API returns it, with
// folders, labels and files expanded.
type APIReference struct {
	ID        string         `json:"id"`
	Citekey   string         `json:"citekey"`
	DOI       string         `json:"doi"`
	Title     string         `json:"title"`
	Abstract  string         `json:"abstract"`
	Journal   string         `json:"journal"`
	Booktitle string         `json:"booktitle"`
	Volume    string         `json:"volume"`
	Issue     string         `json:"issue"`
	Pages     string         `json:"pages"`
	PMID      FlexibleString `json:"pmid"`
	Published string         `json:"published"` // "2023", "2023-10" or "2023-10-05"
	Author    []APIAuthor    `json:"author"`
	Note      string         `json:"note"`
	URL       string         `json:"url"` // newline-separated
	Folders   []APINamed     `json:"folders"`
	Labels    []APINamed     `json:"labels"`
	Files     []APIFile      `json:"files"`
}

// APIAuthor is a person (given/family) or a collective (name).
type APIAuthor struct {
	Given  string `json:"given"`
	Family string `json:"family"`
	Name   string `json:"name"`
	ORCID  string `json:"orcid"`
}

// last is the family name, or a collective's name.
func (a APIAuthor) last() string {
	if a.Family != "" {
		return a.Family
	}
	return a.Name
}

// APINamed is an expanded folder or label.
type APINamed struct {
	Name string `json:"name"`
}

// APIFile is an expanded file attachment.
type APIFile struct {
	Primary bool `json:"primary"`
}

// HasPDF reports whether the reference has a primary PDF.
func (r APIReference) HasPDF() bool {
	for _, f := range r.Files {
		if f.Primary {
			return true
		}
	}
	return false
}

// FetchPaperpileAPI pages through the library, newest added first. After each
// page it calls stop, and it ends when stop returns true or the pages run out.
func FetchPaperpileAPI(client *http.Client, baseURL, key string, stop func(page []APIReference) bool) ([]APIReference, error) {
	var all []APIReference
	cursor := ""
	for {
		q := url.Values{}
		q.Set("limit", strconv.Itoa(paperpileAPIPageSize))
		q.Set("sort", "date_added")
		q.Set("order", "desc")
		for _, e := range []string{"folders", "labels", "files"} {
			q.Add("expand", e)
		}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var page struct {
			Cursor string         `json:"cursor"`
			Data   []APIReference `json:"data"`
		}
		if err := getPaperpileJSON(client, baseURL+"/references?"+q.Encode(), key, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.Cursor == "" || stop(page.Data) {
			return all, nil
		}
		cursor = page.Cursor
	}
}

// getPaperpileJSON GETs one URL into out, waiting out a 429 as Retry-After asks.
func getPaperpileJSON(client *http.Client, u, key string, out any) error {
	return doPaperpileJSON(client, http.MethodGet, u, key, nil, out)
}

// doPaperpileJSON sends one API request with an optional JSON body, retries on
// a rate limit, and decodes the response into out unless out is nil.
func doPaperpileJSON(client *http.Client, method, u, key string, body any, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest(method, u, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+key)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("paperpile API: %w", err)
		}
		respBody, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("paperpile API: reading response: %w", err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < 3 {
			wait, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			time.Sleep(time.Duration(max(wait, 1)) * time.Second)
			continue
		}
		if resp.StatusCode == http.StatusNotFound {
			return fmt.Errorf("%w: %s", ErrPaperpileNotFound, u)
		}
		if resp.StatusCode/100 != 2 {
			return fmt.Errorf("paperpile API: HTTP %d: %.200s", resp.StatusCode, respBody)
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(respBody, out)
	}
}

// ParsePaperpileAPI converts API references the way ParsePaperpile converts an
// export. The API gives no Drive path for a PDF, so PDFPath is left empty.
func ParsePaperpileAPI(refs []APIReference, strict bool) ([]reference.Reference, []ImportWarning, []error) {
	var out []reference.Reference
	var warnings []ImportWarning
	var errs []error
	for i, r := range refs {
		ref, w, err := paperpileEntryToReference(apiToEntry(r), strict)
		if err != nil {
			errs = append(errs, fmt.Errorf("entry %d (%s): %w", i+1, r.Citekey, err))
			continue
		}
		out = append(out, ref)
		if w != nil {
			warnings = append(warnings, *w)
		}
	}
	return out, warnings, errs
}

// apiToEntry maps an API reference onto the export's shape.
func apiToEntry(r APIReference) PaperpileEntry {
	e := PaperpileEntry{
		ID:        r.ID,
		Citekey:   r.Citekey,
		DOI:       r.DOI,
		Title:     r.Title,
		Abstract:  r.Abstract,
		Journal:   r.Journal,
		Booktitle: r.Booktitle,
		Volume:    r.Volume,
		Issue:     r.Issue,
		Pages:     r.Pages,
		PMID:      r.PMID,
		Note:      r.Note,
	}
	parts := strings.SplitN(r.Published, "-", 3)
	e.Published.Year = FlexibleString(parts[0])
	if len(parts) > 1 {
		e.Published.Month = FlexibleString(parts[1])
	}
	if len(parts) > 2 {
		e.Published.Day = FlexibleString(parts[2])
	}
	// The API sends every author of some records, often those with a
	// collective author, with no name at all. Such a list is not trusted:
	// left empty, it keeps the stored authors on update and flags a new entry.
	for _, a := range r.Author {
		if a.last() == "" {
			e.Author = nil
			break
		}
		e.Author = append(e.Author, PaperpileAuthor{First: a.Given, Last: a.last(), ORCID: a.ORCID})
	}
	for _, u := range strings.Split(r.URL, "\n") {
		if u = strings.TrimSpace(u); u != "" {
			e.URL = append(e.URL, u)
		}
	}
	for _, f := range r.Folders {
		e.FoldersNamed = append(e.FoldersNamed, f.Name)
	}
	for _, l := range r.Labels {
		e.LabelsNamed = append(e.LabelsNamed, l.Name)
	}
	return e
}

// Paperpile names a PDF in Drive "<who> <year> - <title>.pdf" and cuts a name
// longer than pdfNameMax bytes to its head, " ... ", and the title's last
// pdfNameTail characters. Measured against 8451 stored paths, the guess
// matches 93% exactly, so a caller checks that the file exists.
const (
	pdfNameMax  = 146
	pdfNameTail = 69
)

// GuessPDFPath returns the Drive path, relative to the PDF root, that
// Paperpile most likely gave the reference's PDF, or "" when it has no PDF
// or no named author.
func GuessPDFPath(r APIReference) string {
	var lasts []string
	for _, a := range r.Author {
		if a.last() != "" {
			lasts = append(lasts, a.last())
		}
	}
	if !r.HasPDF() || len(lasts) == 0 {
		return ""
	}
	who := lasts[0]
	switch {
	case len(lasts) == 2:
		who += " and " + lasts[1]
	case len(lasts) > 2:
		who += " et al."
	}
	year, _, _ := strings.Cut(r.Published, "-")
	initial := []rune(pdfNameClean(who))
	if year == "" || len(initial) == 0 {
		return ""
	}
	prefix := who + " " + year + " - "
	title := []rune(pdfNameClean(r.Title))
	name := prefix + string(title)
	if len(name) > pdfNameMax {
		head := max(pdfNameMax-len([]rune(prefix))-len(" ... ")-pdfNameTail, 0)
		name = prefix + string(title[:min(head, len(title))]) + " ... " + string(title[max(len(title)-pdfNameTail, 0):])
	}
	return "All Papers/" + strings.ToUpper(string(initial[:1])) + "/" + pdfNameClean(name) + ".pdf"
}

// pdfNameClean applies the character replacements Paperpile makes in a file
// name, and collapses runs of spaces.
func pdfNameClean(s string) string {
	s = strings.NewReplacer(":", " -", "/", "-", "?", "", `"`, "'").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
