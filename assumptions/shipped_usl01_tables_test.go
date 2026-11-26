package assumptions

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// shippedRate is one published rate a shipped table must give: the block's
// key, an issue age (an attained age for an ultimate-only table), a 1-based
// policy year and the SOA's rate.
type shippedRate struct {
	k              TableKey
	issueAge, year int
	q              float64
}

// The valuation tables added by USL01_1d (tables/USA_Mortality/, built from
// the SOA table database's XTbML with tools/combine_tables.py; sources in
// docs/actuarial/tables.md). Each loads, has its blocks, every block covers
// the ages below, and three rates per block equal the SOA's: the rates were
// read from the XTbML files, not from the built files (table numbers in the
// comments).
func TestShippedUSL01Tables(t *testing.T) {
	cases := []struct {
		file   string
		blocks int
		period int
		rates  []shippedRate
	}{
		{"2001_cso_anb.csv", 16, 25, []shippedRate{
			{TableKey{Sex: Male}, 0, 1, 0.00097},                                                 // table 1136, issue age 0, duration 1
			{TableKey{Sex: Male}, 45, 10, 0.00459},                                               // issue age 45, duration 10
			{TableKey{Sex: Male}, 45, 26, 0.02577},                                               // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 16, 1, 0.00064},                             // table 1137, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 10, 0.00404},                            // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 26, 0.0241},                             // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 16, 1, 0.00036},    // table 1076, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 10, 0.00233},   // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 26, 0.0166},    // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 16, 1, 0.00047},         // table 1077, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 45, 10, 0.00301},        // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 45, 26, 0.0196},         // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 16, 1, 0.00074},          // table 1078, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 45, 10, 0.00463},         // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 45, 26, 0.02667},         // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker}, 16, 1, 0.00069},                                // table 1138, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 10, 0.00845},                               // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 26, 0.03789},                               // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 16, 1, 0.0005},             // table 1079, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 45, 10, 0.00611},           // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 45, 26, 0.03063},           // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 16, 1, 0.00077},             // table 1080, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 45, 10, 0.00946},            // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 45, 26, 0.041},              // ultimate at age 70
			{TableKey{Sex: Female}, 0, 1, 0.00048},                                               // table 1139, issue age 0, duration 1
			{TableKey{Sex: Female}, 45, 10, 0.00387},                                             // issue age 45, duration 10
			{TableKey{Sex: Female}, 45, 26, 0.01781},                                             // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 16, 1, 0.00033},                           // table 1140, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 10, 0.00345},                          // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 26, 0.01682},                          // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 16, 1, 0.0002},   // table 1081, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 10, 0.00201}, // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 26, 0.0117},  // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 16, 1, 0.00025},       // table 1082, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 45, 10, 0.00259},      // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 45, 26, 0.01375},      // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 16, 1, 0.00037},        // table 1083, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 45, 10, 0.00395},       // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 45, 26, 0.01859},       // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker}, 16, 1, 0.00034},                              // table 1141, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 10, 0.00677},                             // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 26, 0.02982},                             // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 16, 1, 0.00026},          // table 1084, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 45, 10, 0.00492},         // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 45, 26, 0.02416},         // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 16, 1, 0.00038},           // table 1085, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 45, 10, 0.00756},          // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 45, 26, 0.03224},          // ultimate at age 70
		}},
		{"2001_cso_alb.csv", 16, 25, []shippedRate{
			{TableKey{Sex: Male}, 0, 1, 0.00072},                                                 // table 1514, issue age 0, duration 1
			{TableKey{Sex: Male}, 45, 10, 0.00482},                                               // issue age 45, duration 10
			{TableKey{Sex: Male}, 45, 26, 0.02694},                                               // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 16, 1, 0.00069},                             // table 1516, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 10, 0.00426},                            // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 26, 0.02527},                            // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 16, 1, 0.00039},    // table 1096, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 10, 0.00245},   // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 26, 0.0174},    // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 16, 1, 0.00051},         // table 1097, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 45, 10, 0.00317},        // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 45, 26, 0.02055},        // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 16, 1, 0.0008},           // table 1098, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 45, 10, 0.00488},         // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 45, 26, 0.02796},         // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker}, 16, 1, 0.00077},                                // table 1518, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 10, 0.00887},                               // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 26, 0.03931},                               // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 16, 1, 0.00056},            // table 1099, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 45, 10, 0.00641},           // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 45, 26, 0.03178},           // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 16, 1, 0.00086},             // table 1100, issue age 16, duration 1
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 45, 10, 0.00993},            // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 45, 26, 0.04253},            // ultimate at age 70
			{TableKey{Sex: Female}, 0, 1, 0.00042},                                               // table 1515, issue age 0, duration 1
			{TableKey{Sex: Female}, 45, 10, 0.00405},                                             // issue age 45, duration 10
			{TableKey{Sex: Female}, 45, 26, 0.01863},                                             // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 16, 1, 0.00033},                           // table 1517, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 10, 0.00361},                          // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 26, 0.01761},                          // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 16, 1, 0.0002},   // table 1101, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 10, 0.0021},  // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 26, 0.01225}, // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 16, 1, 0.00025},       // table 1102, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 45, 10, 0.0027},       // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 45, 26, 0.0144},       // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 16, 1, 0.00037},        // table 1103, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 45, 10, 0.00413},       // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 45, 26, 0.01946},       // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker}, 16, 1, 0.00036},                              // table 1519, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 10, 0.00709},                             // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 26, 0.03111},                             // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 16, 1, 0.00027},          // table 1104, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 45, 10, 0.00515},         // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 45, 26, 0.0252},          // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 16, 1, 0.0004},            // table 1105, issue age 16, duration 1
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 45, 10, 0.00792},          // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 45, 26, 0.03363},          // ultimate at age 70
		}},
		{"2017_cso_loaded_alb.csv", 16, 25, []shippedRate{
			{TableKey{Sex: Male}, 0, 1, 0.00024},                                                 // table 3289, issue age 0, duration 1
			{TableKey{Sex: Male}, 45, 10, 0.00314},                                               // issue age 45, duration 10
			{TableKey{Sex: Male}, 45, 26, 0.01811},                                               // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 18, 1, 0.0008},                              // table 3295, issue age 18, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 10, 0.00202},                            // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 26, 0.014},                              // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 18, 1, 0.00067},    // table 3309, issue age 18, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 10, 0.00147},   // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 26, 0.01133},   // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 18, 1, 0.00079},         // table 3310, issue age 18, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 45, 10, 0.00196},        // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Preferred}, 45, 26, 0.01375},        // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 18, 1, 0.00091},          // table 3311, issue age 18, duration 1
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 45, 10, 0.0024},          // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Nonsmoker, UWClass: Standard}, 45, 26, 0.01585},         // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker}, 18, 1, 0.0008},                                 // table 3297, issue age 18, duration 1
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 10, 0.00578},                               // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 26, 0.03348},                               // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 18, 1, 0.00079},            // table 3315, issue age 18, duration 1
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 45, 10, 0.00535},           // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Preferred}, 45, 26, 0.03172},           // ultimate at age 70
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 18, 1, 0.0009},              // table 3316, issue age 18, duration 1
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 45, 10, 0.00614},            // issue age 45, duration 10
			{TableKey{Sex: Male, Smoker: Smoker, UWClass: Standard}, 45, 26, 0.03495},            // ultimate at age 70
			{TableKey{Sex: Female}, 0, 1, 0.00026},                                               // table 3290, issue age 0, duration 1
			{TableKey{Sex: Female}, 45, 10, 0.00233},                                             // issue age 45, duration 10
			{TableKey{Sex: Female}, 45, 26, 0.01478},                                             // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 18, 1, 0.00033},                           // table 3296, issue age 18, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 10, 0.00164},                          // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 26, 0.00947},                          // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 18, 1, 0.00028},  // table 3312, issue age 18, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 10, 0.0013},  // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: SuperPreferred}, 45, 26, 0.00801}, // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 18, 1, 0.00033},       // table 3313, issue age 18, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 45, 10, 0.00161},      // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Preferred}, 45, 26, 0.00933},      // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 18, 1, 0.00042},        // table 3314, issue age 18, duration 1
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 45, 10, 0.00198},       // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Nonsmoker, UWClass: Standard}, 45, 26, 0.01093},       // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker}, 18, 1, 0.00033},                              // table 3298, issue age 18, duration 1
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 10, 0.00509},                             // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 26, 0.0261},                              // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 18, 1, 0.00032},          // table 3317, issue age 18, duration 1
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 45, 10, 0.00454},         // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Preferred}, 45, 26, 0.02421},         // ultimate at age 70
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 18, 1, 0.00042},           // table 3318, issue age 18, duration 1
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 45, 10, 0.00579},          // issue age 45, duration 10
			{TableKey{Sex: Female, Smoker: Smoker, UWClass: Standard}, 45, 26, 0.0282},           // ultimate at age 70
		}},
		{"1980_cso_alb.csv", 6, 0, []shippedRate{
			{TableKey{Sex: Male}, 0, 1, 0.00263},                       // table 41, age 0
			{TableKey{Sex: Male}, 45, 1, 0.00473},                      // age 45
			{TableKey{Sex: Male}, 99, 1, 1.00000},                      // age 99
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 15, 1, 0.00136},   // table 43, age 15
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 1, 0.00345},   // age 45
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 99, 1, 1.00000},   // age 99
			{TableKey{Sex: Male, Smoker: Smoker}, 15, 1, 0.00176},      // table 45, age 15
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 1, 0.00655},      // age 45
			{TableKey{Sex: Male, Smoker: Smoker}, 99, 1, 1.00000},      // age 99
			{TableKey{Sex: Female}, 0, 1, 0.00188},                     // table 35, age 0
			{TableKey{Sex: Female}, 45, 1, 0.00368},                    // age 45
			{TableKey{Sex: Female}, 99, 1, 1.00000},                    // age 99
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 15, 1, 0.00086}, // table 37, age 15
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 1, 0.00309}, // age 45
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 99, 1, 1.00000}, // age 99
			{TableKey{Sex: Female, Smoker: Smoker}, 15, 1, 0.00096},    // table 39, age 15
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 1, 0.00478},    // age 45
			{TableKey{Sex: Female, Smoker: Smoker}, 99, 1, 1.00000},    // age 99
		}},
		{"1980_cso_anb.csv", 6, 0, []shippedRate{
			{TableKey{Sex: Male}, 0, 1, 0.00418},                       // table 42, age 0
			{TableKey{Sex: Male}, 45, 1, 0.00455},                      // age 45
			{TableKey{Sex: Male}, 99, 1, 1.00000},                      // age 99
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 15, 1, 0.00129},   // table 44, age 15
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 1, 0.00332},   // age 45
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 99, 1, 1.00000},   // age 99
			{TableKey{Sex: Male, Smoker: Smoker}, 15, 1, 0.00165},      // table 46, age 15
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 1, 0.00627},      // age 45
			{TableKey{Sex: Male, Smoker: Smoker}, 99, 1, 1.00000},      // age 99
			{TableKey{Sex: Female}, 0, 1, 0.00289},                     // table 36, age 0
			{TableKey{Sex: Female}, 45, 1, 0.00356},                    // age 45
			{TableKey{Sex: Female}, 99, 1, 1.00000},                    // age 99
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 15, 1, 0.00084}, // table 38, age 15
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 1, 0.00299}, // age 45
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 99, 1, 1.00000}, // age 99
			{TableKey{Sex: Female, Smoker: Smoker}, 15, 1, 0.00094},    // table 40, age 15
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 1, 0.00461},    // age 45
			{TableKey{Sex: Female, Smoker: Smoker}, 99, 1, 1.00000},    // age 99
		}},
		{"1980_cet_alb.csv", 6, 0, []shippedRate{
			{TableKey{Sex: Male}, 0, 1, 0.00342},                       // table 29, age 0
			{TableKey{Sex: Male}, 45, 1, 0.00615},                      // age 45
			{TableKey{Sex: Male}, 99, 1, 1.00000},                      // age 99
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 15, 1, 0.00211},   // table 31, age 15
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 1, 0.00449},   // age 45
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 99, 1, 1.00000},   // age 99
			{TableKey{Sex: Male, Smoker: Smoker}, 15, 1, 0.00251},      // table 33, age 15
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 1, 0.00852},      // age 45
			{TableKey{Sex: Male, Smoker: Smoker}, 99, 1, 1.00000},      // age 99
			{TableKey{Sex: Female}, 0, 1, 0.00263},                     // table 23, age 0
			{TableKey{Sex: Female}, 45, 1, 0.00478},                    // age 45
			{TableKey{Sex: Female}, 99, 1, 1.00000},                    // age 99
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 15, 1, 0.00161}, // table 25, age 15
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 1, 0.00402}, // age 45
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 99, 1, 1.00000}, // age 99
			{TableKey{Sex: Female, Smoker: Smoker}, 15, 1, 0.00171},    // table 27, age 15
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 1, 0.00621},    // age 45
			{TableKey{Sex: Female, Smoker: Smoker}, 99, 1, 1.00000},    // age 99
		}},
		{"1980_cet_anb.csv", 6, 0, []shippedRate{
			{TableKey{Sex: Male}, 0, 1, 0.00543},                       // table 30, age 0
			{TableKey{Sex: Male}, 45, 1, 0.00592},                      // age 45
			{TableKey{Sex: Male}, 99, 1, 1.00000},                      // age 99
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 15, 1, 0.00204},   // table 32, age 15
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 45, 1, 0.00432},   // age 45
			{TableKey{Sex: Male, Smoker: Nonsmoker}, 99, 1, 1.00000},   // age 99
			{TableKey{Sex: Male, Smoker: Smoker}, 15, 1, 0.00240},      // table 34, age 15
			{TableKey{Sex: Male, Smoker: Smoker}, 45, 1, 0.00815},      // age 45
			{TableKey{Sex: Male, Smoker: Smoker}, 99, 1, 1.00000},      // age 99
			{TableKey{Sex: Female}, 0, 1, 0.00376},                     // table 24, age 0
			{TableKey{Sex: Female}, 45, 1, 0.00463},                    // age 45
			{TableKey{Sex: Female}, 99, 1, 1.00000},                    // age 99
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 15, 1, 0.00159}, // table 26, age 15
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 45, 1, 0.00389}, // age 45
			{TableKey{Sex: Female, Smoker: Nonsmoker}, 99, 1, 1.00000}, // age 99
			{TableKey{Sex: Female, Smoker: Smoker}, 15, 1, 0.00169},    // table 28, age 15
			{TableKey{Sex: Female, Smoker: Smoker}, 45, 1, 0.00599},    // age 45
			{TableKey{Sex: Female, Smoker: Smoker}, 99, 1, 1.00000},    // age 99
		}},
		{"annuity_2000.csv", 2, 0, []shippedRate{
			{TableKey{Sex: Male}, 5, 1, 0.000291},     // table 887, age 5
			{TableKey{Sex: Male}, 45, 1, 0.001752},    // age 45
			{TableKey{Sex: Male}, 115, 1, 1.000000},   // age 115
			{TableKey{Sex: Female}, 5, 1, 0.000171},   // table 886, age 5
			{TableKey{Sex: Female}, 45, 1, 0.000939},  // age 45
			{TableKey{Sex: Female}, 115, 1, 1.000000}, // age 115
		}},
		{"1983_table_a.csv", 2, 0, []shippedRate{
			{TableKey{Sex: Male}, 5, 1, 0.000377},     // table 830, age 5
			{TableKey{Sex: Male}, 45, 1, 0.002399},    // age 45
			{TableKey{Sex: Male}, 115, 1, 1.000000},   // age 115
			{TableKey{Sex: Female}, 5, 1, 0.000194},   // table 829, age 5
			{TableKey{Sex: Female}, 45, 1, 0.001122},  // age 45
			{TableKey{Sex: Female}, 115, 1, 1.000000}, // age 115
		}},
	}
	for _, c := range cases {
		path := "../tables/USA_Mortality/" + c.file
		tbl, err := LoadSelectUltimateCSV(path)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(tbl.Blocks()); n != c.blocks {
			t.Errorf("%s: %d blocks, want %d", c.file, n, c.blocks)
		}
		for _, b := range tbl.Blocks() {
			if b.SelectPeriod != c.period {
				t.Errorf("%s: a block with select period %d, want %d", c.file, b.SelectPeriod, c.period)
			}
			if last := shippedLastAge(c.file); b.LastAge() != last || b.Qx(b.LastAge()-b.SelectPeriod, b.SelectPeriod+1) != 1 {
				t.Errorf("%s: a block ending at age %d with q = %g; want age %d with q = 1",
					c.file, b.LastAge(), b.Qx(b.LastAge()-b.SelectPeriod, b.SelectPeriod+1), last)
			}
			if c.period > 0 && b.MinIssueAge+len(b.sel)-1 != 95 {
				t.Errorf("%s: a block with select issue ages to %d, want 95", c.file, b.MinIssueAge+len(b.sel)-1)
			}
		}
		for _, w := range c.rates {
			b := tableBlock(t, tbl, w.k)
			if first := shippedFirstAge(c.file, w.k); b.MinIssueAge != first {
				t.Errorf("%s %+v: first issue age %d, want %d", c.file, w.k, b.MinIssueAge, first)
			}
			if q := b.Qx(w.issueAge, w.year); q != w.q {
				t.Errorf("%s %+v issue age %d year %d: q = %g, want %g", c.file, w.k, w.issueAge, w.year, q, w.q)
			}
		}
	}

	// The 1980 CSO selection factors (tables 48 male, 47 female): ten
	// years, issue ages 0 to 65 (male) and 0 to 70 (female), 100% from
	// policy year 11 (the SOA record's note), read as the ultimate column.
	f, err := loadDecrementTable("../tables/USA_Mortality/1980_cso_selection_factors.csv", "selection factors", yamlx.TableUnitMultiple, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		k              TableKey
		lastIssueAge   int
		issueAge, year int
		q              float64
	}{
		{TableKey{Sex: Male}, 65, 40, 1, 0.70}, // table 48
		{TableKey{Sex: Male}, 65, 60, 10, 0.75},
		{TableKey{Sex: Male}, 65, 40, 11, 1},
		{TableKey{Sex: Female}, 70, 40, 5, 0.92}, // table 47
		{TableKey{Sex: Female}, 70, 60, 1, 0.68},
		{TableKey{Sex: Female}, 70, 60, 11, 1},
	} {
		b := tableBlock(t, f, w.k)
		if b.SelectPeriod != 10 || b.MinIssueAge != 0 || b.MinIssueAge+len(b.sel)-1 != w.lastIssueAge {
			t.Errorf("selection factors %+v: period %d, issue ages %d to %d; want 10, 0 to %d",
				w.k, b.SelectPeriod, b.MinIssueAge, b.MinIssueAge+len(b.sel)-1, w.lastIssueAge)
		}
		if q := b.Qx(w.issueAge, w.year); q != w.q {
			t.Errorf("selection factors %+v issue age %d year %d: %g, want %g", w.k, w.issueAge, w.year, q, w.q)
		}
	}
}

// shippedFirstAge is the first issue age (attained age for an ultimate-only
// table) of each USL01_1d block: the select tables' blocks all start at
// issue age 0 (OT1d: the smoker-distinct and preferred blocks' rows below 16
// on the 2001 CSO and below 18 on the 2017 CSO take the composite rates up
// to that age, TestShippedJuvenileRows), the 1980 tables' smoker-distinct
// blocks at 15, the annuity tables at 5.
func shippedFirstAge(file string, k TableKey) int {
	switch file {
	case "annuity_2000.csv", "1983_table_a.csv":
		return 5
	case "2001_cso_anb.csv", "2001_cso_alb.csv", "2017_cso_loaded_alb.csv":
	default:
		if k.Smoker != "" {
			return 15
		}
	}
	return 0
}

// shippedLastAge is the last age of each USL01_1d table, where q = 1.
func shippedLastAge(file string) int {
	switch file {
	case "annuity_2000.csv", "1983_table_a.csv":
		return 115
	case "1980_cso_alb.csv", "1980_cso_anb.csv", "1980_cet_alb.csv", "1980_cet_anb.csv":
		return 99
	}
	return 120
}
