#!/usr/bin/env bash
# File: scripts/m4-olcum.sh
# Author: TASK-4
# Purpose: Measures ASK 10 with 1, 3 and 5 nodes (M4, bonus) in two ways:
#     same load   every node holds the same number of records, so 5 nodes
#                 hold 5 times as many records as 1 node
#     same total  the cluster holds the same number of records, spread over
#                 1, 3 or 5 nodes
#   KOPYA=1, so the records of a node are its share of the total. Every value
#   is the average of 3 rounds of 100 ASKs over one connection, after one
#   round that is not counted. The cluster runs as plain processes without
#   Docker and with the fake embedder. Everything is written under
#   veri/m4-olcum, which is deleted at the start. Uses ports 7800, 7801 and
#   7811 to 7815.
# Usage: bash scripts/m4-olcum.sh [location = memory|disk] [records per node = 20000]
#   With disk every ADD waits for fsync, so loading takes much longer.
set -euo pipefail
export LC_NUMERIC=C
cd "$(dirname "$0")/.."

location=${1:-memory}
records_per_node=${2:-20000}
case $location in
memory) store=bellek ;;
disk) store=disk ;;
*) store= ;;
esac
if [[ -z $store || ! $records_per_node =~ ^[1-9][0-9]{1,6}$ || $# -gt 2 ]]; then
  echo "usage: m4-olcum.sh [location = memory|disk] [records per node = 20000]" >&2
  exit 2
fi

round_count=3
same_total=$((records_per_node * 3))
client_address=127.0.0.1:7800
cluster_address=127.0.0.1:7801
node_base_port=7810
work_directory=$PWD/veri/m4-olcum
process_ids=()
stored_count=0

# Stops only the processes that this script started.
stop_cluster() {
  local process_id
  for process_id in "${process_ids[@]}"; do
    kill "$process_id" 2>/dev/null || true
    wait "$process_id" 2>/dev/null || true
  done
  process_ids=()
}

# Prints the reply to STATS, or nothing when nobody answers.
cluster_stats() {
  { exec 3<>"/dev/tcp/${client_address/://}"; } 2>/dev/null || return 0
  printf 'STATS\nQUIT\n' >&3
  timeout 5 grep -v '^BYE$' <&3 || true
  exec 3>&-
}

# Starts an empty cluster and waits for its nodes. $1: number of nodes.
start_cluster() {
  local node_number data_directory=$work_directory/data-$1
  mkdir -p "$data_directory"
  VERI=$data_directory/koordinator YERLESIM=shard KOPYA=1 EMBEDDER=sahte-embedder URETICI='' \
    koordinator -conf kume.conf -istemci "$client_address" -kume "$cluster_address" \
    > "$data_directory/koordinator.log" 2>&1 &
  process_ids+=($!)
  for node_number in $(seq 1 "$1"); do
    dugum -ad "dugum-$node_number" -koordinator "$cluster_address" \
      -dinle "127.0.0.1:$((node_base_port + node_number))" \
      -veri "$data_directory/dugum-$node_number" -depo "$store" \
      > "$data_directory/dugum-$node_number.log" 2>&1 &
    process_ids+=($!)
  done
  stored_count=0
  for _ in $(seq 100); do
    if [[ $(cluster_stats | grep -c ' CANLI ') -eq $1 ]]; then
      return 0
    fi
    sleep 0.2
  done
  echo "the cluster did not start, see $data_directory/*.log" >&2
  exit 1
}

# Adds records until the cluster holds $1 of them.
load_records() {
  local missing_count=$(($1 - stored_count))
  yuk -adres "$client_address" ekle -n "$missing_count" -es 16 -ilk "$((1000000 + stored_count))" > "$work_directory/ekle.txt"
  if [[ $(awk '$1 == "OK" { print $2 }' "$work_directory/ekle.txt") -ne $missing_count ]]; then
    echo "not every ADD answered OK, see $work_directory/ekle.txt" >&2
    exit 1
  fi
  stored_count=$1
}

# Measures the cluster and saves one table row. $1: series, $2: nodes.
measure_ask() {
  local round round_file=$work_directory/sor-$1-$2
  for round in $(seq 0 "$round_count"); do
    yuk -adres "$client_address" sor -n 100 -k 10 -es 1 -tohum "$((round + 2))" > "$round_file-$round.txt"
  done
  rm "$round_file-0.txt"
  sed -n 's/^Gecikme (ms): *ort *\([0-9.]*\) .*/\1/p' "$round_file"-?.txt |
    awk -v series="$1" -v nodes="$2" -v total="$stored_count" '
      { sum += $1; if (NR == 1 || $1 < low) low = $1; if ($1 > high) high = $1 }
      END { printf "%s %d %d %d %.2f %.2f %.2f\n", series, nodes, total / nodes, total, sum / NR, low, high }' \
      >> "$work_directory/rows.txt"
}

# Prints the rows of one series as a Markdown table. $1: series.
print_table() {
  echo "| Nodes | Records per node | Records in total | ASK 10 (ms, average of $round_count rounds) | Lowest to highest | Compared with 1 node |"
  echo "|---|---|---|---|---|---|"
  awk -v series="$1" '$1 == series {
    if (first == "") first = $5
    printf "| %d | %d | %d | %.2f | %.2f to %.2f | %.2f x |\n", $2, $3, $4, $5, $6, $7, $5 / first }' "$work_directory/rows.txt"
}

rm -rf "$work_directory"
mkdir -p "$work_directory"
go build -o "$work_directory/" ./cmd/dugum ./cmd/koordinator ./cmd/sahte-embedder ./cmd/yuk
export PATH=$work_directory:$PATH
trap stop_cluster EXIT

for node_count in 1 3 5; do
  echo "== $node_count nodes"
  start_cluster "$node_count"
  if ((node_count == 1)); then
    load_records "$records_per_node"
    measure_ask load "$node_count"
  fi
  load_records "$same_total"
  measure_ask total "$node_count"
  if ((node_count == 3)); then
    sed -n 's/^total 3/load 3/p' "$work_directory/rows.txt" >> "$work_directory/rows.txt"
  fi
  if ((node_count == 5)); then
    load_records "$((records_per_node * 5))"
    measure_ask load "$node_count"
  fi
  stop_cluster
done

{
  echo "Same number of records on every node:"
  echo
  print_table load
  echo
  echo "Same number of records in total:"
  echo
  print_table total
} | tee "$work_directory/results.md"
