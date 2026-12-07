//go:build all || data_release_reads

package release

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

const releaseReadsProjectID = "11111111-2222-3333-4444-555555555555"

func releaseReadsTime0() *azuredevops.Time {
	return &azuredevops.Time{Time: time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)}
}

func releaseReadsIdentityRef(id, name string) *webapi.IdentityRef {
	return &webapi.IdentityRef{Id: &id, DisplayName: &name}
}

// ---------- artifact types ----------

func TestReleaseArtifactTypes_FlattensCatalog(t *testing.T) {
	mode := forminput.InputMode("combo")
	dataType := forminput.InputDataType("guid")
	fake := &releaseReadsFakeClient{artifactTypes: func(a releasereads.GetArtifactTypesArgs) (*[]releaseapi.ArtifactTypeDefinition, error) {
		require.Equal(t, releaseReadsProjectID, *a.Project)
		return &[]releaseapi.ArtifactTypeDefinition{
			{
				Name:                           releaseReadsPtr("Build"),
				DisplayName:                    releaseReadsPtr("Build"),
				EndpointTypeId:                 releaseReadsPtr("Build"),
				UniqueSourceIdentifier:         releaseReadsPtr("{{project}}:{{definition}}"),
				IsCommitsTraceabilitySupported: releaseReadsPtr(true),
				InputDescriptors: &[]forminput.InputDescriptor{{
					Id:                 releaseReadsPtr("project"),
					Name:               releaseReadsPtr("Project"),
					InputMode:          &mode,
					IsConfidential:     releaseReadsPtr(false),
					DependencyInputIds: &[]string{"IsMultiDefinitionType"},
					Validation:         &forminput.InputValidation{DataType: &dataType, IsRequired: releaseReadsPtr(true)},
				}},
			},
			{
				Name:         releaseReadsPtr("Jenkins"),
				ArtifactType: releaseReadsPtr("Build"),
				ArtifactTriggerConfiguration: &releaseapi.ArtifactTriggerConfiguration{
					IsTriggerSupported: releaseReadsPtr(true),
				},
			},
		}, nil
	}}

	var out releaseArtifactTypesDataModel
	resp := releaseReadsTestRead(t, NewReleaseArtifactTypesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseArtifactTypesDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, releaseReadsProjectID, out.ID.ValueString())
	require.Len(t, out.ArtifactTypes, 2)
	build := out.ArtifactTypes[0]
	require.Equal(t, "Build", build.Name.ValueString())
	require.True(t, build.IsCommitsTraceabilitySupported.ValueBool())
	require.True(t, build.IsWorkitemsTraceabilitySupported.IsNull(), "an absent flag is null, not false")
	require.True(t, build.IsTriggerSupported.IsNull())
	require.True(t, build.ArtifactType.IsNull())
	require.Len(t, build.InputDescriptors, 1)
	in := build.InputDescriptors[0]
	require.Equal(t, "project", in.ID.ValueString())
	require.Equal(t, "combo", in.InputMode.ValueString())
	require.Equal(t, "guid", in.DataType.ValueString())
	require.True(t, in.IsRequired.ValueBool())
	require.Equal(t, []string{"IsMultiDefinitionType"}, in.DependencyInputID)

	jenkins := out.ArtifactTypes[1]
	require.Equal(t, "Build", jenkins.ArtifactType.ValueString())
	require.True(t, jenkins.IsTriggerSupported.ValueBool())
	require.Empty(t, jenkins.InputDescriptors)
}

