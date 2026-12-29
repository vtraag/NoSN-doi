package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type Handler struct {
	table    *Table
	fallback string // resolver for everything that is not in the table
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	hdr := w.Header()
	hdr["Date"] = nil // optional header; leaving it out saves 37 bytes
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		hdr.Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if r.URL.Path == "/healthz" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	target, found := h.table.Lookup(doiFromPath(r.URL.Path))
	if found {
		hdr.Set("Vary", "Accept")
	}
	if !found || wantsMetadata(r.Header.Get("Accept")) || hasResolverOption(r.URL.RawQuery) {
		target = h.fallback + r.URL.EscapedPath()
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
	}
	hdr.Set("Location", asciiURL(target))
	hdr.Set("Cache-Control", "public, max-age=86400")
	hdr.Set("Content-Length", "0")
	w.WriteHeader(http.StatusFound)
}

// doiFromPath accepts /10.x/y, /doi:10.x/y and /https://doi.org/10.x/y.
func doiFromPath(p string) string {
	p = strings.TrimLeft(p, "/")
	if strings.HasPrefix(p, "10.") {
		return p
	}
	if i := strings.Index(p, "doi.org/"); i >= 0 && i <= len("https://www.") {
		p = p[i+len("doi.org/"):]
	}
	if len(p) > 4 && strings.EqualFold(p[:4], "doi:") {
		p = strings.TrimLeft(p[4:], " ")
	}
	return p
}

// wantsMetadata recognises DOI content negotiation, which reference managers use to
// fetch BibTeX, CSL JSON or RDF. Only doi.org can answer those requests.
func wantsMetadata(accept string) bool {
	if accept == "" || strings.Contains(accept, "text/html") {
		return false
	}
	for _, t := range []string{"application/vnd.", "bibtex", "bibliography", "json", "rdf", "turtle", "research-info-systems", "xml"} {
		if strings.Contains(accept, t) {
			return true
		}
	}
	return false
}

// hasResolverOption reports options meant for the doi.org resolver itself.
func hasResolverOption(rawQuery string) bool {
	if rawQuery == "" {
		return false
	}
	q, _ := url.ParseQuery(rawQuery)
	for _, k := range []string{"noredirect", "locatt", "type", "index", "action", "auth", "urlappend"} {
		if q.Has(k) {
			return true
		}
	}
	return false
}

// asciiURL encodes the characters that may not appear in a Location header: spaces,
// control characters and everything outside ASCII.
func asciiURL(u string) string {
	var b strings.Builder
	for i := 0; i < len(u); i++ {
		if c := u[i]; c <= ' ' || c >= 0x7f {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
