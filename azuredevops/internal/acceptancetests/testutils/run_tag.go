package testutils

import "os"

// RunTagNamePrefix returns the prefix every fixture name of this run carries
// ("test-acc-<tag>-"). It reports false when no valid tag is set, because then
// this run's fixtures cannot be told from another run's and nothing may be
// removed by name.
func RunTagNamePrefix() (string, bool) {
	tag := os.Getenv(RunTagEnvVar)
	if !runTagRE.MatchString(tag) {
		return "", false
	}
	return fixtureNamePrefix + tag + "-", true
}
