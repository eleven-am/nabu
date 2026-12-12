#!/usr/bin/env bash
set -euo pipefail

shards="${SHARDS:-4}"
root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

cd "$root"
go test -race -c -o "$work/store.test" ./internal/store

cd "$root/internal/store"
"$work/store.test" -test.list '^Test' > "$work/tests.txt"
total="$(wc -l < "$work/tests.txt" | tr -d ' ')"

for ((shard = 0; shard < shards; shard++)); do
	awk -v n="$shards" -v s="$shard" 'NR % n == s { names = names (names ? "|" : "") $0 } END { print "^(" names ")$" }' \
		"$work/tests.txt" > "$work/shard-$shard.pattern"
done

pids=()
for ((shard = 0; shard < shards; shard++)); do
	"$work/store.test" -test.count=1 -test.timeout="${TIMEOUT:-60m}" \
		-test.run "$(cat "$work/shard-$shard.pattern")" > "$work/shard-$shard.log" 2>&1 &
	pids+=("$!")
done

status=0
for ((shard = 0; shard < shards; shard++)); do
	wait "${pids[$shard]}" || { status=1; cat "$work/shard-$shard.log"; }
done

if [ "$status" -eq 0 ]; then
	echo "ok internal/store: $total tests across $shards shards"
fi
exit "$status"
