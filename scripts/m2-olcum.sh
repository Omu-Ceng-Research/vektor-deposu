#!/usr/bin/env bash
# File: scripts/m2-olcum.sh
# Author: TASK-1
# Purpose: Measures Kaydet per second with and without fsync (M2).
#   The version without fsync is built from a changed copy of dugum/disk.go
#   with "go build -overlay"; the shipped code always calls fsync.
#   Two measurements, 3 rounds each, the two versions taking turns:
#     1. BenchmarkKaydet: only the store, 5000 records.
#     2. yuk ekle: client, coordinator and 1 disk node, 10000 ADDs.
#   Everything is written under veri/m2-olcum, which is deleted at the start.
#   The table is saved to veri/m2-olcum/results.md. Uses ports 7300, 7301, 7311.
# Usage: bash scripts/m2-olcum.sh   (about 35 s; keep a laptop plugged in)
set -euo pipefail
export LC_NUMERIC=C
cd "$(dirname "$0")/.."

work_directory=$PWD/veri/m2-olcum
rm -rf "$work_directory"
mkdir -p "$work_directory"

# The copy without fsync. dugum/disk.go itself is never changed.
sed '/^func appendAndSync/,/^}/ s/return dataFile.Sync()/return nil/' \
  dugum/disk.go > "$work_directory/disk.go"

changed_lines=$(diff dugum/disk.go "$work_directory/disk.go" | grep -c '^>' || true)
if [ "$changed_lines" -ne 1 ]; then
  echo "error: expected 1 changed line, got $changed_lines" >&2
  exit 1
fi

# The overlay makes the go command read the copy instead of dugum/disk.go.
overlay_file=$work_directory/overlay.json
printf '{"Replace":{"%s":"%s"}}\n' \
  "$PWD/dugum/disk.go" "$work_directory/disk.go" > "$overlay_file"

go build -o "$work_directory/dugum-fsync" ./cmd/dugum
go build -overlay "$overlay_file" -o "$work_directory/dugum-nofsync" ./cmd/dugum

if cmp -s "$work_directory/dugum-fsync" "$work_directory/dugum-nofsync"; then
  echo "error: both programs are the same, the overlay had no effect" >&2
  exit 1
fi

# The benchmark writes under TMPDIR, so both runs use the project's disk.
export TMPDIR=$work_directory/tmp
mkdir -p "$TMPDIR"

go test -c -o "$work_directory/bench-fsync" ./dugum
go test -c -overlay "$overlay_file" -o "$work_directory/bench-nofsync" ./dugum

benchmark_file=$work_directory/benchmark.txt
for round in 1 2 3; do
  for mode in fsync nofsync; do
    echo "== benchmark, round $round, $mode"
    "$work_directory/bench-$mode" -test.run '^$' -test.bench '^BenchmarkKaydet$' \
      -test.benchtime 5000x | grep '^BenchmarkKaydet' | sed "s/^/$mode /" | tee -a "$benchmark_file"
  done
done

go build -o "$work_directory/" ./cmd/koordinator ./cmd/yuk ./cmd/sahte-embedder
export PATH=$work_directory:$PATH

client_port=7300
cluster_port=7301
node_port=7311
add_count=10000
process_ids=()

# Prints the coordinator's STATS reply; prints nothing if nobody listens.
cluster_stats() {
  { exec 3<>"/dev/tcp/127.0.0.1/$client_port"; } 2>/dev/null || return 0
  printf 'STATS\nQUIT\n' >&3
  timeout 5 cat <&3 || true
  exec 3>&-
}

# Stops only the processes that this script started.
stop_cluster() {
  local process_id
  for process_id in "${process_ids[@]}"; do
    kill "$process_id" 2>/dev/null || true
    wait "$process_id" 2>/dev/null || true
  done
  process_ids=()
}
trap stop_cluster EXIT

