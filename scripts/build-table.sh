#!/usr/bin/env bash
# Run the BigQuery query and download its result as table.csv.
#
#   PROJECT  your own Google Cloud project; the query is billed to it
#   BUCKET   a Cloud Storage bucket you can write to, in the EU, e.g. gs://my-bucket
#   DATASET  dataset for the result table, in the EU (default doi_oa_referral, created if missing)
#   OUT      file to write (default table.csv)
#   DRY_RUN  set to 1 to print only how many bytes the query would read
set -euo pipefail
: "${PROJECT:?set PROJECT to your Google Cloud project}"
DATASET=${DATASET:-doi_oa_referral}
OUT=${OUT:-table.csv}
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
"${bq[@]}" query --use_legacy_sql=false --max_rows=0 "
  EXPORT DATA OPTIONS (uri = '$export_dir/part-*.csv.gz', format = 'CSV', compression = 'GZIP', header = TRUE)
  AS SELECT doi, url FROM \`$PROJECT.$DATASET.alternatives\`"

# gzip files can be joined end to end; the service skips the repeated headers.
# Look one DOI up, which reads the whole file, before replacing an existing table.
trap 'rm -f "$OUT.new"' EXIT
gcloud storage cat "$export_dir/part-*.csv.gz" | gunzip -c > "$OUT.new"
new=$(realpath "$OUT.new")
go -C "$root" run . lookup -table "$new" 10.1038/test > /dev/null
mv "$OUT.new" "$OUT"
gcloud storage rm "$export_dir/part-*.csv.gz"
echo "$OUT: $(grep -vc '^doi,' "$OUT") DOIs"
