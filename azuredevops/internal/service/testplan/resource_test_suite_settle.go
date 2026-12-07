package testplan

import (
	"context"
	"fmt"
	"time"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// The service is eventually consistent after a write: a read issued straight
// after it can still return the old suite. testSuiteSettle polls until what the
// service returns carries the values the plan asked for.
var (
	testSuiteSettleTimeout  = 60 * time.Second
	testSuiteSettleInterval = 2 * time.Second
)

// testSuiteFetch reads a suite with its expansions. Children and default
// testers are separate expansions of the one route, so it issues one GET for
// each and returns the first response carrying both. A 404 comes back as the
// SDK's wrapped error so callers can tell "gone" from a failure.
func testSuiteFetch(apiCtx context.Context, c *client.AggregatedClient, projectID string, planID, suiteID int) (*testplan.TestSuite, error) {
	children := testplan.SuiteExpandValues.Children
	suite, err := c.TestPlanClient.GetTestSuiteById(apiCtx, testplan.GetTestSuiteByIdArgs{
		Project: &projectID,
		PlanId:  &planID,
		SuiteId: &suiteID,
		Expand:  &children,
	})
	if err != nil {
		return nil, err
	}
	if suite == nil {
		return nil, nil
	}

	testers := testplan.SuiteExpandValues.DefaultTesters
	withTesters, err := c.TestPlanClient.GetTestSuiteById(apiCtx, testplan.GetTestSuiteByIdArgs{
		Project: &projectID,
		PlanId:  &planID,
		SuiteId: &suiteID,
		Expand:  &testers,
	})
	if err != nil {
		return nil, err
	}
	if withTesters != nil {
		merged := *suite
		merged.DefaultTesters = withTesters.DefaultTesters
		return &merged, nil
	}
	return suite, nil
}

// testSuiteFill returns a copy of base where every field the write response
// left out is taken from read.
func testSuiteFill(base, read *testplan.TestSuite) *testplan.TestSuite {
	out := *base
	if out.DefaultConfigurations == nil {
		out.DefaultConfigurations = read.DefaultConfigurations
	}
	if out.DefaultTesters == nil {
		out.DefaultTesters = read.DefaultTesters
	}
	if out.InheritDefaultConfigurations == nil {
		out.InheritDefaultConfigurations = read.InheritDefaultConfigurations
	}
	if out.Name == nil {
		out.Name = read.Name
	}
	if out.ParentSuite == nil {
		out.ParentSuite = read.ParentSuite
	}
	if out.QueryString == nil {
		out.QueryString = read.QueryString
	}
	if out.RequirementId == nil {
		out.RequirementId = read.RequirementId
	}
	if out.SuiteType == nil {
		out.SuiteType = read.SuiteType
	}
	if out.HasChildren == nil {
		out.HasChildren = read.HasChildren
	}
	if out.Children == nil {
		out.Children = read.Children
	}
	if out.Id == nil {
		out.Id = read.Id
	}
	if out.LastError == nil {
		out.LastError = read.LastError
	}
	if out.LastPopulatedDate == nil {
		out.LastPopulatedDate = read.LastPopulatedDate
	}
	if out.LastUpdatedBy == nil {
		out.LastUpdatedBy = read.LastUpdatedBy
	}
	if out.LastUpdatedDate == nil {
		out.LastUpdatedDate = read.LastUpdatedDate
	}
	if out.Plan == nil {
		out.Plan = read.Plan
	}
	if out.Revision == nil {
		out.Revision = read.Revision
	}
	return &out
}

// testSuiteReflects reports whether suite carries every known value of plan
// the service is expected to echo back.
func testSuiteReflects(plan *testSuiteModel, suite *testplan.TestSuite) bool {
	var got testSuiteModel
	got.SuiteType = plan.SuiteType
	flattenTestSuite(&got, suite)

	if testSuiteKnown(plan.Name) && !plan.Name.Equal(got.Name) {
		return false
	}
	if testSuiteKnown(plan.ParentSuiteID) && !plan.ParentSuiteID.Equal(got.ParentSuiteID) {
		return false
	}
	if plan.SuiteType.ValueString() == suiteTypeDynamic && testSuiteKnown(plan.QueryString) && !plan.QueryString.Equal(got.QueryString) {
		return false
	}
	if plan.SuiteType.ValueString() == suiteTypeRequirement && testSuiteKnown(plan.RequirementID) && !plan.RequirementID.Equal(got.RequirementID) {
		return false
	}
	if testSuiteKnown(plan.InheritDefaultConfigurations) && !plan.InheritDefaultConfigurations.Equal(got.InheritDefaultConfigurations) {
		return false
	}
	if testSuiteKnown(plan.DefaultConfigurationIDs) && !plan.DefaultConfigurationIDs.Equal(got.DefaultConfigurationIDs) {
		return false
	}
	if testSuiteKnown(plan.DefaultTesters) && !plan.DefaultTesters.Equal(got.DefaultTesters) {
		return false
	}
	return true
}

// testSuiteSettle returns the suite as the service now holds it, built from the
// write's own response (completed with the expansions a write does not return)
// once that reflects the plan, polling the read until then. It fails with a
// clear error when the service has not caught up before the timeout or the
// context ends.
func testSuiteSettle(ctx context.Context, c *client.AggregatedClient, projectID string, planID, suiteID int, plan *testSuiteModel, written *testplan.TestSuite) (*testplan.TestSuite, error) {
	deadline := time.Now().Add(testSuiteSettleTimeout)
	var lastRead *testplan.TestSuite
	for {
		read, err := testSuiteFetch(c.Ctx, c, projectID, planID, suiteID)
		// A 404 straight after the write is the service not having caught up: keep polling.
		if err != nil && !isNotFound(err) {
			return nil, fmt.Errorf("reading test suite %d to confirm the write: %w", suiteID, err)
		}
		if read != nil {
			lastRead = read
			candidate := testSuiteFill(written, read)
			// Expansions come from the read: a write does not return them.
			candidate.Children = read.Children
			candidate.DefaultTesters = read.DefaultTesters
			if testSuiteReflects(plan, candidate) {
				return candidate, nil
			}
			if testSuiteReflects(plan, read) {
				return read, nil
			}
		}
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for test suite %d to reflect the write: %w", suiteID, ctx.Err())
		case <-time.After(testSuiteSettleInterval):
		}
	}
	if lastRead == nil {
		return nil, fmt.Errorf("test suite %d was not readable within %s of being written", suiteID, testSuiteSettleTimeout)
	}
	return nil, fmt.Errorf("test suite %d still does not reflect the configuration %s after being written; the service returned name %q",
		suiteID, testSuiteSettleTimeout, testSuiteName(lastRead))
}

func testSuiteName(suite *testplan.TestSuite) string {
	if suite == nil || suite.Name == nil {
		return ""
	}
	return *suite.Name
}