func TestReleaseArtifactTypes_ReadErrorIsReported(t *testing.T) {
	fake := &releaseReadsFakeClient{artifactTypes: func(releasereads.GetArtifactTypesArgs) (*[]releaseapi.ArtifactTypeDefinition, error) {
		return nil, errors.New("boom")
	}}
	resp := releaseReadsTestRead(t, NewReleaseArtifactTypesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseArtifactTypesDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

// ---------- approvals ----------

func releaseReadsApproval(id int) releaseapi.ReleaseApproval {
	status := releaseapi.ApprovalStatusValues.Pending
	typ := releaseapi.ApprovalTypeValues.PreDeploy
	return releaseapi.ReleaseApproval{
		Id:                 &id,
		Status:             &status,
		ApprovalType:       &typ,
		Approver:           releaseReadsIdentityRef("approver-id", "Approver Name"),
		Attempt:            releaseReadsPtr(1),
		Rank:               releaseReadsPtr(2),
		IsAutomated:        releaseReadsPtr(false),
		CreatedOn:          releaseReadsTime0(),
		Release:            &releaseapi.ReleaseShallowReference{Id: releaseReadsPtr(7), Name: releaseReadsPtr("Release-7")},
		ReleaseDefinition:  &releaseapi.ReleaseDefinitionShallowReference{Id: releaseReadsPtr(3), Name: releaseReadsPtr("Pipeline")},
		ReleaseEnvironment: &releaseapi.ReleaseEnvironmentShallowReference{Id: releaseReadsPtr(9), Name: releaseReadsPtr("Prod")},
	}
}

func TestReleaseApprovals_PassesFiltersAndFlattens(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetApprovals(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a releaseapi.GetApprovalsArgs) (*releaseapi.GetApprovalsResponseValue, error) {
		require.Equal(t, releaseReadsProjectID, *a.Project)
		require.Equal(t, releaseapi.ApprovalStatusValues.Approved, *a.StatusFilter)
		require.Equal(t, releaseapi.ApprovalTypeValues.PreDeploy, *a.TypeFilter)
		require.Equal(t, "someone", *a.AssignedToFilter)
		require.Equal(t, []int{7, 8}, *a.ReleaseIdsFilter)
		require.Equal(t, releaseapi.ReleaseQueryOrderValues.Ascending, *a.QueryOrder)
		require.True(t, *a.IncludeMyGroupApprovals)
		require.Nil(t, a.ContinuationToken)
		return &releaseapi.GetApprovalsResponseValue{Value: []releaseapi.ReleaseApproval{releaseReadsApproval(41)}}, nil
	})

	var out releaseApprovalsDataModel
	resp := releaseReadsTestRead(t, NewReleaseApprovalsDataSource(), &client.AggregatedClient{ReleaseClient: rc}, releaseApprovalsDataModel{
		ProjectID:               types.StringValue(releaseReadsProjectID),
		StatusFilter:            types.StringValue("approved"),
		TypeFilter:              types.StringValue("preDeploy"),
		AssignedToFilter:        types.StringValue("someone"),
		ReleaseIDsFilter:        []int64{7, 8},
		QueryOrder:              types.StringValue("ascending"),
		IncludeMyGroupApprovals: types.BoolValue(true),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, out.Approvals, 1)
	a := out.Approvals[0]
	require.EqualValues(t, 41, a.ID.ValueInt64())
	require.Equal(t, "pending", a.Status.ValueString())
	require.Equal(t, "preDeploy", a.ApprovalType.ValueString())
	require.Equal(t, "approver-id", a.ApproverID.ValueString())
	require.Equal(t, "Approver Name", a.ApproverName.ValueString())
	require.True(t, a.ApprovedByID.IsNull())
	require.Equal(t, "2026-12-01T10:30:00Z", a.CreatedOn.ValueString())
	require.True(t, a.ModifiedOn.IsNull())
	require.EqualValues(t, 7, a.ReleaseID.ValueInt64())
	require.Equal(t, "Release-7", a.ReleaseName.ValueString())
	require.EqualValues(t, 3, a.ReleaseDefinitionID.ValueInt64())
	require.EqualValues(t, 9, a.ReleaseEnvironmentID.ValueInt64())
	require.Equal(t, "Prod", a.ReleaseEnvironmentName.ValueString())
	require.Equal(t, releaseReadsProjectID, out.ID.ValueString())
}

func TestReleaseApprovals_NoFiltersSendsNone(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetApprovals(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a releaseapi.GetApprovalsArgs) (*releaseapi.GetApprovalsResponseValue, error) {
		require.Nil(t, a.StatusFilter)
		require.Nil(t, a.TypeFilter)
		require.Nil(t, a.AssignedToFilter)
		require.Nil(t, a.ReleaseIdsFilter)
		require.Nil(t, a.QueryOrder)
		require.Nil(t, a.IncludeMyGroupApprovals)
		return &releaseapi.GetApprovalsResponseValue{}, nil
	})
	var out releaseApprovalsDataModel
	resp := releaseReadsTestRead(t, NewReleaseApprovalsDataSource(), &client.AggregatedClient{ReleaseClient: rc},
		releaseApprovalsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, out.Approvals)
	require.Empty(t, out.Approvals)
}

func TestReleaseApprovals_FollowsContinuationToken(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	first := rc.EXPECT().GetApprovals(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a releaseapi.GetApprovalsArgs) (*releaseapi.GetApprovalsResponseValue, error) {
		require.Nil(t, a.ContinuationToken)
		return &releaseapi.GetApprovalsResponseValue{Value: []releaseapi.ReleaseApproval{releaseReadsApproval(50)}, ContinuationToken: "50"}, nil
	})
	rc.EXPECT().GetApprovals(gomock.Any(), gomock.Any()).After(first).DoAndReturn(func(_ context.Context, a releaseapi.GetApprovalsArgs) (*releaseapi.GetApprovalsResponseValue, error) {
		require.Equal(t, 50, *a.ContinuationToken)
		return &releaseapi.GetApprovalsResponseValue{Value: []releaseapi.ReleaseApproval{releaseReadsApproval(49)}}, nil
	})

	var out releaseApprovalsDataModel
	resp := releaseReadsTestRead(t, NewReleaseApprovalsDataSource(), &client.AggregatedClient{ReleaseClient: rc},
		releaseApprovalsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, out.Approvals, 2)
	require.EqualValues(t, 50, out.Approvals[0].ID.ValueInt64())
	require.EqualValues(t, 49, out.Approvals[1].ID.ValueInt64())
}

