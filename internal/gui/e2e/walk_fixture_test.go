//go:build e2e

package e2e

// walkProjection adds the list items the plain fixtures lack (UI04): every
// rider kind (term and accidental death on term, claim cost on preneed,
// accelerated critical illness on whole life, accidental death on UL), the
// income riders of an FIA and an FDA; ulsg holds every guarantee kind and
// preneed_re the treaties.
const walkProjection = e2eProjection + `  - {name: rterm, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: riders_term.yaml}
  - {name: rpre, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: riders_preneed.yaml}
  - {name: rwl, product: whole_life, inforce: modelpoints_wl.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: riders_wl.yaml}
  - {name: rul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: riders_ul.yaml}
  - {name: fiag, product: fia, inforce: modelpoints_fia_glwb.csv, inforce_layout: inforce/actuarigo_fia_glwb.yaml, assumptions: fia_glwb.yaml}
  - {name: fdag, product: fda, inforce: modelpoints_fda_glwb.csv, inforce_layout: inforce/actuarigo_fda_glwb.yaml, assumptions: fda_glwb.yaml}
`
