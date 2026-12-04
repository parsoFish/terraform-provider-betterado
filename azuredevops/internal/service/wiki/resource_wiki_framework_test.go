//go:build all || wiki

package wiki

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var (
	testWikiID    = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	testProjectID = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	testRepoID    = uuid.MustParse("33333333-3333-3333-3333-333333333333")
)

func wikiSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewWikiResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "Schema() diagnostics: %v", resp.Diagnostics)
	return resp.Schema
}

func strList(vals ...string) types.List {
	elems := make([]attr.Value, 0, len(vals))
	for _, v := range vals {
		elems = append(elems, types.StringValue(v))
	}
	return types.ListValueMust(types.StringType, elems)
}

// nullModel is a model with every attribute null.
func nullModel() wikiModel {
	return wikiModel{
		ID: types.StringNull(), Name: types.StringNull(), Type: types.StringNull(),
		ProjectID: types.StringNull(), MappedPath: types.StringNull(), RepositoryID: types.StringNull(),
		Version: types.StringNull(), Versions: types.ListNull(types.StringType),
		RemoteURL: types.StringNull(), URL: types.StringNull(),
		IsDisabled: types.BoolNull(), Properties: types.MapNull(types.StringType),
	}
}

// rawOf encodes a model as the raw terraform value of the wiki schema.
func rawOf(t *testing.T, m wikiModel) tftypes.Value {
	t.Helper()
	s := wikiSchema(t)
	plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, plan.Set(context.Background(), &m).HasError())
	return plan.Raw
}

func nullRaw(t *testing.T) tftypes.Value {
	s := wikiSchema(t)
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

func newResource(t *testing.T) (*WikiResource, *azdosdkmocks.MockWikiClient) {
	t.Helper()
	fast := wikiPollInterval
	wikiPollInterval = time.Millisecond
	t.Cleanup(func() { wikiPollInterval = fast })
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWikiClient(ctrl)
	return &WikiResource{client: &client.AggregatedClient{WikiClient: mock, Ctx: context.Background()}}, mock
}

func codeWikiAPI(name string, versions ...string) *azwiki.WikiV2 {
	wt := azwiki.WikiTypeValues.CodeWiki
	vs := versionDescriptors(versions)
	return &azwiki.WikiV2{
		Id: &testWikiID, Name: converter.String(name), Type: &wt,
		ProjectId: &testProjectID, RepositoryId: &testRepoID,
		MappedPath: converter.String("/"), Versions: &vs,
		IsDisabled: converter.Bool(false),
		Properties: &map[string]string{"repoName": "r"},
	}
}

func codeWikiPlan(name string, versions types.List, version types.String) wikiModel {
	m := nullModel()
	m.Name = types.StringValue(name)
	m.Type = types.StringValue("codeWiki")
	m.ProjectID = types.StringValue(testProjectID.String())
	m.RepositoryID = types.StringValue(testRepoID.String())
	m.MappedPath = types.StringValue("/")
	m.Version = version
	m.Versions = versions
	return m
}

func notFound() error {
	return azuredevops.WrappedError{StatusCode: converter.Int(404), Message: converter.String("not found")}
}

// ── schema ────────────────────────────────────────────────────────────────────

func TestWikiResource_Schema_NewAttributes(t *testing.T) {
	s := wikiSchema(t)
	for _, name := range []string{"is_disabled", "properties", "versions"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, "attribute %q must exist", name)
		assert.True(t, a.IsComputed(), "%q must be Computed", name)
	}
	assert.False(t, s.Attributes["is_disabled"].IsOptional())
	assert.False(t, s.Attributes["properties"].IsOptional())
	assert.True(t, s.Attributes["versions"].IsOptional())
}

