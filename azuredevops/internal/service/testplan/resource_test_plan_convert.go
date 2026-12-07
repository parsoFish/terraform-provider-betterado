package testplan

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/test"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/testplan"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// testPlanWriteFields is the set of plan attributes the create and update
// bodies share. Both bodies carry the same writable fields; only the update
// body adds a revision, which this resource does not send.
type testPlanWriteFields struct {
	Name                         *string
	Description                  *string
	AreaPath                     *string
	Iteration                    *string
	StartDate                    *azuredevops.Time
	EndDate                      *azuredevops.Time
	State                        *string
	Owner                        *webapi.IdentityRef
	BuildID                      *int
	BuildDefinition              *testplan.BuildDefinitionReference
	ReleaseEnvironmentDefinition *test.ReleaseEnvironmentDefinitionReference
	TestOutcomeSettings          *test.TestOutcomeSettings
}

// testPlanKnown reports whether a configured string carries a value to send.
func testPlanKnown(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown()
}

// testPlanParseDate parses an optional RFC 3339 attribute. An empty or
// unset value is "not configured" (nil, no error); an unparsable value is an
// error, never silently dropped.
func testPlanParseDate(attribute string, v types.String) (*azuredevops.Time, error) {
	if !testPlanKnown(v) || v.ValueString() == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v.ValueString())
	if err != nil {
		return nil, fmt.Errorf("%s %q is not an RFC 3339 timestamp: %w", attribute, v.ValueString(), err)
	}
	return &azuredevops.Time{Time: t}, nil
}

func testPlanIntPtr(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := int(v.ValueInt64())
	return &n
}

// testPlanExpandWriteFields converts the model to the fields both write
// bodies share. prior is the stored state on update (nil on create): a
// description removed from configuration is sent as the empty string, because
// an omitted field leaves the server value in place.
func testPlanExpandWriteFields(model, prior *testPlanModel) (*testPlanWriteFields, error) {
	f := &testPlanWriteFields{Name: converter.String(model.Name.ValueString())}

	switch {
	case testPlanKnown(model.Description):
		f.Description = converter.String(model.Description.ValueString())
	case prior != nil && testPlanKnown(prior.Description) && prior.Description.ValueString() != "":
		f.Description = converter.String("")
	}
	if testPlanKnown(model.AreaPath) {
		f.AreaPath = converter.String(model.AreaPath.ValueString())
	}
	if testPlanKnown(model.IterationPath) {
		f.Iteration = converter.String(model.IterationPath.ValueString())
	}
	if testPlanKnown(model.State) && model.State.ValueString() != "" {
		f.State = converter.String(model.State.ValueString())
	}
	if testPlanKnown(model.Owner) && model.Owner.ValueString() != "" {
		f.Owner = &webapi.IdentityRef{Id: converter.String(model.Owner.ValueString())}
	}

	var err error
	if f.StartDate, err = testPlanParseDate("start_date", model.StartDate); err != nil {
		return nil, err
	}
	if f.EndDate, err = testPlanParseDate("end_date", model.EndDate); err != nil {
		return nil, err
	}

	f.BuildID = testPlanIntPtr(model.BuildID)
	if id := testPlanIntPtr(model.BuildDefinitionID); id != nil {
		f.BuildDefinition = &testplan.BuildDefinitionReference{Id: id}
	}
	releaseDef := testPlanIntPtr(model.ReleaseDefinitionID)
	releaseEnv := testPlanIntPtr(model.ReleaseEnvironmentDefinitionID)
	if releaseDef != nil || releaseEnv != nil {
		f.ReleaseEnvironmentDefinition = &test.ReleaseEnvironmentDefinitionReference{
			DefinitionId:            releaseDef,
			EnvironmentDefinitionId: releaseEnv,
		}
	}
	if !model.SyncOutcomeAcrossSuites.IsNull() && !model.SyncOutcomeAcrossSuites.IsUnknown() {
		f.TestOutcomeSettings = &test.TestOutcomeSettings{
			SyncOutcomeAcrossSuites: converter.Bool(model.SyncOutcomeAcrossSuites.ValueBool()),
		}
	}
	return f, nil
}

