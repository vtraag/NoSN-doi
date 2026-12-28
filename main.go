// Command doi-oa-referral redirects Springer Nature DOIs to open access copies hosted
// elsewhere, and every other DOI to doi.org.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const usage = `usage:
  doi-oa-referral build -o table.bin < alternatives.csv
  doi-oa-referral lookup -table table.bin DOI...
  doi-oa-referral serve [-addr :8080] [-table table.bin] [-fallback https://doi.org]
`

func main() {
	log.SetFlags(0)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "build":
		err = build(args)
	case "lookup":
		err = lookup(args)
	case "serve":
		err = serve(args)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal("error: ", err)
	}
}

func build(args []string) error {
	fs := flag.NewFlagSet("build", flag.ExitOnError)
	out := fs.String("o", "table.bin", "table file to write")
	fs.Parse(args)
	entries, err := readCSV(os.Stdin)
	if err != nil {
		return err
	}
	t, err := writeTable(*out, entries)
	if err != nil {
		return err
	}
	st, err := os.Stat(*out)
	if err != nil {
		return err
	}
	log.Printf("%s: %d DOIs, %.1f MB, every entry checked", *out, t.Len(), float64(st.Size())/1e6)
	return nil
}

func lookup(args []string) error {
	fs := flag.NewFlagSet("lookup", flag.ExitOnError)
	path := fs.String("table", "table.bin", "table file")
	fs.Parse(args)
	t, err := OpenTable(*path)
	if err != nil {
		return err
	}
	for _, d := range fs.Args() {
		u, ok := t.Lookup(d)
		if !ok {
			u = "(not in table, goes to doi.org)"
		}
		fmt.Printf("%s\t%s\n", d, u)
	}
	return nil
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "address to listen on")
	path := fs.String("table", "table.bin", "table file")
	fallback := fs.String("fallback", "https://doi.org", "resolver for DOIs that are not in the table")
	fs.Parse(args)
	t, err := OpenTable(*path)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           &Handler{table: t, fallback: strings.TrimRight(*fallback, "/")},
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done <- srv.Shutdown(c)
	}()
	log.Printf("%d DOIs loaded, listening on %s", t.Len(), *addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return <-done
}