// requiresReplace runs an attribute's string plan modifiers for a state to plan change.
func requiresReplace(t *testing.T, attrName string, state, plan, config types.String) bool {
	t.Helper()
	a, ok := wikiSchema(t).Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok)
	req := planmodifier.StringRequest{
		Path:        path.Root(attrName),
		StateValue:  state,
		PlanValue:   plan,
		ConfigValue: config,
		State:       tfsdk.State{Raw: rawOf(t, nullModel())},
		Plan:        tfsdk.Plan{Raw: rawOf(t, nullModel())},
	}
	resp := &planmodifier.StringResponse{PlanValue: plan}
	for _, m := range a.PlanModifiers {
		m.PlanModifyString(context.Background(), req, resp)
		req.PlanValue = resp.PlanValue
	}
	return resp.RequiresReplace
}

func TestWikiResource_ForceNewAttributes(t *testing.T) {
	// wiki-004 mapped_path, wiki-059 repository_id: the API cannot update them.
	for _, name := range []string{"mapped_path", "repository_id"} {
		t.Run(name+"/changed forces replacement", func(t *testing.T) {
			assert.True(t, requiresReplace(t, name, types.StringValue("a"), types.StringValue("b"), types.StringValue("b")))
		})
		t.Run(name+"/unchanged does not", func(t *testing.T) {
			assert.False(t, requiresReplace(t, name, types.StringValue("a"), types.StringValue("a"), types.StringValue("a")))
		})
		t.Run(name+"/unset in config does not", func(t *testing.T) {
			assert.False(t, requiresReplace(t, name, types.StringValue("a"), types.StringUnknown(), types.StringNull()))
		})
	}
	t.Run("project_id unset in config does not", func(t *testing.T) {
		assert.False(t, requiresReplace(t, "project_id", types.StringValue("a"), types.StringUnknown(), types.StringNull()))
	})
	t.Run("project_id changed forces replacement", func(t *testing.T) {
		assert.True(t, requiresReplace(t, "project_id", types.StringValue("a"), types.StringValue("b"), types.StringValue("b")))
	})
}

// ── attribute validators ──────────────────────────────────────────────────────

func runStringValidators(t *testing.T, attrName, value string) bool {
	t.Helper()
	a, ok := wikiSchema(t).Attributes[attrName].(schema.StringAttribute)
	require.True(t, ok)
	req := validator.StringRequest{Path: path.Root(attrName), ConfigValue: types.StringValue(value)}
	resp := &validator.StringResponse{}
	for _, v := range a.Validators {
		v.ValidateString(context.Background(), req, resp)
	}
	return resp.Diagnostics.HasError()
}

func TestWikiResource_UUIDValidators(t *testing.T) {
	for _, attrName := range []string{"project_id", "repository_id"} {
		assert.False(t, runStringValidators(t, attrName, testProjectID.String()), "%s: valid UUID", attrName)
		assert.False(t, runStringValidators(t, attrName, "AAAAAAAA-1111-2222-3333-444444444444"), "%s: upper-case UUID", attrName)
		assert.True(t, runStringValidators(t, attrName, "not-a-uuid"), "%s: free text", attrName)
		assert.True(t, runStringValidators(t, attrName, ""), "%s: empty", attrName)
		assert.True(t, runStringValidators(t, attrName, "1111111111111111111111111111111111"), "%s: no dashes", attrName)
	}
}

func TestWikiResource_NameValidator(t *testing.T) {
	assert.False(t, runStringValidators(t, "name", "My wiki"))
	assert.True(t, runStringValidators(t, "name", ""))
	assert.True(t, runStringValidators(t, "name", "   "))
}

// ── config validators ─────────────────────────────────────────────────────────

func validateConfig(t *testing.T, m wikiModel) (hasError bool, attrs []string) {
	t.Helper()
	s := wikiSchema(t)
	req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: s, Raw: rawOf(t, m)}}
	for _, v := range NewWikiResource().(*WikiResource).ConfigValidators(context.Background()) {
		resp := &resource.ValidateConfigResponse{}
		v.ValidateResource(context.Background(), req, resp)
		for _, d := range resp.Diagnostics.Errors() {
			hasError = true
			attrs = append(attrs, d.Summary())
		}
	}
	return hasError, attrs
}

