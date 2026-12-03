//go:build !race

package sitedef

// raceDetector is whether the tests run under the race detector, which
// makes a parse several times slower.
const raceDetector = false
