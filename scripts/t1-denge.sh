#!/usr/bin/env bash
# File: scripts/t1-denge.sh
# Author: TASK-3
# Purpose: Runs scenario T1 of the assignment (odev/ODEV-METNI.md, section 7):
#   5 nodes, 2 copies of every record, 10000 ADDs. T1 passes when every ADD
#   answers OK and every node holds 0.8 to 1.2 times the average number of
#   records (section 6.1).
#   The cluster has 1 coordinator with ShardYerlesim and 5 nodes, as plain
#   processes without Docker, with the fake embedder. The ADDs are sent by
#   cmd/yuk. Everything is written under veri/t1-denge, which is deleted at
#   the start. Uses ports 7500, 7501 and 7511 to 7515.
# Usage: bash scripts/t1-denge.sh [location = memory] [records = 10000]
#   location: where the nodes keep the records, memory or disk
# Exit status: 0 GECTI (passed), 1 KALDI (failed), 2 the test could not run.
set -euo pipefail
cd "$(dirname "$0")/.."

location=${1:-memory}
record_count=${2:-10000}
case $location in
memory) store=bellek ;;
disk) store=disk ;;
*) store= ;;
esac
if [[ -z $store || ! $record_count =~ ^[1-9][0-9]{0,6}$ || $# -gt 2 ]]; then
  echo "usage: t1-denge.sh [location = memory|disk] [records = 10000]" >&2
  exit 2
fi

node_count=5
copy_count=2
connection_count=8
wait_limit=20
expected_copies=$((record_count * copy_count))

client_address=127.0.0.1:7500
cluster_address=127.0.0.1:7501
node_base_port=7510
work_directory=$PWD/veri/t1-denge
data_directory=$work_directory/data
process_ids=()

# Stops with exit status 2: the test itself could not run.
abort_test() {
  echo "t1-denge: $*" >&2
  exit 2
}

# Prints the result line and stops with exit status 1.
fail_test() {
  echo "T1 ($location): KALDI  ($*)"
  exit 1
}

# Stops only the processes that this script started.
stop_cluster() {
  local process_id
  for process_id in "${process_ids[@]}"; do
    kill "$process_id" 2>/dev/null || true
    wait "$process_id" 2>/dev/null || true
  done
}

# Prints the reply to STATS: one line per node, then the TOPLAM line. Prints
# nothing when nobody listens on the client port.
cluster_stats() {
  { exec 3<>"/dev/tcp/${client_address/://}"; } 2>/dev/null || return 0
  printf 'STATS\nQUIT\n' >&3
  timeout 5 grep -v '^BYE$' <&3 || true
  exec 3>&-
}

# Prints how many nodes are CANLI.
live_node_count() {
  cluster_stats | grep -c ' CANLI ' || true
}

# Prints the sum of the record counts of all nodes.
stored_copy_count() {
  cluster_stats | awk '$1 == "DUGUM" { sum += $5 } END { print sum + 0 }'
}

# Waits until a number reaches a target, at most wait_limit seconds, and
# returns 1 if it does not. $1: function that prints the number, $2: target.
wait_until_at_least() {
  local deadline=$((SECONDS + wait_limit))
  while ((SECONDS < deadline)); do
    if (($("$1") >= $2)); then
      return 0
    fi
    sleep 0.2
  done
  return 1
}

# Starts the coordinator and the nodes with empty data, and waits until every
# node has joined.
start_cluster() {
  local node_number
  VERI=$data_directory/koordinator YERLESIM=shard KOPYA=$copy_count \
    EMBEDDER=sahte-embedder URETICI='' \
    koordinator -conf kume.conf -istemci "$client_address" -kume "$cluster_address" \
    > "$work_directory/koordinator.log" 2>&1 &
  process_ids+=($!)
  for node_number in $(seq 1 "$node_count"); do
    dugum -ad "dugum-$node_number" -koordinator "$cluster_address" \
      -dinle "127.0.0.1:$((node_base_port + node_number))" \
      -veri "$data_directory/dugum-$node_number" -depo "$store" \
      > "$work_directory/dugum-$node_number.log" 2>&1 &
    process_ids+=($!)
  done
  wait_until_at_least live_node_count "$node_count" ||
    abort_test "the cluster did not start, see $work_directory/*.log"
}

# Sends the ADDs and checks that every one of them answered OK.
add_records() {
  local ok_count
  yuk -adres "$client_address" ekle -n "$record_count" -es "$connection_count" \
    > "$work_directory/yuk.txt" || abort_test "yuk stopped, see $work_directory/yuk.txt"
  ok_count=$(awk '$1 == "OK" { print $2 }' "$work_directory/yuk.txt")
  echo "ADD: ${ok_count:-0} of $record_count answered OK"
  if [[ ${ok_count:-0} -ne $record_count ]]; then
    fail_test "not every ADD answered OK, see $work_directory/yuk.txt"
  fi
}

# Reads a STATS reply, prints how far every node is from the average, and
# returns 1 if a node is outside 0.8 to 1.2 times the average. The limits are
# compared as whole numbers, so rounding cannot change the result.
check_balance() {
  awk -v nodes="$node_count" -v copies="$expected_copies" '
    BEGIN {
      average = copies / nodes
      printf "average = %d / %d = %.1f, allowed %.1f to %.1f\n",
        copies, nodes, average, average * 0.8, average * 1.2
    }
    $1 == "DUGUM" {
      inside = ($5 * nodes * 10 >= copies * 8 && $5 * nodes * 10 <= copies * 12)
      if (!inside)
        outside_count++
      printf "node %d: %d records, %.3f x average, %s\n",
        $2, $5, $5 / average, inside ? "inside" : "OUTSIDE"
    }
    END { exit outside_count > 0 }' "$1"
}

rm -rf "$work_directory"
mkdir -p "$data_directory"
go build -o "$work_directory/" ./cmd/dugum ./cmd/koordinator ./cmd/sahte-embedder ./cmd/yuk ||
  abort_test "go build failed"
export PATH=$work_directory:$PATH

[[ -z $(cluster_stats) ]] || abort_test "$client_address is already in use"
trap stop_cluster EXIT
start_cluster
add_records

# STATS shows the counts from the last heartbeats, which come every 2 s.
wait_until_at_least stored_copy_count "$expected_copies" ||
  fail_test "the nodes hold $(stored_copy_count) copies, expected $expected_copies"

cluster_stats | tee "$work_directory/stats.txt"
check_balance "$work_directory/stats.txt" ||
  fail_test "at least one node is outside 0.8 to 1.2 times the average"
echo "T1 ($location): GECTI  ($record_count ADDs OK, every node inside 0.8 to 1.2 times the average)"
