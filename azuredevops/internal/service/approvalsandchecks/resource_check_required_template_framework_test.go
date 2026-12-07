//go:build all || approvalsandchecks

package approvalsandchecks

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const requiredTemplateTestProjectID = "11111111-2222-3333-4444-555555555555"

func requiredTemplateNotFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

func requiredTemplateNewResource(t *testing.T) (*RequiredTemplateResource, *azdosdkmocks.MockPipelineschecksextrasClient) {
	t.Helper()
	mock := azdosdkmocks.NewMockPipelineschecksextrasClient(gomock.NewController(t))
	return &RequiredTemplateResource{client: &client.AggregatedClient{PipelinesChecksClientExtras: mock, Ctx: context.Background()}}, mock
}

func requiredTemplateResourceSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()
	var sResp resource.SchemaResponse
	(&RequiredTemplateResource{}).Schema(context.Background(), resource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "%v", sResp.Diagnostics)
	return sResp
}

func requiredTemplateRawOf(t *testing.T, m requiredTemplateModel) tftypes.Value {
	t.Helper()
	s := requiredTemplateResourceSchema(t).Schema
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func requiredTemplateNullRaw(t *testing.T) tftypes.Value {
	s := requiredTemplateResourceSchema(t).Schema
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func requiredTemplateItems(t *testing.T, items ...requiredTemplateItemModel) types.List {
	t.Helper()
	l, d := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: requiredTemplateAttrTypes()}, append([]requiredTemplateItemModel{}, items...))
	require.False(t, d.HasError(), "%v", d)
	return l
}

// requiredTemplatePlan is what Terraform hands Create: configured values known, server-assigned unknown.
func requiredTemplatePlan(t *testing.T) requiredTemplateModel {
	return requiredTemplateModel{
		ID:                 types.StringUnknown(),
		ProjectID:          types.StringValue(requiredTemplateTestProjectID),
		TargetResourceID:   types.StringValue("endpoint-1"),
		TargetResourceType: types.StringValue("endpoint"),
		Timeout:            types.Int64Unknown(),
		Version:            types.Int64Unknown(),
		RequiredTemplate: requiredTemplateItems(t, requiredTemplateItemModel{
			RepositoryType: types.StringValue("azuregit"), RepositoryName: types.StringValue("repo"),
			RepositoryRef: types.StringValue("refs/heads/main"), TemplatePath: types.StringValue("a/b.yml"),
		}),
		TargetResourceName: types.StringUnknown(),
		CheckTypeName:      types.StringUnknown(),
		CreatedBy:          types.StringUnknown(),
		CreatedOn:          types.StringUnknown(),
		ModifiedBy:         types.StringUnknown(),
		ModifiedOn:         types.StringUnknown(),
		Issue:              types.ObjectUnknown(requiredTemplateIssueAttrTypes),
	}
}

