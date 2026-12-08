//go:build all || policybase

package policybase_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const testProject = "11111111-1111-1111-1111-111111111111"

var testTypeID = uuid.MustParse("22222222-2222-2222-2222-222222222222")

// testFields are one field of each kind the base encodes and decodes itself.
func testFields() []policybase.Field {
	return []policybase.Field{
		{Attr: "limit", Key: "limit", Schema: rschema.Int64Attribute{Required: true}},
		{Attr: "names", Key: "names", Schema: rschema.ListAttribute{ElementType: types.StringType, Optional: true, Computed: true}},
		{Attr: "label", Key: "label", Schema: rschema.StringAttribute{Optional: true, Computed: true, Default: policybase.StaticString("x")}},
		{Attr: "strict", Key: "strict", Nullable: true, Schema: rschema.BoolAttribute{Optional: true}},
		{Attr: "depth", Key: "depth", Nullable: true, Schema: rschema.Int64Attribute{Optional: true}},
	}
}

func repositorySpec() policybase.Spec {
	return policybase.Spec{
		TypeSuffix: "_test_policy",
		TypeID:     testTypeID,
		Subject:    "test policy",
		Layout:     policybase.RepositoryIDs{},
		Fields:     testFields(),
	}
}

func branchSpec() policybase.Spec {
	return policybase.Spec{
		TypeSuffix: "_test_branch_policy",
		TypeID:     testTypeID,
		Subject:    "test branch policy",
		Layout:     policybase.SettingsBlock{},
		Fields:     testFields(),
	}
}

type mockedPolicyClient struct {
	mock *azdosdkmocks.MockPolicyClient
	agg  *client.AggregatedClient
}

func newMockedClient(t *testing.T) mockedPolicyClient {
	t.Helper()
	m := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	return mockedPolicyClient{mock: m, agg: &client.AggregatedClient{PolicyClient: m, Ctx: context.Background()}}
}

func intPtr(i int) *int    { return &i }
func boolPtr(b bool) *bool { return &b }

func apiConfiguration(settings map[string]interface{}) *policy.PolicyConfiguration {
	typeID := testTypeID
	return &policy.PolicyConfiguration{
		Id:          intPtr(7),
		Revision:    intPtr(3),
		Type:        &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:   boolPtr(true),
		IsBlocking:  boolPtr(false),
		CreatedBy:   &webapi.IdentityRef{DisplayName: stringPtr("Ada")},
		CreatedDate: &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 123456789, time.UTC)},
		Settings:    settings,
	}
}

func stringPtr(s string) *string { return &s }

func repositoryPlan(ids ...attr.Value) policybase.Values {
	return policybase.Values{
		"id":                    types.StringUnknown(),
		"project_id":            types.StringValue(testProject),
		"enabled":               types.BoolValue(true),
		"blocking":              types.BoolValue(true),
		"is_enterprise_managed": types.BoolUnknown(),
		"revision":              types.Int64Unknown(),
		"created_by":            types.StringUnknown(),
		"created_date":          types.StringUnknown(),
		"repository_ids":        types.ListValueMust(types.StringType, ids),
		"limit":                 types.Int64Value(5),
		"names":                 types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a")}),
		"label":                 types.StringValue("x"),
		"strict":                types.BoolNull(),
		"depth":                 types.Int64Null(),
	}
}

