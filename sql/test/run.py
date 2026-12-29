#!/usr/bin/env python3
"""Run sql/alternatives.sql on made-up rows in a local BigQuery emulator.

Usage: run.py /path/to/bigquery-emulator
Get the emulator (v0.6.6) from https://github.com/goccy/bigquery-emulator/releases.
Nothing is sent to Google. Table and column types follow the CWTS schema.
"""
import json
import pathlib
import subprocess
import sys
import tempfile
import time
import urllib.request

PROJECT, DATASET, PORT = "cwts-leiden", "openalex_2026aug", 19050
API = f"http://127.0.0.1:{PORT}/bigquery/v2/projects/{PROJECT}"

SCHEMA = {
    "publisher": "publisher_id:INTEGER publisher:STRING parent_publisher_id:INTEGER",
    "institution_type": "institution_type_id:INTEGER institution_type:STRING",
    "institution": "institution_id:INTEGER institution:STRING institution_type_id:INTEGER",
    "source_type": "source_type_id:INTEGER source_type:STRING",
    "source": "source_id:INTEGER source:STRING source_type_id:INTEGER "
              "host_organization_publisher_id:INTEGER host_organization_institution_id:INTEGER "
              "is_preprint_repository:BOOLEAN",
    "version": "version_id:INTEGER version:STRING",
    "work": "work_id:INTEGER doi:STRING source_id:INTEGER",
    "work_location": "work_id:INTEGER location_seq:INTEGER id:STRING source_id:INTEGER "
                     "landing_page_url:STRING pdf_url:STRING version_id:INTEGER is_oa:BOOLEAN",
}
SN, SPRINGER, BIRKHAUSER, ELSEVIER = 4310319965, 4310319900, 4310320186, 1
PUB, ACC, SUB = 1, 2, 3
NATURE, MATHS, CELL, ARXIV, PMC, LEIDEN, NAMED, ZENODO, DOAJ, RSQ, HOSPITAL = range(1, 12)
ROWS = {
    "publisher": [[SN, "Springer Nature", None], [SPRINGER, "Springer S+BM", SN],
                  [BIRKHAUSER, "Birkhäuser", SPRINGER], [ELSEVIER, "Elsevier", None]],
    "institution_type": [[1, "education"], [2, "facility"], [3, "healthcare"]],
    "institution": [[1, "Leiden University", 1], [2, "CERN", 2], [3, "A hospital", 3]],
    "source_type": [[1, "journal"], [2, "repository"]],
    "source": [
        [NATURE, "Nature", 1, SN, None, None],
        [MATHS, "A Birkhäuser journal", 1, BIRKHAUSER, None, None],
        [CELL, "Cell", 1, ELSEVIER, None, None],
        [ARXIV, "arXiv (Cornell University)", 2, None, 1, True],
        [PMC, "PubMed Central", 2, None, None, False],
        [LEIDEN, "Scholarly Publications", 2, None, 1, False],
        [NAMED, "Repositório da Universidade X", 2, None, None, False],
        [ZENODO, "Zenodo", 2, None, 2, False],
        [DOAJ, "DOAJ", 2, None, None, False],
        [RSQ, "Research Square", 2, None, None, True],
        [HOSPITAL, "University Hospital Repository", 2, None, 3, False]],
    "version": [[PUB, "publishedVersion"], [ACC, "acceptedVersion"], [SUB, "submittedVersion"]],
    "work": [], "work_location": [],
}
EXPECTED = {}


def case(doi, source, locations, expected=None, also=()):
    """Add a work. locations: (source, landing, pdf, version, is_oa[, id])."""
    wid = len(ROWS["work"]) + 1
    ROWS["work"].append([wid, doi, source])
    own = [(source, f"https://doi.org/{doi}", None, PUB, True, f"doi:{doi}")] if source != "none" else []
    if source == "none":
        ROWS["work"][-1][2] = None
    for seq, loc in enumerate(own + list(locations), 1):
        src, landing, pdf, version, oa, *ident = loc
        ROWS["work_location"].append(
            [wid, seq, ident[0] if ident else f"pmh:{wid}:{seq}", src, landing, pdf, version, oa])
    for d, url in [(doi, expected), *also]:
        if url:
            EXPECTED[d.lower()] = url


