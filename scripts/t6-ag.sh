#!/usr/bin/env bash
# File: scripts/t6-ag.sh
# Author: TASK-4
# Purpose: Runs scenario T6 of the assignment (odev/ODEV-METNI.md, section 7):
#   T1 and T2 on a cluster that is already running on several computers.
#   It can be started on any machine that reaches the coordinator:
#     T1  sends the ADDs, all must answer OK, and every node must hold 0.8 to
#         1.2 times the average number of records.
#     T2  sends 20 fixed ASK questions, asks you to kill -9 one node, waits
#         until the coordinator marks it OLU, then reads every record back
#         and asks the same questions again: all texts must be right and the
#         results must be the same.
#   The cluster needs YERLESIM=shard, KOPYA=2 and all nodes CANLI. The ids
#   must be new, so give another first id for a second run. The replies are
#   kept in veri/t6-ag, which is deleted at the start.
# Usage: bash scripts/t6-ag.sh <coordinator>[:7000] [records = 10000] [first id = 100000]
# Exit status: 0 both passed, 1 at least one KALDI, 2 the test could not run.
set -euo pipefail
cd "$(dirname "$0")/.."

coordinator=${1:-}
record_count=${2:-10000}
first_record_id=${3:-100000}
if [[ -z $coordinator || ! $record_count =~ ^[1-9][0-9]{1,6}$ || ! $first_record_id =~ ^[0-9]{1,18}$ || $# -gt 3 ]] || ((record_count < 20)); then
  echo "usage: t6-ag.sh <coordinator>[:7000] [records = 10000, at least 20] [first id = 100000]" >&2
  exit 2
fi
[[ $coordinator == *:* ]] || coordinator+=:7000

kill_wait_limit=600
work_directory=$PWD/veri/t6-ag

# Prints the reply to STATS, or nothing when nobody answers.
cluster_stats() {
  { exec 3<>"/dev/tcp/${coordinator/://}"; } 2>/dev/null || return 0
  printf 'STATS\nQUIT\n' >&3
  timeout 5 grep -v '^BYE$' <&3 || true
  exec 3>&-
}

# Prints how many nodes are in a state. $1: CANLI or OLU.
node_count_in_state() {
  cluster_stats | grep -c " $1 " || true
}

# Prints the result line of one part and remembers a failure.
# $1: T1 or T2, $2: exit status of the part.
report() {
  if (($2 == 0)); then
    echo "T6, $1 on the network: GECTI"
  else
    echo "T6, $1 on the network: KALDI"
    failed_parts=$((failed_parts + 1))
  fi
}

# Runs the test client with the options that every command shares.
client() {
  local command_name=$1
  shift
  "$work_directory/clustertest" "$command_name" -address "$coordinator" \
    -first "$first_record_id" -count "$record_count" "$@"
}

run_t1() {
  client add -file "$work_directory/ids.txt" || return 1
  # STATS shows the counts from the last heartbeats, which come every 2 s.
  sleep 5
  client balance
}

run_t2() {
  local deadline
  client ask -file "$work_directory/ask-before.txt" || return 1
  echo "Now stop ONE node with kill -9 (Docker: docker kill -s KILL <container>). Waiting for it to become OLU ..."
  deadline=$((SECONDS + kill_wait_limit))
  until (($(node_count_in_state OLU) == 1)); do
    if ((SECONDS >= deadline)); then
      echo "no node was marked OLU within $kill_wait_limit s"
      return 1
    fi
    sleep 0.5
  done
  cluster_stats | grep ' OLU '
  client get -file "$work_directory/ids.txt" || return 1
  client ask -file "$work_directory/ask-after.txt" -compare "$work_directory/ask-before.txt"
}

rm -rf "$work_directory"
mkdir -p "$work_directory"
go build -o "$work_directory/" ./cmd/clustertest || exit 2
if (($(node_count_in_state CANLI) < 3 || $(node_count_in_state OLU) > 0)); then
  echo "t6-ag: $coordinator must answer STATS with at least 3 nodes, all CANLI" >&2
  exit 2
fi

failed_parts=0
echo "nodes on $(cluster_stats | awk '$1 == "DUGUM" { sub(/:.*/, "", $3); print $3 }' | sort -u | wc -l) computers"
part_status=0
run_t1 || part_status=$?
report T1 "$part_status"
part_status=0
run_t2 || part_status=$?
report T2 "$part_status"
((failed_parts == 0))
