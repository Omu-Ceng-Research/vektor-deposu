#!/usr/bin/env bash
# File: scripts/ek-testler.sh
# Author: TASK-4
# Purpose: Extra failure tests that the assignment does not list (T1 to T6 do
#   not cover them). Prints GECTI or KALDI for each:
#     E1  3 copies, 2 of 5 nodes killed: every GET right, same ASK results
#     E2  50 connections add the same id at once: exactly one gets OK
#     E3  the embedder is killed with kill -9 under load: it is started
#         again, no zombie is left and every ADD that got OK is readable
#     E4  the language model cannot be reached: ANSWER answers ERROR URETICI,
#         ASK and GET go on working
#     E5  fewer live nodes than copies: ADD answers ERROR YETERSIZ_KOPYA, and
#         the same ADD works once a node is back
#     E6  1 copy, 1 node killed: GET answers ERROR ERISILEMEZ for the records
#         of that node and the right text for all others
#     E7  wrong commands: ERROR GECERSIZ, NOT_FOUND, and texts of 4096 bytes
#         are accepted, 4097 are not
#   Every test has its own fresh cluster of plain processes, without Docker
#   and with the fake embedder. Everything is written under veri/ek-testler,
#   which is deleted at the start. Uses ports 7900, 7901 and 7911 to 7915.
# Usage: bash scripts/ek-testler.sh [location = disk|memory] [records = 1000]
# Exit status: 0 all passed, 1 at least one KALDI, 2 the test could not run.
set -euo pipefail
cd "$(dirname "$0")/.."

