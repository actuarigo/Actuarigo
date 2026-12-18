// Package tables ships, inside the binaries, the prescribed tables the
// engine reads without a file named in a model: VM-20's Grading Table and
// its prescribed mortality margins (US1d), read by the mortality
// assumption's toward block (assumptions/prudentmortality.go), and VM-20
// Table K (US2a), read by the VM-20 default costs and spreads when their
// pbr_rating_table is blank (assets/pbrrating.go), and the 2017 CSO loaded
// ANB, VM-20 3.C.1's mortality for the US stat basis's net premium reserve
// (US4; reporting/compile/npr_basis.go). go:embed
// cannot reach above a package's folder, so the embedding lives here, beside
// the files; each file's first line is its source.
//
// Library (CL4a, P23) is every table in this folder, the tables shipped
// with Actuarigo, carried inside the program so a user can put one into a
// model wherever its folder sits: the GUI copies it into the model's own
// tables/ folder, which the model then names by its path. The engine never
// reads Library: a run reads only the files its model names, and the
// prescribed ones above.
package tables

import "embed"

// Prescribed are the embedded prescribed tables, by their path under
// tables/.
//
//go:embed USA_Mortality/vm20_grading.csv USA_Mortality/vm20_margins/*.csv USA_Assets/vm20_table_k.csv USA_Mortality/2017_cso_loaded_anb.csv
var Prescribed embed.FS

// Library is every shipped table, by its path under tables/: each
// file's header lines give its name, kind, what it is for and its source
// (yamlx.TableMetadata). Prescribed's files are among them, the same
// bytes.
//
//go:embed USA_Mortality USA_Improvements USA_Lapse USA_Assets no_mortality.csv
var Library embed.FS

// TableK is the shipped VM-20 Table K's path in Prescribed and under
// tables/.
const TableK = "USA_Assets/vm20_table_k.csv"

// CSO2017LoadedANB is the shipped 2017 CSO loaded table, age nearest
// birthday (VM-20 3.C.1's mortality), in Prescribed and under tables/: the
// US stat basis's VM-20 chapter writes it beside its net premium reserve
// basis (US4).
const CSO2017LoadedANB = "USA_Mortality/2017_cso_loaded_anb.csv"
