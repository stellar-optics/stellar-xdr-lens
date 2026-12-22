//go:build race

package main

// e2eRaceEnabled mirrors the test binary's race instrumentation so the lens
// executable built for E2E tests is instrumented the same way.
const e2eRaceEnabled = true
