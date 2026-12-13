//go:build all || resource_wiki || resource_wiki_page || data_wiki_page

package acceptancetests

import (
	"testing"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// lockProjectWiki serialises the tests that create a project wiki in the shared fixture
// project, which allows only one, across test processes, until the test (including its
// destroy) ends. It is taken from PreCheck, which runs after the test has called
// t.Parallel: locking before that would deadlock the parallel pause (the waiting test
// never reaches t.Parallel).
func lockProjectWiki(t *testing.T) {
	t.Helper()
	testutils.LockOrgResource(t, "fixture-project-wiki")
}
