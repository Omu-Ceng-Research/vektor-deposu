#!/usr/bin/env bash
# File: scripts/t3-dugum.sh
# Author: TASK-1
# Purpose: Kills one disk node with kill -9 under ADD load, starts it again,
#   and checks that every record that got OK is still readable (T3, node side).
#   The cluster has 1 coordinator and 1 node, so there is no second copy:
#   every GET must be answered from the files of the killed node. The data
#   folder is kept between rounds, so each recovery works on a longer file.
#   Everything is written under veri/t3-dugum, which is deleted at the start.
#   Uses ports 7400, 7401 and 7411.
# Usage: bash scripts/t3-dugum.sh [rounds = 10]   (about 30 s)
# Exit status: 0 GECTI (passed), 1 KALDI (failed), 2 the test could not run.
set -euo pipefail
cd "$(dirname "$0")/.."

round_count=${1:-10}
if ! [[ $round_count =~ ^[1-9][0-9]{0,2}$ ]]; then
  echo "usage: t3-dugum.sh [rounds = 10]" >&2
  exit 2
fi
worker_count=4

work_directory=$PWD/veri/t3-dugum
data_directory=$work_directory/data
rm -rf "$work_directory"
mkdir -p "$data_directory"

go build -o "$work_directory/" ./cmd/dugum ./cmd/koordinator ./cmd/sahte-embedder || exit 2
export PATH=$work_directory:$PATH

client_port=7400
cluster_port=7401
node_port=7411
coordinator_id=
node_id=

# Stops with exit status 2: the test itself could not run.
abort_test() {
  echo "t3-dugum: $*" >&2
  exit 2
}

# basit keeps the place of every record in memory, so the coordinator stays
# up for the whole test and only the node is killed.
start_coordinator() {
  VERI=$data_directory/koordinator YERLESIM=basit EMBEDDER=sahte-embedder URETICI='' \
    koordinator -conf kume.conf -istemci "127.0.0.1:$client_port" \
    -kume "127.0.0.1:$cluster_port" > "$work_directory/koordinator.log" 2>&1 &
  coordinator_id=$!
}

# Starts the node, always with the same name and data folder.
start_node() {
  dugum -ad dugum-1 -koordinator "127.0.0.1:$cluster_port" \
    -dinle "127.0.0.1:$node_port" -veri "$data_directory/dugum-1" -depo disk \
    >> "$work_directory/dugum.log" 2>&1 &
  node_id=$!
}

# Stops only the processes that this script started.
stop_cluster() {
  local process_id
  for process_id in $node_id $coordinator_id; do
    kill "$process_id" 2>/dev/null || true
    wait "$process_id" 2>/dev/null || true
  done
}
trap stop_cluster EXIT

# Sends one command on its own connection and prints the reply.
ask_once() {
  { exec 3<>"/dev/tcp/127.0.0.1/$client_port"; } 2>/dev/null || return 0
  printf '%s\nQUIT\n' "$1" >&3
  timeout 5 cat <&3 || true
  exec 3>&-
}

# Repeats a command until its reply matches a pattern, at most about 20 s.
# $1: command, $2: pattern.
wait_for_reply() {
  local attempt
  for attempt in $(seq 1 200); do
    if ask_once "$1" | grep -q "$2"; then
      return 0
    fi
    sleep 0.1
  done
  abort_test "no reply matching '$2' to '$1', see $work_directory/*.log"
}

# Sends ADDs one at a time until one is not answered with OK, and writes the
# id and text of every OK record to a file. $1: round, $2: worker.
add_records() {
  local id text reply number=0 ok_file=$work_directory/ok-$1-$2.txt
  : > "$ok_file"
  exec 3<>"/dev/tcp/127.0.0.1/$client_port"
  while true; do
    number=$((number + 1))
    id=$(($1 * 1000000 + $2 * 100000 + number))
    text="round $1 worker $2 record $number"
    reply=
    printf 'ADD %s %s\n' "$id" "$text" >&3
    IFS= read -r -t 10 reply <&3 || break
    [ "$reply" = OK ] || break
    printf '%s\t%s\n' "$id" "$text" >> "$ok_file"
  done
  exec 3>&-
  echo "$reply" > "$work_directory/last-$1-$2.txt"
}

# GETs every record that got OK so far and counts the wrong replies.
count_wrong_records() {
  cut -f2 "$work_directory/ok.txt" | sed 's/^/TEXT /' > "$work_directory/expected.txt"
  exec 3<>"/dev/tcp/127.0.0.1/$client_port"
  { cut -f1 "$work_directory/ok.txt" | sed 's/^/GET /'; echo QUIT; } >&3 &
  local writer_id=$!
  { timeout 60 cat <&3 || true; } | grep -v '^BYE$' > "$work_directory/replies.txt" || true
  wait "$writer_id" || true
  exec 3>&-
  diff "$work_directory/expected.txt" "$work_directory/replies.txt" | grep -c '^<' || true
}

[ -z "$(ask_once STATS)" ] || abort_test "port $client_port is already in use"
start_coordinator
start_node
wait_for_reply STATS ' CANLI '

failed_rounds=0
for round in $(seq 1 "$round_count"); do
  worker_ids=()
  for worker in $(seq 1 "$worker_count"); do
    add_records "$round" "$worker" &
    worker_ids+=($!)
  done

  # Kill the node at a random moment between 0.2 s and 1.9 s, under load.
  sleep "$((RANDOM % 2)).$((RANDOM % 8 + 2))"
  kill -9 "$node_id" 2>/dev/null || abort_test "the node stopped on its own, see $work_directory/dugum.log"
  wait "$node_id" 2>/dev/null || true
  wait "${worker_ids[@]}"

  start_node
  cat "$work_directory"/ok-*.txt > "$work_directory/ok.txt"
  [ -s "$work_directory/ok.txt" ] || abort_test "no ADD answered OK"
  # A new ADD shows that the node is back and accepts records again. Waiting
  # for an old record instead would hide a lost record as a test error.
  wait_for_reply "ADD $((999000000 + round)) after restart $round" '^OK$'

  ok_count=$(wc -l < "$work_directory/ok.txt")
  wrong_count=$(count_wrong_records)
  echo "round $round: $ok_count records got OK so far, $wrong_count not readable"
  if [ "$wrong_count" -ne 0 ]; then
    failed_rounds=$((failed_rounds + 1))
    break
  fi
done

cut_count=$(grep -c 'recovery: kept' "$work_directory/dugum.log" || true)
echo "recovery cut a half-written tail in $cut_count restarts"
grep 'recovery: kept' "$work_directory/dugum.log" | sed 's/^.*recovery: /  /' || true

if [ "$failed_rounds" -ne 0 ]; then
  echo "T3 (node): KALDI  (evidence in $work_directory)"
  exit 1
fi
echo "T3 (node): GECTI  ($round_count kills, all $ok_count records that got OK are readable)"
