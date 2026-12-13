package provider

import (
	"os"
	"regexp"
	"testing"

	"kizuna/internal/fetch"
)

// No file these tests write is read back after a crash, and on macOS each
// sync also flushes the drive's cache: with it the tests take several
// times as long.
//
// Every setting starts unset, so the machine's environment never decides
// what a test builds: most tests run config.Load() as it is and expect the
// defaults. A test that wants a value sets it with t.Setenv. The names are
// .env.sample's, which TestEnvSampleMatchesSettings keeps equal to the
// settings config reads.
func TestMain(m *testing.M) {
	fetch.SkipSyncInTests()
	b, err := os.ReadFile("../../.env.sample")
	if err != nil {
		panic(err) // always in the image build's context too
	}
	for _, m := range regexp.MustCompile(`(?m)^(?:# ?)?([A-Z][A-Z0-9_]*)=`).FindAllSubmatch(b, -1) {
		if err := os.Unsetenv(string(m[1])); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