func TestWikiResource_ConfigValidators(t *testing.T) {
	t.Run("codeWiki with every field is valid", func(t *testing.T) {
		m := codeWikiPlan("w", types.ListNull(types.StringType), types.StringValue("main"))
		has, _ := validateConfig(t, m)
		assert.False(t, has)
	})
	t.Run("codeWiki with versions is valid", func(t *testing.T) {
		m := codeWikiPlan("w", strList("main", "dev"), types.StringNull())
		has, _ := validateConfig(t, m)
		assert.False(t, has)
	})
	t.Run("codeWiki missing repository_id", func(t *testing.T) {
		m := codeWikiPlan("w", types.ListNull(types.StringType), types.StringValue("main"))
		m.RepositoryID = types.StringNull()
		has, summaries := validateConfig(t, m)
		assert.True(t, has)
		assert.Contains(t, summaries, "Missing repository_id")
	})
	t.Run("codeWiki missing mapped_path", func(t *testing.T) {
		m := codeWikiPlan("w", types.ListNull(types.StringType), types.StringValue("main"))
		m.MappedPath = types.StringNull()
		_, summaries := validateConfig(t, m)
		assert.Contains(t, summaries, "Missing mapped_path")
	})
	t.Run("codeWiki missing version", func(t *testing.T) {
		m := codeWikiPlan("w", types.ListNull(types.StringType), types.StringNull())
		_, summaries := validateConfig(t, m)
		assert.Contains(t, summaries, "Missing version")
	})
	t.Run("codeWiki with unknown repository_id is deferred", func(t *testing.T) {
		m := codeWikiPlan("w", types.ListNull(types.StringType), types.StringValue("main"))
		m.RepositoryID = types.StringUnknown()
		has, _ := validateConfig(t, m)
		assert.False(t, has)
	})
	t.Run("projectWiki alone is valid", func(t *testing.T) {
		m := nullModel()
		m.Name = types.StringValue("w")
		m.Type = types.StringValue("projectWiki")
		has, _ := validateConfig(t, m)
		assert.False(t, has)
	})
	t.Run("projectWiki forbids code wiki attributes", func(t *testing.T) {
		m := nullModel()
		m.Name = types.StringValue("w")
		m.Type = types.StringValue("projectWiki")
		m.RepositoryID = types.StringValue(testRepoID.String())
		m.MappedPath = types.StringValue("/")
		m.Version = types.StringValue("main")
		_, summaries := validateConfig(t, m)
		assert.Len(t, summaries, 3)
	})
	t.Run("version and versions conflict", func(t *testing.T) {
		m := codeWikiPlan("w", strList("main"), types.StringValue("main"))
		has, _ := validateConfig(t, m)
		assert.True(t, has)
	})
}

// ── Create ────────────────────────────────────────────────────────────────────

func TestWikiResource_Create_ProjectWikiAlreadyExists_IsNotAdopted(t *testing.T) {
	// wiki-005: the old behaviour adopted and renamed the existing wiki (and a
	// later destroy deleted its repository). The mock has no GetAllWikis or
	// UpdateWiki expectation, so any such call fails the test.
	r, mock := newResource(t)
	mock.EXPECT().CreateWiki(gomock.Any(), gomock.Any()).
		Return(nil, errors.New("TF400898: A wiki named x already exists")).Times(1)

	m := nullModel()
	m.Name = types.StringValue("x")
	m.Type = types.StringValue("projectWiki")
	m.ProjectID = types.StringValue(testProjectID.String())

	s := wikiSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: nullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: rawOf(t, m)}}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Project wiki already exists", resp.Diagnostics.Errors()[0].Summary())
	assert.True(t, resp.State.Raw.IsNull(), "nothing may be written to state")
}