func TestExpandRepositoryLayout(t *testing.T) {
	spec := repositorySpec()

	t.Run("a project-wide policy has one scope entry with an empty repository", func(t *testing.T) {
		pc, project, diags := spec.Expand(context.Background(), repositoryPlan())
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, testProject, project)
		assert.Equal(t, testTypeID, *pc.Type.Id)
		settings := pc.Settings.(map[string]any)
		assert.Equal(t, []map[string]interface{}{{"repositoryId": ""}}, settings["scope"])
		assert.Equal(t, int64(5), settings["limit"])
		assert.Equal(t, []string{"a"}, settings["names"])
		assert.Equal(t, "x", settings["label"])
	})

	t.Run("a nullable field that is null is left out", func(t *testing.T) {
		pc, _, diags := spec.Expand(context.Background(), repositoryPlan())
		require.False(t, diags.HasError(), "%v", diags)
		settings := pc.Settings.(map[string]any)
		assert.NotContains(t, settings, "strict")
		assert.NotContains(t, settings, "depth")

		withStrict := repositoryPlan().With("strict", types.BoolValue(false)).With("depth", types.Int64Value(0))
		pc, _, diags = spec.Expand(context.Background(), withStrict)
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, false, pc.Settings.(map[string]any)["strict"])
		assert.Equal(t, int64(0), pc.Settings.(map[string]any)["depth"])
	})

	t.Run("one scope entry per repository", func(t *testing.T) {
		pc, _, diags := spec.Expand(context.Background(), repositoryPlan(types.StringValue("r1"), types.StringValue("r2")))
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, []map[string]interface{}{{"repositoryId": "r1"}, {"repositoryId": "r2"}}, pc.Settings.(map[string]any)["scope"])
	})

	t.Run("is_enterprise_managed is sent only when known, unless the spec always sends it", func(t *testing.T) {
		pc, _, diags := spec.Expand(context.Background(), repositoryPlan())
		require.False(t, diags.HasError(), "%v", diags)
		assert.Nil(t, pc.IsEnterpriseManaged)

		pc, _, diags = spec.Expand(context.Background(), repositoryPlan().With("is_enterprise_managed", types.BoolValue(true)))
		require.False(t, diags.HasError(), "%v", diags)
		assert.True(t, *pc.IsEnterpriseManaged)

		always := spec
		always.SendEnterpriseManagedAlways = true
		pc, _, diags = always.Expand(context.Background(), repositoryPlan())
		require.False(t, diags.HasError(), "%v", diags)
		assert.False(t, *pc.IsEnterpriseManaged)
	})

	t.Run("an id that is not an integer is reported, an empty one is a create", func(t *testing.T) {
		_, _, diags := spec.Expand(context.Background(), repositoryPlan().With("id", types.StringValue("abc")))
		assert.True(t, diags.HasError())
		pc, _, diags := spec.Expand(context.Background(), repositoryPlan().With("id", types.StringValue("41")))
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, 41, *pc.Id)
	})
}

func TestFlattenReadsTheConfigurationTheServiceReturned(t *testing.T) {
	spec := repositorySpec()
	settings := map[string]interface{}{
		"scope":  []interface{}{map[string]interface{}{"repositoryId": "r1"}, map[string]interface{}{"repositoryId": ""}, "not an object"},
		"limit":  float64(9),
		"names":  []interface{}{"a", "b"},
		"label":  "y",
		"strict": true,
		"depth":  nil,
	}
	values, diags := spec.Flatten(context.Background(), policybase.Values{}, apiConfiguration(settings), testProject)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, "7", values.String("id").ValueString())
	assert.EqualValues(t, 3, values.Int64("revision").ValueInt64())
	assert.Equal(t, "Ada", values.String("created_by").ValueString())
	assert.Equal(t, "2026-12-04T09:30:00.123456789Z", values.String("created_date").ValueString())
	assert.True(t, values.Bool("enabled").ValueBool())
	assert.False(t, values.Bool("blocking").ValueBool())
	assert.False(t, values.Bool("is_enterprise_managed").ValueBool(), "an absent flag reads false")
	assert.Equal(t, int64(9), values["limit"].(types.Int64).ValueInt64())
	assert.Equal(t, "y", values.String("label").ValueString())
	assert.True(t, values.Bool("strict").ValueBool())
	assert.True(t, values["depth"].IsNull(), "a nullable field the service holds as null is null")
	ids := values.List("repository_ids")
	require.Len(t, ids.Elements(), 1, "empty ids and entries that are not objects are dropped")
	assert.Equal(t, "r1", ids.Elements()[0].(types.String).ValueString())
}