location=${1:-disk}
record_count=${2:-1000}
case $location in
memory) store=bellek ;;
disk) store=disk ;;
*) store= ;;
esac
if [[ -z $store || ! $record_count =~ ^[1-9][0-9]{1,5}$ || $# -gt 2 ]] || ((record_count < 20)); then
  echo "usage: ek-testler.sh [location = disk|memory] [records = 1000, at least 20]" >&2
  exit 2
fi

client_address=127.0.0.1:7900
cluster_address=127.0.0.1:7901
node_base_port=7910
work_directory=$PWD/veri/ek-testler
failed_tests=0
coordinator_pid=
declare -A node_pids=()

# Stops only the processes that this script started.
stop_cluster() {
  local process_id
  for process_id in $coordinator_pid "${node_pids[@]}"; do
    kill -9 "$process_id" 2>/dev/null || true
    while kill -0 "$process_id" 2>/dev/null; do
      sleep 0.01
    done
  done
  coordinator_pid=
  node_pids=()
}

# Sends one command and prints the first line of the reply.
send_command() {
  local reply_line=
  exec 3<>"/dev/tcp/${client_address/://}"
  printf '%s\n' "$1" >&3
  IFS= read -r -t 30 reply_line <&3 || true
  exec 3>&-
  printf '%s\n' "$reply_line"
}

# Waits until a number of nodes is in a state. $1: CANLI or OLU, $2: number.
wait_for_nodes() {
  local deadline=$((SECONDS + 30)) stats_reply
  while ((SECONDS < deadline)); do
    if exec 4<>"/dev/tcp/${client_address/://}"; then
      printf 'STATS\nQUIT\n' >&4
      stats_reply=$(timeout 5 cat <&4 || true)
      exec 4>&-
      if [[ $(grep -c " $1 " <<< "$stats_reply" || true) -eq $2 ]]; then
        return 0
      fi
    fi 2>/dev/null
    sleep 0.2
  done
  echo "not $2 nodes $1 within 30 s, see $work_directory/*.log" >&2
  return 1
}

start_node() {
  dugum -ad "dugum-$1" -koordinator "$cluster_address" -dinle "127.0.0.1:$((node_base_port + $1))" \
    -veri "$work_directory/data/dugum-$1" -depo "$store" >> "$work_directory/dugum-$1.log" 2>&1 &
  node_pids[$1]=$!
  disown
}

kill_node() {
  kill -9 "${node_pids[$1]}"
  unset "node_pids[$1]"
}

# Starts an empty cluster. $1: nodes, $2: copies of every record.
start_cluster() {
  local node_number
  stop_cluster
  rm -rf "$work_directory/data"
  mkdir -p "$work_directory/data"
  VERI=$work_directory/data/koordinator YERLESIM=shard KOPYA=$2 EMBEDDER=sahte-embedder \
    URETICI=http://127.0.0.1:9 koordinator -conf kume.conf -istemci "$client_address" \
    -kume "$cluster_address" >> "$work_directory/koordinator.log" 2>&1 &
  coordinator_pid=$!
  disown
  for node_number in $(seq 1 "$1"); do
    start_node "$node_number"
  done
  wait_for_nodes CANLI "$1"
}

# Runs the test client. $1: command, then more options.
client() {
  local command_name=$1
  shift
  clustertest "$command_name" -address "$client_address" -count "$record_count" "$@"
}

test_e1() {
  start_cluster 5 3
  client add -file "$work_directory/ids.txt"
  client ask -file "$work_directory/ask.txt"
  kill_node 2
  kill_node 3
  wait_for_nodes OLU 2
  client get -file "$work_directory/ids.txt"
  client ask -compare "$work_directory/ask.txt"
}

test_e2() {
  start_cluster 5 2
  client race -connections 50
}

test_e3() {
  local load_pid embedder_pid new_pid zombie_count
  start_cluster 5 2
  embedder_pid=$(pgrep -P "$coordinator_pid")
  client add -file "$work_directory/ids.txt" &
  load_pid=$!
  sleep 0.05
  kill -9 "$embedder_pid"
  wait "$load_pid" || echo "(ADDs that ran during the kill may answer ERROR MODEL)"
  new_pid=$(pgrep -P "$coordinator_pid")
  zombie_count=$(ps -o stat= --ppid "$coordinator_pid" | grep -c Z || true)
  echo "embedder $embedder_pid was killed, $new_pid runs now, zombies: $zombie_count"
  [[ $new_pid != "$embedder_pid" && $zombie_count -eq 0 ]]
  [[ $(send_command "ADD 5 after the new start") == OK ]]
  client get -file "$work_directory/ids.txt"
}

test_e4() {
  local answer_reply ask_reply
  start_cluster 3 2
  client add -file "$work_directory/ids.txt"
  answer_reply=$(send_command "ANSWER 3 Who found the red lantern?")
  ask_reply=$(send_command "ASK 3 Who found the red lantern?")
  echo "ANSWER: $answer_reply, ASK: $ask_reply"
  [[ $answer_reply == "ERROR URETICI" && $ask_reply == "RESULTS 3 3/3" ]]
  client get -file "$work_directory/ids.txt"
}

test_e5() {
  local refused_reply missing_reply repeated_reply
  start_cluster 2 2
  kill_node 2
  wait_for_nodes OLU 1
  refused_reply=$(send_command "ADD 1 needs two nodes")
  missing_reply=$(send_command "GET 1")
  start_node 2
  wait_for_nodes CANLI 2
  repeated_reply=$(send_command "ADD 1 needs two nodes")
  echo "one node: ADD $refused_reply, GET $missing_reply; two nodes: ADD $repeated_reply"
  [[ $refused_reply == "ERROR YETERSIZ_KOPYA" && $missing_reply == NOT_FOUND && $repeated_reply == OK ]]
}

test_e6() {
  local lost_count client_status=0
  start_cluster 3 1
  client add -file "$work_directory/ids.txt"
  # STATS shows the counts from the last heartbeats, which come every 2 s.
  sleep 3
  lost_count=$(send_command STATS | awk '{ print $5 }')
  kill_node 1
  wait_for_nodes OLU 1
  client get -file "$work_directory/ids.txt" > "$work_directory/e6.txt" 2>&1 || client_status=$?
  echo "node 1 held $lost_count records. $(head -n 2 "$work_directory/e6.txt" | tr -s '\n ' ' ')"
  ((client_status == 1 && lost_count > 0))
  grep -q "^GET: $((record_count - lost_count)) of $record_count right" "$work_directory/e6.txt"
  [[ $(grep -c '^  id' "$work_directory/e6.txt") -eq $(grep -c 'ERROR ERISILEMEZ$' "$work_directory/e6.txt") ]]
}

test_e7() {
  local longest_text command_line wanted_reply received_reply
  start_cluster 3 2
  longest_text=$(head -c 4096 /dev/zero | tr '\0' x)
  while IFS='|' read -r command_line wanted_reply; do
    received_reply=$(send_command "$command_line")
    if [[ $received_reply != "$wanted_reply" ]]; then
      echo "'${command_line:0:40}' answered '$received_reply', expected '$wanted_reply'"
      return 1
    fi
  done << COMMANDS
ADD abc text|ERROR GECERSIZ
ADD -1 text|ERROR GECERSIZ
ADD 18446744073709551616 text|ERROR GECERSIZ
ADD 18446744073709551615 largest id|OK
GET 18446744073709551615|TEXT largest id
ADD 1|ERROR GECERSIZ
ADD 2 $longest_text|OK
ADD 3 ${longest_text}x|ERROR GECERSIZ
ADD 2 again|ERROR VAR
GET 3|NOT_FOUND
ASK 0 text|ERROR GECERSIZ
ASK 101 text|ERROR GECERSIZ
HELLO|ERROR GECERSIZ
QUIT|BYE
COMMANDS
  echo "14 commands answered as the protocol says"
}

# Runs one test in a shell of its own, so that the first wrong step ends it.
# $1: function, $2: description.
run_test() {
  local test_status=0
  echo "== $2"
  (
    set -e
    trap stop_cluster EXIT
    "$1"
  ) &
  wait $! || test_status=$?
  if ((test_status == 0)); then
    echo "$2: GECTI"
  else
    echo "$2: KALDI"
    failed_tests=$((failed_tests + 1))
  fi
}

rm -rf "$work_directory"
mkdir -p "$work_directory"
go build -o "$work_directory/" ./cmd/dugum ./cmd/koordinator ./cmd/sahte-embedder ./cmd/clustertest || exit 2
export PATH=$work_directory:$PATH

run_test test_e1 "E1 (3 copies, 2 nodes killed)"
run_test test_e2 "E2 (one id from 50 connections)"
run_test test_e3 "E3 (embedder killed under load)"
run_test test_e4 "E4 (no language model)"
run_test test_e5 "E5 (fewer nodes than copies)"
run_test test_e6 "E6 (1 copy, 1 node killed)"
run_test test_e7 "E7 (wrong commands and limits)"
((failed_tests == 0))