func TestWikiResource_Create_CodeWiki_SingleVersion(t *testing.T) {
	r, mock := newResource(t)
	var got *azwiki.WikiCreateParametersV2
	mock.EXPECT().CreateWiki(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a azwiki.CreateWikiArgs) (*azwiki.WikiV2, error) {
			got = a.WikiCreateParams
			return codeWikiAPI("w", "main"), nil
		},
	).Times(1)

	m := codeWikiPlan("w", types.ListUnknown(types.StringType), types.StringValue("main"))
	m.ID = types.StringUnknown()
	s := wikiSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: nullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: rawOf(t, m)}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, got.Version)
	assert.Equal(t, "main", *got.Version.Version)

	var state wikiModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, testWikiID.String(), state.ID.ValueString())
	assert.False(t, state.IsDisabled.ValueBool())
	assert.Equal(t, "r", state.Properties.Elements()["repoName"].(types.String).ValueString())
	assert.Equal(t, []attr.Value{types.StringValue("main")}, state.Versions.Elements())
}

func TestWikiResource_Create_CodeWiki_MultipleVersionsPublishedByUpdate(t *testing.T) {
	// wiki-003: create takes one version, so the rest go out by update.
	r, mock := newResource(t)
	mock.EXPECT().CreateWiki(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a azwiki.CreateWikiArgs) (*azwiki.WikiV2, error) {
			assert.Equal(t, "main", *a.WikiCreateParams.Version.Version)
			return codeWikiAPI("w", "main"), nil
		},
	).Times(1)
	mock.EXPECT().UpdateWiki(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a azwiki.UpdateWikiArgs) (*azwiki.WikiV2, error) {
			assert.Nil(t, a.UpdateParameters.Name)
			assert.Equal(t, []string{"main", "dev"}, versionNames(a.UpdateParameters.Versions))
			return codeWikiAPI("w", "main", "dev"), nil
		},
	).Times(1)
	mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("w", "main", "dev"), nil).MinTimes(2)

	m := codeWikiPlan("w", strList("main", "dev"), types.StringUnknown())
	m.ID = types.StringUnknown()
	s := wikiSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: nullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: rawOf(t, m)}}, resp)

	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var state wikiModel
	require.False(t, resp.State.Get(context.Background(), &state).HasError())
	assert.Equal(t, "main", state.Version.ValueString())
	assert.Len(t, state.Versions.Elements(), 2)
}

func TestWikiResource_Create_VersionsUpdateFailure_KeepsCreatedWikiInState(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().CreateWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("w", "main"), nil)
	mock.EXPECT().UpdateWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))

	m := codeWikiPlan("w", strList("main", "dev"), types.StringUnknown())
	m.ID = types.StringUnknown()
	s := wikiSchema(t)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: nullRaw(t)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: rawOf(t, m)}}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull(), "the created wiki must be recorded so it is not leaked")
}

// ── Read ──────────────────────────────────────────────────────────────────────

func stateWith(t *testing.T, m wikiModel) tfsdk.State {
	return tfsdk.State{Schema: wikiSchema(t), Raw: rawOf(t, m)}
}