func TestFlattenDoesNotChangeItsPriorValues(t *testing.T) {
	prior := repositoryPlan()
	_, diags := repositorySpec().Flatten(context.Background(), prior, apiConfiguration(map[string]interface{}{"limit": float64(1)}), testProject)
	require.False(t, diags.HasError(), "%v", diags)
	assert.True(t, prior.String("id").IsUnknown(), "the prior values are copied, not written to")
}

func TestFlattenKnownRepositoryIDsAreNeverNull(t *testing.T) {
	values, diags := repositorySpec().Flatten(context.Background(), policybase.Values{}, apiConfiguration(map[string]interface{}{"limit": float64(1)}), testProject)
	require.False(t, diags.HasError(), "%v", diags)
	assert.False(t, values.List("repository_ids").IsNull())
	assert.Empty(t, values.List("repository_ids").Elements())
}

func TestFlattenRefusals(t *testing.T) {
	spec := repositorySpec()
	ctx := context.Background()

	_, diags := spec.Flatten(ctx, nil, nil, testProject)
	assert.True(t, diags.HasError(), "no configuration")
	noID := apiConfiguration(nil)
	noID.Id = nil
	_, diags = spec.Flatten(ctx, nil, noID, testProject)
	assert.True(t, diags.HasError(), "no id")

	t.Run("another policy type is accepted unless the spec refuses it", func(t *testing.T) {
		other := apiConfiguration(map[string]interface{}{"limit": float64(1)})
		otherType := uuid.MustParse("33333333-3333-3333-3333-333333333333")
		other.Type = &policy.PolicyTypeRef{Id: &otherType}
		_, diags := spec.Flatten(ctx, nil, other, testProject)
		assert.False(t, diags.HasError())

		strict := spec
		var gotID int
		var gotType *uuid.UUID
		strict.RefuseOtherType = func(id int, got *uuid.UUID) (string, string) {
			gotID, gotType = id, got
			return "Unexpected type", "detail"
		}
		_, diags = strict.Flatten(ctx, nil, other, testProject)
		require.True(t, diags.HasError())
		assert.Equal(t, "Unexpected type", diags.Errors()[0].Summary())
		assert.Equal(t, 7, gotID)
		assert.Equal(t, otherType, *gotType)

		untyped := apiConfiguration(nil)
		untyped.Type = nil
		_, diags = strict.Flatten(ctx, nil, untyped, testProject)
		assert.True(t, diags.HasError())
		assert.Nil(t, gotType)
	})

	t.Run("a settings object that does not fit the wire shape", func(t *testing.T) {
		type wire struct {
			Limit int `json:"limit"`
		}
		typed := spec
		typed.Wire = func() any { return &wire{} }
		_, diags := typed.Flatten(ctx, nil, apiConfiguration(map[string]interface{}{"limit": "many"}), testProject)
		assert.True(t, diags.HasError())
		_, diags = typed.Flatten(ctx, nil, apiConfiguration(map[string]interface{}{"limit": float64(2)}), testProject)
		assert.False(t, diags.HasError(), "%v", diags)
	})

	t.Run("a nullable field of the wrong type is refused, not coerced", func(t *testing.T) {
		for name, settings := range map[string]map[string]interface{}{
			"bool":       {"strict": "yes"},
			"int":        {"depth": "deep"},
			"fractional": {"depth": 1.5},
		} {
			t.Run(name, func(t *testing.T) {
				_, diags := spec.Flatten(ctx, nil, apiConfiguration(settings), testProject)
				assert.True(t, diags.HasError())
			})
		}
	})

	t.Run("created_date takes the spec's layout", func(t *testing.T) {
		seconds := spec
		seconds.CreatedDateLayout = time.RFC3339
		values, diags := seconds.Flatten(ctx, nil, apiConfiguration(map[string]interface{}{"limit": float64(1)}), testProject)
		require.False(t, diags.HasError(), "%v", diags)
		assert.Equal(t, "2026-12-04T09:30:00Z", values.String("created_date").ValueString())
	})
}

