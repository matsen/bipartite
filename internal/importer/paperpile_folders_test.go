package importer

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFindPaperpileFolder(t *testing.T) {
	for _, tc := range []struct {
		name, body, want, wantErr string
	}{
		{"found", `{"data":[{"id":"a","name":"paper"},{"id":"b","name":"other"}],"cursor":null}`, "a", ""},
		{"absent", `{"data":[{"id":"b","name":"other"}]}`, "", ""},
		{"duplicate", `{"data":[{"id":"a","name":"paper"},{"id":"b","name":"paper"}]}`, "", "two Paperpile folders"},
		{"paged", `{"data":[],"cursor":"c2"}`, "", "more than one page"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			got, err := FindPaperpileFolder(srv.Client(), srv.URL, "k", "paper")
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want one containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
