//go:build all || git

package git

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	testRepoUUID    = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	testParentUUID  = uuid.MustParse("22222222-2222-2222-2222-222222222222")
	testProjectUUID = uuid.MustParse("33333333-3333-3333-3333-333333333333")
	testEndpointID  = uuid.MustParse("44444444-4444-4444-4444-444444444444")
)

const testSourceURL = "https://example.test/repo.git"

// nullInit returns an initialization block with every attribute null except init_type.
func nullInit(initType string) initializationModel {
	return initializationModel{
		InitType:                         types.StringValue(initType),
		SourceType:                       types.StringNull(),
		SourceURL:                        types.StringNull(),
		ServiceConnectionID:              types.StringNull(),
		Username:                         types.StringNull(),
		Password:                         types.StringNull(),
		SourceOverwrite:                  types.BoolNull(),
		DeleteServiceEndpointAfterImport: types.BoolNull(),
		SourceRef:                        types.StringNull(),
		TfvcPath:                         types.StringNull(),
		TfvcImportHistory:                types.BoolNull(),
		TfvcImportHistoryDurationInDays:  types.Int64Null(),
	}
}

func mutated(initType string, mutate func(*initializationModel)) initializationModel {
	b := nullInit(initType)
	mutate(&b)
	return b
}

func initList(t *testing.T, blocks ...initializationModel) types.List {
	t.Helper()
	objType := types.ObjectType{AttrTypes: initializationAttrTypes}
	values := make([]attr.Value, 0, len(blocks))
	for _, b := range blocks {
		obj, diags := types.ObjectValueFrom(context.Background(), initializationAttrTypes, b)
		require.False(t, diags.HasError(), "%v", diags)
		values = append(values, obj)
	}
	return types.ListValueMust(objType, values)
}

func nullRepoModel() gitRepositoryModel {
	return gitRepositoryModel{
		ID:                 types.StringNull(),
		ProjectID:          types.StringNull(),
		Name:               types.StringNull(),
		Initialization:     types.ListNull(types.ObjectType{AttrTypes: initializationAttrTypes}),
		ParentRepositoryID: types.StringNull(),
		DefaultBranch:      types.StringNull(),
		Disabled:           types.BoolNull(),
		IsFork:             types.BoolNull(),
		RemoteURL:          types.StringNull(),
		Size:               types.Int64Null(),
		SSHURL:             types.StringNull(),
		URL:                types.StringNull(),
		WebURL:             types.StringNull(),
		ProjectName:        types.StringNull(),
		IsInMaintenance:    types.BoolNull(),
		ValidRemoteURLs:    types.ListNull(types.StringType),
		ParentRepository:   types.ObjectNull(parentRepositoryAttrTypes),
	}
}

func repoSchema(t *testing.T) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	NewGitRepositoryResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func repoConfig(t *testing.T, m gitRepositoryModel) tfsdk.Config {
	t.Helper()
	s := repoSchema(t)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return tfsdk.Config{Schema: s, Raw: st.Raw}
}

// validateInit runs ValidateConfig on a repository configured with the given blocks.
func validateInit(t *testing.T, blocks ...initializationModel) diag.Diagnostics {
	t.Helper()
	m := nullRepoModel()
	m.Name = types.StringValue("repo")
	m.Initialization = initList(t, blocks...)
	r, ok := NewGitRepositoryResource().(*gitRepositoryResource)
	require.True(t, ok)
	resp := &resource.ValidateConfigResponse{}
	r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: repoConfig(t, m)}, resp)
	return resp.Diagnostics
}

func TestGitRepositoryConfig_missingInitializationBlockIsRejected(t *testing.T) {
	diags := validateInit(t)
	require.True(t, diags.HasError())
	assert.Contains(t, diags.Errors()[0].Summary(), "Insufficient initialization blocks")
}