func requiredTemplateAPICheck(id, version, timeout int) *pipelineschecksextras.CheckConfiguration {
	created := azuredevops.Time{Time: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	modified := azuredevops.Time{Time: time.Date(2026, 12, 2, 11, 30, 0, 0, time.UTC)}
	issueType := pipelineschecksextras.CheckIssueType("warning")
	return &pipelineschecksextras.CheckConfiguration{
		Id:      &id,
		Version: &version,
		Timeout: &timeout,
		Type:    &pipelineschecksextras.CheckType{Id: approvalAndCheckType.ExtendsCheck.Id, Name: converter.String("Required template")},
		Resource: &pipelineschecksextras.Resource{
			Id: converter.String("endpoint-1"), Type: converter.String("endpoint"), Name: converter.String("my endpoint"),
		},
		CreatedBy:  &webapi.IdentityRef{DisplayName: converter.String("Creator")},
		CreatedOn:  &created,
		ModifiedBy: &webapi.IdentityRef{DisplayName: converter.String("Modifier")},
		ModifiedOn: &modified,
		Issue:      &pipelineschecksextras.CheckIssue{Type: &issueType, Message: converter.String("m"), DetailedMessage: converter.String("dm")},
		Settings: map[string]interface{}{"extendsChecks": []interface{}{map[string]interface{}{
			"repositoryType": "git", "repositoryName": "repo", "repositoryRef": "refs/heads/main", "templatePath": "a/b.yml",
		}}},
	}
}

// ── schema and validators ─────────────────────────────────────────────────────

func TestRequiredTemplateResource_Schema_NewAttributes(t *testing.T) {
	attrs := requiredTemplateResourceSchema(t).Schema.Attributes
	for _, name := range []string{"target_resource_name", "check_type_name", "created_by", "created_on", "modified_by", "modified_on", "issue"} {
		a, ok := attrs[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
	}
	timeout := attrs["timeout"]
	assert.True(t, timeout.IsOptional())
	assert.True(t, timeout.IsComputed())
}

func requiredTemplateValidateString(t *testing.T, vs []validator.String, v string) bool {
	t.Helper()
	for _, val := range vs {
		resp := &validator.StringResponse{}
		val.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(v)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestRequiredTemplateResource_Validators(t *testing.T) {
	cases := map[string]struct {
		accept, reject []string
	}{
		"project_id":           {accept: []string{requiredTemplateTestProjectID}, reject: []string{"", "not-a-uuid", "my-project"}},
		"target_resource_id":   {accept: []string{"1", "abc-def"}, reject: []string{"", "   ", "\t"}},
		"target_resource_type": {accept: requiredTemplateTargetResourceTypes, reject: []string{"", "pipeline", "Endpoint"}},
	}
	for name, c := range cases {
		vs := requiredTemplateAttrValidators(t, name)
		for _, v := range c.accept {
			assert.True(t, requiredTemplateValidateString(t, vs, v), "%s should accept %q", name, v)
		}
		for _, v := range c.reject {
			assert.False(t, requiredTemplateValidateString(t, vs, v), "%s should reject %q", name, v)
		}
	}
}

func requiredTemplateAttrValidators(t *testing.T, name string) []validator.String {
	t.Helper()
	switch name {
	case "project_id":
		return requiredTemplateProjectIDValidators()
	case "target_resource_id":
		return requiredTemplateNonBlankValidators()
	case "target_resource_type":
		return requiredTemplateTargetResourceTypeValidators()
	}
	t.Fatalf("unknown attribute %s", name)
	return nil
}

func TestRequiredTemplateResource_NestedValidators(t *testing.T) {
	assert.True(t, requiredTemplateValidateString(t, requiredTemplateRepositoryTypeValidators(), "github"))
	assert.True(t, requiredTemplateValidateString(t, requiredTemplateRepositoryTypeValidators(), "azuregit"))
	assert.True(t, requiredTemplateValidateString(t, requiredTemplateRepositoryTypeValidators(), "githubenterprise"))
	assert.True(t, requiredTemplateValidateString(t, requiredTemplateRepositoryTypeValidators(), "bitbucket"))
	assert.False(t, requiredTemplateValidateString(t, requiredTemplateRepositoryTypeValidators(), "git"))
	assert.False(t, requiredTemplateValidateString(t, requiredTemplateRepositoryTypeValidators(), "gitlab"))
	assert.True(t, requiredTemplateValidateString(t, requiredTemplateNonEmptyValidators(), "x"))
	assert.False(t, requiredTemplateValidateString(t, requiredTemplateNonEmptyValidators(), ""))
}

func TestRequiredTemplateResource_BlockNeedsAtLeastOneTemplate(t *testing.T) {
	block := requiredTemplateResourceSchema(t).Schema.Blocks["required_template"]
	listBlock, ok := block.(interface{ ListValidators() []validator.List })
	require.True(t, ok)
	validators := listBlock.ListValidators()
	require.Len(t, validators, 1)

	run := func(l types.List) bool {
		resp := &validator.ListResponse{}
		validators[0].ValidateList(context.Background(), validator.ListRequest{ConfigValue: l}, resp)
		return !resp.Diagnostics.HasError()
	}
	assert.False(t, run(requiredTemplateItems(t)), "an empty block list must be rejected")
	assert.True(t, run(requiredTemplateItems(t, requiredTemplateItemModel{})))
}

// ── Create / Update build state from the write response ──────────────────────

func TestRequiredTemplateResource_Create_StateComesFromWriteResponse(t *testing.T) {
	// No GetCheckConfiguration expectation: a read straight after the write can be stale, so
	// any read here fails the test.
	r, mock := requiredTemplateNewResource(t)
	var sent *pipelineschecksextras.CheckConfiguration
	mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			sent = a.Configuration
			return requiredTemplateAPICheck(42, 1, 43200), nil
		},
	).Times(1)

	s := requiredTemplateResourceSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: requiredTemplateNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: requiredTemplateRawOf(t, requiredTemplatePlan(t))}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Nil(t, sent.Timeout, "an unset timeout is left to the service")

	var state requiredTemplateModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "42", state.ID.ValueString())
	assert.Equal(t, int64(1), state.Version.ValueInt64())
	assert.Equal(t, int64(43200), state.Timeout.ValueInt64())
	assert.Equal(t, "my endpoint", state.TargetResourceName.ValueString())
	assert.Equal(t, "Required template", state.CheckTypeName.ValueString())
	assert.Equal(t, "Creator", state.CreatedBy.ValueString())
	assert.Equal(t, "2026-12-01T10:00:00Z", state.CreatedOn.ValueString())
	assert.Equal(t, "Modifier", state.ModifiedBy.ValueString())
	assert.Equal(t, "2026-12-02T11:30:00Z", state.ModifiedOn.ValueString())
	assert.Equal(t, "warning", state.Issue.Attributes()["type"].(types.String).ValueString())
	assert.Equal(t, "dm", state.Issue.Attributes()["detailed_message"].(types.String).ValueString())
	assert.Equal(t, "repo", state.RequiredTemplate.Elements()[0].(types.Object).Attributes()["repository_name"].(types.String).ValueString())
}

