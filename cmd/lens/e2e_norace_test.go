//go:build !race

package main

// e2eRaceEnabled is false when the test binary was built without -race.
const e2eRaceEnabled = false