func TestWikiResource_Read(t *testing.T) {
	m := nullModel()
	m.ID = types.StringValue(testWikiID.String())

	t.Run("populates is_disabled, properties and versions", func(t *testing.T) {
		r, mock := newResource(t)
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("w", "main", "dev"), nil)
		resp := &resource.ReadResponse{State: stateWith(t, m)}
		r.Read(context.Background(), resource.ReadRequest{State: stateWith(t, m)}, resp)
		require.False(t, resp.Diagnostics.HasError())
		var got wikiModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.False(t, got.IsDisabled.ValueBool())
		assert.Len(t, got.Properties.Elements(), 1)
		assert.Len(t, got.Versions.Elements(), 2)
		assert.Equal(t, "main", got.Version.ValueString())
	})
	t.Run("404 removes the resource", func(t *testing.T) {
		r, mock := newResource(t)
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, notFound())
		resp := &resource.ReadResponse{State: stateWith(t, m)}
		r.Read(context.Background(), resource.ReadRequest{State: stateWith(t, m)}, resp)
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("other errors are returned, not treated as gone", func(t *testing.T) {
		r, mock := newResource(t)
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("503 unavailable"))
		resp := &resource.ReadResponse{State: stateWith(t, m)}
		r.Read(context.Background(), resource.ReadRequest{State: stateWith(t, m)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("disabled wiki is removed", func(t *testing.T) {
		r, mock := newResource(t)
		w := codeWikiAPI("w", "main")
		w.IsDisabled = converter.Bool(true)
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(w, nil)
		resp := &resource.ReadResponse{State: stateWith(t, m)}
		r.Read(context.Background(), resource.ReadRequest{State: stateWith(t, m)}, resp)
		assert.True(t, resp.State.Raw.IsNull())
	})
}

// ── Update ────────────────────────────────────────────────────────────────────

func runUpdate(t *testing.T, r *WikiResource, state, plan wikiModel) *resource.UpdateResponse {
	s := wikiSchema(t)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: rawOf(t, state)}}
	r.Update(context.Background(), resource.UpdateRequest{
		State: tfsdk.State{Schema: s, Raw: rawOf(t, state)},
		Plan:  tfsdk.Plan{Schema: s, Raw: rawOf(t, plan)},
	}, resp)
	return resp
}

func existingState(versions ...string) wikiModel {
	m := codeWikiPlan("w", strList(versions...), types.StringValue(versions[0]))
	m.ID = types.StringValue(testWikiID.String())
	m.RemoteURL = types.StringValue("")
	m.URL = types.StringValue("")
	m.IsDisabled = types.BoolValue(false)
	m.Properties = types.MapValueMust(types.StringType, map[string]attr.Value{})
	return m
}

func TestWikiResource_Update_SendsVersions(t *testing.T) {
	// wiki-060: a changed version was dropped by Update.
	r, mock := newResource(t)
	state := existingState("main")
	plan := existingState("dev")
	mock.EXPECT().UpdateWiki(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a azwiki.UpdateWikiArgs) (*azwiki.WikiV2, error) {
			assert.Nil(t, a.UpdateParameters.Name, "name unchanged must not be sent")
			assert.Equal(t, []string{"dev"}, versionNames(a.UpdateParameters.Versions))
			return codeWikiAPI("w", "dev"), nil
		},
	).Times(1)
	mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("w", "dev"), nil).MinTimes(2)

	resp := runUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got wikiModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "dev", got.Version.ValueString())
}

func TestWikiResource_Update_RenameOnly(t *testing.T) {
	r, mock := newResource(t)
	state := existingState("main")
	plan := existingState("main")
	plan.Name = types.StringValue("renamed")
	mock.EXPECT().UpdateWiki(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a azwiki.UpdateWikiArgs) (*azwiki.WikiV2, error) {
			assert.Equal(t, "renamed", *a.UpdateParameters.Name)
			assert.Nil(t, a.UpdateParameters.Versions, "versions unchanged must not be sent")
			return codeWikiAPI("renamed", "main"), nil
		},
	).Times(1)
	mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("renamed", "main"), nil).MinTimes(2)

	resp := runUpdate(t, r, state, plan)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func TestWikiResource_Update_Error(t *testing.T) {
	r, mock := newResource(t)
	state := existingState("main")
	plan := existingState("dev")
	mock.EXPECT().UpdateWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := runUpdate(t, r, state, plan)
	assert.True(t, resp.Diagnostics.HasError())
}

// ── ModifyPlan ────────────────────────────────────────────────────────────────

func runModifyPlan(t *testing.T, config, state, plan wikiModel) (wikiModel, bool) {
	t.Helper()
	s := wikiSchema(t)
	r := NewWikiResource().(*WikiResource)
	resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: s, Raw: rawOf(t, plan)}}
	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: s, Raw: rawOf(t, config)},
		State:  tfsdk.State{Schema: s, Raw: rawOf(t, state)},
		Plan:   tfsdk.Plan{Schema: s, Raw: rawOf(t, plan)},
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var out wikiModel
	require.False(t, resp.Plan.Get(context.Background(), &out).HasError())
	return out, true
}

