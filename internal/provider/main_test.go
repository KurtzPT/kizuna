package provider

import (
	"os"
	"testing"

	"kizuna/internal/config"
	"kizuna/internal/fetch"
)

// No file these tests write is read back after a crash, and on macOS each
// sync also flushes the drive's cache: with it the tests take several
// times as long.
//
// These tests expect the defaults of config.Load(), so none of the machine's
// settings may reach them.
func TestMain(m *testing.M) {
	fetch.SkipSyncInTests()
	b, err := os.ReadFile("../../.env.sample")
	if err != nil {
		panic(err) // always in the image build's context too
	}
	names := config.SampleNames(b)
	if len(names) == 0 {
		panic("no setting names in .env.sample")
	}
	for _, name := range names {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	if err := os.Setenv("TZ", "UTC"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
