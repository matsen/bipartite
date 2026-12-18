package export

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/matsen/bipartite/internal/s2"
)

// BibTeXIndex indexes existing BibTeX entries for deduplication.
type BibTeXIndex struct {
	// Keys maps citation keys to true for existence check
	Keys map[string]bool
	// DOIs maps DOI values to citation keys
	DOIs map[string]string
}

// NewBibTeXIndex creates an empty BibTeX index.
func NewBibTeXIndex() *BibTeXIndex {
	return &BibTeXIndex{
		Keys: make(map[string]bool),
		DOIs: make(map[string]string),
	}
}

// HasEntry returns true if the entry already exists (by DOI or key).
// DOI is the primary match; citation key is the fallback if no DOI.
func (idx *BibTeXIndex) HasEntry(key, doi string) bool {
	// Primary: match by DOI if available
	if doi != "" {
		if _, exists := idx.DOIs[s2.NormalizeDOI(doi)]; exists {
			return true
		}
	}

	// Fallback: match by citation key
	return idx.Keys[key]
}

// ParseBibTeXFile builds an index from an existing .bib file.
// Returns an empty index if the file doesn't exist or is empty.
func ParseBibTeXFile(path string) (*BibTeXIndex, error) {
	idx := NewBibTeXIndex()

	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return idx, nil
		}
		return nil, err
	}
	defer file.Close()

	// Regex patterns
	// Match entry start: @type{key,
	entryStartRegex := regexp.MustCompile(`@\w+\{([^,]+),`)
	// Match DOI field: doi = {value} or doi = "value"
	doiFieldRegex := regexp.MustCompile(`(?i)^\s*doi\s*=\s*[\{"]([^\}"]+)[\}"]`)

	scanner := bufio.NewScanner(file)
	var currentKey string

	for scanner.Scan() {
		line := scanner.Text()

		// Check for entry start
		if matches := entryStartRegex.FindStringSubmatch(line); len(matches) > 1 {
			currentKey = strings.TrimSpace(matches[1])
			idx.Keys[currentKey] = true
		}

		// Check for DOI field
		if matches := doiFieldRegex.FindStringSubmatch(line); len(matches) > 1 {
			doi := s2.NormalizeDOI(matches[1])
			if doi != "" && currentKey != "" {
				idx.DOIs[doi] = currentKey
			}
		}
	}

	return idx, scanner.Err()
}

// AppendToBibFile appends BibTeX content to a file.
func AppendToBibFile(path, content string) error {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644)
	if err != nil {
		return err
	}
	defer file.Close()

	// Ensure we start on a new line
	_, err = file.WriteString("\n" + content)
	return err
}

// RefreshTitles rewrites the title field of each entry in content whose key
// lookup knows, to the protected title lookup returns, when the file's title
// is that title with fewer braces: same words, same spelling, and no braced
// group the new title lacks. It changes nothing else, so a hand-curated entry
// keeps its type and fields. Any other title was edited by hand; it is kept
// and its key listed in edited. An entry that never closes is an error, since
// the entries after it cannot be found.
func RefreshTitles(content string, lookup func(key string) (protected string, ok bool)) (out string, rewrote, edited []string, err error) {
	rewrote, edited = []string{}, []string{}
	var b strings.Builder
	rest := content
	for {
		loc := bibEntryStart.FindStringSubmatchIndex(rest)
		if loc == nil {
			b.WriteString(rest)
			return b.String(), rewrote, edited, nil
		}
		key := strings.TrimSpace(rest[loc[2]:loc[3]])
		braceStart := strings.IndexByte(rest[loc[0]:], '{') + loc[0]
		end := matchingBrace(rest, braceStart)
		if end < 0 {
			return "", nil, nil, fmt.Errorf("entry %s never closes", key)
		}
		entry := rest[loc[0] : end+1]
		if protected, ok := lookup(key); ok {
			if vStart, vEnd, found := titleValue(entry); found {
				current := entry[vStart+1 : vEnd-1]
				switch {
				case current == protected:
				case !onlyLessProtected(current, protected):
					edited = append(edited, key)
				default:
					entry = entry[:vStart] + "{" + protected + "}" + entry[vEnd:]
					rewrote = append(rewrote, key)
				}
			}
		}
		b.WriteString(rest[:loc[0]])
		b.WriteString(entry)
		rest = rest[end+1:]
	}
}

// onlyLessProtected reports whether current is protected with braces as a
// subset of protected: the same text once braces and spacing are ignored, and
// every braced group in current also braced in protected.
func onlyLessProtected(current, protected string) bool {
	strip := func(t string) string {
		return strings.Join(strings.Fields(strings.NewReplacer("{", "", "}", "").Replace(t)), " ")
	}
	if strip(current) != strip(protected) {
		return false
	}
	have := map[string]bool{}
	for _, g := range bracedGroups(protected) {
		have[g] = true
	}
	for _, g := range bracedGroups(current) {
		if !have[g] {
			return false
		}
	}
	return true
}

// bracedGroups returns the text of each top-level {...} group in t.
func bracedGroups(t string) []string {
	var groups []string
	for i := 0; i < len(t); i++ {
		if t[i] != '{' {
			continue
		}
		end := matchingBrace(t, i)
		if end < 0 {
			break
		}
		groups = append(groups, t[i:end+1])
		i = end
	}
	return groups
}

// titleRe finds the title field (not booktitle) at the start of a line.
var titleRe = regexp.MustCompile(`(?im)^[ \t]*title[ \t]*=[ \t]*`)

// titleValue returns the span of the title field's value in entry, delimiters
// included: a {...} group or a "..." string.
func titleValue(entry string) (start, end int, ok bool) {
	loc := titleRe.FindStringIndex(entry)
	if loc == nil || loc[1] >= len(entry) {
		return 0, 0, false
	}
	start = loc[1]
	switch entry[start] {
	case '{':
		if e := matchingBrace(entry, start); e >= 0 {
			return start, e + 1, true
		}
	case '"':
		if i := strings.IndexByte(entry[start+1:], '"'); i >= 0 {
			return start, start + i + 2, true
		}
	}
	return 0, 0, false
}

// bibEntryStart matches "@type{key," at the start of a line; group 1 is the
// key. @string, @comment and @preamble have no "key," and pass through.
var bibEntryStart = regexp.MustCompile(`(?m)^[ \t]*@\w+[ \t]*\{[ \t]*([^,\s{}=]+)[ \t]*,`)

// matchingBrace returns the index of the brace that closes the one at open,
// or -1 if it is never closed. Like BibTeX it counts every brace, escaped or
// not. titlecase.go's verbatimEnd does the same over runes for title spans.
func matchingBrace(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
