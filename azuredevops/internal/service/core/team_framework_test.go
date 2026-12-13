//go:build all || core

package core

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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

// teamMatchesWant reports whether the service shows every value the caller wrote.
func teamMatchesWant(got, want teamModel) bool { return len(teamMismatches(got, want)) == 0 }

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

// fakeTeamReader returns a team reader that serves reads in order: the last
// entry repeats once the list runs out. It counts the reads.
func fakeTeamReader(reads []teamModel, calls *int) teamReader {
	return func(_ context.Context, model *teamModel) error {
		i := *calls
		if i >= len(reads) {
			i = len(reads) - 1
		}
		*calls++
		model.Name = reads[i].Name
		model.Description = reads[i].Description
		model.Administrators = reads[i].Administrators
		model.Members = reads[i].Members
		model.Descriptor = reads[i].Descriptor
		return nil
	}
}

var fastTeamConverge = teamConvergeConfig{timeout: 200 * time.Millisecond, interval: 5 * time.Millisecond, stableReads: 2}

func teamStringSet(t *testing.T, values ...string) types.Set {
	t.Helper()
	s, diags := types.SetValueFrom(context.Background(), types.StringType, values)
	require.False(t, diags.HasError())
	return s
}

func TestTeamWrittenFromResponse(t *testing.T) {
	t.Parallel()
	plan := teamModel{Name: types.StringValue("new"), Description: types.StringUnknown()}
	strPtr := func(s string) *string { return &s }

	got := teamWrittenFromResponse(&adocore.WebApiTeam{Name: strPtr("new"), Description: strPtr("server default")}, true, true, plan)
	assert.Equal(t, "new", got.Name.ValueString())
	assert.Equal(t, "server default", got.Description.ValueString(), "an unknown description takes the service's value")

	got = teamWrittenFromResponse(&adocore.WebApiTeam{Name: strPtr("new")}, true, true, plan)
	assert.Equal(t, "", got.Description.ValueString(), "an omitted description is the empty string")

	known := teamModel{Name: types.StringValue("new"), Description: types.StringValue("kept")}
	got = teamWrittenFromResponse(&adocore.WebApiTeam{Name: strPtr("new")}, true, true, known)
	assert.Equal(t, "kept", got.Description.ValueString(), "a response silent about a known description is not a contradiction")

	got = teamWrittenFromResponse(&adocore.WebApiTeam{Name: strPtr("other"), Description: strPtr("other")}, false, false, known)
	assert.Equal(t, "new", got.Name.ValueString(), "a field the call did not carry keeps the plan")
	assert.Equal(t, "kept", got.Description.ValueString())
}

