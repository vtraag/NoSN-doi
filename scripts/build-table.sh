#!/usr/bin/env bash
# Create two tables in BigQuery and download the second, columns doi and url, as table.csv:
#   nosn-doi.oa.sn_doi            all Springer Nature DOIs
#   nosn-doi.oa.nosn_alternative  the open access copy elsewhere, for DOIs that have one
#
#   PROJECT  Google Cloud project the queries are billed to; you need write access to nosn-doi.oa
#   BUCKET   a Cloud Storage bucket you can write to, in the EU, e.g. gs://my-bucket
#   OUT      file to write (default table.csv)
#   DRY_RUN  set to 1 to print only how many bytes the queries would read
set -euo pipefail
: "${PROJECT:?set PROJECT to your Google Cloud project}"
TABLE=nosn-doi.oa.nosn_alternative   # created by sql/alternatives.sql
OUT=${OUT:-table.csv}
root=$(cd "$(dirname "$0")/.." && pwd)
bq=(bq --location=EU --project_id="$PROJECT")

if [[ ${DRY_RUN:-} == 1 ]]; then
  "${bq[@]}" query --use_legacy_sql=false --dry_run < "$root/sql/sn_doi.sql"
  if "${bq[@]}" show nosn-doi:oa.sn_doi > /dev/null 2>&1; then
    "${bq[@]}" query --use_legacy_sql=false --dry_run < "$root/sql/alternatives.sql"
  else
    echo "sql/alternatives.sql not checked: it reads nosn-doi.oa.sn_doi, which does not exist yet."
  fi
  exit
fi
: "${BUCKET:?set BUCKET to a Cloud Storage bucket, such as gs://my-bucket}"

# Always build both, in this order, so that they agree.
"${bq[@]}" query --use_legacy_sql=false --max_rows=0 < "$root/sql/sn_doi.sql"
"${bq[@]}" query --use_legacy_sql=false --max_rows=0 < "$root/sql/alternatives.sql"

export_dir="${BUCKET%/}/doi-oa-referral/$(date +%Y%m%d-%H%M%S)"
"${bq[@]}" query --use_legacy_sql=false --max_rows=0 "
  EXPORT DATA OPTIONS (uri = '$export_dir/part-*.csv.gz', format = 'CSV', compression = 'GZIP', header = TRUE)
  AS SELECT doi, url FROM \`$TABLE\`"

# gzip files can be joined end to end; the service skips the repeated headers.
# Look one DOI up, which reads the whole file, before replacing an existing table.
trap 'rm -f "$OUT.new"' EXIT
gcloud storage cat "$export_dir/part-*.csv.gz" | gunzip -c > "$OUT.new"
new=$(realpath "$OUT.new")
go -C "$root" run ./src lookup -table "$new" 10.1038/test > /dev/null
mv "$OUT.new" "$OUT"
gcloud storage rm "$export_dir/part-*.csv.gz"
echo "$OUT: $(grep -vc '^doi,' "$OUT") DOIs"
