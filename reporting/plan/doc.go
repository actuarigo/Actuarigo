// Package plan is the regime package's plan file: plan.yaml, the steps a
// regime runs, its scope rules, nested plans, movements, output shape,
// capability requests and declared settings (VB01_2g; handoff 01_runtime
// section 12). It loads and checks a plan; it does not run or flatten one
// (the compiler, VB01_5a, does).
//
// A regime is a folder: plan.yaml, stresses/, tables/, overlays/, packs/
// and README.md. This package reads plan.yaml and checks that every file
// the plan names exists. It does not read the contents of stresses/,
// tables/, overlays/ or packs/: each has its own loader.
//
// Loading is strict: an unknown key, a bad step kind, a duplicate id, a
// step named in of that is not there, a cycle and a bad when expression are
// errors. A function, capability or solve target nobody has registered
// (Registry) is not: it is a Missing on the loaded plan, so a period can
// list it in its requirements and mark the step's numbers. Nothing blocks
// but sign-off.
package plan
