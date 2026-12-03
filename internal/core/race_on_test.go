//go:build race

package core

// The tests are running under the race detector, which slows the SQLite library down about
// thirtyfold.
const raceDetector = true
