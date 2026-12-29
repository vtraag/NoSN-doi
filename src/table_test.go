package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustTable(t testing.TB, csv string) Table {
	t.Helper()
	table, err := parseTable(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestLookup(t *testing.T) {
	const csv = `doi,url
10.1038/a,https://repo.example/1
"10.1007/b,""c""","https://repo.example/2?x=1,2"
doi,url
10.1007/UPPER,http://repo.example/3,publishedVersion,"A source, with a comma"
"10.1007/""q""",https://repo.example/4
10.1007/last,https://repo.example/5`
	want := map[string]string{
		"10.1038/a":        "https://repo.example/1",
		"10.1038/A":        "https://repo.example/1",
		`10.1007/B,"c"`:    "https://repo.example/2?x=1,2",
		"10.1007/upper":    "http://repo.example/3",
		`10.1007/"q"`:      "https://repo.example/4",
		"10.1007/last":     "https://repo.example/5",
		"10.1038/a/":       "",
		"10.1016/whatever": "",
		"doi":              "",
		"":                 "",
	}
	for name, text := range map[string]string{"unix": csv, "windows": strings.ReplaceAll(csv, "\n", "\r\n")} {
		table := mustTable(t, text)
		for doi, url := range want {
			if got, ok := table.Lookup(doi); got != url || ok != (url != "") {
				t.Errorf("%s: Lookup(%q) = %q, %v; want %q", name, doi, got, ok, url)
			}
		}
		if len(table) != 5 {
			t.Errorf("%s: %d entries, want 5", name, len(table))
		}
	}
}

func TestBadInput(t *testing.T) {
	for name, csv := range map[string]string{
		"empty":         "",
		"only a header": "doi,url\n",
		"not a DOI":     "hello,https://a.example/\n",
		"not a URL":     "10.1007/a,javascript:alert(1)\n",
		"one column":    "10.1007/a\n",
		"open quote":    "\"10.1007/a,https://a.example/\n",
		"lone quote":    "\"\n",
	} {
		if _, err := parseTable(strings.NewReader(csv)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := LoadTable(filepath.Join(t.TempDir(), "missing.csv")); err == nil {
		t.Error("missing file: no error")
	}
}

// Three million made-up DOIs, to measure loading and lookups.
const benchmarkRows = 3_000_000

func benchmarkDOI(i int) string {
	return fmt.Sprintf("10.1007/s%05d-%03d-%05d-%d", i%50000, i%1000, i, i%10)
}

func benchmarkFile(b *testing.B) string {
	var csv strings.Builder
	csv.WriteString("doi,url\n")
	for i := range benchmarkRows {
		csv.WriteString(benchmarkDOI(i))
		switch i % 4 {
		case 0:
			fmt.Fprintf(&csv, ",https://pmc.ncbi.nlm.nih.gov/articles/PMC%d/\n", 1000000+i)
		case 1:
			fmt.Fprintf(&csv, ",https://arxiv.org/abs/%04d.%05d\n", i%2400, i%100000)
		default:
			fmt.Fprintf(&csv, ",https://repository%d.example.edu/handle/%d/%d\n", i%2000, i%2000, i)
		}
	}
	path := filepath.Join(b.TempDir(), "table.csv")
	if err := os.WriteFile(path, []byte(csv.String()), 0o644); err != nil {
		b.Fatal(err)
	}
	return path
}

func BenchmarkTable(b *testing.B) {
	path := benchmarkFile(b)
	var table Table
	b.Run("load", func(b *testing.B) {
		for range b.N {
			var err error
			if table, err = LoadTable(path); err != nil {
				b.Fatal(err)
			}
		}
	})
	dois := make([]string, 1<<16)
	for i := range dois {
		dois[i] = benchmarkDOI(i * 45)
	}
	b.Run("hit", func(b *testing.B) {
		for i := range b.N {
			if _, ok := table.Lookup(dois[i%len(dois)]); !ok {
				b.Fatal("missing")
			}
		}
	})
	b.Run("miss", func(b *testing.B) {
		for range b.N {
			table.Lookup("10.1016/j.cell.2020.01.001")
		}
	})
}
