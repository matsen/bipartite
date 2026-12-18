package importer

import (
	"net/http"
	"net/url"
)

// APIFolder is one Paperpile folder as GET /folders returns it.
type APIFolder struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent string `json:"parent"`
}

// APIReferenceFolders is the part of a single reference that folder filing
// reads: its folder IDs and whether it is in the trash.
type APIReferenceFolders struct {
	ID      string   `json:"id"`
	Citekey string   `json:"citekey"`
	Folders []string `json:"folders"`
	Trashed bool     `json:"trashed"`
}

// ListPaperpileFolders returns every folder in the personal library.
func ListPaperpileFolders(client *http.Client, baseURL, key string) ([]APIFolder, error) {
	var resp struct {
		Data []APIFolder `json:"data"`
	}
	err := getPaperpileJSON(client, baseURL+"/folders", key, &resp)
	return resp.Data, err
}

// CreatePaperpileFolder creates a top-level folder.
func CreatePaperpileFolder(client *http.Client, baseURL, key, name string) error {
	return doPaperpileJSON(client, http.MethodPost, baseURL+"/folders", key, map[string]string{"name": name}, nil)
}

// GetPaperpileReferenceFolders reads one reference's folder IDs.
func GetPaperpileReferenceFolders(client *http.Client, baseURL, key, id string) (APIReferenceFolders, error) {
	var ref APIReferenceFolders
	err := getPaperpileJSON(client, baseURL+"/references/"+url.PathEscape(id), key, &ref)
	return ref, err
}

// SetPaperpileReferenceFolders sets one reference's folders. The API replaces
// the whole list, so folders must include the ones the reference keeps.
func SetPaperpileReferenceFolders(client *http.Client, baseURL, key, id string, folders []string) error {
	return doPaperpileJSON(client, http.MethodPatch, baseURL+"/references/"+url.PathEscape(id), key, map[string][]string{"folders": folders}, nil)
}
