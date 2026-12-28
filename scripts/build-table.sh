#!/usr/bin/env bash
# Run the BigQuery query and turn its result into table.bin.
#
#   PROJECT  your own Google Cloud project; the query is billed to it
#   BUCKET   a Cloud Storage bucket you can write to, in the EU, e.g. gs://my-bucket
#   DATASET  dataset for the result table, in the EU (default doi_oa_referral, created if missing)
#   OUT      file to write (default table.bin)
#   DRY_RUN  set to 1 to print only how many bytes the query would read
set -euo pipefail
: "${PROJECT:?set PROJECT to your Google Cloud project}"
DATASET=${DATASET:-doi_oa_referral}
OUT=${OUT:-table.bin}
root=$(cd "$(dirname "$0")/.." && pwd)
bq=(bq --location=EU --project_id="$PROJECT")

if [[ ${DRY_RUN:-} == 1 ]]; then
  "${bq[@]}" query --use_legacy_sql=false --dry_run < "$root/sql/alternatives.sql"
  exit
fi
: "${BUCKET:?set BUCKET to a Cloud Storage bucket, such as gs://my-bucket}"

"${bq[@]}" show "$PROJECT:$DATASET" > /dev/null 2>&1 || "${bq[@]}" mk --dataset "$PROJECT:$DATASET"

# Keep version, source and is_university in BigQuery, for checking the choices.
"${bq[@]}" query --use_legacy_sql=false --max_rows=0 --replace \
  --destination_table="$PROJECT:$DATASET.alternatives" < "$root/sql/alternatives.sql"

export_dir="${BUCKET%/}/doi-oa-referral/$(date +%Y%m%d-%H%M%S)"
"${bq[@]}" extract --destination_format=CSV --compression=GZIP \
  "$PROJECT:$DATASET.alternatives" "$export_dir/part-*.csv.gz"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go -C "$root" build -o "$tmp/doi-oa-referral" .
# gzip files can be joined end to end; the builder skips the repeated headers.
gcloud storage cat "$export_dir/part-*.csv.gz" | gunzip -c | "$tmp/doi-oa-referral" build -o "$OUT"
gcloud storage rm "$export_dir/part-*.csv.gz"