func TestRequiredTemplateResource_Create_SendsTimeout(t *testing.T) {
	r, mock := requiredTemplateNewResource(t)
	var sent *pipelineschecksextras.CheckConfiguration
	mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.AddCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			sent = a.Configuration
			return requiredTemplateAPICheck(42, 1, 90), nil
		},
	).Times(1)

	plan := requiredTemplatePlan(t)
	plan.Timeout = types.Int64Value(90)
	s := requiredTemplateResourceSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: requiredTemplateNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: requiredTemplateRawOf(t, plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, sent.Timeout)
	assert.Equal(t, 90, *sent.Timeout)

	var state requiredTemplateModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, int64(90), state.Timeout.ValueInt64())
}

func TestRequiredTemplateResource_Create_ResponseWithoutIDIsAnError(t *testing.T) {
	r, mock := requiredTemplateNewResource(t)
	mock.EXPECT().AddCheckConfiguration(gomock.Any(), gomock.Any()).Return(&pipelineschecksextras.CheckConfiguration{}, nil)
	s := requiredTemplateResourceSchema(t).Schema
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: requiredTemplateNullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: requiredTemplateRawOf(t, requiredTemplatePlan(t))}}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestRequiredTemplateResource_Update_StateComesFromWriteResponse(t *testing.T) {
	r, mock := requiredTemplateNewResource(t)
	mock.EXPECT().UpdateCheckConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a pipelineschecksextras.UpdateCheckConfigurationArgs) (*pipelineschecksextras.CheckConfiguration, error) {
			require.Equal(t, 1, *a.Configuration.Version, "the stored version goes out with the update")
			return requiredTemplateAPICheck(42, 2, 120), nil
		},
	).Times(1)

	prior := requiredTemplatePlan(t)
	prior.ID = types.StringValue("42")
	prior.Version = types.Int64Value(1)
	prior.Timeout = types.Int64Value(43200)
	plan := requiredTemplatePlan(t)
	plan.ID = types.StringValue("42")
	plan.Timeout = types.Int64Value(120)

	s := requiredTemplateResourceSchema(t).Schema
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: requiredTemplateRawOf(t, prior)}}
	r.Update(context.Background(), resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: s, Raw: requiredTemplateRawOf(t, plan)},
		State: tfsdk.State{Schema: s, Raw: requiredTemplateRawOf(t, prior)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var state requiredTemplateModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, int64(2), state.Version.ValueInt64())
	assert.Equal(t, int64(120), state.Timeout.ValueInt64())
	assert.Equal(t, "Modifier", state.ModifiedBy.ValueString())
}

