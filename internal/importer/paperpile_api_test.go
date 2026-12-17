package importer

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/matsen/bipartite/internal/reference"
)

func TestFetchPaperpileAPIPagesUntilStop(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("Authorization = %q", r.Header.Get("Authorization"))
		}
		queries = append(queries, r.URL.RawQuery)
		switch r.URL.Query().Get("cursor") {
		case "":
			fmt.Fprint(w, `{"cursor":"c2","data":[{"id":"a"},{"id":"b"}]}`)
		case "c2":
			fmt.Fprint(w, `{"cursor":"c3","data":[{"id":"c"}]}`)
		default:
			t.Errorf("fetched past the stop: %s", r.URL.RawQuery)
			fmt.Fprint(w, `{"data":[]}`)
		}
	}))
	defer srv.Close()

	stop := func(page []APIReference) bool { return page[0].ID == "c" }
	got, err := FetchPaperpileAPI(srv.Client(), srv.URL, "k", stop)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d references, want 3", len(got))
	}
	q := queries[0]
	for _, want := range []string{"sort=date_added", "order=desc", "limit=100", "expand=folders", "expand=labels", "expand=files"} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q lacks %s", q, want)
		}
	}
}

func TestFetchPaperpileAPIReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"code":"unauthorized"}}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := FetchPaperpileAPI(srv.Client(), srv.URL, "bad", func([]APIReference) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
}

func TestParsePaperpileAPI(t *testing.T) {
	refs, warnings, errs := ParsePaperpileAPI([]APIReference{{
		ID:        "uuid-1",
		Citekey:   "Lubow2023-tp",
		Title:     "Single B cell transcriptomics",
		Published: "2023-10",
		Author: []APIAuthor{
			{Given: "Jay", Family: "Lubow"},
			{Name: "IMGT Consortium"},
		},
		URL:     "https://a.example\nhttps://b.example",
		Folders: []APINamed{{Name: "my papers"}},
		Labels:  []APINamed{{Name: "bcr"}},
	}}, false)
	if len(errs) != 0 || len(warnings) != 0 {
		t.Fatalf("errs %v, warnings %v", errs, warnings)
	}
	r := refs[0]
	if r.ID != "Lubow2023-tp" || r.Source != (reference.ImportSource{Type: "paperpile", ID: "uuid-1"}) {
		t.Errorf("ID %q, Source %+v", r.ID, r.Source)
	}
	if r.Published != (reference.PublicationDate{Year: 2023, Month: 10}) {
		t.Errorf("Published = %+v", r.Published)
	}
	wantAuthors := []reference.Author{{First: "Jay", Last: "Lubow"}, {Last: "IMGT Consortium"}}
	if !reflect.DeepEqual(r.Authors, wantAuthors) {
		t.Errorf("Authors = %+v", r.Authors)
	}
	if r.URL != "https://a.example" {
		t.Errorf("URL = %q", r.URL)
	}
	if !reflect.DeepEqual(r.Tags, []string{"bcr", "my papers"}) {
		t.Errorf("Tags = %v", r.Tags)
	}
	if r.PDFPath != "" {
		t.Errorf("PDFPath = %q, want empty", r.PDFPath)
	}
}

// TestParsePaperpileAPINamelessAuthorsAreMissing checks that one nameless
// author voids the list: the API sends a consortium paper's 25 authors as the
// consortium plus 24 empty names.
func TestParsePaperpileAPINamelessAuthorsAreMissing(t *testing.T) {
	_, warnings, _ := ParsePaperpileAPI([]APIReference{{
		ID: "u", Citekey: "X2009-aa", Title: "T", Published: "2009",
		Author: []APIAuthor{{Name: ""}, {Name: "MOPH-TAVEG Investigators"}, {Name: ""}},
	}}, false)
	if len(warnings) != 1 || !reflect.DeepEqual(warnings[0].Fields, []string{"author"}) {
		t.Fatalf("warnings = %+v, want one for author", warnings)
	}
}

func TestGuessPDFPath(t *testing.T) {
	pdf := []APIFile{{Primary: true}}
	long := "Specificity and mutagenesis bias of the mycobacterial alternative mismatch repair analyzed by mutation accumulation studies"
	tests := []struct {
		name string
		ref  APIReference
		want string
	}{
		{"one author", APIReference{Author: []APIAuthor{{Family: "Snoek"}}, Published: "2012-01", Title: "Practical", Files: pdf},
			"All Papers/S/Snoek 2012 - Practical.pdf"},
		{"two authors and a colon", APIReference{Author: []APIAuthor{{Family: "Zanini"}, {Family: "Neher"}}, Published: "2012", Title: "FFPopSim: an efficient package", Files: pdf},
			"All Papers/Z/Zanini and Neher 2012 - FFPopSim - an efficient package.pdf"},
		{"truncated title", APIReference{Author: []APIAuthor{{Family: "Castañeda-García"}, {Family: "B"}, {Family: "C"}}, Published: "2020", Title: long, Files: pdf},
			"All Papers/C/Castañeda-García et al. 2020 - Specificity and mutagenesis bias of the m ... alternative mismatch repair analyzed by mutation accumulation studies.pdf"},
		{"no PDF", APIReference{Author: []APIAuthor{{Family: "A"}}, Published: "2020", Title: "T"}, ""},
		{"no named author", APIReference{Author: []APIAuthor{{Name: ""}}, Published: "2020", Title: "T", Files: pdf}, ""},
		{"name that cleans to nothing", APIReference{Author: []APIAuthor{{Family: "?"}}, Published: "2020", Title: "T", Files: pdf}, ""},
		{"no year", APIReference{Author: []APIAuthor{{Family: "A"}}, Title: "T", Files: pdf}, ""},
	}
	for _, tt := range tests {
		if got := GuessPDFPath(tt.ref); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}

func TestMergeImportedKeepsIDAndDropsSentinels(t *testing.T) {
	existing := reference.Reference{
		ID:      "Lakner2008-aa",
		Title:   "Efficiency of MCMC tree proposals",
		Authors: []reference.Author{{First: "Clemens", Last: "Lakner"}},
		Tags:    []string{"phylo"},
		Source:  reference.ImportSource{Type: "paperpile", ID: "old"},
	}
	incoming := reference.Reference{
		ID:        "Lakner2008-wu",
		Title:     "Efficiency of MCMC tree proposals",
		Authors:   []reference.Author{{Last: UnknownAuthor}},
		Published: reference.PublicationDate{Year: 2008},
		Tags:      []string{IncompleteTag},
		Source:    reference.ImportSource{Type: "paperpile", ID: "new"},
	}
	got := MergeImported(existing, incoming)
	if got.ID != "Lakner2008-aa" {
		t.Errorf("ID = %q, want the stored ID", got.ID)
	}
	if got.Source.ID != "new" {
		t.Errorf("Source.ID = %q, want the import's", got.Source.ID)
	}
	if !reflect.DeepEqual(got.Authors, existing.Authors) {
		t.Errorf("Authors = %+v, want the stored ones", got.Authors)
	}
	if !reflect.DeepEqual(got.Tags, []string{"phylo"}) {
		t.Errorf("Tags = %v, want [phylo] without %s", got.Tags, IncompleteTag)
	}

	stillIncomplete := MergeImported(reference.Reference{ID: "x"}, incoming)
	if !reflect.DeepEqual(stillIncomplete.Tags, []string{IncompleteTag}) {
		t.Errorf("Tags = %v, want [%s] when nothing fills the author", stillIncomplete.Tags, IncompleteTag)
	}
}