// expandTestPlan converts the model to the API create body.
func expandTestPlan(model *testPlanModel) (*testplan.TestPlanCreateParams, error) {
	f, err := testPlanExpandWriteFields(model, nil)
	if err != nil {
		return nil, err
	}
	return &testplan.TestPlanCreateParams{
		Name:                         f.Name,
		Description:                  f.Description,
		AreaPath:                     f.AreaPath,
		Iteration:                    f.Iteration,
		StartDate:                    f.StartDate,
		EndDate:                      f.EndDate,
		State:                        f.State,
		Owner:                        f.Owner,
		BuildId:                      f.BuildID,
		BuildDefinition:              f.BuildDefinition,
		ReleaseEnvironmentDefinition: f.ReleaseEnvironmentDefinition,
		TestOutcomeSettings:          f.TestOutcomeSettings,
	}, nil
}

// expandTestPlanUpdate converts the planned model to the API update body;
// prior is the stored state.
func expandTestPlanUpdate(model, prior *testPlanModel) (*testplan.TestPlanUpdateParams, error) {
	f, err := testPlanExpandWriteFields(model, prior)
	if err != nil {
		return nil, err
	}
	return &testplan.TestPlanUpdateParams{
		Name:                         f.Name,
		Description:                  f.Description,
		AreaPath:                     f.AreaPath,
		Iteration:                    f.Iteration,
		StartDate:                    f.StartDate,
		EndDate:                      f.EndDate,
		State:                        f.State,
		Owner:                        f.Owner,
		BuildId:                      f.BuildID,
		BuildDefinition:              f.BuildDefinition,
		ReleaseEnvironmentDefinition: f.ReleaseEnvironmentDefinition,
		TestOutcomeSettings:          f.TestOutcomeSettings,
	}, nil
}

// testPlanDateString renders an API timestamp as RFC 3339 in UTC, or "" when
// the plan has none. When prior already denotes the same instant (the same
// moment written with another UTC offset) prior is kept, so a configured
// offset does not read back as a change.
func testPlanDateString(prior types.String, t *azuredevops.Time) types.String {
	if t == nil || t.Time.IsZero() {
		return types.StringValue("")
	}
	if testPlanKnown(prior) {
		if p, err := time.Parse(time.RFC3339, prior.ValueString()); err == nil && p.Equal(t.Time) {
			return prior
		}
	}
	return types.StringValue(t.Time.UTC().Format(time.RFC3339))
}

// testPlanOptionalString maps an optional API string. An absent value is null
// when the configuration left it unset and "" when it was set to "".
func testPlanOptionalString(prior types.String, api *string) types.String {
	v := converter.ToString(api, "")
	if v == "" && (prior.IsNull() || prior.IsUnknown()) {
		return types.StringNull()
	}
	return types.StringValue(v)
}

func testPlanOptionalInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func testPlanIdentityID(ref *webapi.IdentityRef) types.String {
	if ref == nil {
		return types.StringValue("")
	}
	return types.StringValue(converter.ToString(ref.Id, ""))
}

// testPlanView is the read side of a plan shared by the resource and the
// data source: every field the API returns, mapped to Terraform values.
type testPlanView struct {
	ID                             types.String
	Name                           types.String
	AreaPath                       types.String
	IterationPath                  types.String
	State                          types.String
	Owner                          types.String
	BuildID                        types.Int64
	BuildDefinitionID              types.Int64
	BuildDefinitionName            types.String
	ReleaseDefinitionID            types.Int64
	ReleaseEnvironmentDefinitionID types.Int64
	SyncOutcomeAcrossSuites        types.Bool
	Revision                       types.Int64
	PreviousBuildID                types.Int64
	RootSuiteID                    types.String
	RootSuiteName                  types.String
	UpdatedBy                      types.String
}

