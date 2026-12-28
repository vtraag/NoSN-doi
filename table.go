package main

import (
	"bufio"
	"encoding/binary"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Table file, little endian:
//
//	magic      8 bytes
//	n          uint32  number of DOIs
//	bucketBits uint32
//	nPrefixes  uint32
//	blobLen    uint32
//	buckets    uint32 x (2^bucketBits + 1)  first entry of each bucket
//	hashes     uint64 x n                   sorted
//	offsets    uint32 x n                   position in blob
//	prefixes   (uvarint length, bytes) x nPrefixes
//	blob       (uvarint prefix id, uvarint length, bytes) x n
//
// DOIs themselves are not stored, only 64-bit hashes. With 5 million entries, an
// unrelated DOI matches by accident about once in 4 x 10^12 lookups.
const (
	magic      = "DOIOA\x00\x00\x01"
	headerSize = 24
)

var le = binary.LittleEndian

// hashDOI hashes a DOI. DOIs are case-insensitive in ASCII only.
func hashDOI(doi string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(doi); i++ {
		c := doi[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		h = (h ^ uint64(c)) * 1099511628211
	}
	// Finaliser, so that the top bits (the bucket number) are well mixed.
	h = (h ^ h>>30) * 0xbf58476d1ce4e5b9
	h = (h ^ h>>27) * 0x94d049bb133111eb
	return h ^ h>>31
}

type Table struct {
	n        int
	shift    uint
	buckets  []byte
	hashes   []byte
	offsets  []byte
	blob     []byte
	prefixes []string
}

// OpenTable maps the file into memory. Pages are read on first use and shared
// between processes, so start-up is immediate whatever the size.
func OpenTable(path string) (*Table, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() < headerSize {
		return nil, errors.New("table file is too short")
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(st.Size()), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	return parseTable(data)
}

func parseTable(data []byte) (*Table, error) {
	if len(data) < headerSize || string(data[:8]) != magic {
		return nil, errors.New("not a table file, or a different format version")
	}
	n, bucketBits := int(le.Uint32(data[8:])), le.Uint32(data[12:])
	nPrefixes, blobLen := int(le.Uint32(data[16:])), int(le.Uint32(data[20:]))
	if bucketBits > 31 {
		return nil, errors.New("table file is damaged")
	}
	t := &Table{n: n, shift: uint(64 - bucketBits)}
	rest := data[headerSize:]
	take := func(size int) []byte {
		if size > len(rest) {
			rest = nil
			return nil
		}
		part := rest[:size]
		rest = rest[size:]
		return part
	}
	t.buckets = take(4 * (1<<bucketBits + 1))
	t.hashes = take(8 * n)
	t.offsets = take(4 * n)
	for i := 0; i < nPrefixes; i++ {
		l, w := binary.Uvarint(rest)
		if w <= 0 || l > uint64(len(rest)-w) {
			return nil, errors.New("table file is damaged")
		}
		rest = rest[w:]
		t.prefixes = append(t.prefixes, string(take(int(l))))
	}
	if len(rest) != blobLen {
		return nil, errors.New("table file is truncated or damaged")
	}
	t.blob = rest
	return t, nil
}

func (t *Table) Len() int { return t.n }

// Lookup returns the URL for a DOI, in any letter case.
func (t *Table) Lookup(doi string) (string, bool) {
	h := hashDOI(doi)
	b := 4 * int(h>>t.shift)
	lo, hi := int(le.Uint32(t.buckets[b:])), int(le.Uint32(t.buckets[b+4:]))
	for i := lo; i < hi; i++ {
		if le.Uint64(t.hashes[8*i:]) == h {
			p := t.blob[le.Uint32(t.offsets[4*i:]):]
			prefix, w := binary.Uvarint(p)
			p = p[w:]
			l, w := binary.Uvarint(p)
			return t.prefixes[prefix] + string(p[w:w+int(l)]), true
		}
	}
	return "", false
}

type entry struct {
	hash uint64
	doi  string
	url  string
}

// readCSV reads rows whose first two columns are doi and url. A header is optional.
func readCSV(r io.Reader) ([]entry, error) {
	c := csv.NewReader(bufio.NewReaderSize(r, 1<<20))
	c.ReuseRecord = true
	c.FieldsPerRecord = -1
	var out []entry
	for {
		rec, err := c.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if len(rec) < 2 {
			return nil, fmt.Errorf("row %d has fewer than two columns", len(out)+1)
		}
		if rec[0] == "doi" { // header; sharded exports repeat it
			continue
		}
		if !strings.HasPrefix(rec[0], "10.") {
			return nil, fmt.Errorf("not a DOI: %q", rec[0])
		}
		u, err := cleanURL(rec[1])
		if err != nil {
			return nil, fmt.Errorf("DOI %s: %w", rec[0], err)
		}
		doi := strings.Clone(rec[0])
		out = append(out, entry{hashDOI(doi), doi, u})
	}
}

// cleanURL makes a URL safe for a Location header: ASCII, no spaces or controls.
func cleanURL(u string) (string, error) {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return "", fmt.Errorf("not a web address: %q", u)
	}
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		if c := u[i]; c <= ' ' || c >= 0x7f {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}

// splitURL cuts after the last separator, so that the first part is shared.
func splitURL(u string) (prefix, rest string) {
	i := strings.LastIndexAny(u, "/=:")
	for i == len(u)-1 && i > 0 { // trailing slash
		i = strings.LastIndexAny(u[:i], "/=:")
	}
	return u[:i+1], u[i+1:]
}

const maxPrefixes = 1 << 14

func encodeTable(w io.Writer, entries []entry) error {
	sort.Slice(entries, func(i, j int) bool { return entries[i].hash < entries[j].hash })
	kept := entries[:0]
	for _, e := range entries {
		if len(kept) > 0 && kept[len(kept)-1].hash == e.hash {
			last := kept[len(kept)-1]
			if !strings.EqualFold(last.doi, e.doi) {
				return fmt.Errorf("hash collision between %s and %s", last.doi, e.doi)
			}
			if last.url != e.url {
				return fmt.Errorf("two addresses for %s", e.doi)
			}
			continue
		}
		kept = append(kept, e)
	}
	n := len(kept)

	// Most frequent URL prefixes get the lowest numbers; number 0 is the empty prefix.
	count := map[string]int{}
	for _, e := range kept {
		p, _ := splitURL(e.url)
		count[p]++
	}
	var common []string
	for p, c := range count {
		if c > 1 {
			common = append(common, p)
		}
	}
	sort.Slice(common, func(i, j int) bool {
		if count[common[i]] != count[common[j]] {
			return count[common[i]] > count[common[j]]
		}
		return common[i] < common[j]
	})
	prefixes := append([]string{""}, common[:min(len(common), maxPrefixes-1)]...)
	id := make(map[string]uint64, len(prefixes))
	for i, p := range prefixes {
		id[p] = uint64(i)
	}

	var blob, offsets, hashes []byte
	for _, e := range kept {
		p, rest := splitURL(e.url)
		pid, ok := id[p]
		if !ok {
			pid, rest = 0, e.url
		}
		if len(blob) > 1<<32-1<<16 {
			return errors.New("addresses exceed 4 GB")
		}
		offsets = le.AppendUint32(offsets, uint32(len(blob)))
		hashes = le.AppendUint64(hashes, e.hash)
		blob = binary.AppendUvarint(blob, pid)
		blob = binary.AppendUvarint(blob, uint64(len(rest)))
		blob = append(blob, rest...)
	}

	bucketBits := max(bits.Len(uint(n))-2, 0) // two to four entries per bucket
	shift := uint(64 - bucketBits)
	buckets := make([]byte, 0, 4*(1<<bucketBits+1))
	i := 0
	for b := 0; b < 1<<bucketBits; b++ {
		for i < n && kept[i].hash>>shift < uint64(b) {
			i++
		}
		buckets = le.AppendUint32(buckets, uint32(i))
	}
	buckets = le.AppendUint32(buckets, uint32(n))

	head := []byte(magic)
	for _, v := range []int{n, bucketBits, len(prefixes), len(blob)} {
		head = le.AppendUint32(head, uint32(v))
	}
	var dict []byte
	for _, p := range prefixes {
		dict = binary.AppendUvarint(dict, uint64(len(p)))
		dict = append(dict, p...)
	}
	for _, part := range [][]byte{head, buckets, hashes, offsets, dict, blob} {
		if _, err := w.Write(part); err != nil {
			return err
		}
	}
	return nil
}

// writeTable writes to a temporary file, checks every entry, then renames, so that
// a failed build never replaces a working table.
func writeTable(path string, entries []entry) (*Table, error) {
	if len(entries) == 0 {
		return nil, errors.New("no rows in the input")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".table-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := encodeTable(f, entries); err != nil {
		return nil, err
	}
	if err := errors.Join(f.Chmod(0o644), f.Sync()); err != nil {
		return nil, err
	}
	t, err := OpenTable(f.Name())
	if err != nil {
		return nil, err
	}
	for _, e := range entries[:t.n] {
		if u, ok := t.Lookup(e.doi); !ok || u != e.url {
			return nil, fmt.Errorf("check failed for %s: got %q, want %q", e.doi, u, e.url)
		}
	}
	return t, os.Rename(f.Name(), path)
}