// A rename read straight back can return the old name. State must hold the
// name the update's own response reported, and the apply must wait until the
// reads show it too.
func TestSettleTeamAfterWrite_NameComesFromTheWriteResponseAndTheReadIsWaitedOn(t *testing.T) {
	t.Parallel()
	stale := teamModel{Name: types.StringValue("old"), Description: types.StringValue("d"), Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m")}
	want := teamModel{Name: types.StringValue("new"), Description: types.StringValue("d"), Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m")}
	written := teamWritten{Name: types.StringValue("new"), Description: types.StringValue("d")}

	calls := 0
	model := teamModel{ID: types.StringValue("id")}
	err := settleTeamAfterWrite(context.Background(), &model, written, want, fakeTeamReader([]teamModel{stale, stale, want}, &calls), fastTeamConverge)
	require.NoError(t, err)
	assert.Equal(t, "new", model.Name.ValueString())
	assert.Equal(t, "id", model.ID.ValueString(), "attributes the read does not touch survive")
	assert.GreaterOrEqual(t, calls, 4, "the stale reads were not taken as the answer")
}

func TestSettleTeamAfterWrite_NameThatNeverShowsIsAnErrorNotStaleState(t *testing.T) {
	t.Parallel()
	stale := teamModel{Name: types.StringValue("old"), Description: types.StringValue("d")}
	want := teamModel{Name: types.StringValue("new"), Description: types.StringValue("d")}
	written := teamWritten{Name: types.StringValue("new"), Description: types.StringValue("d")}

	calls := 0
	err := settleTeamAfterWrite(context.Background(), &teamModel{}, written, want, fakeTeamReader([]teamModel{stale}, &calls), fastTeamConverge)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "name")
}

// With no wait needed for the members, one read fills the rest and the name
// still comes from the write.
func TestSettleTeamAfterWrite_NameFromResponseWhenNothingElseIsCompared(t *testing.T) {
	t.Parallel()
	read := teamModel{Name: types.StringValue("old"), Description: types.StringValue("d"), Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m")}
	written := teamWritten{Name: types.StringValue("new"), Description: types.StringValue("d")}
	want := teamModel{Administrators: types.SetUnknown(types.StringType), Members: types.SetUnknown(types.StringType)}

	calls := 0
	model := teamModel{}
	require.NoError(t, settleTeamAfterWrite(context.Background(), &model, written, want, fakeTeamReader([]teamModel{read}, &calls), fastTeamConverge))
	assert.Equal(t, "new", model.Name.ValueString())
}

func TestSettleTeamAfterWrite_WaitsForMembersTheServiceLags(t *testing.T) {
	t.Parallel()
	lagging := teamModel{Name: types.StringValue("n"), Description: types.StringValue("d"), Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m1")}
	caught := teamModel{Name: types.StringValue("n"), Description: types.StringValue("d"), Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m1", "m2")}
	want := caught
	written := teamWritten{Name: types.StringValue("n"), Description: types.StringValue("d")}

	calls := 0
	model := teamModel{}
	err := settleTeamAfterWrite(context.Background(), &model, written, want, fakeTeamReader([]teamModel{lagging, lagging, caught}, &calls), fastTeamConverge)
	require.NoError(t, err)
	assert.True(t, model.Members.Equal(caught.Members), "state holds the converged members")
	assert.GreaterOrEqual(t, calls, 4, "two stable matching reads were required after the lag")
}

// Three agreeing reads were followed by a stale one in a live run, and the next plan added the
// member again: the wait the resource uses must not end before such a read.
func TestSettleTeamAfterWrite_DefaultOutlastsAStaleReadAfterThreeAgreeingOnes(t *testing.T) {
	t.Parallel()
	written := teamModel{Members: teamStringSet(t, "m1")}
	stale := teamModel{Members: teamStringSet(t)}
	cfg := defaultTeamConverge
	cfg.interval = time.Millisecond

	calls := 0
	model := teamModel{}
	reads := []teamModel{written, written, written, stale, written}
	require.NoError(t, settleTeamAfterWrite(context.Background(), &model, teamWritten{}, written, fakeTeamReader(reads, &calls), cfg))
	assert.Greater(t, calls, 4, "the wait ended before the stale read")
	assert.True(t, model.Members.Equal(written.Members))
}

func TestSettleTeamAfterWrite_TimesOutWithAClearError(t *testing.T) {
	t.Parallel()
	lagging := teamModel{Name: types.StringValue("n"), Description: types.StringValue("d"), Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m1")}
	want := teamModel{Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m1", "m2")}

	calls := 0
	err := settleTeamAfterWrite(context.Background(), &teamModel{}, teamWritten{}, want, fakeTeamReader([]teamModel{lagging}, &calls), fastTeamConverge)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "members")
	assert.NotContains(t, err.Error(), "administrators")
	assert.Contains(t, err.Error(), "after waiting")
}

func TestSettleTeamAfterWrite_StopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	lagging := teamModel{Members: teamStringSet(t, "m1")}
	want := teamModel{Members: teamStringSet(t, "m1", "m2")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	calls := 0
	cfg := teamConvergeConfig{timeout: time.Hour, interval: time.Minute, stableReads: 2}
	err := settleTeamAfterWrite(ctx, &teamModel{}, teamWritten{}, want, fakeTeamReader([]teamModel{lagging}, &calls), cfg)
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestSettleTeamAfterWrite_ReadErrorIsReturned(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	read := func(context.Context, *teamModel) error { return boom }
	err := settleTeamAfterWrite(context.Background(), &teamModel{}, teamWritten{}, teamModel{}, read, fastTeamConverge)
	assert.ErrorIs(t, err, boom)
}

func TestSettleTeamAfterWrite_NothingToCompareReadsOnce(t *testing.T) {
	t.Parallel()
	read := teamModel{Name: types.StringValue("n"), Description: types.StringValue("d"), Administrators: teamStringSet(t, "a"), Members: teamStringSet(t, "m")}
	want := teamModel{Administrators: types.SetUnknown(types.StringType), Members: types.SetNull(types.StringType)}

	calls := 0
	require.NoError(t, settleTeamAfterWrite(context.Background(), &teamModel{}, teamWritten{}, want, fakeTeamReader([]teamModel{read}, &calls), fastTeamConverge))
	assert.Equal(t, 1, calls)
}

// A team the list does not show yet is waited for, not failed on.
func TestSettleTeamAfterWrite_WaitsForTheTeamToBeListed(t *testing.T) {
	t.Parallel()
	listed := teamModel{Name: types.StringValue("n"), Description: types.StringValue("d")}
	want := teamModel{Name: types.StringValue("n"), Description: types.StringValue("d")}
	calls := 0
	read := func(_ context.Context, model *teamModel) error {
		calls++
		if calls <= 2 {
			return errTeamNotListed
		}
		*model = listed
		return nil
	}

	model := teamModel{}
	require.NoError(t, settleTeamAfterWrite(context.Background(), &model, teamWritten{}, want, read, fastTeamConverge))
	assert.Equal(t, "n", model.Name.ValueString())

	err := settleTeamAfterWrite(context.Background(), &teamModel{}, teamWritten{}, want, func(context.Context, *teamModel) error { return errTeamNotListed }, fastTeamConverge)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "list")
}
