package acceptancetests

import "testing"

func TestIsFixtureProject(t *testing.T) {
	cases := map[string]bool{
		"test-acc-abcdefghij":            true,
		"test-acc-p042-abcdefghij":       true,
		"test-acc-l7-0123456789":         true,
		"AccTestSomething":               true,
		"betterado-standing-demo":        false,
		"test-acc-":                      false,
		"test-acc-abcdefghij-repo":       false,
		"test-acc-toolongtag-abcdefghij": false,
		"my-test-acc-abcdefghij":         false,
		"production":                     false,
		// the project pool's standing range is never swept
		"betterado-acc-pool-01":  false,
		"betterado-acc-pool-24":  false,
		"betterado-acc-pool-100": false,
	}
	for name, want := range cases {
		if got := isFixtureProject(name); got != want {
			t.Errorf("isFixtureProject(%q) = %v, want %v", name, got, want)
		}
	}
	for name := range keepProjects {
		if isFixtureProject(name) {
			t.Errorf("kept project %q must never be reported as a fixture", name)
		}
	}
}