func TestReleaseApprovals_BadContinuationTokenIsAnError(t *testing.T) {
	for name, token := range map[string]string{"not a number": "abc", "repeated": "50"} {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			rc := azdosdkmocks.NewMockReleaseClient(ctrl)
			rc.EXPECT().GetApprovals(gomock.Any(), gomock.Any()).Return(
				&releaseapi.GetApprovalsResponseValue{ContinuationToken: token}, nil,
			).MinTimes(1).MaxTimes(2)
			resp := releaseReadsTestRead(t, NewReleaseApprovalsDataSource(), &client.AggregatedClient{ReleaseClient: rc},
				releaseApprovalsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, nil)
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}

func TestReleaseApprovals_ReadErrorIsReported(t *testing.T) {
	ctrl := gomock.NewController(t)
	rc := azdosdkmocks.NewMockReleaseClient(ctrl)
	rc.EXPECT().GetApprovals(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := releaseReadsTestRead(t, NewReleaseApprovalsDataSource(), &client.AggregatedClient{ReleaseClient: rc},
		releaseApprovalsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestReleaseApprovals_GroupApprovalsNeedTheFullCombination(t *testing.T) {
	ds := NewReleaseApprovalsDataSource()
	base := func() releaseApprovalsDataModel {
		return releaseApprovalsDataModel{
			ProjectID:               types.StringValue(releaseReadsProjectID),
			IncludeMyGroupApprovals: types.BoolValue(true),
			ReleaseIDsFilter:        []int64{7},
			AssignedToFilter:        types.StringValue("someone"),
			StatusFilter:            types.StringValue("pending"),
		}
	}
	require.False(t, releaseReadsTestValidate(t, ds, base()), "the full combination is accepted")

	noRelease := base()
	noRelease.ReleaseIDsFilter = nil
	require.True(t, releaseReadsTestValidate(t, ds, noRelease))

	noAssignee := base()
	noAssignee.AssignedToFilter = types.StringNull()
	require.True(t, releaseReadsTestValidate(t, ds, noAssignee))

	notPending := base()
	notPending.StatusFilter = types.StringValue("approved")
	require.True(t, releaseReadsTestValidate(t, ds, notPending))

	noStatus := base()
	noStatus.StatusFilter = types.StringNull()
	require.True(t, releaseReadsTestValidate(t, ds, noStatus))

	off := releaseApprovalsDataModel{ProjectID: types.StringValue(releaseReadsProjectID), IncludeMyGroupApprovals: types.BoolValue(false)}
	require.False(t, releaseReadsTestValidate(t, ds, off), "the flag off needs no other filter")
	require.False(t, releaseReadsTestValidate(t, ds, releaseApprovalsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}))
}

// A value that comes from another resource is unknown at validate time; the check waits for it.
func TestReleaseApprovals_ValidateConfigToleratesUnknownValues(t *testing.T) {
	ds := NewReleaseApprovalsDataSource()
	base := releaseApprovalsDataModel{
		ProjectID:               types.StringValue(releaseReadsProjectID),
		IncludeMyGroupApprovals: types.BoolValue(true),
		ReleaseIDsFilter:        []int64{7, 8},
		AssignedToFilter:        types.StringValue("someone"),
		StatusFilter:            types.StringValue("pending"),
	}
	config := releaseReadsTestConfig(t, ds, base)
	elemType := tftypes.Number

	withUnknown := func(attr string, value tftypes.Value) tfsdk.Config {
		var obj map[string]tftypes.Value
		require.NoError(t, config.Raw.As(&obj))
		next := make(map[string]tftypes.Value, len(obj))
		for k, v := range obj {
			next[k] = v
		}
		next[attr] = value
		raw := tftypes.NewValue(config.Raw.Type(), next)
		return tfsdk.Config{Schema: config.Schema, Raw: raw}
	}
	listType := tftypes.List{ElementType: elemType}

	cases := map[string]tfsdk.Config{
		"whole list unknown": withUnknown("release_ids_filter", tftypes.NewValue(listType, tftypes.UnknownValue)),
		"element unknown": withUnknown("release_ids_filter", tftypes.NewValue(listType, []tftypes.Value{
			tftypes.NewValue(tftypes.Number, 7), tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
		})),
		"status unknown":   withUnknown("status_filter", tftypes.NewValue(tftypes.String, tftypes.UnknownValue)),
		"assignee unknown": withUnknown("assigned_to_filter", tftypes.NewValue(tftypes.String, tftypes.UnknownValue)),
		"flag unknown":     withUnknown("include_my_group_approvals", tftypes.NewValue(tftypes.Bool, tftypes.UnknownValue)),
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			resp := releaseReadsTestValidateConfig(t, ds, cfg)
			require.Empty(t, resp.Diagnostics, "%v", resp.Diagnostics)
		})
	}

	// An empty list is no filter, just as a known value would be.
	empty := releaseApprovalsDataModel{
		ProjectID: types.StringValue(releaseReadsProjectID), IncludeMyGroupApprovals: types.BoolValue(true),
		ReleaseIDsFilter: []int64{}, AssignedToFilter: types.StringValue("someone"), StatusFilter: types.StringValue("pending"),
	}
	require.True(t, releaseReadsTestValidate(t, ds, empty), "an empty release_ids_filter is no filter")
}

// ---------- changes ----------

func TestReleaseChanges_PassesArgumentsAndFlattens(t *testing.T) {
	fake := &releaseReadsFakeClient{changes: func(a releasereads.GetReleaseChangesArgs) (*[]releaseapi.Change, error) {
		require.Equal(t, releaseReadsProjectID, *a.Project)
		require.Equal(t, 7, *a.ReleaseID)
		require.Equal(t, 5, *a.BaseReleaseID)
		require.Equal(t, "_build", *a.ArtifactAlias)
		require.Equal(t, 20, *a.Top)
		return &[]releaseapi.Change{{
			Id:         releaseReadsPtr("abc123"),
			Message:    releaseReadsPtr("fix the thing"),
			ChangeType: releaseReadsPtr("commit"),
			Author:     releaseReadsIdentityRef("author-id", "Author Name"),
			PushedBy:   releaseReadsIdentityRef("pusher-id", "Pusher Name"),
			Timestamp:  releaseReadsTime0(),
			Location:   releaseReadsPtr("https://example.test/commit/abc123"),
		}}, nil
	}}

	var out releaseChangesDataModel
	resp := releaseReadsTestRead(t, NewReleaseChangesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake}, releaseChangesDataModel{
		ProjectID:     types.StringValue(releaseReadsProjectID),
		ReleaseID:     types.Int64Value(7),
		BaseReleaseID: types.Int64Value(5),
		ArtifactAlias: types.StringValue("_build"),
		Top:           types.Int64Value(20),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, releaseReadsProjectID+"/7", out.ID.ValueString())
	require.Len(t, out.Changes, 1)
	c := out.Changes[0]
	require.Equal(t, "abc123", c.ID.ValueString())
	require.Equal(t, "fix the thing", c.Message.ValueString())
	require.Equal(t, "commit", c.ChangeType.ValueString())
	require.Equal(t, "author-id", c.AuthorID.ValueString())
	require.Equal(t, "Author Name", c.AuthorName.ValueString())
	require.Equal(t, "Pusher Name", c.PushedBy.ValueString())
	require.Equal(t, "2026-12-01T10:30:00Z", c.Timestamp.ValueString())
	require.True(t, c.DisplayURI.IsNull())
}

func TestReleaseChanges_OptionalArgumentsAreOmitted(t *testing.T) {
	fake := &releaseReadsFakeClient{changes: func(a releasereads.GetReleaseChangesArgs) (*[]releaseapi.Change, error) {
		require.Nil(t, a.BaseReleaseID)
		require.Nil(t, a.ArtifactAlias)
		require.Nil(t, a.Top)
		return nil, nil
	}}
	var out releaseChangesDataModel
	resp := releaseReadsTestRead(t, NewReleaseChangesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseChangesDataModel{ProjectID: types.StringValue(releaseReadsProjectID), ReleaseID: types.Int64Value(7)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, out.Changes)
	require.Empty(t, out.Changes)
}

func TestReleaseChanges_ReadErrorIsReported(t *testing.T) {
	fake := &releaseReadsFakeClient{changes: func(releasereads.GetReleaseChangesArgs) (*[]releaseapi.Change, error) {
		return nil, errors.New("release 7 does not exist")
	}}
	resp := releaseReadsTestRead(t, NewReleaseChangesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseChangesDataModel{ProjectID: types.StringValue(releaseReadsProjectID), ReleaseID: types.Int64Value(7)}, nil)
	require.True(t, resp.Diagnostics.HasError())
	require.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "release 7 does not exist")
}

// ---------- environment templates ----------

func TestReleaseEnvironmentTemplates_FlattensList(t *testing.T) {
	templateID := uuid.MustParse("c608de31-73e0-42a5-8d9c-8dec308a2db6")
	iconTask := uuid.MustParse("c6650aa0-185b-11e6-a47d-df93e7a34c64")
	fake := &releaseReadsFakeClient{templates: func(a releasereads.ListEnvironmentTemplatesArgs) (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		require.Equal(t, releaseReadsProjectID, *a.Project)
		require.Nil(t, a.IsDeleted)
		return &[]releaseapi.ReleaseDefinitionEnvironmentTemplate{
			{Id: &templateID, Name: releaseReadsPtr("Azure Service Fabric deployment"), Category: releaseReadsPtr("Deployment"), CanDelete: releaseReadsPtr(false), IsDeleted: releaseReadsPtr(false), IconTaskId: &iconTask, IconUri: releaseReadsPtr("https://example.test/icon")},
			{Name: releaseReadsPtr("Bare")},
		}, nil
	}}

	var out releaseEnvironmentTemplatesDataModel
	resp := releaseReadsTestRead(t, NewReleaseDefinitionEnvironmentTemplatesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseEnvironmentTemplatesDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, out.Templates, 2)
	require.Equal(t, templateID.String(), out.Templates[0].ID.ValueString())
	require.Equal(t, "Deployment", out.Templates[0].Category.ValueString())
	require.False(t, out.Templates[0].CanDelete.ValueBool())
	require.False(t, out.Templates[0].CanDelete.IsNull())
	require.Equal(t, iconTask.String(), out.Templates[0].IconTaskID.ValueString())
	require.True(t, out.Templates[1].ID.IsNull())
	require.True(t, out.Templates[1].IconURI.IsNull())
}

func TestReleaseEnvironmentTemplates_IncludeDeletedIsSent(t *testing.T) {
	fake := &releaseReadsFakeClient{templates: func(a releasereads.ListEnvironmentTemplatesArgs) (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		require.True(t, *a.IsDeleted)
		return &[]releaseapi.ReleaseDefinitionEnvironmentTemplate{}, nil
	}}
	var out releaseEnvironmentTemplatesDataModel
	resp := releaseReadsTestRead(t, NewReleaseDefinitionEnvironmentTemplatesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseEnvironmentTemplatesDataModel{ProjectID: types.StringValue(releaseReadsProjectID), IncludeDeleted: types.BoolValue(true)}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Empty(t, out.Templates)
}

func TestReleaseEnvironmentTemplates_ReadErrorIsReported(t *testing.T) {
	fake := &releaseReadsFakeClient{templates: func(releasereads.ListEnvironmentTemplatesArgs) (*[]releaseapi.ReleaseDefinitionEnvironmentTemplate, error) {
		return nil, errors.New("boom")
	}}
	resp := releaseReadsTestRead(t, NewReleaseDefinitionEnvironmentTemplatesDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseEnvironmentTemplatesDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, nil)
	require.True(t, resp.Diagnostics.HasError())
}

// ---------- definition environments ----------

func TestReleaseDefinitionEnvironments_NeedsAFilter(t *testing.T) {
	ds := NewReleaseDefinitionEnvironmentsDataSource()
	require.True(t, releaseReadsTestValidate(t, ds, releaseDefinitionEnvironmentsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}),
		"neither task_group_id nor property_filters must be rejected before any request")
	require.False(t, releaseReadsTestValidate(t, ds, releaseDefinitionEnvironmentsDataModel{ProjectID: types.StringValue(releaseReadsProjectID), TaskGroupID: types.StringValue(uuid.NewString())}))
	require.False(t, releaseReadsTestValidate(t, ds, releaseDefinitionEnvironmentsDataModel{ProjectID: types.StringValue(releaseReadsProjectID), PropertyFilters: []string{"a"}}))
}

func TestReleaseDefinitionEnvironments_ReadWithoutFilterIsRefused(t *testing.T) {
	fake := &releaseReadsFakeClient{environments: func(releasereads.GetDefinitionEnvironmentsArgs) (*[]releaseapi.DefinitionEnvironmentReference, error) {
		t.Fatal("the service must not be called without a filter")
		return nil, nil
	}}
	resp := releaseReadsTestRead(t, NewReleaseDefinitionEnvironmentsDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseDefinitionEnvironmentsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}, nil)
	require.True(t, resp.Diagnostics.HasError())
}