func TestGitRepositoryConfig_initializationRules(t *testing.T) {
	git := func(b *initializationModel) {
		b.SourceType, b.SourceURL = types.StringValue("Git"), types.StringValue(testSourceURL)
	}
	tests := []struct {
		name    string
		block   initializationModel
		wantErr string // substring of the first error detail; empty means valid
	}{
		{"clean is valid", nullInit("Clean"), ""},
		{"git import with url is valid", mutated("Import", git), ""},
		{"git import with an unknown url is valid", mutated("Import", func(b *initializationModel) {
			b.SourceType, b.SourceURL = types.StringValue("Git"), types.StringUnknown()
		}), ""},
		{"git type without url", mutated("Import", func(b *initializationModel) {
			b.SourceType = types.StringValue("Git")
		}), "requires \"source_url\""},
		{"url without type", mutated("Import", func(b *initializationModel) {
			b.SourceURL = types.StringValue(testSourceURL)
		}), "requires \"source_type\""},
		{"service connection with username", mutated("Import", func(b *initializationModel) {
			git(b)
			b.ServiceConnectionID, b.Username = types.StringValue(testEndpointID.String()), types.StringValue("u")
		}), "cannot be set together"},
		{"source overwrite on a git import is valid", mutated("Import", func(b *initializationModel) {
			git(b)
			b.SourceOverwrite = types.BoolValue(true)
		}), ""},
		{"source overwrite without a git source", mutated("Clean", func(b *initializationModel) {
			b.SourceOverwrite = types.BoolValue(true)
		}), "\"source_overwrite\" requires"},
		{"delete endpoint flag with a service connection is valid", mutated("Import", func(b *initializationModel) {
			git(b)
			b.ServiceConnectionID = types.StringValue(testEndpointID.String())
			b.DeleteServiceEndpointAfterImport = types.BoolValue(true)
		}), ""},
		{"delete endpoint flag without credentials", mutated("Import", func(b *initializationModel) {
			git(b)
			b.DeleteServiceEndpointAfterImport = types.BoolValue(true)
		}), "\"delete_service_endpoint_after_import\" requires"},
		{"source ref on a fork is valid", mutated("Fork", func(b *initializationModel) {
			b.SourceRef = types.StringValue("refs/heads/main")
		}), ""},
		{"source ref on a clean repository", mutated("Clean", func(b *initializationModel) {
			b.SourceRef = types.StringValue("refs/heads/main")
		}), "\"source_ref\" requires"},
		{"tfvc import is valid", mutated("Import", func(b *initializationModel) {
			b.SourceType, b.TfvcPath = types.StringValue("Tfvc"), types.StringValue("$/Project/Folder")
			b.TfvcImportHistory = types.BoolValue(true)
			b.TfvcImportHistoryDurationInDays = types.Int64Value(30)
		}), ""},
		{"tfvc import without path", mutated("Import", func(b *initializationModel) {
			b.SourceType = types.StringValue("Tfvc")
		}), "\"tfvc_path\" must be set"},
		{"tfvc import with a git url", mutated("Import", func(b *initializationModel) {
			b.SourceType, b.TfvcPath = types.StringValue("Tfvc"), types.StringValue("$/P")
			b.SourceURL = types.StringValue(testSourceURL)
		}), "cannot be set when"},
		{"tfvc attributes on a git source", mutated("Import", func(b *initializationModel) {
			git(b)
			b.TfvcPath = types.StringValue("$/P")
		}), "\"tfvc_path\" requires"},
		{"tfvc history flag without tfvc", mutated("Clean", func(b *initializationModel) {
			b.TfvcImportHistory = types.BoolValue(true)
		}), "\"tfvc_import_history\" requires"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diags := validateInit(t, tt.block)
			if tt.wantErr == "" {
				require.False(t, diags.HasError(), "%v", diags)
				return
			}
			require.True(t, diags.HasError())
			assert.Contains(t, diags.Errors()[0].Detail(), tt.wantErr)
		})
	}
}

