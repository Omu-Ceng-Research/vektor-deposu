#!/usr/bin/env bash
# File: scripts/m3-olcum.sh
# Author: TASK-4
# Purpose: Counts the system calls of one disk node while it handles 1000
#   Kaydet and 100 Ara requests (M3 of odev/ODEV-METNI.md, section 8).
#   The cluster has 1 coordinator (YERLESIM=shard, KOPYA=1) and 1 node, as
#   plain processes without Docker, so the node gets every request. The node
#   is started under "strace -c -f" and stopped with SIGTERM, so the counts
#   also hold its start and its stop. To show how many calls that is, one
#   more node runs for 10 s without any request (the "idle" column).
#   The table lists the calls that the requests raised by at least 100.
#   Everything is written under veri/m3-olcum, which is deleted at the start.
#   The table is saved to veri/m3-olcum/results.md, and the output of strace
#   to strace-<round>.txt next to it. Uses ports 7600, 7601 and 7611.
# Usage: bash scripts/m3-olcum.sh [rounds = 3]   (needs strace; a round
#   takes a few seconds on an SSD and over a minute on a hard disk)
set -euo pipefail
export LC_ALL=C
cd "$(dirname "$0")/.."

round_count=${1:-3}
if ! [[ $round_count =~ ^[1-9]$ && $# -le 1 ]]; then
    echo "usage: m3-olcum.sh [rounds = 3]" >&2
    exit 2
fi
add_count=1000
ask_count=100
idle_seconds=10

work_directory=$PWD/veri/m3-olcum
client_port=7600
cluster_port=7601
node_port=7611
coordinator_pid=
strace_pid=

# Stops with exit status 2: the measurement could not run.
abort_measurement() {
    echo "m3-olcum: $*" >&2
    exit 2
}

# Prints the coordinator's STATS reply; prints nothing if nobody listens.
cluster_stats() {
    { exec 3<>"/dev/tcp/127.0.0.1/$client_port"; } 2>/dev/null || return 0
    printf 'STATS\nQUIT\n' >&3
    timeout 5 cat <&3 || true
    exec 3>&-
}

# Stops the node, which makes strace write its table, then the coordinator.
stop_cluster() {
    if [[ -n $strace_pid ]]; then
        pkill -TERM -P "$strace_pid" || true
        wait "$strace_pid" || true
        strace_pid=
    fi
    if [[ -n $coordinator_pid ]]; then
        kill "$coordinator_pid" 2>/dev/null || true
        wait "$coordinator_pid" || true
        coordinator_pid=
    fi
}

# Starts the coordinator and the traced node on empty folders and waits until
# the node has joined. $1: file for the table of strace.
start_cluster() {
    local data_directory=$work_directory/data
    [[ -z $(cluster_stats) ]] || abort_measurement "port $client_port is already in use"
    rm -rf "$data_directory"
    mkdir -p "$data_directory"
    VERI=$data_directory/koordinator YERLESIM=shard KOPYA=1 EMBEDDER=sahte-embedder URETICI='' \
        koordinator -conf kume.conf -istemci "127.0.0.1:$client_port" -kume "127.0.0.1:$cluster_port" \
        >"$work_directory/koordinator.log" 2>&1 &
    coordinator_pid=$!
    strace -c -f -o "$1" dugum -ad dugum-1 -koordinator "127.0.0.1:$cluster_port" \
        -dinle "127.0.0.1:$node_port" -veri "$data_directory/dugum-1" -depo disk \
        >"$work_directory/dugum.log" 2>&1 &
    strace_pid=$!
    for _ in $(seq 1 100); do
        if cluster_stats | grep -q ' CANLI '; then
            return 0
        fi
        sleep 0.1
    done
    abort_measurement "the node did not join, see $work_directory/*.log"
}

# Prints the result table from the strace tables of all rounds and of the idle
# node. In a line of strace the 4th field is the number of calls, the 1st the
# share of the kernel CPU time, and the last one the name of the call.
print_table() {
    echo "| System call | Calls (average of $round_count) | Lowest to highest | Idle node, $idle_seconds s | Kernel CPU time |"
    echo "|---|---|---|---|---|"
    awk -v rounds="$round_count" '
        $4 !~ /^[0-9]+$/ || $NF == "total" { next }
        FILENAME ~ /idle/ { idle[$NF] = $4; next }
        {
            calls[$NF] += $4
            share[$NF] += $1
            if (!($NF in lowest) || $4 < lowest[$NF]) lowest[$NF] = $4
            if ($4 > highest[$NF]) highest[$NF] = $4
        }
        END {
            for (name in calls)
                if (calls[name] / rounds - idle[name] >= 100)
                    printf "| `%s` | %.0f | %d to %d | %d | %.1f%% |\n", name,
                        calls[name] / rounds, lowest[name], highest[name], idle[name], share[name] / rounds
        }' "$work_directory"/strace-[0-9].txt "$work_directory/strace-idle.txt" | sort -t '|' -k 3,3nr
}

command -v strace >/dev/null || abort_measurement "strace is not installed"
rm -rf "$work_directory"
mkdir -p "$work_directory"
go build -o "$work_directory/" ./cmd/dugum ./cmd/koordinator ./cmd/sahte-embedder ./cmd/yuk ||
    abort_measurement "go build failed"
export PATH=$work_directory:$PATH
trap stop_cluster EXIT

for round in $(seq 1 "$round_count"); do
    echo "== round $round: $add_count Kaydet, $ask_count Ara"
    start_cluster "$work_directory/strace-$round.txt"
    yuk -adres "127.0.0.1:$client_port" ekle -n "$add_count" -es 1 >"$work_directory/yuk-ekle-$round.txt"
    yuk -adres "127.0.0.1:$client_port" sor -n "$ask_count" -k 10 >"$work_directory/yuk-sor-$round.txt"
    stop_cluster
    grep -Eq "^ +OK +$add_count\$" "$work_directory/yuk-ekle-$round.txt" ||
        abort_measurement "not every ADD answered OK, see yuk-ekle-$round.txt"
    grep -Eq "1/1 +$ask_count\$" "$work_directory/yuk-sor-$round.txt" ||
        abort_measurement "not every ASK was answered by the node, see yuk-sor-$round.txt"
done

echo "== idle node for $idle_seconds s"
start_cluster "$work_directory/strace-idle.txt"
sleep "$idle_seconds"
stop_cluster

{
    print_table
    echo
    echo "- CPU: $(awk -F ': ' '/^model name/ { print $2; exit }' /proc/cpuinfo)"
    echo "- Disk: $(lsblk -sno MODEL "$(df --output=source "$work_directory" | tail -n 1)" 2>/dev/null | awk 'NF { print; exit }')"
    echo "- File system: $(df --output=fstype "$work_directory" | tail -n 1)"
    echo "- Linux $(uname -r), $(go version | cut -d ' ' -f 3), $(strace --version | head -n 1), no Docker"
} | tee "$work_directory/results.md"
