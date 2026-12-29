package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Table maps each DOI, in lower case, to the address of its open access copy.
type Table map[string]string

// LoadTable reads a CSV file whose first two columns are doi and url. Further columns
// and header lines are ignored.
//
// The file is read into memory in one go. The DOIs and addresses in the table are pieces
// of that text rather than copies, and the table gets its full size at the start. That
// makes loading several times faster than reading the file line by line.
func LoadTable(path string) (Table, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	text.Grow(int(info.Size()))
	if _, err := io.Copy(&text, f); err != nil {
		return nil, err
	}
	return parseTable(text.String())
}

func parseTable(text string) (Table, error) {
	table := make(Table, strings.Count(text, "\n")+1)
	for n := 1; text != ""; n++ {
		var line string
		line, text, _ = strings.Cut(text, "\n")
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, "doi,") {
			continue
		}
		doi, rest := cutField(line)
		url, _ := cutField(rest)
		if !strings.HasPrefix(doi, "10.") || !isWebAddress(url) {
			return nil, fmt.Errorf("line %d is not a DOI and a web address: %q", n, line)
		}
		table[strings.ToLower(doi)] = url
	}
	if len(table) == 0 {
		return nil, errors.New("the table is empty")
	}
	return table, nil
}

// cutField splits off the first field of a CSV line. A field that contains a comma or a
// quote is itself in quotes, with every quote inside it doubled.
func cutField(line string) (field, rest string) {
	if !strings.HasPrefix(line, `"`) {
		field, rest, _ = strings.Cut(line, ",")
		return field, rest
	}
	line = line[1:]
	end := 0
	for end < len(line) && (line[end] != '"' || strings.HasPrefix(line[end:], `""`)) {
		if line[end] == '"' {
			end++ // skip the second quote of a pair
		}
		end++
	}
	if end >= len(line) {
		return "", "" // closing quote is missing
	}
	return strings.ReplaceAll(line[:end], `""`, `"`), strings.TrimPrefix(line[end+1:], ",")
}

func isWebAddress(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// Lookup returns the address for a DOI, in any letter case.
func (t Table) Lookup(doi string) (url string, found bool) {
	url, found = t[strings.ToLower(doi)]
	return url, found
}
