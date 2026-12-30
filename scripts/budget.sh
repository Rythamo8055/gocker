#!/bin/sh
# Little memory is a promise, so it is checked like everything else: this starts an empty panel on Linux, lets it rest,
# and fails when it needs more than the budget. Whoever needs more raises the numbers here and says why in the commit.
# The full measurement, next to other panels, is .github/workflows/bench.yml.
set -eu
size_most=58   # MB (1,000,000 bytes) of the program for linux/amd64
pss_most=56    # MB (1,048,576 bytes) of memory in all, with the pages of the program that are in use
own_most=20    # MB of it that the kernel cannot drop when an app needs the room
rest=${1:-120} # seconds

work=$(mktemp -d)
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$work/gocker" ./cmd/gocker
GOCKER_DATA="$work/data" GOCKER_HTTP=127.0.0.1:18080 GOCKER_HTTPS=off "$work/gocker" > "$work/log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null || true; wait $pid 2>/dev/null || true; rm -rf "$work"' EXIT
sleep "$rest"
kill -0 $pid || { cat "$work/log"; exit 1; }
threads=$(ls /proc/$pid/task | wc -l)
awk -v size="$(stat -c %s "$work/gocker")" -v threads="$threads" -v size_most=$size_most -v pss_most=$pss_most -v own_most=$own_most '
  $1 == "Pss:" { pss = $2 / 1024 }
  $1 == "Pss_Anon:" { own = $2 / 1024 }
  function line(what, is, most) { printf "%-32s %5.1f MB of %d\n", what, is, most; if (is > most) { bad = 1; print "  more than the budget in scripts/budget.sh" } }
  END { line("Program", size / 1000000, size_most); line("Memory at rest", pss, pss_most); line("Of it nobody else can have", own, own_most); print "Threads: " threads; exit bad }
' /proc/$pid/smaps_rollup
