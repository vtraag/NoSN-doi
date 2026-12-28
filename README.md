# DOI open access referral service

A replacement for `https://doi.org/<DOI>` that sends readers of Springer Nature
publications to an open access copy hosted by someone else.

| Request | Redirect |
|---|---|
| Springer Nature DOI with an open access copy elsewhere | that copy |
| Springer Nature DOI without one | doi.org, unchanged |
| any other DOI, or anything else | doi.org, unchanged |

The service is one program and one file, `table.bin`. It has no database and no
dependencies, and makes no outgoing connections.

```
CWTS OpenAlex on BigQuery ──sql/alternatives.sql──▶ CSV ──build──▶ table.bin ──serve──▶ redirects
```

## Status

The SQL has been run on made-up rows in a local BigQuery emulator, **not yet on the
real data**. Column names and types come from the CWTS source code for the 2026aug
release. Check the first real result as described below before going live.

## Use

You need Go 1.24 or later, and for the first step the Google Cloud command line
tools, signed in, with a project of your own that the query is billed to.

```sh
# 1. See how much data the query reads. This is free.
DRY_RUN=1 PROJECT=my-project scripts/build-table.sh

# 2. Run the query and write table.bin.
PROJECT=my-project BUCKET=gs://my-bucket scripts/build-table.sh

# 3. Try a few DOIs, then start the service.
go build
./doi-oa-referral lookup -table table.bin 10.1038/nature12373
./doi-oa-referral serve -table table.bin -addr :8080
curl -I http://localhost:8080/10.1038/nature12373
```

The CWTS datasets are in the EU location, so the bucket and result dataset must be
too. You can also paste `sql/alternatives.sql` into the BigQuery console, export the
result as CSV, and run `./doi-oa-referral build -o table.bin < result.csv`. Only the
first two columns, `doi` and `url`, are used.

**Check the first result.** The full result stays in
`my-project.doi_oa_referral.alternatives`, with the version and source of each copy:

```sql
SELECT version, is_university, source, COUNT(*) AS n
FROM `my-project.doi_oa_referral.alternatives`
GROUP BY ALL ORDER BY n DESC LIMIT 50
```

Look for sources that are really Springer Nature or hold only metadata, and add
their hosts to `settings` in the SQL.

**Update.** For a new CWTS release, replace `openalex_2026aug` in the SQL, rebuild and
restart. A failed build leaves the old `table.bin` in place.

**Host.** The [deployment guide](docs/deploy.md) covers a rented server with HTTPS. There
is also a `Dockerfile` (not yet tested) for an image containing only the program; mount
the table at `/data/table.bin`. `/healthz` answers 204. Answers may be cached for a day.

## How a location is chosen

All rules are in `sql/alternatives.sql`; the lists are in `settings` at the top.

**Is it a Springer Nature DOI?** Yes if OpenAlex says the journal or book series belongs
to Springer Nature or one of its imprints, whatever the DOI prefix. If OpenAlex does not
know the publisher, the prefix decides, using the list Crossref keeps for Springer
Nature. A journal that moved to another publisher therefore goes to doi.org. If a work
has several DOIs, each is judged separately.

**Which copies count?** Those OpenAlex marks as open access, except:
- copies on Springer Nature sites, including BMC, Palgrave, Research Square, Cureus,
  Atlantis Press and protocols.io;
- pages that only describe the article and link to the publisher (DOAJ, PubMed).

**Which copy is best?**
1. Version: published, accepted manuscript, university copy of unknown version,
   preprint, anything else.
2. Between equal versions: university repository, then PubMed Central, Europe PMC or
   arXiv, then others.
3. Landing page before PDF, as doi.org does.

A repository counts as a university's if OpenAlex links it to an institution of type
`education`. If OpenAlex links it to no institution, its name decides. National
repositories such as HAL do not count as university ones.

PubMed Central and arXiv addresses are rewritten to their current form, which saves
the reader one or two redirects.

**Known limits**
- OpenAlex often does not know which version a repository holds, or has it wrong. A
  university copy labelled as a preprint may be the published version; it ranks above
  other preprints but below accepted manuscripts.
- Links are as good as OpenAlex's. Nothing checks that a page still exists.

## How the service works

**Lookup.** `table.bin` holds a sorted 64-bit hash of each DOI, not the DOI. The top bits
of the hash point to a bucket of about three entries, so a lookup reads a few memory
locations whatever the table size. Addresses are stored as a number for a shared
beginning plus the remainder. The file is memory-mapped, so start-up is immediate. The
format is described in `table.go`. The builder reads back every entry before it
replaces the old file, and stops if two DOIs share a hash. A DOI that is not in the table
could match by accident, with odds of about 1 in 6 × 10¹² at 3 million entries.

**Response.** A 302 with no body and four or five short headers.

**Same behaviour as doi.org.**
- Upper and lower case are equal. `/doi:10.…` and `/https://doi.org/10.…` also work.
- Reference managers that ask for BibTeX, CSL JSON or RDF go to doi.org, since only it
  can answer. So do its own options, such as `?noredirect`.
- The path and query are passed on with their original encoding.

Measured with 3 million made-up DOIs on a 4-core virtual machine:

| | |
|---|---|
| Table | 73 MB, built in 6 seconds |
| Program | 6 MB |
| Lookup | 0.6 µs if found, 0.04 µs if not |
| Response | about 150 bytes |
| Throughput | 50,000 requests per second, with the load generator on the same machine |

## Files

| | |
|---|---|
| `sql/alternatives.sql` | chooses the copy for each DOI |
| `sql/test/run.py` | tests that query on made-up rows |
| `scripts/build-table.sh` | runs the query and builds the table |
| `table.go` | table format, lookup and builder |
| `handler.go` | redirect rules |
| `main.go` | command line |
| `deploy/` | server settings and installation script |
| `docs/deploy.md` | deployment guide |

## Tests

```sh
go test ./...                                    # table and redirects
go test -run xxx -bench .                        # size and speed
python3 sql/test/run.py /path/to/bigquery-emulator  # query, see the file for the download
```
