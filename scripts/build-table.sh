#!/usr/bin/env bash
# Store the query result in BigQuery, as nosn-doi.oa.nosn_alternative, and download its
# doi and url columns as table.csv.
#
#   PROJECT  Google Cloud project the query is billed to; you need write access to nosn-doi.oa
#   BUCKET   a Cloud Storage bucket you can write to, in the EU, e.g. gs://my-bucket
#   OUT      file to write (default table.csv)
#   DRY_RUN  set to 1 to print only how many bytes the query would read
set -euo pipefail
: "${PROJECT:?set PROJECT to your Google Cloud project}"
TABLE=nosn-doi.oa.nosn_alternative   # created by sql/alternatives.sql
OUT=${OUT:-table.csv}
root=$(cd "$(dirname "$0")/.." && pwd)
bq=(bq --location=EU --project_id="$PROJECT")

if [[ ${DRY_RUN:-} == 1 ]]; then
  "${bq[@]}" query --use_legacy_sql=false --dry_run < "$root/sql/alternatives.sql"
  exit
fi
: "${BUCKET:?set BUCKET to a Cloud Storage bucket, such as gs://my-bucket}"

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
go -C "$root" run . lookup -table "$new" 10.1038/test > /dev/null
mv "$OUT.new" "$OUT"
gcloud storage rm "$export_dir/part-*.csv.gz"
echo "$OUT: $(grep -vc '^doi,' "$OUT") DOIs"
