package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustTable(t testing.TB, csv string) *Table {
	t.Helper()
	entries, err := readCSV(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	table, err := writeTable(filepath.Join(t.TempDir(), "table.bin"), entries)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func TestLookup(t *testing.T) {
	table := mustTable(t, `doi,url,version
10.1038/a,https://repo.example/1,publishedVersion
"10.1007/b,""c""",https://repo.example/2?x=1&y=2,
doi,url,version
10.1007/d,https://únic.example/a b/,
10.1007/e,https://solo.example,
`)
	want := map[string]string{
		"10.1038/a":        "https://repo.example/1",
		"10.1038/A":        "https://repo.example/1",
		`10.1007/B,"c"`:    "https://repo.example/2?x=1&y=2",
		"10.1007/d":        "https://%C3%BAnic.example/a%20b/",
		"10.1007/e":        "https://solo.example",
		"10.1038/a/":       "",
		"10.1016/whatever": "",
		"":                 "",
	}
	for doi, url := range want {
		if got, ok := table.Lookup(doi); got != url || ok != (url != "") {
			t.Errorf("Lookup(%q) = %q, %v; want %q", doi, got, ok, url)
		}
	}
	if table.Len() != 4 {
		t.Errorf("Len = %d, want 4", table.Len())
	}
}

// Sizes around powers of two exercise the bucket boundaries.
func TestManySizes(t *testing.T) {
	for _, n := range []int{1, 2, 3, 4, 7, 8, 9, 1000, 4096} {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "10.1007/s%d,https://h%d.example/%d\n", i, i%7, i)
		}
		table := mustTable(t, b.String()) // writeTable looks every entry up again
		for i := n; i < n+1000; i++ {
			if u, ok := table.Lookup(fmt.Sprintf("10.1007/s%d", i)); ok {
				t.Fatalf("n=%d: unexpected hit %s", n, u)
			}
		}
	}
}

func TestBadInput(t *testing.T) {
	for name, csv := range map[string]string{
		"empty":         "doi,url\n",
		"not a DOI":     "hello,https://a.example/\n",
		"not a URL":     "10.1007/a,javascript:alert(1)\n",
		"one column":    "10.1007/a\n",
		"contradiction": "10.1007/a,https://a.example/1\n10.1007/A,https://a.example/2\n",
	} {
		path := filepath.Join(t.TempDir(), "table.bin")
		entries, err := readCSV(strings.NewReader(csv))
		if err == nil {
			_, err = writeTable(path, entries)
		}
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s: a table was written", name)
		}
	}
}

func TestDamagedFile(t *testing.T) {
	var b bytes.Buffer
	if err := encodeTable(&b, []entry{{hashDOI("10.1/a"), "10.1/a", "https://a.example/1"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := parseTable(b.Bytes()); err != nil {
		t.Fatal(err)
	}
	for n := range b.Len() {
		if _, err := parseTable(b.Bytes()[:n]); err == nil {
			t.Errorf("file cut at %d of %d bytes was accepted", n, b.Len())
		}
	}
}

// A synthetic table of 3 million DOIs, to measure size and speed.
func syntheticEntries(n int) []entry {
	entries := make([]entry, n)
	for i := range entries {
		doi := fmt.Sprintf("10.1007/s%05d-%03d-%05d-%d", i%50000, i%1000, i, i%10)
		var u string
		switch i % 4 {
		case 0:
			u = fmt.Sprintf("https://pmc.ncbi.nlm.nih.gov/articles/PMC%d/", 1000000+i)
		case 1:
			u = fmt.Sprintf("http://arxiv.org/abs/%04d.%05d", i%2400, i%100000)
		default:
			u = fmt.Sprintf("https://repository%d.example.edu/handle/%d/%d", i%2000, i%2000, i)
		}
		entries[i] = entry{hashDOI(doi), doi, u}
	}
	return entries
}

func BenchmarkLookup(b *testing.B) {
	const n = 3_000_000
	path := filepath.Join(b.TempDir(), "table.bin")
	entries := syntheticEntries(n)
	hits := make([]string, 1<<16)
	for i := range hits {
		hits[i] = entries[i*45].doi
	}
	table, err := writeTable(path, entries)
	if err != nil {
		b.Fatal(err)
	}
	st, _ := os.Stat(path)
	b.Run("hit", func(b *testing.B) {
		b.ReportAllocs()
		b.ReportMetric(float64(st.Size())/n, "file-bytes/DOI")
		for i := 0; i < b.N; i++ {
			if _, ok := table.Lookup(hits[i&(len(hits)-1)]); !ok {
				b.Fatal("missing")
			}
		}
	})
	b.Run("miss", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			table.Lookup("10.1016/j.cell.2020.01.001")
		}
	})
}
