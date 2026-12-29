package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Table maps each DOI, in lower case, to the address of its alternative copy.
type Table map[string]string

// LoadTable reads a CSV file whose first two columns are doi and url. Further columns
// and header lines are ignored.
func LoadTable(path string) (Table, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseTable(f)
}

func parseTable(r io.Reader) (Table, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1 // the number of columns may vary
	reader.ReuseRecord = true
	table := make(Table)
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if record[0] == "doi" {
			continue
		}
		if len(record) < 2 || !strings.HasPrefix(record[0], "10.") || !isWebAddress(record[1]) {
			line, _ := reader.FieldPos(0)
			return nil, fmt.Errorf("line %d is not a DOI and a web address: %q", line, record)
		}
		table[strings.ToLower(record[0])] = record[1]
	}
	if len(table) == 0 {
		return nil, errors.New("the table is empty")
	}
	return table, nil
}

func isWebAddress(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// Lookup returns the address for a DOI, in any letter case.
func (t Table) Lookup(doi string) (url string, found bool) {
	url, found = t[strings.ToLower(doi)]
	return url, found
}
