package testplan

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
)

// How long, and how often, the resource polls the service while a write settles. They are
// variables so the unit tests can shorten them.
var (
	testSuiteEntryOrderPollInterval = 2 * time.Second
	testSuiteEntryOrderPollTimeout  = 90 * time.Second
)

// testSuiteEntryOrderEntry is one wanted or observed entry: a test case or a child suite.
type testSuiteEntryOrderEntry struct {
	ID   int
	Type testplan.SuiteEntryTypes
}

func (e testSuiteEntryOrderEntry) String() string {
	return fmt.Sprintf("%s %d", e.Type, e.ID)
}

// testSuiteEntryOrderFromAPI turns a service answer into entries in sequence order.
func testSuiteEntryOrderFromAPI(entries *[]testplan.SuiteEntry) []testSuiteEntryOrderEntry {
	sorted := testSuiteEntriesSorted(entries)
	out := make([]testSuiteEntryOrderEntry, 0, len(sorted))
	for _, e := range sorted {
		if e.Id == nil || e.SuiteEntryType == nil {
			continue
		}
		out = append(out, testSuiteEntryOrderEntry{ID: *e.Id, Type: *e.SuiteEntryType})
	}
	return out
}

// testSuiteEntryOrderSameOrder reports whether both lists hold the same entries in the same order.
func testSuiteEntryOrderSameOrder(a, b []testSuiteEntryOrderEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// testSuiteEntryOrderDiff names the entries that are in want and not in have (missing)
// and in have and not in want (extra).
func testSuiteEntryOrderDiff(want, have []testSuiteEntryOrderEntry) (missing, extra []testSuiteEntryOrderEntry) {
	wantSet := make(map[testSuiteEntryOrderEntry]bool, len(want))
	for _, e := range want {
		wantSet[e] = true
	}
	haveSet := make(map[testSuiteEntryOrderEntry]bool, len(have))
	for _, e := range have {
		haveSet[e] = true
		if !wantSet[e] {
			extra = append(extra, e)
		}
	}
	for _, e := range want {
		if !haveSet[e] {
			missing = append(missing, e)
		}
	}
	return missing, extra
}

func testSuiteEntryOrderJoin(entries []testSuiteEntryOrderEntry) string {
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = e.String()
	}
	return strings.Join(parts, ", ")
}

// testSuiteEntryOrderUpdateParams numbers the wanted order. The service's own numbers are
// reused (sorted, so the base and any gaps stay what the service chose); without them the
// entries are numbered from 1.
func testSuiteEntryOrderUpdateParams(want []testSuiteEntryOrderEntry, current *[]testplan.SuiteEntry) []testplan.SuiteEntryUpdateParams {
	var numbers []int
	if current != nil {
		for _, e := range *current {
			if e.SequenceNumber != nil {
				numbers = append(numbers, *e.SequenceNumber)
			}
		}
	}
	sort.Ints(numbers)
	if len(numbers) != len(want) {
		numbers = make([]int, len(want))
		for i := range numbers {
			numbers[i] = i + 1
		}
	}
	params := make([]testplan.SuiteEntryUpdateParams, len(want))
	for i, e := range want {
		id, entryType, number := e.ID, e.Type, numbers[i]
		params[i] = testplan.SuiteEntryUpdateParams{Id: &id, SuiteEntryType: &entryType, SequenceNumber: &number}
	}
	return params
}

// testSuiteEntryOrderWait polls until done reports true, the context ends, or the timeout
// passes. The last error from done is part of the timeout message.
func testSuiteEntryOrderWait(ctx context.Context, what string, done func() (bool, error)) error {
	deadline := time.Now().Add(testSuiteEntryOrderPollTimeout)
	for {
		ok, err := done()
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for %s", testSuiteEntryOrderPollTimeout, what)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(testSuiteEntryOrderPollInterval):
		}
	}
}

// testSuiteEntryOrderParseID parses an id a configuration holds.
func testSuiteEntryOrderParseID(value, what string) (int, error) {
	id, err := strconv.Atoi(value)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%s must be a positive number, got %q", what, value)
	}
	return id, nil
}

// testSuiteEntryOrderApply waits until the suite lists every wanted entry, reorders them
// and returns the order the service then reports. The service is eventually consistent: a
// test case or child suite created a moment ago may not be listed yet, and the answer to
// the reorder may still show the old order, so both are polled, bounded by the timeout.
func testSuiteEntryOrderApply(ctx context.Context, c testplan.Client, projectID string, suiteID int, wanted []testSuiteEntryOrderEntry) ([]testSuiteEntryOrderEntry, error) {
	return testSuiteEntryOrderApplyHooked(ctx, c, projectID, suiteID, wanted, testSuiteEntryOrderHooks{})
}

// testSuiteEntryOrderHooks lets Create adopt the suite's order: before is called with the order
// the suite has when the reorder is about to be sent (an error stops the apply, nothing has
// been written), accepted once the service has accepted the reorder.
type testSuiteEntryOrderHooks struct {
	before   func(current []testSuiteEntryOrderEntry) error
	accepted func()
}

func testSuiteEntryOrderApplyHooked(ctx context.Context, c testplan.Client, projectID string, suiteID int, wanted []testSuiteEntryOrderEntry, hooks testSuiteEntryOrderHooks) ([]testSuiteEntryOrderEntry, error) {
	var current *[]testplan.SuiteEntry
	err := testSuiteEntryOrderWait(ctx, "the suite to list every entry of the order: "+testSuiteEntryOrderJoin(wanted), func() (bool, error) {
		entries, err := c.GetSuiteEntries(ctx, testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID})
		if err != nil {
			return false, fmt.Errorf("reading the suite entries: %w", err)
		}
		current = entries
		missing, extra := testSuiteEntryOrderDiff(wanted, testSuiteEntryOrderFromAPI(entries))
		if len(extra) > 0 {
			return false, fmt.Errorf("entries must name every entry of suite %d; the suite also holds: %s", suiteID, testSuiteEntryOrderJoin(extra))
		}
		return len(missing) == 0, nil
	})
	if err != nil {
		return nil, err
	}

	if hooks.before != nil {
		if err := hooks.before(testSuiteEntryOrderFromAPI(current)); err != nil {
			return nil, err
		}
	}
	params := testSuiteEntryOrderUpdateParams(wanted, current)
	reply, err := c.ReorderSuiteEntries(ctx, testplan.ReorderSuiteEntriesArgs{
		SuiteEntries: &params,
		Project:      &projectID,
		SuiteId:      &suiteID,
	})
	if err != nil {
		return nil, fmt.Errorf("reordering the suite entries: %w", err)
	}
	if hooks.accepted != nil {
		hooks.accepted()
	}
	observed := testSuiteEntryOrderFromAPI(reply)
	if testSuiteEntryOrderSameOrder(observed, wanted) {
		return observed, nil
	}

	err = testSuiteEntryOrderWait(ctx, "the suite to report the new order: "+testSuiteEntryOrderJoin(wanted), func() (bool, error) {
		entries, err := c.GetSuiteEntries(ctx, testplan.GetSuiteEntriesArgs{Project: &projectID, SuiteId: &suiteID})
		if err != nil {
			return false, fmt.Errorf("reading the suite entries: %w", err)
		}
		observed = testSuiteEntryOrderFromAPI(entries)
		return testSuiteEntryOrderSameOrder(observed, wanted), nil
	})
	if err != nil {
		return nil, err
	}
	return observed, nil
}
