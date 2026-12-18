//go:build e2e && sweep

package e2e

// With the sweep build tag the item-source replay replays every field of
// every page (item_sources_replay_test.go).
func init() { itemReplayAll = true }
