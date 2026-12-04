//go:build all || core

package core

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func teamResourceSchema(t *testing.T) resourceschema.Schema {
	t.Helper()
	resp := &resource.SchemaResponse{}
	NewTeamResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp.Schema
}

func teamDataSourceSchema(t *testing.T) datasourceschema.Schema {
	t.Helper()
	resp := &datasource.SchemaResponse{}
	NewTeamDataSource().Schema(context.Background(), datasource.SchemaRequest{}, resp)
	require.False(t, resp.Diagnostics.HasError())
	return resp.Schema
}

func validateString(t *testing.T, validators []validator.String, value string) bool {
	t.Helper()
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

func TestTeamResource_IdentityAttributesAreComputed(t *testing.T) {
	t.Parallel()
	attrs := teamResourceSchema(t).Attributes
	for _, name := range []string{"project_name", "identity_url", "identity_descriptor"} {
		attr, ok := attrs[name].(resourceschema.StringAttribute)
		require.Truef(t, ok, "%s must be a string attribute", name)
		assert.Truef(t, attr.Computed, "%s must be computed", name)
		assert.Falsef(t, attr.Optional || attr.Required, "%s must be read-only", name)
	}
}

func TestTeamResource_DescriptionLength(t *testing.T) {
	t.Parallel()
	attr := teamResourceSchema(t).Attributes["description"].(resourceschema.StringAttribute)
	assert.True(t, validateString(t, attr.Validators, ""))
	assert.True(t, validateString(t, attr.Validators, strings.Repeat("a", 256)))
	assert.False(t, validateString(t, attr.Validators, strings.Repeat("a", 257)))
}

func TestTeamResource_DescriptorSetElementsRejectBlank(t *testing.T) {
	t.Parallel()
	attrs := teamResourceSchema(t).Attributes
	for _, name := range []string{"administrators", "members"} {
		attr, ok := attrs[name].(resourceschema.SetAttribute)
		require.Truef(t, ok, "%s must be a set attribute", name)
		require.NotEmpty(t, attr.Validators)

		check := func(elements ...string) bool {
			values := make([]types.String, 0, len(elements))
			for _, e := range elements {
				values = append(values, types.StringValue(e))
			}
			set, diags := types.SetValueFrom(context.Background(), types.StringType, values)
			require.False(t, diags.HasError())
			for _, v := range attr.Validators {
				resp := &validator.SetResponse{}
				v.ValidateSet(context.Background(), validator.SetRequest{ConfigValue: set}, resp)
				if resp.Diagnostics.HasError() {
					return false
				}
			}
			return true
		}

		assert.Truef(t, check("vssgp.Uy0xLTktMTU1MTM3NDI0NS0xMjA0NDAwOTY5"), "%s: a descriptor is accepted", name)
		assert.Falsef(t, check("   "), "%s: a whitespace-only element is rejected", name)
		assert.Falsef(t, check("\t\n"), "%s: a tab/newline-only element is rejected", name)
		assert.Falsef(t, check(""), "%s: an empty element is rejected", name)
		assert.Falsef(t, check("vssgp.valid", " "), "%s: one blank element among valid ones is rejected", name)
	}
}

func TestTeamDataSource_SchemaLookupAttributes(t *testing.T) {
	t.Parallel()
	attrs := teamDataSourceSchema(t).Attributes

	for _, name := range []string{"name", "team_id"} {
		attr, ok := attrs[name].(datasourceschema.StringAttribute)
		require.Truef(t, ok, "%s must be a string attribute", name)
		assert.Truef(t, attr.Optional && attr.Computed, "%s must be optional and computed", name)
		assert.Falsef(t, attr.Required, "%s must not be required", name)
	}
	for _, name := range []string{"project_name", "identity_url", "identity_descriptor"} {
		attr, ok := attrs[name].(datasourceschema.StringAttribute)
		require.Truef(t, ok, "%s must be a string attribute", name)
		assert.Truef(t, attr.Computed && !attr.Optional && !attr.Required, "%s must be computed only", name)
	}

	teamID := attrs["team_id"].(datasourceschema.StringAttribute)
	assert.True(t, validateString(t, teamID.Validators, uuid.NewString()))
	assert.False(t, validateString(t, teamID.Validators, "not-a-uuid"))
}

// validateTeamDataSourceConfig runs the schema validators against a config
// that sets only the named attributes.
func validateTeamDataSourceConfig(t *testing.T, values map[string]string) bool {
	t.Helper()
	sch := teamDataSourceSchema(t)
	objType, ok := sch.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)

	attrValues := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		if v, set := values[name]; set {
			attrValues[name] = tftypes.NewValue(typ, v)
			continue
		}
		attrValues[name] = tftypes.NewValue(typ, nil)
	}
	cfg := tfsdk.Config{Schema: sch, Raw: tftypes.NewValue(objType, attrValues)}

	resp := &datasource.ValidateConfigResponse{}
	// Attribute validators run through the schema walk; reproduce it for the
	// attributes under test.
	for _, name := range []string{"name", "team_id"} {
		attr := sch.Attributes[name].(datasourceschema.StringAttribute)
		var val types.String
		require.False(t, cfg.GetAttribute(context.Background(), pathRoot(name), &val).HasError())
		for _, v := range attr.Validators {
			r := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{
				Path:           pathRoot(name),
				PathExpression: pathExprRoot(name),
				Config:         cfg,
				ConfigValue:    val,
			}, r)
			resp.Diagnostics.Append(r.Diagnostics...)
		}
	}
	return !resp.Diagnostics.HasError()
}

