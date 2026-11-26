package scenarios

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ParseList reads a list of scenario numbers: "all", or comma-separated
// numbers (from 1) and ranges such as "1-3,7,10-12". Numbers given twice
// run once, in the order first given. The projection's scenarios.run, the
// command line's -scenarios and a run file's scenarios all read it.
func ParseList(spec string) (all bool, nums []int, err error) {
	spec = strings.TrimSpace(spec)
	if strings.EqualFold(spec, "all") {
		return true, nil, nil
	}
	num := func(s string) (int, error) {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n < 1 {
			return 0, fmt.Errorf("%q must be a scenario number (1 or more), a range such as 1-3, or all", strings.TrimSpace(s))
		}
		return n, nil
	}
	seen := map[int]bool{}
	for _, item := range strings.Split(spec, ",") {
		lo, hi := item, item
		if a, b, ok := strings.Cut(item, "-"); ok {
			lo, hi = a, b
		}
		a, err := num(lo)
		if err != nil {
			return false, nil, err
		}
		b, err := num(hi)
		if err != nil {
			return false, nil, err
		}
		if a > b {
			return false, nil, fmt.Errorf("range %s runs backwards", strings.TrimSpace(item))
		}
		if b-a+1 > yamlx.MaxScenarios || len(nums)+(b-a+1) > yamlx.MaxScenarios { // before expanding
			return false, nil, yamlx.OverLimit(fmt.Sprintf("scenario list %q", spec), fmt.Sprintf("%d scenarios", len(nums)+b-a+1), yamlx.MaxScenarios, "run fewer scenarios at once")
		}
		for n := a; n <= b; n++ {
			if !seen[n] {
				seen[n] = true
				nums = append(nums, n)
			}
		}
	}
	return false, nums, nil
}

// ResolveList reads a scenario list (ParseList) against a scenario file of
// count scenarios: all is 1 to count, and every number given must be at
// most count. file names the file in the error.
func ResolveList(spec string, count int, file string) ([]int, error) {
	all, nums, err := ParseList(spec)
	if err != nil {
		return nil, err
	}
	if all {
		nums = make([]int, count)
		for i := range nums {
			nums[i] = i + 1
		}
		return nums, nil
	}
	for _, n := range nums {
		if n > count {
			return nil, fmt.Errorf("scenario %d is not in %s (it has %d)", n, file, count)
		}
	}
	return nums, nil
}
