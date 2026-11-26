#!/bin/sh
# Builds the five shipped select-and-ultimate files with smoker distinct and
# preferred blocks from the SOA's XTbML files (OT1d):
#   2001_cso_anb.csv 2001_cso_alb.csv 2017_cso_loaded_anb.csv
#   2017_cso_loaded_alb.csv 2015_vbt_anb.csv
#
#   tools/build_select_tables.sh SRC OUT [--no-juvenile]
#
# SRC holds the SOA table database's files as t<number>.xml
# (https://mort.soa.org/data/t<number>.xml; the numbers are the cells below,
# 70 files). They are not kept in the repository: download them into an
# empty folder of their own. OUT is where the five files are written; compare
# them with tables/USA_Mortality/ before copying (sha256sum).
#
# Each smoker distinct and preferred block carries the SOA's select issue
# ages (16-95 on the 2001 CSO, 18-95 on the 2017 CSO and the 2015 VBT) and,
# below them, rows from issue age 0: the same sex's composite (2015 VBT:
# unismoke) rates while the attained age is below 16 (18), then the table's
# own rates (tools/combine_tables.py, FILE.xml@LO-HI^COMPOSITE.xml).
# --no-juvenile leaves those rows out for rate-text checks against the
# pre-OT1d tables. Not carried either way: the 2001 CSO's select issue ages 96-99
# (their rows stop at age 120, so they have no ultimate rate at issue age +
# 25, and the file format has no short row).
set -eu

[ $# -ge 2 ] || { sed -n '2,24p' "$0"; exit 2; }
src=$1
out=$2
juvenile=1
[ "${3:-}" = "--no-juvenile" ] && juvenile=0
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$out"
out=$(cd "$out" && pwd)

# cell LO NUMBER COMPOSITE: one dedicated block's FILE argument.
cell() {
	if [ "$juvenile" = 1 ]; then
		printf '%s' "$src/t$2.xml@$1-95^$src/t$3.xml"
	else
		printf '%s' "$src/t$2.xml@$1-95"
	fi
}

# cso NAME LO COMPOSITE_RANGE then the 16 table numbers in block order:
# male composite, nonsmoker, nonsmoker super preferred, preferred, residual
# standard, smoker, smoker preferred, residual standard; then female.
cso() {
	name=$1 lo=$2 comp=$3
	shift 3
	python3 -I "$here/combine_tables.py" keyed sex,smoker,uw_class "$out/$name" \
		"M::=$src/t$1.xml$comp" \
		"M:NS:=$(cell "$lo" "$2" "$1")" \
		"M:NS:super_preferred=$(cell "$lo" "$3" "$1")" \
		"M:NS:preferred=$(cell "$lo" "$4" "$1")" \
		"M:NS:standard=$(cell "$lo" "$5" "$1")" \
		"M:SM:=$(cell "$lo" "$6" "$1")" \
		"M:SM:preferred=$(cell "$lo" "$7" "$1")" \
		"M:SM:standard=$(cell "$lo" "$8" "$1")" \
		"F::=$src/t$9.xml$comp" \
		"F:NS:=$(cell "$lo" "${10}" "$9")" \
		"F:NS:super_preferred=$(cell "$lo" "${11}" "$9")" \
		"F:NS:preferred=$(cell "$lo" "${12}" "$9")" \
		"F:NS:standard=$(cell "$lo" "${13}" "$9")" \
		"F:SM:=$(cell "$lo" "${14}" "$9")" \
		"F:SM:preferred=$(cell "$lo" "${15}" "$9")" \
		"F:SM:standard=$(cell "$lo" "${16}" "$9")"
}

cso 2001_cso_anb.csv 16 @0-95 1136 1137 1076 1077 1078 1138 1079 1080 1139 1140 1081 1082 1083 1141 1084 1085
cso 2001_cso_alb.csv 16 @0-95 1514 1516 1096 1097 1098 1518 1099 1100 1515 1517 1101 1102 1103 1519 1104 1105
cso 2017_cso_loaded_anb.csv 18 "" 3287 3291 3299 3300 3301 3293 3305 3306 3288 3292 3302 3303 3304 3294 3307 3308
cso 2017_cso_loaded_alb.csv 18 "" 3289 3295 3309 3310 3311 3297 3315 3316 3290 3296 3312 3313 3314 3298 3317 3318

python3 -I "$here/combine_tables.py" keyed sex,smoker "$out/2015_vbt_anb.csv" \
	"M:=$src/t3273.xml" \
	"M:NS=$(cell 18 3265 3273)" \
	"M:SM=$(cell 18 3267 3273)" \
	"F:=$src/t3274.xml" \
	"F:NS=$(cell 18 3266 3274)" \
	"F:SM=$(cell 18 3268 3274)"

# The combined source tables are exported in their native layout. The
# shared conversion tool writes the engine's layout and declaration.
(
	cd "$here/.."
	go run ./tools/convert_select_ultimate -source "Society of Actuaries mortality table collection" \
		"$out/2001_cso_anb.csv" "$out/2001_cso_alb.csv" \
		"$out/2017_cso_loaded_anb.csv" "$out/2017_cso_loaded_alb.csv" "$out/2015_vbt_anb.csv"
)
