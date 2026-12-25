#!/usr/bin/env bash
# race-shards.sh DIR BIN N [FLAGS]: runs the tests of BIN, a package's test
# binary (go test -c, with -race or without: CI's Test step runs the
# gateway's plain binary through it too, #2191), from the package's DIR in N
# processes at once, and
# fails if any test process does. FLAGS go to every process. A package's
# tests run one at a time unless they call t.Parallel, which t.Setenv rules
# out, so the gateway's suite under the race detector keeps one core busy;
# N processes keep N busy. Each process isolates its own home (the
# package's TestMain).
#
# The tests go in chunks of about RACE_CHUNK (default 32), and each of the
# N workers takes the next chunk when it is done with one. A
# fixed split of the tests into N shares left one share with the slow
# tests: on macOS CI the gateway's three took 12, 16 and over 20 minutes
# (#5361, #5320), while chunks taken in turn end within a chunk of each
# other. Each chunk is a process of its own, ~1s of start-up under -race.
#
# Cut short (SIGINT or SIGTERM, which is how a CI step ends at its cap), it
# says how far it got, and names the chunks still running with the tests and
# the stacks they are in, and the slowest ones: a chunk that hung on macOS CI
# met the step's cap with nothing printed (#11449). The runner signals only
# the step's own process, so the step starts this with exec, and it gives it
# ~7 seconds.
set -euo pipefail
pkg=$1 bin=$2 n=$3
shift 3
size=${RACE_CHUNK:-32}
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
(cd "$pkg" && "$bin" -test.list '.*') | grep -E '^(Test|Example|Fuzz)' | sort >"$dir/all"
total=$(wc -l <"$dir/all" | tr -d ' ')
# the Nth test goes in chunk N mod m: tests named alike are often slow
# alike (TestCodex..., TestCompaction...), and spread they don't make one
# chunk that ends long after the rest
m=$(((total + size - 1) / size))
awk -v m="$m" -v d="$dir" '{f = sprintf("%s/c.%04d", d, NR % m); print >> f; close(f)}' "$dir/all"
printf '%s\n' "$dir"/c.* >"$dir/chunks"
chunks=$(wc -l <"$dir/chunks" | tr -d ' ')
echo "$total tests in $chunks chunks of $size, $n at a time"

# run CHUNK DIR BIN FLAGS...: one chunk's tests. Beside it go its log, when it
# started, its process and, at its end, its status, seconds and tests.
cat >"$dir/run" <<'EOF2'
#!/usr/bin/env bash
c=$1 pkg=$2 bin=$3
shift 3
re="^($(paste -sd'|' "$c"))\$"
start=$(date +%s)
echo "$start" >"$c.start"
if (cd "$pkg" && exec sh -c 'echo $$ >"$0" && exec "$@"' "$c.pid" "$bin" -test.run "$re" "$@") >"$c.log" 2>&1; then st=ok; else st=FAIL; fi
echo "$st $(($(date +%s) - start)) ${c##*/}: $(head -1 "$c") .. $(tail -1 "$c")" >"$c.new"
mv "$c.new" "$c.st"
EOF2
chmod +x "$dir/run"

# slowest: the chunks that took longest, of those that ended
slowest() {
	cat "$dir"/c.*.st 2>/dev/null | sort -k2,2rn | awk 'NR <= 5 {end = $1 == "ok" ? "" : ", " $1; $1 = ""; sub(/^ /, ""); sub(/ /, "s "); print $0 end}'
}

# cut: told to stop before the end. xargs goes first, so that no other chunk
# starts; SIGQUIT makes a Go test process write every goroutine's stack.
cut() {
	trap '' INT TERM
	{ kill -KILL "$xargs" && wait "$xargs"; } 2>/dev/null || true
	local now done c running=()
	now=$(date +%s)
	done=$(slowest)
	while read -r c; do
		if [ -f "$c.start" ] && [ ! -f "$c.st" ]; then
			running+=("$c")
			kill -QUIT "$(cat "$c.pid" 2>/dev/null)" 2>/dev/null || true
		fi
	done <"$dir/chunks"
	echo "::error::cut after $((now - start))s: $(ls "$dir" | grep -c '\.st$') of $chunks chunks done, ${#running[@]} running"
	sleep 1
	for c in ${running[@]+"${running[@]}"}; do
		echo "still running, $((now - $(cat "$c.start")))s: ${c##*/}, in $(grep -oE '\.(Test|Example|Fuzz)[A-Za-z0-9_]*' "$c.log" | tr -d . | grep -xF -f "$c" | sort -u | paste -sd' ' -)"
		echo "::group::${c##*/}: its tests, then its log and stacks"
		paste -sd' ' "$c"
		cat "$c.log"
		echo "::endgroup::"
	done
	echo "the slowest chunks done:"
	echo "$done"
	# what a killed xargs and its chunks leave is in its process group
	kill -KILL -- "-$xargs" 2>/dev/null || true
	exit 1
}

start=$(date +%s)
# a chunk whose process didn't finish has no status, and fails below.
# In the background, since bash runs a trap only once its command has ended,
# and with job control (-m), since without it bash has a background command,
# and so every test, ignore SIGINT and SIGQUIT.
set -m
xargs -P "$n" -I{} "$dir/run" {} "$pkg" "$bin" "$@" <"$dir/chunks" &
xargs=$!
trap cut INT TERM
wait "$xargs" || true
trap - INT TERM
set +m
fail=0
while read -r c; do
	st=FAIL secs=?
	if [ -f "$c.st" ]; then read -r st secs _ <"$c.st"; fi
	echo "::group::${c##*/} $st ($(wc -l <"$c" | tr -d ' ') tests, ${secs}s): $(head -1 "$c") .. $(tail -1 "$c")"
	cat "$c.log" 2>/dev/null || true
	echo "::endgroup::"
	if [ "$st" != ok ]; then
		fail=1
		# a timed-out process names the tests it was in under its panic
		awk '/^(--- FAIL|FAIL|panic|WARNING: DATA RACE)/ {print; n = 1; in_run = 0; next}
			/^\trunning tests:/ {in_run = 1}
			in_run && /^\t/ {print; next}
			{in_run = 0}
			END {exit !n}' "$c.log" 2>/dev/null || echo "${c##*/}: no status, its process didn't finish"
	fi
done <"$dir/chunks"
echo "$total tests in $(($(date +%s) - start))s; the slowest chunks:"
slowest
exit $fail