func TestReleaseDefinitionEnvironments_TaskGroupMustBeAGUID(t *testing.T) {
	ds := NewReleaseDefinitionEnvironmentsDataSource()
	fake := &releaseReadsFakeClient{environments: func(releasereads.GetDefinitionEnvironmentsArgs) (*[]releaseapi.DefinitionEnvironmentReference, error) {
		t.Fatal("the service must not be called with a malformed task group id")
		return nil, nil
	}}
	got := releaseReadsTestRead(t, ds, &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseDefinitionEnvironmentsDataModel{ProjectID: types.StringValue(releaseReadsProjectID), TaskGroupID: types.StringValue("not-a-guid")}, nil)
	require.True(t, got.Diagnostics.HasError())
}

func TestReleaseDefinitionEnvironments_PassesFiltersAndFlattens(t *testing.T) {
	taskGroup := uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000001")
	fake := &releaseReadsFakeClient{environments: func(a releasereads.GetDefinitionEnvironmentsArgs) (*[]releaseapi.DefinitionEnvironmentReference, error) {
		require.Equal(t, releaseReadsProjectID, *a.Project)
		require.Equal(t, taskGroup, *a.TaskGroupID)
		require.Equal(t, []string{"p1", "p2"}, *a.PropertyFilters)
		return &[]releaseapi.DefinitionEnvironmentReference{{
			DefinitionEnvironmentId:   releaseReadsPtr(3),
			DefinitionEnvironmentName: releaseReadsPtr("Prod"),
			ReleaseDefinitionId:       releaseReadsPtr(9),
			ReleaseDefinitionName:     releaseReadsPtr("Pipeline"),
		}}, nil
	}}

	var out releaseDefinitionEnvironmentsDataModel
	resp := releaseReadsTestRead(t, NewReleaseDefinitionEnvironmentsDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake}, releaseDefinitionEnvironmentsDataModel{
		ProjectID:       types.StringValue(releaseReadsProjectID),
		TaskGroupID:     types.StringValue(taskGroup.String()),
		PropertyFilters: []string{"p1", "p2"},
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Equal(t, releaseReadsProjectID+"/taskgroup/"+taskGroup.String()+"/property/p1/property/p2", out.ID.ValueString())
	require.Len(t, out.Environments, 1)
	require.EqualValues(t, 3, out.Environments[0].DefinitionEnvironmentID.ValueInt64())
	require.Equal(t, "Prod", out.Environments[0].DefinitionEnvironmentName.ValueString())
	require.EqualValues(t, 9, out.Environments[0].ReleaseDefinitionID.ValueInt64())
	require.Equal(t, "Pipeline", out.Environments[0].ReleaseDefinitionName.ValueString())
}

func TestReleaseDefinitionEnvironments_ReadErrorIsReported(t *testing.T) {
	fake := &releaseReadsFakeClient{environments: func(releasereads.GetDefinitionEnvironmentsArgs) (*[]releaseapi.DefinitionEnvironmentReference, error) {
		return nil, errors.New("boom")
	}}
	resp := releaseReadsTestRead(t, NewReleaseDefinitionEnvironmentsDataSource(), &client.AggregatedClient{ReleaseReadsClient: fake},
		releaseDefinitionEnvironmentsDataModel{ProjectID: types.StringValue(releaseReadsProjectID), PropertyFilters: []string{"p"}}, nil)
	require.True(t, resp.Diagnostics.HasError())
}

// ---------- shared ----------

func TestReleaseReads_ConfigureRejectsForeignProviderData(t *testing.T) {
	for _, ds := range []datasource.DataSourceWithConfigure{
		NewReleaseApprovalsDataSource().(datasource.DataSourceWithConfigure),
		NewReleaseArtifactTypesDataSource().(datasource.DataSourceWithConfigure),
		NewReleaseChangesDataSource().(datasource.DataSourceWithConfigure),
		NewReleaseDefinitionEnvironmentTemplatesDataSource().(datasource.DataSourceWithConfigure),
		NewReleaseDefinitionEnvironmentsDataSource().(datasource.DataSourceWithConfigure),
	} {
		var nilResp datasource.ConfigureResponse
		ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: nil}, &nilResp)
		require.False(t, nilResp.Diagnostics.HasError(), "nil provider data is the pre-configure call")

		var wrongResp datasource.ConfigureResponse
		ds.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "not a client"}, &wrongResp)
		require.True(t, wrongResp.Diagnostics.HasError())
	}
}

func TestReleaseReads_ReadWithoutClientIsReported(t *testing.T) {
	cases := map[string]struct {
		ds    datasource.DataSource
		input any
	}{
		"approvals":    {NewReleaseApprovalsDataSource(), releaseApprovalsDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}},
		"artifacts":    {NewReleaseArtifactTypesDataSource(), releaseArtifactTypesDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}},
		"changes":      {NewReleaseChangesDataSource(), releaseChangesDataModel{ProjectID: types.StringValue(releaseReadsProjectID), ReleaseID: types.Int64Value(1)}},
		"templates":    {NewReleaseDefinitionEnvironmentTemplatesDataSource(), releaseEnvironmentTemplatesDataModel{ProjectID: types.StringValue(releaseReadsProjectID)}},
		"environments": {NewReleaseDefinitionEnvironmentsDataSource(), releaseDefinitionEnvironmentsDataModel{ProjectID: types.StringValue(releaseReadsProjectID), PropertyFilters: []string{"p"}}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resp := releaseReadsTestRead(t, tc.ds, &client.AggregatedClient{}, tc.input, nil)
			require.True(t, resp.Diagnostics.HasError())
		})
	}
}
