package prov

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScanPaperCites(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"main.tex": "As shown~\\citep[Thm.~2]{A2020-aa, B2021-bb}.\n" +
			"% \\cite{Commented2020-cc}\n" +
			"\\citet{A2020-aa} and \\nocite{*}\\textcite{C2022-dd} 50\\% \\cite*{E2024-ff}\n" +
			"\\citep{F2025-gg,\n  G2026-hh} \\setcitestyle{authoryear}\n" +
			"\\newcommand{\\mycite}[1]{\\cite{#1}}\n" +
			"\\input{sec/intro}\n",
		"sec/intro.tex": "\\Citeauthor{D2023-ee}\n",
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := ScanPaper(dir, "main.tex")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"A2020-aa", "B2021-bb", "C2022-dd", "E2024-ff", "F2025-gg", "G2026-hh", "D2023-ee"}
	if !reflect.DeepEqual(p.Cites, want) {
		t.Errorf("Cites = %v, want %v", p.Cites, want)
	}
}