func TestWikiResource_ModifyPlan_VersionChangeReplacesList(t *testing.T) {
	state := existingState("main", "dev")
	config := codeWikiPlan("w", types.ListNull(types.StringType), types.StringValue("release"))
	plan := existingState("main", "dev") // computed values carried from state
	plan.Version = types.StringValue("release")

	out, _ := runModifyPlan(t, config, state, plan)
	assert.Equal(t, "release", out.Version.ValueString())
	assert.Equal(t, []attr.Value{types.StringValue("release")}, out.Versions.Elements())
}

func TestWikiResource_ModifyPlan_UnchangedVersionKeepsServerList(t *testing.T) {
	state := existingState("main", "dev")
	config := codeWikiPlan("w", types.ListNull(types.StringType), types.StringValue("main"))
	plan := existingState("main", "dev")

	out, _ := runModifyPlan(t, config, state, plan)
	assert.Len(t, out.Versions.Elements(), 2)
}

func TestWikiResource_ModifyPlan_VersionsDriveVersion(t *testing.T) {
	state := existingState("main")
	config := codeWikiPlan("w", strList("dev", "main"), types.StringNull())
	plan := existingState("main")
	plan.Versions = strList("dev", "main")

	out, _ := runModifyPlan(t, config, state, plan)
	assert.Equal(t, "dev", out.Version.ValueString())
}

func TestWikiResource_ModifyPlan_SkipsCreate(t *testing.T) {
	s := wikiSchema(t)
	r := NewWikiResource().(*WikiResource)
	plan := codeWikiPlan("w", types.ListUnknown(types.StringType), types.StringUnknown())
	resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Schema: s, Raw: rawOf(t, plan)}}
	r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: s, Raw: rawOf(t, plan)},
		State:  tfsdk.State{Schema: s, Raw: nullRaw(t)},
		Plan:   tfsdk.Plan{Schema: s, Raw: rawOf(t, plan)},
	}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

// ── Import ────────────────────────────────────────────────────────────────────

func runImport(t *testing.T, r *WikiResource, id string) *resource.ImportStateResponse {
	s := wikiSchema(t)
	resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: nullRaw(t)}}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
	return resp
}

func TestWikiResource_ImportState(t *testing.T) {
	t.Run("by wiki id", func(t *testing.T) {
		r, _ := newResource(t)
		resp := runImport(t, r, testWikiID.String())
		require.False(t, resp.Diagnostics.HasError())
		var id types.String
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
		assert.Equal(t, testWikiID.String(), id.ValueString())
	})
	t.Run("by project and name", func(t *testing.T) {
		r, mock := newResource(t)
		mock.EXPECT().GetWiki(gomock.Any(), azwiki.GetWikiArgs{
			Project: converter.String("my project"), WikiIdentifier: converter.String("my wiki"),
		}).Return(codeWikiAPI("my wiki", "main"), nil)
		resp := runImport(t, r, "my project/my wiki")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var id types.String
		require.False(t, resp.State.GetAttribute(context.Background(), path.Root("id"), &id).HasError())
		assert.Equal(t, testWikiID.String(), id.ValueString())
	})
	t.Run("unknown wiki", func(t *testing.T) {
		r, mock := newResource(t)
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, notFound())
		resp := runImport(t, r, "p/missing")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Wiki not found", resp.Diagnostics.Errors()[0].Summary())
	})
	t.Run("API error is returned", func(t *testing.T) {
		r, mock := newResource(t)
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
		assert.True(t, runImport(t, r, "p/w").Diagnostics.HasError())
	})
	for _, bad := range []string{"", "not-a-uuid", "/name", "project/", "a/b/c"} {
		t.Run("rejects "+bad, func(t *testing.T) {
			r, _ := newResource(t)
			resp := runImport(t, r, bad)
			require.True(t, resp.Diagnostics.HasError())
			assert.Equal(t, "Invalid import ID", resp.Diagnostics.Errors()[0].Summary())
		})
	}
}

// ── Delete ────────────────────────────────────────────────────────────────────

func TestWikiResource_Delete_CodeWiki(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().DeleteWiki(gomock.Any(), gomock.Any()).Return(nil, nil)
	m := existingState("main")
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: stateWith(t, m)}, resp)
	assert.False(t, resp.Diagnostics.HasError())
}

