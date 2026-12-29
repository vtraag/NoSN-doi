package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const oaCopy = "https://repo.example/1"

func testServer(t testing.TB) *httptest.Server {
	table := mustTable(t, "10.1038/abc,"+oaCopy+"\n10.1007/a<b>;2-#,https://repo.example/2\n10.1007/c,https://únic.example/a b\n")
	s := httptest.NewServer(&Handler{table: table, fallback: "https://doi.org"})
	t.Cleanup(s.Close)
	return s
}

// raw sends the request line untouched, as Go's client would tidy the path.
func raw(t testing.TB, s *httptest.Server, method, target, headers string) *http.Response {
	t.Helper()
	c, err := net.Dial("tcp", s.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprintf(c, "%s %s HTTP/1.1\r\nHost: x\r\n%sConnection: close\r\n\r\n", method, target, headers)
	r, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	return r
}

func TestRedirects(t *testing.T) {
	s := testServer(t)
	for _, c := range []struct{ target, accept, want string }{
		// Springer Nature DOIs in the table, in every form doi.org accepts
		{"/10.1038/abc", "", oaCopy},
		{"/10.1038/ABC", "text/html,application/xml;q=0.9,*/*;q=0.8", oaCopy},
		{"/10.1038%2Fabc", "*/*", oaCopy},
		{"/doi:10.1038/abc", "", oaCopy},
		{"/https://doi.org/10.1038/abc", "", oaCopy},
		{"/https:/dx.doi.org/10.1038/abc", "", oaCopy},
		{"/10.1038/abc?utm_source=x", "", oaCopy},
		{"/10.1007/a%3Cb%3E;2-%23", "", "https://repo.example/2"},
		{"/10.1007/c", "", "https://%C3%BAnic.example/a%20b"},
		// Everything else goes to doi.org unchanged
		{"/10.1038/unknown", "", "https://doi.org/10.1038/unknown"},
		{"/10.1016/J.Cell.1", "", "https://doi.org/10.1016/J.Cell.1"},
		{"/10.1002/(SICI)1097%3C1::AID%3E3.0.CO;2-%23", "", "https://doi.org/10.1002/(SICI)1097%3C1::AID%3E3.0.CO;2-%23"},
		{"/10.5555%2Fa%2520b?x=1&y=%20", "", "https://doi.org/10.5555%2Fa%2520b?x=1&y=%20"},
		{"/api/handles/10.1038/abc", "", "https://doi.org/api/handles/10.1038/abc"},
		{"/", "", "https://doi.org/"},
		{"//evil.example/x", "", "https://doi.org//evil.example/x"},
		// Requests only doi.org can answer
		{"/10.1038/abc", "application/x-bibtex", "https://doi.org/10.1038/abc"},
		{"/10.1038/abc", "application/vnd.citationstyles.csl+json", "https://doi.org/10.1038/abc"},
		{"/10.1038/abc?noredirect", "", "https://doi.org/10.1038/abc?noredirect"},
	} {
		headers := ""
		if c.accept != "" {
			headers = "Accept: " + c.accept + "\r\n"
		}
		r := raw(t, s, "GET", c.target, headers)
		if got := r.Header.Get("Location"); r.StatusCode != 302 || got != c.want {
			t.Errorf("%s (Accept %q): %d %s; want %s", c.target, c.accept, r.StatusCode, got, c.want)
		}
	}
}

func TestOtherMethods(t *testing.T) {
	s := testServer(t)
	if r := raw(t, s, "HEAD", "/10.1038/abc", ""); r.StatusCode != 302 || r.Header.Get("Location") != oaCopy {
		t.Errorf("HEAD: %d", r.StatusCode)
	}
	if r := raw(t, s, "POST", "/10.1038/abc", ""); r.StatusCode != 405 {
		t.Errorf("POST: %d", r.StatusCode)
	}
	if r := raw(t, s, "GET", "/healthz", ""); r.StatusCode != 204 {
		t.Errorf("healthz: %d", r.StatusCode)
	}
}

func TestResponseIsSmall(t *testing.T) {
	c, err := net.Dial("tcp", testServer(t).Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, "GET /10.1038/abc HTTP/1.1\r\nHost: x\r\n\r\n")
	buf := make([]byte, 4096)
	n, _ := c.Read(buf)
	t.Logf("%d bytes:\n%s", n, buf[:n])
	if n > 200 || !strings.HasSuffix(string(buf[:n]), "\r\n\r\n") {
		t.Errorf("response is %d bytes, want at most 200 and no body", n)
	}
}