// stringAccepted runs the schema validators of a string attribute on one value.
func stringAccepted(t *testing.T, attribute schema.Attribute, value string) bool {
	t.Helper()
	sa, ok := attribute.(schema.StringAttribute)
	require.True(t, ok)
	require.NotEmpty(t, sa.Validators, "attribute has no validator")
	for _, v := range sa.Validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("x"), ConfigValue: types.StringValue(value),
		}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func initAttribute(t *testing.T, name string) schema.Attribute {
	t.Helper()
	block, ok := repoSchema(t).Blocks["initialization"].(schema.ListNestedBlock)
	require.True(t, ok)
	a, ok := block.NestedObject.Attributes[name]
	require.True(t, ok, name)
	return a
}

func TestGitRepositorySchema_nameValidator(t *testing.T) {
	a := repoSchema(t).Attributes["name"]
	for value, valid := range map[string]bool{
		"repo": true, "my repo": true, "": false, "   ": false, " lead": false, "trail ": false,
	} {
		assert.Equal(t, valid, stringAccepted(t, a, value), "name %q", value)
	}
}

func TestGitRepositorySchema_defaultBranchValidator(t *testing.T) {
	a := repoSchema(t).Attributes["default_branch"]
	for value, valid := range map[string]bool{
		"refs/heads/main": true, "refs/heads/feature/x": true, "main": false, "refs/tags/v1": false, "refs/heads/": false,
	} {
		assert.Equal(t, valid, stringAccepted(t, a, value), "branch %q", value)
	}
}

func TestGitRepositorySchema_serviceConnectionIDValidator(t *testing.T) {
	a := initAttribute(t, "service_connection_id")
	for value, valid := range map[string]bool{
		testEndpointID.String(): true, "": true, "not-a-uuid": false, testEndpointID.String() + "0": false,
	} {
		assert.Equal(t, valid, stringAccepted(t, a, value), "id %q", value)
	}
}

func TestGitRepositorySchema_sourceRefAndSourceTypeValidators(t *testing.T) {
	ref := initAttribute(t, "source_ref")
	assert.True(t, stringAccepted(t, ref, "refs/heads/main"))
	assert.False(t, stringAccepted(t, ref, "main"))

	st := initAttribute(t, "source_type")
	for value, valid := range map[string]bool{"Git": true, "Tfvc": true, "": true, "Svn": false} {
		assert.Equal(t, valid, stringAccepted(t, st, value), "source_type %q", value)
	}
}

// repoPlanModifierData builds the state and plan a parent_repository_id modifier sees: one
// repository, fork or not, with the given parent in state and in plan and the given init_type
// in the plan.
func repoPlanModifierData(t *testing.T, fork bool, statedParent, plannedParent types.String, initType string) (tfsdk.State, tfsdk.Plan) {
	t.Helper()
	s := repoSchema(t)
	objType := s.Type().TerraformType(context.Background())
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(objType, nil)}
	stateModel := nullRepoModel()
	stateModel.IsFork = types.BoolValue(fork)
	stateModel.ParentRepositoryID = statedParent
	stateModel.Initialization = initList(t, nullInit(initType))
	require.False(t, st.Set(context.Background(), &stateModel).HasError())

	pl := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(objType, nil)}
	planModel := stateModel
	planModel.ParentRepositoryID = plannedParent
	require.False(t, pl.Set(context.Background(), &planModel).HasError())
	return st, pl
}

