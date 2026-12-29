# DOI open access referral service

A replacement for `https://doi.org/<DOI>` that sends readers of Springer Nature
publications to an open access copy hosted by someone else.

| Request | Redirect |
|---|---|
| Springer Nature DOI with an open access copy elsewhere | that copy |
| Springer Nature DOI without one | doi.org, unchanged |
| any other DOI, or anything else | doi.org, unchanged |

The service is one program and one file, `table.csv`, which it reads into memory when it
starts. It has no database and no dependencies, and makes no outgoing connections.

```
CWTS OpenAlex on BigQuery ──sql/sn_doi.sql──▶ nosn-doi.oa.sn_doi
  ──sql/alternatives.sql──▶ nosn-doi.oa.nosn_alternative
  ──export──▶ table.csv ──serve──▶ redirects
```

## Status

A table with all Springer Nature DOIs is available from `nosn-doi.oa.sn_doi`,
which lists 20,490,042 DOIs. The DOIs with an alternative location outside of
Springer Nature is available from `nosn-doi.oa.nosn_alternative`, which lists
2,876,840 DOIs, amounting to about 14% of all Springer Nature DOIs.

## Use

You need Go 1.24 or later, and for the first step the Google Cloud command line
tools, signed in, with a project that the queries are billed to and write access to the
dataset `nosn-doi.oa`.

```sh
# 1. See how much data the queries read. This is free. The second query can only be
#    checked once the first has been run.
DRY_RUN=1 PROJECT=my-project scripts/build-table.sh

# 2. Run the queries, store the results in BigQuery and write table.csv.
PROJECT=my-project BUCKET=gs://my-bucket scripts/build-table.sh

# 3. Try a few DOIs, then start the service.
go build -o doi-oa-referral ./src
./doi-oa-referral lookup -table table.csv 10.1038/s41598-019-41695-z
./doi-oa-referral serve -table table.csv -addr :8080
curl -I http://localhost:8080/10.1038/s41598-019-41695-z
```

The CWTS datasets are in the EU location, so the bucket and result dataset must be too.
You can also paste `sql/sn_doi.sql` and then `sql/alternatives.sql` into the BigQuery
console, export the table the second one creates as CSV, and use that file as
`table.csv`. Only the first two columns, `doi` and `url`, are used. To store the results
elsewhere, change the table names in both SQL files and `scripts/build-table.sh`.

**Check the first result.** The full result stays in
`nosn-doi.oa.nosn_alternative`, with the version and source of each copy, and the
OpenAlex `work_id` for joining to the CWTS tables:

```sql
SELECT version, is_university, source, COUNT(*) AS n
FROM `nosn-doi.oa.nosn_alternative`
GROUP BY ALL ORDER BY n DESC LIMIT 50
```

Look for sources that are really Springer Nature or hold only metadata, and add
their hosts to `settings` in the SQL.

**DOIs without an alternative.** `nosn-doi.oa.sn_doi` holds all Springer Nature DOIs, one
row per DOI and OpenAlex work, so count DOIs with `COUNT(DISTINCT doi)`:

```sql
SELECT COUNT(DISTINCT s.doi) AS sn_dois, COUNT(DISTINCT a.doi) AS with_alternative,
  COUNT(DISTINCT IF(a.doi IS NULL, s.doi, NULL)) AS without_alternative
FROM `nosn-doi.oa.sn_doi` AS s
LEFT JOIN `nosn-doi.oa.nosn_alternative` AS a ON s.doi = a.doi
```

Without an alternative means that OpenAlex lists no usable open access copy outside
Springer Nature. The article can still be open access at Springer Nature itself.

**Update.** For a new CWTS release, replace `openalex_2026aug` in both SQL files, run the
script again and restart. If the script fails, it leaves the old `table.csv` in place.

**Host.** The [deployment guide](docs/deploy.md) covers a rented server with HTTPS. There
is also a `Dockerfile` (not yet tested) for an image containing only the program; mount
the table at `/data/table.csv`. `/healthz` answers 204. Answers may be cached for a day.

## How a location is chosen

`sql/sn_doi.sql` decides which DOIs are Springer Nature's and `sql/alternatives.sql` chooses
the copy. The lists are in `settings` at the top. The publisher ID, the DOI prefixes and
the publisher rule are in both files, so change them in both.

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

**Lookup.** The table is an ordinary dictionary (a Go map) from DOI to address. To load it
fast, the file is read in one go, the dictionary gets its full size at the start, and the
DOIs and addresses in it are pieces of the file's text rather than copies. A line that is
not a DOI and a web address stops the program from starting.

**Response.** A 302 with no body and four or five short headers.

**Same behaviour as doi.org.**
- Upper and lower case are equal. `/doi:10.…` and `/https://doi.org/10.…` also work.
- Reference managers that ask for BibTeX, CSL JSON or RDF go to doi.org, since only it
  can answer. So do its own options, such as `?noredirect`.
- The path and query are passed on with their original encoding.

Measured with 3 million made-up DOIs on a 4-core virtual machine:

| | |
|---|---|
| Start-up | 1 second, to read a 230 MB `table.csv` |
| Memory | 430 MB under load |
| Program | 6 MB |
| Lookup | 0.4 µs if found, 0.03 µs if not |
| Response | about 150 bytes |
| Throughput | 80,000 requests per second, with the load generator on the same machine |

## Files

| | |
|---|---|
| `sql/sn_doi.sql` | finds all Springer Nature DOIs |
| `sql/alternatives.sql` | chooses the copy for each DOI |
| `scripts/build-table.sh` | runs the queries and downloads the table |
| `src/table.go` | reads the table and looks DOIs up |
| `src/handler.go` | redirect rules |
| `src/main.go` | command line |
| `deploy/` | server settings and installation script |
| `docs/deploy.md` | deployment guide |

## Tests

```sh
go test ./...                    # table and redirects
go test -run xxx -bench . ./src  # size and speed
```
