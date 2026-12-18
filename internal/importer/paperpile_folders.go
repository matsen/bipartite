package importer

import (
	"fmt"
	"net/http"
	"net/url"
)

// APIReferenceFolders is the part of a single reference that folder filing
// reads: its folder IDs and whether it is in the trash.
type APIReferenceFolders struct {
	Folders []string `json:"folders"`
	Trashed bool     `json:"trashed"`
}

// FindPaperpileFolder returns the ID of the folder called name, or "" if there
// is none. Two folders with that name are an error, since either could be meant.
func FindPaperpileFolder(client *http.Client, baseURL, key, name string) (string, error) {
	var resp struct {
		Cursor string `json:"cursor"`
		Data   []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := getPaperpileJSON(client, baseURL+"/folders", key, &resp); err != nil {
		return "", err
	}
	if resp.Cursor != "" {
		return "", fmt.Errorf("paperpile API: the folder list has more than one page, which bip does not read")
	}
	id := ""
	for _, f := range resp.Data {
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