L, A, A_OLD, P = "https://hdl.handle.net/1887/", "https://arxiv.org/abs/", "http://arxiv.org/abs/", "https://www.ncbi.nlm.nih.gov/pmc/articles/"
PMC_NEW = "https://pmc.ncbi.nlm.nih.gov/articles/PMC"

# Ranking
case("10.1038/uni-published-first", NATURE, [(PMC, P + "1", None, PUB, True), (LEIDEN, L + "1", None, PUB, True)], L + "1")
case("10.1038/published-over-uni-accepted", NATURE, [(LEIDEN, L + "2", None, ACC, True), (PMC, P + "PMC2/", None, PUB, True)], PMC_NEW + "2/")
case("10.1038/accepted-over-preprint", NATURE, [(ARXIV, A_OLD + "3", None, SUB, True), (ZENODO, "https://zenodo.org/3", None, ACC, True)], "https://zenodo.org/3")
case("10.1038/uni-unknown-over-preprint", NATURE, [(ARXIV, A_OLD + "4", None, SUB, True), (LEIDEN, L + "4", None, None, True)], L + "4")
case("10.1038/preprint-over-other-unknown", NATURE, [(ZENODO, "https://zenodo.org/5", None, None, True), (ARXIV, A_OLD + "5", None, SUB, True)], A + "5")
case("10.1038/uni-known-by-name", NATURE, [(ZENODO, "https://zenodo.org/6", None, PUB, True), (NAMED, "https://repo.x.br/6", None, PUB, True)], "https://repo.x.br/6")
case("10.1038/arxiv-is-not-uni", NATURE, [(ARXIV, A_OLD + "7", None, None, True), (LEIDEN, L + "7", None, None, True)], L + "7")
case("10.1038/hospital-is-not-uni", NATURE, [(HOSPITAL, "https://h.org/8", None, PUB, True), (PMC, P + "8", None, PUB, True)], PMC_NEW + "8/")
case("10.1038/landing-before-pdf", NATURE, [(LEIDEN, L + "9", "https://u.nl/9.pdf", PUB, True)], L + "9")
case("10.1038/pdf-if-no-landing", NATURE, [(LEIDEN, None, "https://u.nl/10.pdf", PUB, True)], "https://u.nl/10.pdf")

# What is not a usable copy
case("10.1038/no-copy", NATURE, [])
case("10.1038/closed-copy", NATURE, [(LEIDEN, L + "11", None, PUB, False)])
case("10.1038/only-sn-hosts", NATURE, [
    (None, "https://link.springer.com/x", None, PUB, True), (None, "https://www.nature.com/x", None, PUB, True),
    (None, "https://x.biomedcentral.com/x", None, PUB, True), (RSQ, "https://www.researchsquare.com/x", None, SUB, True),
    (None, "https://doi.org/10.1007/other", None, PUB, True), (None, "https://doi.org/10.1038/only-sn-hosts", None, PUB, True),
    (MATHS, "https://elsewhere.org/x", None, PUB, True)])
case("10.1038/metadata-only", NATURE, [(DOAJ, "https://doaj.org/article/1", None, PUB, True)])
case("10.1038/bad-url", NATURE, [(LEIDEN, "ftp://u.nl/x", "https://u.nl/a b", PUB, True)])
case("10.1038/signature-host-kept", NATURE, [(LEIDEN, "https://signature.com/1", None, PUB, True)], "https://signature.com/1")
case("10.1038/zenodo-doi-kept", NATURE, [(ZENODO, "https://doi.org/10.5281/zenodo.1", None, ACC, True)], "https://doi.org/10.5281/zenodo.1")

