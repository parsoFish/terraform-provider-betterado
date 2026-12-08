//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// teamFieldValuesAdoptionPrior is what the team owned before Terraform managed it.
func teamFieldValuesAdoptionPrior() *adowork.TeamFieldValues {
	return teamFieldValuesTestWire(`Fabrikam\Legacy`,
		teamFieldValuesTestValue(`Fabrikam\Legacy`, true),
		teamFieldValuesTestValue(`Fabrikam\Other`, false))
}

func teamFieldValuesAdoptionPriorPatch() *adowork.TeamFieldValuesPatch {
	values := []adowork.TeamFieldValue{
		teamFieldValuesTestValue(`Fabrikam\Legacy`, true),
		teamFieldValuesTestValue(`Fabrikam\Other`, false),
	}
	return &adowork.TeamFieldValuesPatch{DefaultValue: converter.String(`Fabrikam\Legacy`), Values: &values}
}

// teamFieldValuesAdoptionCreate runs Create with a private state and returns the response.
func teamFieldValuesAdoptionCreate(t *testing.T, r *TeamFieldValuesResource) *resource.CreateResponse {
	t.Helper()
	s := teamFieldValuesTestSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
	teamAdoptionTestPrivate(t, resp)
	r.Create(context.Background(), resource.CreateRequest{Plan: teamFieldValuesTestPlan(t, teamFieldValuesTestPlanModel(t))}, resp)
	return resp
}

func teamFieldValuesAdoptionDelete(t *testing.T, r *TeamFieldValuesResource, created *resource.CreateResponse) *resource.DeleteResponse {
	t.Helper()
	req := resource.DeleteRequest{State: teamFieldValuesTestState(t)}
	teamAdoptionTestPrivate(t, &req)
	if created != nil {
		teamAdoptionTestSharePrivate(t, created, &req)
	}
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), req, resp)
	return resp
}

// A failure after the write (the service never shows it) still leaves the resource in
// state with its record, so a destroy can put the prior area paths back.
func TestTeamFieldValuesResource_Create_KeepsStateAndRecordWhenSettleFails(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	gomock.InOrder(
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesAdoptionPrior(), nil),
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), teamFieldValuesTestUpdateArgs(teamFieldValuesTestPatch())).Return(teamFieldValuesTestServed(), nil),
	)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesAdoptionPrior(), nil).AnyTimes()

	r := teamFieldValuesTestResource(mock)
	r.settle = teamFieldValuesSettleConfig{timeout: 20 * time.Millisecond, interval: time.Millisecond, stableReads: 2}
	created := teamFieldValuesAdoptionCreate(t, r)
	require.True(t, created.Diagnostics.HasError())
	require.False(t, created.State.Raw.IsNull(), "the state must be kept so Terraform tracks the resource")
	assert.True(t, created.State.Raw.IsFullyKnown())

	// The record survived: destroying restores the prior area paths.
	mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), teamFieldValuesTestUpdateArgs(teamFieldValuesAdoptionPriorPatch())).Return(teamFieldValuesAdoptionPrior(), nil)
	deleted := teamFieldValuesAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}

func TestTeamFieldValuesResource_Create_ReportsATeamThatDoesNotExist(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(nil, teamFieldValuesTestNotFound())

	created := teamFieldValuesAdoptionCreate(t, teamFieldValuesTestResource(mock))
	require.True(t, created.Diagnostics.HasError())
	assert.Contains(t, created.Diagnostics.Errors()[0].Summary(), "Team not found")
}

func TestTeamFieldValuesResource_Delete_RestoresTheRecordedAreaPathsAndReadsThemBack(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	gomock.InOrder(
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesAdoptionPrior(), nil),
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), teamFieldValuesTestUpdateArgs(teamFieldValuesTestPatch())).Return(teamFieldValuesTestServed(), nil),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil).Times(2),
		// destroy: put the record back, read it back (first read still stale)
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), teamFieldValuesTestUpdateArgs(teamFieldValuesAdoptionPriorPatch())).Return(teamFieldValuesAdoptionPrior(), nil),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesAdoptionPrior(), nil),
	)
	r := teamFieldValuesTestResource(mock)
	created := teamFieldValuesAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	deleted := teamFieldValuesAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}

func TestTeamFieldValuesResource_Delete_ReportsTheServiceRefusingTheRecordedValue(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	gomock.InOrder(
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesAdoptionPrior(), nil),
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(teamFieldValuesTestServed(), nil),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil).Times(2),
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF401347: the default area path is not a team area path")),
	)
	r := teamFieldValuesTestResource(mock)
	created := teamFieldValuesAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	deleted := teamFieldValuesAdoptionDelete(t, r, created)
	require.True(t, deleted.Diagnostics.HasError())
	assert.Contains(t, deleted.Diagnostics.Errors()[0].Detail(), "TF401347")
	assert.Contains(t, deleted.Diagnostics.Errors()[0].Detail(), "Legacy", "the error names the recorded value that could not be put back")
}

// A team that owned no area path when it was adopted cannot get that state back: the
// service refuses an empty list. Destroy says so as a warning and writes nothing.
func TestTeamFieldValuesResource_Delete_WarnsWhenThePriorHadNoAreaPath(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	gomock.InOrder(
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestWire(""), nil),
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(teamFieldValuesTestServed(), nil),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil).Times(2),
	)
	r := teamFieldValuesTestResource(mock)
	created := teamFieldValuesAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)

	deleted := teamFieldValuesAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	require.Len(t, deleted.Diagnostics.Warnings(), 1)
	assert.Contains(t, deleted.Diagnostics.Warnings()[0].Detail(), "no area path")
}

func TestTeamFieldValuesResource_Delete_ImportedResourceLeavesTheAreaPaths(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl) // no expectation: any call fails the test
	deleted := teamFieldValuesAdoptionDelete(t, teamFieldValuesTestResource(mock), nil)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
	assert.Len(t, deleted.Diagnostics.Warnings(), 1, "destroy says the area paths stay as written")
}

func TestTeamFieldValuesResource_Delete_TeamGoneIsNotAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	gomock.InOrder(
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesAdoptionPrior(), nil),
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(teamFieldValuesTestServed(), nil),
		mock.EXPECT().GetTeamFieldValues(gomock.Any(), teamFieldValuesTestArgs()).Return(teamFieldValuesTestServed(), nil).Times(2),
		mock.EXPECT().UpdateTeamFieldValues(gomock.Any(), gomock.Any()).Return(nil, teamFieldValuesTestNotFound()),
	)
	r := teamFieldValuesTestResource(mock)
	created := teamFieldValuesAdoptionCreate(t, r)
	require.False(t, created.Diagnostics.HasError(), "%v", created.Diagnostics)
	deleted := teamFieldValuesAdoptionDelete(t, r, created)
	require.False(t, deleted.Diagnostics.HasError(), "%v", deleted.Diagnostics)
}