func TestSettingsBlockLayout(t *testing.T) {
	spec := branchSpec()
	ctx := context.Background()
	scope := types.ListValueMust(types.ObjectType{AttrTypes: policybase.ScopeAttrTypes()}, []attr.Value{
		types.ObjectValueMust(policybase.ScopeAttrTypes(), map[string]attr.Value{
			"repository_id":  types.StringValue(""),
			"repository_ref": types.StringValue("refs/heads/main"),
			"match_type":     types.StringValue("Exact"),
		}),
	})
	settingsType := types.ObjectType{AttrTypes: map[string]attr.Type{
		"limit": types.Int64Type, "names": types.ListType{ElemType: types.StringType}, "label": types.StringType,
		"strict": types.BoolType, "depth": types.Int64Type, "scope": scope.Type(ctx),
	}}
	settings := func(scope types.List, count int) types.List {
		obj := types.ObjectValueMust(settingsType.AttrTypes, map[string]attr.Value{
			"limit": types.Int64Value(4), "names": types.ListValueMust(types.StringType, nil), "label": types.StringValue("x"),
			"strict": types.BoolNull(), "depth": types.Int64Null(), "scope": scope,
		})
		elems := make([]attr.Value, count)
		for i := range elems {
			elems[i] = obj
		}
		return types.ListValueMust(settingsType, elems)
	}
	plan := func(list types.List) policybase.Values {
		return policybase.Values{
			"id": types.StringUnknown(), "project_id": types.StringValue(testProject),
			"enabled": types.BoolValue(true), "blocking": types.BoolValue(false),
			"is_enterprise_managed": types.BoolUnknown(), "settings": list,
		}
	}

	t.Run("the scope is written as the service's match entries", func(t *testing.T) {
		pc, _, diags := spec.Expand(ctx, plan(settings(scope, 1)))
		require.False(t, diags.HasError(), "%v", diags)
		got := pc.Settings.(map[string]any)
		assert.Equal(t, []map[string]interface{}{{"repositoryId": nil, "refName": "refs/heads/main", "matchKind": "Exact"}}, got["scope"])
		assert.Equal(t, int64(4), got["limit"])
		assert.False(t, *pc.IsBlocking)
	})

	t.Run("exactly one settings block", func(t *testing.T) {
		for _, count := range []int{0, 2} {
			_, _, diags := spec.Expand(ctx, plan(settings(scope, count)))
			require.True(t, diags.HasError(), "%d blocks", count)
		}
		_, _, diags := spec.Expand(ctx, plan(types.ListNull(settingsType)))
		assert.True(t, diags.HasError(), "an omitted block")
	})

	t.Run("the layout chooses the diagnostic for the count", func(t *testing.T) {
		_, _, diags := spec.Expand(ctx, plan(settings(scope, 0)))
		require.True(t, diags.HasError())
		withPath, ok := diags.Errors()[0].(diag.DiagnosticWithPath)
		require.True(t, ok, "by default the error is on the settings attribute")
		assert.Equal(t, path.Root("settings"), withPath.Path())

		named := spec
		named.Layout = policybase.SettingsBlock{CountError: func(count int) diag.Diagnostic {
			return diag.NewErrorDiagnostic("Invalid settings", "custom")
		}}
		_, _, diags = named.Expand(ctx, plan(settings(scope, 0)))
		require.True(t, diags.HasError())
		_, ok = diags.Errors()[0].(diag.DiagnosticWithPath)
		assert.False(t, ok)
		assert.Equal(t, "custom", diags.Errors()[0].Detail())
	})

	t.Run("DefaultBranch takes no repository or ref", func(t *testing.T) {
		bad := types.ListValueMust(types.ObjectType{AttrTypes: policybase.ScopeAttrTypes()}, []attr.Value{
			types.ObjectValueMust(policybase.ScopeAttrTypes(), map[string]attr.Value{
				"repository_id": types.StringValue("r"), "repository_ref": types.StringValue(""), "match_type": types.StringValue("DefaultBranch"),
			}),
		})
		_, _, diags := spec.Expand(ctx, plan(settings(bad, 1)))
		assert.True(t, diags.HasError())
	})

	t.Run("flatten wraps the fields and the scope in one settings entry", func(t *testing.T) {
		values, diags := spec.Flatten(ctx, plan(types.ListNull(settingsType)), apiConfiguration(map[string]interface{}{
			"limit": float64(8), "scope": []interface{}{map[string]interface{}{"repositoryId": "r", "refName": "refs/heads/x", "matchKind": "Prefix"}},
		}), testProject)
		require.False(t, diags.HasError(), "%v", diags)
		list := values.List("settings")
		require.Len(t, list.Elements(), 1)
		entry := list.Elements()[0].(types.Object).Attributes()
		assert.Equal(t, int64(8), entry["limit"].(types.Int64).ValueInt64())
		scopes := entry["scope"].(types.List).Elements()
		require.Len(t, scopes, 1)
		assert.Equal(t, "Prefix", scopes[0].(types.Object).Attributes()["match_type"].(types.String).ValueString())
	})
}

