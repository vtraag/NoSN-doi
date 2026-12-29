#!/usr/bin/env bash
# Build the program and install it, with table.csv, on the server. Run it for the first
# installation and again for each new table or program version.
#
#   deploy/deploy.sh root@server [table.csv]
#
# ARCH=arm64 builds for an ARM server.
set -euo pipefail
host=${1:?usage: deploy.sh user@server [table.csv]}
table=${2:-table.csv}
root=$(cd "$(dirname "$0")/.." && pwd)
dir=/opt/doi-oa-referral

[[ -r $table ]] || { echo "no table file at $table" >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go -C "$root" vet ./src
CGO_ENABLED=0 GOOS=linux GOARCH=${ARCH:-amd64} go -C "$root" build -trimpath -ldflags="-s -w" -o "$tmp/doi-oa-referral" ./src

ssh "$host" "mkdir -p $dir"
scp "$tmp/doi-oa-referral" "$host:$dir/doi-oa-referral.new"
scp "$table" "$host:$dir/table.csv.new"
scp "$root/deploy/doi-oa-referral.service" "$host:/etc/systemd/system/"

# Check the new files before they replace the old ones, then restart. If the service does
# not answer, put the previous files back.
ssh "$host" bash -s <<REMOTE
set -euo pipefail
cd $dir
chmod 755 doi-oa-referral.new
chmod 644 table.csv.new
./doi-oa-referral.new lookup -table table.csv.new 10.1038/test > /dev/null
for f in doi-oa-referral table.csv; do
  if [[ -e \$f ]]; then cp -p \$f \$f.old; fi
  mv \$f.new \$f
done
systemctl daemon-reload
systemctl enable --quiet doi-oa-referral
healthy() {
  systemctl restart doi-oa-referral
  for _ in {1..60}; do  # up to 30 seconds, for loading the table
    if curl -fsS -o /dev/null http://127.0.0.1:8080/healthz 2> /dev/null; then return 0; fi
    sleep 0.5
  done
  return 1
}
if healthy; then echo "installed and running"; exit 0; fi
echo "the new version does not answer" >&2
if [[ -e table.csv.old ]]; then
  mv doi-oa-referral.old doi-oa-referral
  mv table.csv.old table.csv
  if healthy; then echo "the previous version is running again" >&2; fi
fi
exit 1
REMOTE
