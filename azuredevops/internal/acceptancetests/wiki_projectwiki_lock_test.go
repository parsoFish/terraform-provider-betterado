//go:build all || resource_wiki || resource_wiki_page || data_wiki_page

package acceptancetests

import (
	"sync"
	"testing"
)

// projectWikiMu serialises the tests that create a project wiki in the shared
// fixture project, which allows only one. It is taken from PreCheck, which runs
// after the test has called t.Parallel: locking before that would deadlock the
// parallel pause (the waiting test never reaches t.Parallel).
var projectWikiMu sync.Mutex

// lockProjectWiki takes projectWikiMu until the test (including its destroy) ends.
func lockProjectWiki(t *testing.T) {
	t.Helper()
	projectWikiMu.Lock()
	t.Cleanup(projectWikiMu.Unlock)
}