# Starts 1 coordinator and 1 disk node on empty folders. $1: fsync or nofsync.
# YERLESIM=basit, because shard adds the fsync of the catalog to every ADD.
start_cluster() {
  local data_directory=$work_directory/data attempt
  if [ -n "$(cluster_stats)" ]; then
    echo "error: port $client_port is already in use" >&2
    exit 1
  fi
  rm -rf "$data_directory"
  mkdir -p "$data_directory"

  VERI=$data_directory/koordinator YERLESIM=basit EMBEDDER=sahte-embedder URETICI='' \
    koordinator -conf kume.conf -istemci "127.0.0.1:$client_port" \
    -kume "127.0.0.1:$cluster_port" > "$work_directory/koordinator.log" 2>&1 &
  process_ids+=($!)
  "dugum-$1" -ad dugum-1 -koordinator "127.0.0.1:$cluster_port" \
    -dinle "127.0.0.1:$node_port" -veri "$data_directory/dugum-1" -depo disk \
    > "$work_directory/dugum.log" 2>&1 &
  process_ids+=($!)

  for attempt in $(seq 1 100); do
    if cluster_stats | grep -q ' CANLI '; then
      return 0
    fi
    sleep 0.1
  done
  echo "error: the node did not join, see $work_directory/*.log" >&2
  exit 1
}

for round in 1 2 3; do
  for mode in fsync nofsync; do
    echo "== end to end, round $round, $mode"
    start_cluster "$mode"
    output_file=$work_directory/yuk-$mode-$round.txt
    yuk -adres "127.0.0.1:$client_port" ekle -n "$add_count" -es 8 > "$output_file"
    stop_cluster
    grep -E 'ADD/sn$|^Gecikme' "$output_file"
    # A run with failed ADDs measures something else, so it does not count.
    if ! grep -Eq "^ +OK +$add_count\$" "$output_file"; then
      echo "error: not every ADD answered OK, see $output_file" >&2
      exit 1
    fi
  done
done

# Prints one table row: the average of the 3 rounds of one version.
# $1: fsync or nofsync, $2: the name shown in the table.
print_row() {
  local benchmark_ns add_speed add_latency
  benchmark_ns=$(awk -v mode="$1" '$1 == mode { sum += $4; n++ } END { print sum / n }' "$benchmark_file")
  add_speed=$(cat "$work_directory/yuk-$1-"?.txt | awk '/ADD\/sn$/ { sum += $2; n++ } END { print sum / n }')
  add_latency=$(cat "$work_directory/yuk-$1-"?.txt | awk '/^Gecikme/ { sum += $4; n++ } END { print sum / n }')
  awk -v name="$2" -v ns="$benchmark_ns" -v speed="$add_speed" -v latency="$add_latency" 'BEGIN {
    printf "| %s | %.4f | %.0f | %.0f | %.2f |\n", name, ns / 1e6, 1e9 / ns, speed, latency
  }'
}

# Prints the machine details that the numbers depend on.
print_machine() {
  local power_file power_source=unknown device
  device=$(df --output=source "$work_directory" | tail -n 1)
  for power_file in /sys/class/power_supply/A*/online; do
    [ -r "$power_file" ] || continue
    if [ "$(cat "$power_file")" = 1 ]; then power_source=AC; else power_source=battery; fi
  done
  echo "- CPU: $(awk -F ': ' '/^model name/ { print $2; exit }' /proc/cpuinfo)"
  echo "- Governor: $(cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor 2>/dev/null || echo unknown), power: $power_source"
  echo "- Disk: $(lsblk -sno MODEL "$device" 2>/dev/null | awk 'NF { print; exit }')"
  echo "- File system: $(df --output=fstype "$work_directory" | tail -n 1)"
  echo "- Linux $(uname -r), $(go version | cut -d ' ' -f 3)"
}

echo
{
  echo "| Version | Kaydet (ms) | Kaydet per second | ADD per second (yuk) | ADD latency (ms) |"
  echo "|---|---|---|---|---|"
  print_row fsync "with fsync"
  print_row nofsync "without fsync"
  echo
  print_machine
} | tee "$work_directory/results.md"
