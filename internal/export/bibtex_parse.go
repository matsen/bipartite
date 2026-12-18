package export

import (
	"bufio"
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
// title knows, to the protected title title returns, when the file's title is
// the library's title up to braces and spacing. It changes nothing else, so a
// hand-curated entry keeps its type and fields. A title whose words differ from
// the library's was edited by hand, and is kept and listed in edited. It
// returns the new content, the keys it rewrote, and the keys it kept.
func RefreshTitles(content string, title func(key string) (raw, protected string, ok bool)) (out string, rewrote, edited []string) {
	var b strings.Builder
	rest := content
	for {
		loc := bibEntryStart.FindStringSubmatchIndex(rest)
		if loc == nil {
			b.WriteString(rest)
			return b.String(), rewrote, edited
		}
		key := strings.TrimSpace(rest[loc[4]:loc[5]])
		open := strings.IndexByte(rest[loc[0]:], '{') + loc[0]
		end := matchingBrace(rest, open)
		if end < 0 {
			b.WriteString(rest)
			return b.String(), rewrote, edited
		}
		entry := rest[loc[0] : end+1]
		if raw, protected, ok := title(key); ok {
			if vStart, vEnd, found := titleValue(entry); found {
				current := entry[vStart:vEnd]
				switch {
				case normalizeTitle(current) != normalizeTitle(raw):
					edited = append(edited, key)
				case current != "{"+protected+"}":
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
		for i := start + 1; i < len(entry); i++ {
			if entry[i] == '\\' {
				i++
			} else if entry[i] == '"' {
				return start, i + 1, true
			}
		}
	}
	return 0, 0, false
}

// normalizeTitle drops braces, quotes and LaTeX ties, and collapses spacing, so
// two titles compare equal when only their protection differs.
func normalizeTitle(t string) string {
	t = strings.NewReplacer("{", "", "}", "", `"`, "", "~", " ").Replace(t)
	return strings.Join(strings.Fields(t), " ")
}

// bibEntryStart matches "@type{key," at the start of a line; group 1 is the
// type and group 2 the key.
var bibEntryStart = regexp.MustCompile(`(?m)^[ \t]*@(\w+)[ \t]*\{[ \t]*([^,\s{}]+)[ \t]*,`)

// matchingBrace returns the index of the brace that closes the one at open,
// or -1 if it is never closed.
func matchingBrace(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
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