func TestSchemas(t *testing.T) {
	t.Run("a repository policy has its fields next to repository_ids; a branch policy in one settings block", func(t *testing.T) {
		repo := repositorySpec().ResourceSchema()
		for _, name := range []string{"id", "project_id", "enabled", "blocking", "is_enterprise_managed", "revision", "created_by", "created_date", "repository_ids", "limit", "names"} {
			assert.Contains(t, repo.Attributes, name)
		}
		assert.Empty(t, repo.Blocks)

		branch := branchSpec().ResourceSchema()
		assert.NotContains(t, branch.Attributes, "limit")
		block, ok := branch.Blocks["settings"].(rschema.ListNestedBlock)
		require.True(t, ok)
		assert.Contains(t, block.NestedObject.Attributes, "limit")
		assert.Contains(t, block.NestedObject.Blocks, "scope")
	})

	t.Run("the data source has the same attributes, computed, behind an id and a project", func(t *testing.T) {
		for _, spec := range []policybase.Spec{repositorySpec(), branchSpec()} {
			res := spec.ResourceSchema()
			ds := spec.DataSchema()
			for name := range res.Attributes {
				assert.Contains(t, ds.Attributes, name)
			}
			assert.True(t, ds.Attributes["id"].IsRequired())
			assert.True(t, ds.Attributes["project_id"].IsRequired())
			assert.True(t, ds.Attributes["blocking"].IsComputed())
		}
	})

	t.Run("CommonOverrides replaces a common attribute", func(t *testing.T) {
		spec := repositorySpec()
		spec.CommonOverrides = map[string]rschema.Attribute{"revision": rschema.Int64Attribute{Computed: true, Description: "mine"}}
		assert.Equal(t, "mine", spec.ResourceSchema().Attributes["revision"].GetDescription())
	})
}

func plan(t *testing.T, spec policybase.Spec, values policybase.Values) tfsdk.Plan {
	t.Helper()
	sch := spec.ResourceSchema()
	st := tfsdk.State{Schema: sch}
	obj := types.ObjectValueMust(sch.Type().(types.ObjectType).AttrTypes, values)
	require.False(t, st.Set(context.Background(), obj).HasError())
	return tfsdk.Plan{Schema: sch, Raw: st.Raw}
}

