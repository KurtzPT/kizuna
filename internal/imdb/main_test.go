package imdb

import (
	"testing"

	"kizuna/internal/fetch"
)

// No file these tests write is read back after a crash.
func TestMain(m *testing.M) {
	fetch.SkipSyncInTests()
	m.Run()
}
