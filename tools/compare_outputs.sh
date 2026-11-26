#!/bin/sh
# Compares two output trees written by tools/run_outputs.sh, file by file, and lists every file
# that differs or exists on one side only. Exits 1 if anything differs.
#
#   tools/compare_outputs.sh /tmp/baseline /tmp/after
set -eu

BASE=${1:?usage: tools/compare_outputs.sh BASE NEW}
NEW=${2:?usage: tools/compare_outputs.sh BASE NEW}
# run_inputs.csv is left out: it records the run's input files, whose paths and times differ
# between runs of the same inputs.
list() { (cd "$1" && find . -type f ! -name run_inputs.csv | sort); }
status=0
for f in $( (list "$BASE"; list "$NEW") | sort -u); do
	if [ ! -f "$BASE/$f" ]; then
		echo "only in new:  ${f#./}"; status=1
	elif [ ! -f "$NEW/$f" ]; then
		echo "only in base: ${f#./}"; status=1
	elif ! cmp -s "$BASE/$f" "$NEW/$f"; then
		echo "differs:      ${f#./}"; status=1
	fi
done
[ $status -eq 0 ] && echo "no differences ($(list "$BASE" | wc -l | tr -d ' ') files)"
exit $status