// testPlanViewOf maps an API plan. Dates and description are left to the
// caller because they depend on the prior value.
func testPlanViewOf(plan *testplan.TestPlan) testPlanView {
	v := testPlanView{
		ID:                             types.StringValue(""),
		Name:                           types.StringValue(converter.ToString(plan.Name, "")),
		AreaPath:                       types.StringValue(converter.ToString(plan.AreaPath, "")),
		IterationPath:                  types.StringValue(converter.ToString(plan.Iteration, "")),
		State:                          types.StringValue(converter.ToString(plan.State, "")),
		Owner:                          testPlanIdentityID(plan.Owner),
		BuildID:                        testPlanOptionalInt(plan.BuildId),
		BuildDefinitionID:              types.Int64Null(),
		BuildDefinitionName:            types.StringValue(""),
		ReleaseDefinitionID:            types.Int64Null(),
		ReleaseEnvironmentDefinitionID: types.Int64Null(),
		SyncOutcomeAcrossSuites:        types.BoolValue(false),
		Revision:                       testPlanOptionalInt(plan.Revision),
		PreviousBuildID:                testPlanOptionalInt(plan.PreviousBuildId),
		RootSuiteID:                    types.StringValue(""),
		RootSuiteName:                  types.StringValue(""),
		UpdatedBy:                      testPlanIdentityID(plan.UpdatedBy),
	}
	if plan.Id != nil {
		v.ID = types.StringValue(strconv.Itoa(*plan.Id))
	}
	if plan.BuildDefinition != nil {
		v.BuildDefinitionID = testPlanOptionalInt(plan.BuildDefinition.Id)
		v.BuildDefinitionName = types.StringValue(converter.ToString(plan.BuildDefinition.Name, ""))
	}
	if plan.ReleaseEnvironmentDefinition != nil {
		v.ReleaseDefinitionID = testPlanOptionalInt(plan.ReleaseEnvironmentDefinition.DefinitionId)
		v.ReleaseEnvironmentDefinitionID = testPlanOptionalInt(plan.ReleaseEnvironmentDefinition.EnvironmentDefinitionId)
	}
	if plan.TestOutcomeSettings != nil && plan.TestOutcomeSettings.SyncOutcomeAcrossSuites != nil {
		v.SyncOutcomeAcrossSuites = types.BoolValue(*plan.TestOutcomeSettings.SyncOutcomeAcrossSuites)
	}
	if plan.RootSuite != nil {
		if plan.RootSuite.Id != nil {
			v.RootSuiteID = types.StringValue(strconv.Itoa(*plan.RootSuite.Id))
		}
		v.RootSuiteName = types.StringValue(converter.ToString(plan.RootSuite.Name, ""))
	}
	return v
}

// flattenTestPlan maps an API response onto the resource model. The model's
// current values act as the prior for description and the date strings.
func flattenTestPlan(model *testPlanModel, plan *testplan.TestPlan) {
	v := testPlanViewOf(plan)
	if plan.Id != nil {
		model.ID = v.ID
	}
	model.Name = v.Name
	model.Description = testPlanOptionalString(model.Description, plan.Description)
	model.AreaPath = v.AreaPath
	model.IterationPath = v.IterationPath
	model.StartDate = testPlanDateString(model.StartDate, plan.StartDate)
	model.EndDate = testPlanDateString(model.EndDate, plan.EndDate)
	model.State = v.State
	model.Owner = v.Owner
	model.BuildID = v.BuildID
	model.BuildDefinitionID = v.BuildDefinitionID
	model.BuildDefinitionName = v.BuildDefinitionName
	model.ReleaseDefinitionID = v.ReleaseDefinitionID
	model.ReleaseEnvironmentDefinitionID = v.ReleaseEnvironmentDefinitionID
	model.SyncOutcomeAcrossSuites = v.SyncOutcomeAcrossSuites
	model.Revision = v.Revision
	model.PreviousBuildID = v.PreviousBuildID
	model.RootSuiteID = v.RootSuiteID
	model.RootSuiteName = v.RootSuiteName
	model.UpdatedBy = v.UpdatedBy
	model.UpdatedDate = testPlanDateString(types.StringNull(), plan.UpdatedDate)
}

// testPlanIsNotFound reports a 404 from the Test Plans API. The SDK returns
// the error both by value and by pointer.
func testPlanIsNotFound(err error) bool {
	if err == nil {
		return false
	}
	var byValue azuredevops.WrappedError
	if errors.As(err, &byValue) {
		return byValue.StatusCode != nil && *byValue.StatusCode == 404
	}
	var byPointer *azuredevops.WrappedError
	if errors.As(err, &byPointer) {
		return byPointer != nil && byPointer.StatusCode != nil && *byPointer.StatusCode == 404
	}
	return false
}