func TestResourceCreateBuildsStateFromTheWriteResponse(t *testing.T) {
	spec := repositorySpec()
	c := newMockedClient(t)
	r := policytest.NewResource(spec, c.agg)

	c.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(
		apiConfiguration(map[string]interface{}{"limit": float64(5), "names": []interface{}{"a"}, "label": "x"}), nil,
	)
	// No GetPolicyConfiguration: a read straight after the write can serve the old object.

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: spec.ResourceSchema()}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan(t, spec, repositoryPlan())}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var id types.String
	require.False(t, resp.State.GetAttribute(context.Background(), pathRoot("id"), &id).HasError())
	assert.Equal(t, "7", id.ValueString())
}

func TestResourceCreateReportsAServiceError(t *testing.T) {
	spec := repositorySpec()
	c := newMockedClient(t)
	r := policytest.NewResource(spec, c.agg)
	c.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: spec.ResourceSchema()}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan(t, spec, repositoryPlan())}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error creating test policy", resp.Diagnostics.Errors()[0].Summary())
}

func TestResourceDelete(t *testing.T) {
	gone := func() error {
		code := http.StatusNotFound
		return azuredevops.WrappedError{StatusCode: &code}
	}
	prior := repositoryPlan().With("id", types.StringValue("7"))

	run := func(t *testing.T, spec policybase.Spec, err error) *resource.DeleteResponse {
		t.Helper()
		c := newMockedClient(t)
		r := policytest.NewResource(spec, c.agg)
		c.mock.EXPECT().DeletePolicyConfiguration(gomock.Any(), gomock.Any()).Return(err)
		st := tfsdk.State{Schema: spec.ResourceSchema(), Raw: plan(t, spec, prior).Raw}
		resp := &resource.DeleteResponse{State: st}
		r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
		return resp
	}

	spec := repositorySpec()
	assert.False(t, run(t, spec, nil).Diagnostics.HasError())
	assert.True(t, run(t, spec, gone()).Diagnostics.HasError(), "by default a 404 on delete is an error")
	assert.True(t, run(t, spec, errors.New("boom")).Diagnostics.HasError())

	tolerant := spec
	tolerant.DeleteToleratesGone = true
	assert.False(t, run(t, tolerant, gone()).Diagnostics.HasError(), "a configuration already gone is deleted")
	assert.True(t, run(t, tolerant, errors.New("boom")).Diagnostics.HasError(), "any other error still surfaces")
}

func TestResourceReadRemovesWhatIsGone(t *testing.T) {
	spec := repositorySpec()
	prior := repositoryPlan().With("id", types.StringValue("7"))
	read := func(t *testing.T, pc *policy.PolicyConfiguration, err error) *resource.ReadResponse {
		t.Helper()
		c := newMockedClient(t)
		r := policytest.NewResource(spec, c.agg)
		c.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, err)
		st := tfsdk.State{Schema: spec.ResourceSchema(), Raw: plan(t, spec, prior).Raw}
		resp := &resource.ReadResponse{State: st}
		r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
		return resp
	}

	code := http.StatusNotFound
	resp := read(t, nil, azuredevops.WrappedError{StatusCode: &code})
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a 404 removes the resource from state")

	deleted := apiConfiguration(map[string]interface{}{"limit": float64(5)})
	deleted.IsDeleted = boolPtr(true)
	resp = read(t, deleted, nil)
	assert.False(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull(), "a soft-deleted configuration is gone")

	resp = read(t, nil, errors.New("boom"))
	assert.True(t, resp.Diagnostics.HasError(), "any other error is returned")
	assert.False(t, resp.State.Raw.IsNull())
}

func TestResourceImportState(t *testing.T) {
	spec := repositorySpec()
	r := policytest.NewResource(spec, nil).(resource.ResourceWithImportState)
	for id, ok := range map[string]bool{
		testProject + "/41": true,
		"41":                false,
		testProject + "/x":  false,
		"":                  false,
	} {
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: spec.ResourceSchema(), Raw: plan(t, spec, repositoryPlan()).Raw}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
		assert.Equal(t, !ok, resp.Diagnostics.HasError(), id)
	}
}