func TestGitRepositorySchema_parentRepositoryIDForcesReplacementOnlyWhenTheForkChanges(t *testing.T) {
	sa, ok := repoSchema(t).Attributes["parent_repository_id"].(schema.StringAttribute)
	require.True(t, ok)
	require.NotEmpty(t, sa.PlanModifiers)

	run := func(fork bool, state, plan types.String, initType string) bool {
		st, pl := repoPlanModifierData(t, fork, state, plan, initType)
		req := planmodifier.StringRequest{
			Path:        path.Root("parent_repository_id"),
			PlanValue:   plan,
			StateValue:  state,
			ConfigValue: plan,
			State:       st,
			Plan:        pl,
		}
		resp := &planmodifier.StringResponse{PlanValue: plan}
		for _, m := range sa.PlanModifiers {
			m.PlanModifyString(context.Background(), req, resp)
		}
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		return resp.RequiresReplace
	}
	parent := types.StringValue(testParentUUID.String())
	other := types.StringValue(testRepoUUID.String())

	assert.True(t, run(true, parent, other, "Fork"), "another parent must replace a fork")
	assert.False(t, run(true, parent, parent, "Fork"))
	assert.False(t, run(true, parent, types.StringValue(strings.ToUpper(testParentUUID.String())), "Fork"),
		"the spelling of an id is not another parent")
	assert.True(t, run(false, types.StringNull(), parent, "Fork"), "a repository that becomes a fork is replaced")
	assert.False(t, run(false, parent, other, "Clean"), "a parent the service never stored replaces nothing")
	assert.False(t, run(false, types.StringNull(), parent, "Clean"))
	assert.False(t, run(false, parent, types.StringNull(), "Clean"))
}

func TestGitRepositorySchema_computedAttributes(t *testing.T) {
	s := repoSchema(t)
	for _, name := range []string{"project_name", "is_in_maintenance", "valid_remote_urls", "parent_repository"} {
		a, ok := s.Attributes[name]
		require.True(t, ok, name)
		assert.True(t, a.IsComputed(), name)
		assert.False(t, a.IsOptional(), name)
	}
	for _, name := range []string{
		"source_overwrite", "delete_service_endpoint_after_import", "source_ref", "tfvc_path",
		"tfvc_import_history", "tfvc_import_history_duration_in_days",
	} {
		a := initAttribute(t, name)
		assert.True(t, a.IsOptional(), name)
		assert.False(t, a.IsComputed(), name)
	}
}

// The clone URLs embed the repository name: they are carried over from state by every update
// except a rename.
func TestGitRepositorySchema_cloneURLsAreCarriedOverUnlessRenamed(t *testing.T) {
	s := repoSchema(t)
	ctx := context.Background()
	objType := s.Type().TerraformType(ctx)
	build := func(name string, urls types.List, remote types.String) (tfsdk.State, tfsdk.Plan) {
		m := nullRepoModel()
		m.Name = types.StringValue(name)
		m.RemoteURL = remote
		m.ValidRemoteURLs = urls
		m.Initialization = initList(t, nullInit("Clean"))
		st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(objType, nil)}
		require.False(t, st.Set(ctx, &m).HasError())
		return st, tfsdk.Plan{Schema: s, Raw: st.Raw}
	}
	urls := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("https://example.test/_git/old")})
	remote := types.StringValue("https://example.test/_git/old")

	for _, tc := range []struct {
		name    string
		renamed bool
	}{{"old", false}, {"new", true}} {
		st, _ := build("old", urls, remote)
		_, pl := build(tc.name, urls, remote)

		sa := s.Attributes["remote_url"].(schema.StringAttribute)
		sresp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		for _, m := range sa.PlanModifiers {
			m.PlanModifyString(ctx, planmodifier.StringRequest{PlanValue: types.StringUnknown(), StateValue: remote, State: st, Plan: pl}, sresp)
		}
		assert.Equal(t, tc.renamed, sresp.PlanValue.IsUnknown(), "remote_url, renamed=%v", tc.renamed)

		la := s.Attributes["valid_remote_urls"].(schema.ListAttribute)
		lresp := &planmodifier.ListResponse{PlanValue: types.ListUnknown(types.StringType)}
		for _, m := range la.PlanModifiers {
			m.PlanModifyList(ctx, planmodifier.ListRequest{PlanValue: types.ListUnknown(types.StringType), StateValue: urls, State: st, Plan: pl}, lresp)
		}
		assert.Equal(t, tc.renamed, lresp.PlanValue.IsUnknown(), "valid_remote_urls, renamed=%v", tc.renamed)
	}
}
