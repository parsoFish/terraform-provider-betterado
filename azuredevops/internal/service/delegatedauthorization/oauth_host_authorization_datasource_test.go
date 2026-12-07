//go:build all || delegatedauthorization

package delegatedauthorization

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func oauthHostAuthorizationTestDataSourceRead(t *testing.T, fake *oauthHostAuthorizationFake, config oauthHostAuthorizationModel) *datasource.ReadResponse {
	t.Helper()
	sr := datasource.SchemaResponse{}
	NewOAuthHostAuthorizationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	raw := tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: sr.Schema, Raw: raw}
	require.False(t, st.Set(context.Background(), &config).HasError())
	cfg := tfsdk.Config{Schema: sr.Schema, Raw: st.Raw}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sr.Schema, Raw: raw}}
	(&OAuthHostAuthorizationDataSource{client: oauthHostAuthorizationTestAggregated(t, fake)}).Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func oauthHostAuthorizationTestLookup(id, registration types.String) oauthHostAuthorizationModel {
	return oauthHostAuthorizationModel{ID: id, RegistrationID: registration, HostID: types.StringNull(), IsValid: types.BoolNull()}
}

func oauthHostAuthorizationTestListOne() *oauthHostAuthorizationFake {
	return &oauthHostAuthorizationFake{list: func(int) ([]delegatedauthorization.HostAuthorization, error) {
		return []delegatedauthorization.HostAuthorization{oauthHostAuthorizationTestItem()}, nil
	}}
}

func TestOAuthHostAuthorizationDataSource_FindsByRegistration(t *testing.T) {
	resp := oauthHostAuthorizationTestDataSourceRead(t, oauthHostAuthorizationTestListOne(),
		oauthHostAuthorizationTestLookup(types.StringNull(), types.StringValue(oauthHostAuthorizationTestRegistration.String())))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got oauthHostAuthorizationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, oauthHostAuthorizationTestStoredModel(), got)
}

func TestOAuthHostAuthorizationDataSource_FindsByID(t *testing.T) {
	resp := oauthHostAuthorizationTestDataSourceRead(t, oauthHostAuthorizationTestListOne(),
		oauthHostAuthorizationTestLookup(types.StringValue(oauthHostAuthorizationTestID.String()), types.StringNull()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got oauthHostAuthorizationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, oauthHostAuthorizationTestStoredModel(), got)
}

func TestOAuthHostAuthorizationDataSource_ReportsAnAbsentAuthorizationAsNotFound(t *testing.T) {
	fake := &oauthHostAuthorizationFake{list: func(int) ([]delegatedauthorization.HostAuthorization, error) { return nil, nil }}
	resp := oauthHostAuthorizationTestDataSourceRead(t, fake,
		oauthHostAuthorizationTestLookup(types.StringNull(), types.StringValue(oauthHostAuthorizationTestRegistration.String())))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, oauthHostAuthorizationTestErrorText(resp.Diagnostics), "OAuth host authorization not found")
}

func TestOAuthHostAuthorizationDataSource_ReportsAListError(t *testing.T) {
	fake := &oauthHostAuthorizationFake{list: func(int) ([]delegatedauthorization.HostAuthorization, error) { return nil, errors.New("forbidden") }}
	resp := oauthHostAuthorizationTestDataSourceRead(t, fake,
		oauthHostAuthorizationTestLookup(types.StringNull(), types.StringValue(oauthHostAuthorizationTestRegistration.String())))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, oauthHostAuthorizationTestErrorText(resp.Diagnostics), "forbidden")
}

func oauthHostAuthorizationTestValidate(t *testing.T, id, registration types.String) []string {
	t.Helper()
	sr := datasource.SchemaResponse{}
	NewOAuthHostAuthorizationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &sr)
	st := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	model := oauthHostAuthorizationTestLookup(id, registration)
	require.False(t, st.Set(context.Background(), &model).HasError())
	cfg := tfsdk.Config{Schema: sr.Schema, Raw: st.Raw}

	var problems []string
	for _, name := range []string{"id", "registration_id"} {
		attr, ok := sr.Schema.Attributes[name].(dschema.StringAttribute)
		require.True(t, ok)
		value := model.ID
		if name == "registration_id" {
			value = model.RegistrationID
		}
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root(name), PathExpression: path.MatchRoot(name), Config: cfg, ConfigValue: value}, resp)
			for _, e := range resp.Diagnostics.Errors() {
				problems = append(problems, name+": "+e.Summary())
			}
		}
	}
	return problems
}

func TestOAuthHostAuthorizationDataSource_ConfigNeedsExactlyOneValidUUID(t *testing.T) {
	uuidText := types.StringValue(oauthHostAuthorizationTestID.String())
	assert.Empty(t, oauthHostAuthorizationTestValidate(t, uuidText, types.StringNull()))
	assert.Empty(t, oauthHostAuthorizationTestValidate(t, types.StringNull(), uuidText))
	assert.NotEmpty(t, oauthHostAuthorizationTestValidate(t, types.StringNull(), types.StringNull()), "neither set")
	assert.NotEmpty(t, oauthHostAuthorizationTestValidate(t, uuidText, uuidText), "both set")
	assert.NotEmpty(t, oauthHostAuthorizationTestValidate(t, types.StringValue("nope"), types.StringNull()), "not a UUID")
}