func TestMetadataFollowsTheProviderTypeName(t *testing.T) {
	var rmeta resource.MetadataResponse
	policybase.NewResource(repositorySpec()).Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &rmeta)
	assert.Equal(t, "betterado_test_policy", rmeta.TypeName)
	var dmeta datasource.MetadataResponse
	policybase.NewDataSource(repositorySpec()).Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &dmeta)
	assert.Equal(t, "betterado_test_policy", dmeta.TypeName)
}

func TestDataSourceRead(t *testing.T) {
	ctx := context.Background()
	read := func(t *testing.T, spec policybase.Spec, id string, pc *policy.PolicyConfiguration, err error) *datasource.ReadResponse {
		t.Helper()
		c := newMockedClient(t)
		d := policytest.NewDataSource(spec, c.agg)
		var sresp datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &sresp)
		attrTypes := sresp.Schema.Type().(types.ObjectType).AttrTypes
		values := map[string]attr.Value{}
		for name, typ := range attrTypes {
			switch typ {
			case types.StringType:
				values[name] = types.StringNull()
			case types.BoolType:
				values[name] = types.BoolNull()
			case types.Int64Type:
				values[name] = types.Int64Null()
			default:
				values[name] = types.ListNull(typ.(types.ListType).ElemType)
			}
		}
		values["id"] = types.StringValue(id)
		values["project_id"] = types.StringValue(testProject)
		st := tfsdk.State{Schema: sresp.Schema}
		require.False(t, st.Set(ctx, types.ObjectValueMust(attrTypes, values)).HasError())
		if id != "bad" && id != "0" {
			c.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, err)
		}
		resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sresp.Schema}}
		d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: st.Raw}}, resp)
		return resp
	}

	good := apiConfiguration(map[string]interface{}{"limit": float64(5)})
	other := apiConfiguration(nil)
	otherType := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	other.Type = &policy.PolicyTypeRef{Id: &otherType}
	deleted := apiConfiguration(nil)
	deleted.IsDeleted = boolPtr(true)
	code := http.StatusNotFound
	notFound := azuredevops.WrappedError{StatusCode: &code}

	spec := repositorySpec()
	spec.Noun = "test"
	assert.False(t, read(t, spec, "7", good, nil).Diagnostics.HasError())
	assert.True(t, read(t, spec, "bad", nil, nil).Diagnostics.HasError(), "an id that is not an integer")
	assert.True(t, read(t, spec, "7", nil, notFound).Diagnostics.HasError(), "not found")
	assert.True(t, read(t, spec, "7", deleted, nil).Diagnostics.HasError(), "a soft-deleted configuration is not found")
	assert.True(t, read(t, spec, "7", nil, errors.New("boom")).Diagnostics.HasError())
	wrong := read(t, spec, "7", other, nil)
	require.True(t, wrong.Diagnostics.HasError())
	assert.Equal(t, "Wrong policy type", wrong.Diagnostics.Errors()[0].Summary())

	strict := spec
	strict.DataRequiresPositiveID = true
	strict.RefuseOtherType = func(int, *uuid.UUID) (string, string) { return "Unexpected policy type", "detail" }
	assert.True(t, read(t, strict, "0", nil, nil).Diagnostics.HasError(), "an id that is not positive")
	assert.False(t, read(t, strict, "7", deleted, nil).Diagnostics.HasError(), "a soft-deleted configuration is read as it is")
	refused := read(t, strict, "7", other, nil)
	require.True(t, refused.Diagnostics.HasError())
	assert.Equal(t, "Unexpected policy type", refused.Diagnostics.Errors()[0].Summary())
}

func pathRoot(name string) path.Path { return path.Root(name) }