func TestWikiResource_Delete_NotFoundIsFine_OtherErrorsAreNot(t *testing.T) {
	m := existingState("main")
	r, mock := newResource(t)
	mock.EXPECT().DeleteWiki(gomock.Any(), gomock.Any()).Return(nil, notFound())
	resp := &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: stateWith(t, m)}, resp)
	assert.False(t, resp.Diagnostics.HasError())

	r, mock = newResource(t)
	mock.EXPECT().DeleteWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("403"))
	resp = &resource.DeleteResponse{}
	r.Delete(context.Background(), resource.DeleteRequest{State: stateWith(t, m)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

// ── flatten ───────────────────────────────────────────────────────────────────

func TestFlattenWiki_DefaultsAreKnown(t *testing.T) {
	m := nullModel()
	flattenWiki(&azwiki.WikiV2{Id: &testWikiID}, &m)
	assert.False(t, m.IsDisabled.IsNull())
	assert.False(t, m.IsDisabled.ValueBool())
	assert.False(t, m.Properties.IsNull())
	assert.Empty(t, m.Properties.Elements())
	assert.False(t, m.Versions.IsNull())
	assert.Empty(t, m.Versions.Elements())
	assert.Equal(t, "", m.Version.ValueString())
}

func TestFlattenWiki_VersionsKeepServerOrder(t *testing.T) {
	m := nullModel()
	flattenWiki(codeWikiAPI("w", "b", "a", "c"), &m)
	assert.Equal(t, "b", m.Version.ValueString())
	assert.Equal(t, []attr.Value{types.StringValue("b"), types.StringValue("a"), types.StringValue("c")}, m.Versions.Elements())
}

func TestVersionDescriptorsRoundTrip(t *testing.T) {
	ds := versionDescriptors([]string{"a", "b"})
	assert.Equal(t, []string{"a", "b"}, versionNames(&ds))
	assert.Nil(t, versionNames(nil))
	empty := []git.GitVersionDescriptor{{}}
	assert.Empty(t, versionNames(&empty))
}

// ── awaitWiki ─────────────────────────────────────────────────────────────────

func TestAwaitWiki_WaitsForTwoConsecutiveMatches(t *testing.T) {
	r, mock := newResource(t)
	gomock.InOrder(
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("old", "main"), nil),
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("new", "main"), nil),
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("old", "main"), nil), // replica flip-flop
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("new", "main"), nil),
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("new", "main"), nil),
	)
	got, err := r.awaitWiki(context.Background(), testWikiID.String(), "", wikiWant{name: "new"})
	require.NoError(t, err)
	assert.Equal(t, "new", *got.Name)
}

func TestAwaitWiki_ChecksVersionsInOrder(t *testing.T) {
	r, mock := newResource(t)
	gomock.InOrder(
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("w", "main", "dev"), nil),
		mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("w", "dev"), nil).Times(2),
	)
	got, err := r.awaitWiki(context.Background(), testWikiID.String(), "", wikiWant{versions: []string{"dev"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"dev"}, versionNames(got.Versions))
}

func TestAwaitWiki_TimeoutReturnsLastRead(t *testing.T) {
	r, mock := newResource(t)
	slow := wikiPollTimeout
	wikiPollTimeout = 20 * time.Millisecond
	t.Cleanup(func() { wikiPollTimeout = slow })
	mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(codeWikiAPI("old", "main"), nil).MinTimes(1)
	got, err := r.awaitWiki(context.Background(), testWikiID.String(), "", wikiWant{name: "new"})
	require.NoError(t, err)
	assert.Equal(t, "old", *got.Name)
}

func TestAwaitWiki_ReadErrorIsReturned(t *testing.T) {
	r, mock := newResource(t)
	mock.EXPECT().GetWiki(gomock.Any(), gomock.Any()).Return(nil, errors.New("503"))
	_, err := r.awaitWiki(context.Background(), testWikiID.String(), "", wikiWant{name: "new"})
	assert.Error(t, err)
}