func TestTeamDataSource_ExactlyOneOfNameAndTeamID(t *testing.T) {
	t.Parallel()
	id := uuid.NewString()
	assert.True(t, validateTeamDataSourceConfig(t, map[string]string{"name": "Team A"}), "name only")
	assert.True(t, validateTeamDataSourceConfig(t, map[string]string{"team_id": id}), "team_id only")
	assert.False(t, validateTeamDataSourceConfig(t, map[string]string{"name": "Team A", "team_id": id}), "both")
	assert.False(t, validateTeamDataSourceConfig(t, map[string]string{}), "neither")
}

func TestTeamLookupRef(t *testing.T) {
	t.Parallel()
	id := uuid.NewString()
	assert.Equal(t, "Team A", teamLookupRef(teamDataSourceModel{Name: types.StringValue("Team A"), TeamID: types.StringNull()}))
	assert.Equal(t, id, teamLookupRef(teamDataSourceModel{Name: types.StringNull(), TeamID: types.StringValue(id)}))
	assert.Equal(t, id, teamLookupRef(teamDataSourceModel{Name: types.StringUnknown(), TeamID: types.StringValue(id)}))
}

func TestFlattenTeamIdentityFields(t *testing.T) {
	t.Parallel()
	projectName := "proj"
	identityURL := "https://vssps.example/_apis/Identities/1"
	descriptor := "Microsoft.TeamFoundation.Identity;S-1-9-1"

	name, url, desc := flattenTeamIdentityFields(&adocore.WebApiTeam{
		ProjectName: &projectName,
		IdentityUrl: &identityURL,
		Identity:    &identity.Identity{Descriptor: &descriptor},
	})
	assert.Equal(t, projectName, name.ValueString())
	assert.Equal(t, identityURL, url.ValueString())
	assert.Equal(t, descriptor, desc.ValueString())

	name, url, desc = flattenTeamIdentityFields(&adocore.WebApiTeam{})
	assert.True(t, name.IsNull() && url.IsNull() && desc.IsNull(), "absent values are null, not empty strings")
}

func pathRoot(name string) path.Path { return path.Root(name) }

func pathExprRoot(name string) path.Expression { return path.MatchRoot(name) }

func TestTeamMatchesWant(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	set := func(values ...string) types.Set {
		s, diags := types.SetValueFrom(ctx, types.StringType, values)
		require.False(t, diags.HasError())
		return s
	}
	got := teamModel{
		Name:           types.StringValue("n"),
		Description:    types.StringValue("d"),
		Administrators: set("a"),
		Members:        set("m1", "m2"),
	}

	assert.True(t, teamMatchesWant(got, got), "identical")
	assert.True(t, teamMatchesWant(got, teamModel{
		Name:           types.StringValue("n"),
		Description:    types.StringUnknown(),
		Administrators: types.SetUnknown(types.StringType),
		Members:        types.SetNull(types.StringType),
	}), "unknown and null wants are not compared")
	assert.False(t, teamMatchesWant(got, teamModel{Name: types.StringValue("other")}), "stale name")
	assert.False(t, teamMatchesWant(got, teamModel{Description: types.StringValue("other")}), "stale description")
	assert.False(t, teamMatchesWant(got, teamModel{Members: set("m1")}), "a removed member still listed")
	assert.False(t, teamMatchesWant(got, teamModel{Administrators: set("a", "b")}), "an added administrator not yet listed")
}