# Which DOIs belong to Springer Nature
case("10.1007/S00-UPPER", MATHS, [(ARXIV, A_OLD + "20", None, SUB, True)], A + "20")
case("10.9999/transferred-journal", NATURE, [(LEIDEN, L + "21", None, PUB, True)], L + "21")
case("10.1016/elsevier", CELL, [(LEIDEN, L + "22", None, PUB, True)])
case("10.1007/left-sn", CELL, [(LEIDEN, L + "23", None, PUB, True)])
case("10.1007/978-3-book", None, [(LEIDEN, L + "24", None, PUB, True)], L + "24")
case("10.1007/no-location", "none", [(LEIDEN, L + "25", None, PUB, True)], L + "25")
case("10.21203/rs.1", RSQ, [(LEIDEN, L + "26", None, PUB, True)], L + "26")
case("10.1038/line\nbreak", NATURE, [(LEIDEN, L + "30", None, PUB, True)])
# One work, two DOIs: only the SN one is referred.
case("10.1038/with-arxiv-doi", NATURE,
     [(ARXIV, "https://doi.org/10.48550/arxiv.27", None, SUB, True, "doi:10.48550/arxiv.27")],
     A + "27")
case("10.48550/arxiv.28", ARXIV,
     [(NATURE, "https://doi.org/10.1038/secondary", None, PUB, True, "doi:10.1038/secondary")],
     None, also=[("10.1038/secondary", A + "28")])
# The same DOI on two works gives one row.
case("10.1038/twice", NATURE, [(ARXIV, A_OLD + "29", None, SUB, True)])
case("10.1038/twice", NATURE, [(LEIDEN, L + "29", None, PUB, True)], L + "29")


def call(path, body):
    req = urllib.request.Request(API + path, json.dumps(body).encode(), {"Content-Type": "application/json"})
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.load(r)


def main():
    sql = (pathlib.Path(__file__).parent.parent / "alternatives.sql").read_text()
    with tempfile.NamedTemporaryFile() as db:
        emulator = subprocess.Popen(
            [sys.argv[1], f"--project={PROJECT}", f"--dataset={DATASET}", f"--port={PORT}",
             "--grpc-port=19060", f"--database={db.name}", "--log-level=error"])
        try:
            for _ in range(50):
                try:
                    urllib.request.urlopen(API + "/datasets", timeout=2).close()
                    break
                except OSError:
                    time.sleep(0.2)
            for table, spec in SCHEMA.items():
                fields = [dict(zip(("name", "type"), f.split(":"))) for f in spec.split()]
                call(f"/datasets/{DATASET}/tables",
                     {"tableReference": {"projectId": PROJECT, "datasetId": DATASET, "tableId": table},
                      "schema": {"fields": fields}})
                rows = [{"json": {f["name"]: v for f, v in zip(fields, row) if v is not None}} for row in ROWS[table]]
                errors = call(f"/datasets/{DATASET}/tables/{table}/insertAll", {"rows": rows}).get("insertErrors")
                assert not errors, errors
            result = call("/queries", {"query": sql, "useLegacySql": False, "maxResults": 1000})
        finally:
            emulator.terminate()
            emulator.wait()
    got = [[c["v"] for c in row["f"]] for row in result.get("rows", [])]
    urls = {row[0]: row[1] for row in got}
    failures = [f"{d}\n  expected {EXPECTED.get(d)}\n  got      {urls.get(d)}"
                for d in sorted({*urls, *EXPECTED}) if urls.get(d) != EXPECTED.get(d)]
    if len(got) != len(urls):
        failures.append("a DOI appears more than once")
    print("\n".join(failures))
    print(f"{len(ROWS['work'])} works, {len(EXPECTED)} referrals expected, {len(got)} found, {len(failures)} failures")
    sys.exit(bool(failures))


if __name__ == "__main__":
    main()
