//go:build race

package syntax

// raceEnabled: the race detector makes sync.Pool drop items at random,
// so allocation counts are not checked under -race.
const raceEnabled = true