// ── Delete / Read ─────────────────────────────────────────────────────────────

func requiredTemplateStateWithID(t *testing.T) tfsdk.State {
	m := requiredTemplatePlan(t)
	m.ID = types.StringValue("42")
	m.Version = types.Int64Value(1)
	m.Timeout = types.Int64Value(43200)
	return tfsdk.State{Schema: requiredTemplateResourceSchema(t).Schema, Raw: requiredTemplateRawOf(t, m)}
}

func TestRequiredTemplateResource_Delete(t *testing.T) {
	t.Run("already deleted is not an error", func(t *testing.T) {
		r, mock := requiredTemplateNewResource(t)
		mock.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(requiredTemplateNotFound())
		resp := &resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: requiredTemplateStateWithID(t)}, resp)
		assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	})
	t.Run("other errors are reported", func(t *testing.T) {
		r, mock := requiredTemplateNewResource(t)
		mock.EXPECT().DeleteCheckConfiguration(gomock.Any(), gomock.Any()).Return(errors.New("503 unavailable"))
		resp := &resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: requiredTemplateStateWithID(t)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestRequiredTemplateResource_Read(t *testing.T) {
	t.Run("populates the server-assigned fields", func(t *testing.T) {
		r, mock := requiredTemplateNewResource(t)
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(requiredTemplateAPICheck(42, 3, 600), nil)
		resp := &resource.ReadResponse{State: requiredTemplateStateWithID(t)}
		r.Read(context.Background(), resource.ReadRequest{State: requiredTemplateStateWithID(t)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got requiredTemplateModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, int64(3), got.Version.ValueInt64())
		assert.Equal(t, int64(600), got.Timeout.ValueInt64())
		assert.Equal(t, "my endpoint", got.TargetResourceName.ValueString())
		assert.Equal(t, "azuregit", got.RequiredTemplate.Elements()[0].(types.Object).Attributes()["repository_type"].(types.String).ValueString())
	})
	t.Run("no issue reads as null", func(t *testing.T) {
		r, mock := requiredTemplateNewResource(t)
		check := requiredTemplateAPICheck(42, 3, 600)
		check.Issue = nil
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(check, nil)
		resp := &resource.ReadResponse{State: requiredTemplateStateWithID(t)}
		r.Read(context.Background(), resource.ReadRequest{State: requiredTemplateStateWithID(t)}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got requiredTemplateModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.True(t, got.Issue.IsNull())
	})
	t.Run("404 removes the resource", func(t *testing.T) {
		r, mock := requiredTemplateNewResource(t)
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, requiredTemplateNotFound())
		resp := &resource.ReadResponse{State: requiredTemplateStateWithID(t)}
		r.Read(context.Background(), resource.ReadRequest{State: requiredTemplateStateWithID(t)}, resp)
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("other errors are returned, not treated as gone", func(t *testing.T) {
		r, mock := requiredTemplateNewResource(t)
		mock.EXPECT().GetCheckConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := &resource.ReadResponse{State: requiredTemplateStateWithID(t)}
		r.Read(context.Background(), resource.ReadRequest{State: requiredTemplateStateWithID(t)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}
