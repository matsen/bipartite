package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/matsen/bipartite/internal/reference"
)

// fakePaperpile serves GET/POST /folders and GET/PATCH /references/{id} from
// in-memory state, and records each PATCH body by reference ID.
type fakePaperpile struct {
	folders map[string]string   // name -> id
	refs    map[string][]string // reference id -> folder ids
	trashed map[string]bool
	patches map[string][]string
}

func (f *fakePaperpile) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer k" {
		http.Error(w, "bad key", http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == "/folders" && r.Method == http.MethodGet:
		var data []map[string]any
		for name, id := range f.folders {
			data = append(data, map[string]any{"id": id, "name": name, "parent": nil})
		}
		json.NewEncoder(w).Encode(map[string]any{"data": data})
	case r.URL.Path == "/folders" && r.Method == http.MethodPost:
		var body struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
			http.Error(w, "bad folder body", http.StatusBadRequest)
			return
		}
		f.folders[body.Name] = "new-" + body.Name
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{}`)
	case strings.HasPrefix(r.URL.Path, "/references/"):
		id := strings.TrimPrefix(r.URL.Path, "/references/")
		folders, ok := f.refs[id]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPatch {
			var body struct {
				Folders []string `json:"folders"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Folders == nil {
				http.Error(w, "bad patch body", http.StatusBadRequest)
				return
			}
			f.patches[id] = body.Folders
			f.refs[id] = body.Folders
		}
		resp := map[string]any{"id": id, "trashed": f.trashed[id]}
		if folders != nil {
			resp["folders"] = folders
		}
		json.NewEncoder(w).Encode(resp)
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusTeapot)
	}
}

func newFake() *fakePaperpile {
	return &fakePaperpile{
		folders: map[string]string{"other": "f-other"},
		refs:    map[string][]string{"p1": {"f-other"}, "p2": {}, "p3": {}},
		trashed: map[string]bool{"p3": true},
		patches: map[string][]string{},
	}
}

var folderTestRefs = map[string]reference.Reference{
	"One2020-aa":   {ID: "One2020-aa", Source: reference.ImportSource{Type: "paperpile", ID: "p1"}},
	"Two2021-bb":   {ID: "Two2021-bb", Source: reference.ImportSource{Type: "paperpile", ID: "p2"}},
	"Trash2022-cc": {ID: "Trash2022-cc", Source: reference.ImportSource{Type: "paperpile", ID: "p3"}},
	"Gone2023-dd":  {ID: "Gone2023-dd", Source: reference.ImportSource{Type: "paperpile", ID: "p4"}},
	"S2only-ee":    {ID: "S2only-ee", Source: reference.ImportSource{Type: "s2", ID: "x"}},
}

var folderTestCites = []string{"One2020-aa", "Two2021-bb", "Trash2022-cc", "Gone2023-dd", "S2only-ee", "Missing-ff"}

func TestFileCitesInFolderCreatesAndKeepsOtherFolders(t *testing.T) {
	fake := newFake()
	srv := httptest.NewServer(fake)
	defer srv.Close()

	res, err := fileCitesInFolder(srv.Client(), srv.URL, "k", "paper", folderTestCites, folderTestRefs, false)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Created || fake.folders["paper"] != "new-paper" {
		t.Errorf("folder not created: %+v", res)
	}
	wantPatches := map[string][]string{"p1": {"f-other", "new-paper"}, "p2": {"new-paper"}}
	if !reflect.DeepEqual(fake.patches, wantPatches) {
		t.Errorf("patches = %v, want %v", fake.patches, wantPatches)
	}
	if !reflect.DeepEqual(res.Added, []string{"One2020-aa", "Two2021-bb"}) ||
		!reflect.DeepEqual(res.TrashedInPaperpile, []string{"Trash2022-cc"}) ||
		!reflect.DeepEqual(res.NotInPaperpile, []string{"Gone2023-dd", "S2only-ee"}) ||
		!reflect.DeepEqual(res.NotInLibrary, []string{"Missing-ff"}) {
		t.Errorf("result = %+v", res)
	}

	again, err := fileCitesInFolder(srv.Client(), srv.URL, "k", "paper", folderTestCites, folderTestRefs, false)
	if err != nil {
		t.Fatal(err)
	}
	if again.Created || len(again.Added) != 0 || again.AlreadyFiled != 2 {
		t.Errorf("second run = %+v, want nothing added and 2 already filed", again)
	}
}

func TestFileCitesInFolderDryRunWritesNothing(t *testing.T) {
	fake := newFake()
	srv := httptest.NewServer(fake)
	defer srv.Close()

	res, err := fileCitesInFolder(srv.Client(), srv.URL, "k", "paper", folderTestCites, folderTestRefs, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.folders["paper"]; ok || len(fake.patches) != 0 {
		t.Errorf("dry run wrote: folders=%v patches=%v", fake.folders, fake.patches)
	}
	if !res.Created || !reflect.DeepEqual(res.Added, []string{"One2020-aa", "Two2021-bb"}) {
		t.Errorf("dry run result = %+v, want would-create and 2 to add", res)
	}
}

func TestFileCitesInFolderRefusesMissingFolderList(t *testing.T) {
	fake := newFake()
	fake.refs["p2"] = nil // the response then has no "folders" field
	srv := httptest.NewServer(fake)
	defer srv.Close()

	_, err := fileCitesInFolder(srv.Client(), srv.URL, "k", "other", []string{"Two2021-bb"}, folderTestRefs, false)
	if err == nil || len(fake.patches) != 0 {
		t.Errorf("err = %v, patches = %v; want an error and no write", err, fake.patches)
	}
}
