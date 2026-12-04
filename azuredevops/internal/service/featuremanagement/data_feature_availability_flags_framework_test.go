//go:build all || data_feature_availability_flags

package featuremanagement

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	featureavailabilityapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featureavailability"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// featureAvailabilityFlagsListFakeClient answers GetAllFeatureFlags only; any
// other call panics on the nil embedded interface.
type featureAvailabilityFlagsListFakeClient struct {
	featureavailabilityapi.Client
	flags   *[]featureavailabilityapi.FeatureFlag
	err     error
	gotArgs []featureavailabilityapi.GetAllFeatureFlagsArgs
}

func (f *featureAvailabilityFlagsListFakeClient) GetAllFeatureFlags(_ context.Context, args featureavailabilityapi.GetAllFeatureFlagsArgs) (*[]featureavailabilityapi.FeatureFlag, error) {
	f.gotArgs = append(f.gotArgs, args)
	return f.flags, f.err
}

func featureAvailabilityFlagsListRead(t *testing.T, fake *featureAvailabilityFlagsListFakeClient, email types.String) (*datasource.ReadResponse, featureAvailabilityFlagsListDataModel) {
	t.Helper()
	var agg *client.AggregatedClient
	if fake != nil {
		agg = &client.AggregatedClient{FeatureAvailabilityClient: fake}
	}
	d := &FeatureAvailabilityFlagsDataSource{client: agg}
	schemaResp := datasource.SchemaResponse{}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	st := tfsdk.State{Schema: schemaResp.Schema}
	require.False(t, st.Set(context.Background(), featureAvailabilityFlagsListDataModel{
		ID:        types.StringNull(),
		UserEmail: email,
		Flags:     types.ListNull(featureAvailabilityFlagsListItemObjectType),
	}).HasError())
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: st.Raw}

	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema}}
	d.Read(context.Background(), datasource.ReadRequest{Config: config}, resp)
	var got featureAvailabilityFlagsListDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
	}
	return resp, got
}

func TestFeatureAvailabilityFlagsDataSource_Schema(t *testing.T) {
	resp := datasource.SchemaResponse{}
	(&FeatureAvailabilityFlagsDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())

	assert.True(t, resp.Schema.Attributes["user_email"].IsOptional())
	assert.True(t, resp.Schema.Attributes["flags"].IsComputed())
	assert.True(t, resp.Schema.Attributes["id"].IsComputed())

	strAttr, ok := resp.Schema.Attributes["user_email"].(interface {
		StringValidators() []validator.String
	})
	require.True(t, ok)
	vResp := validator.StringResponse{}
	for _, v := range strAttr.StringValidators() {
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue("")}, &vResp)
	}
	assert.True(t, vResp.Diagnostics.HasError(), "an empty user_email must be rejected")
}

func TestFeatureAvailabilityFlagsDataSource_Read_flattensFlags(t *testing.T) {
	flags := []featureavailabilityapi.FeatureFlag{
		{Name: converter.String("Zeta.Flag"), Description: converter.String("last"), EffectiveState: converter.String("Off"), ExplicitState: converter.String("Undefined")},
		{Name: converter.String("Alpha.Flag"), Description: converter.String("first"), EffectiveState: converter.String("On"), ExplicitState: converter.String("On")},
		{Name: converter.String("Sparse.Flag")},
	}
	fake := &featureAvailabilityFlagsListFakeClient{flags: &flags}

	resp, got := featureAvailabilityFlagsListRead(t, fake, types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "all", got.ID.ValueString())
	require.Len(t, fake.gotArgs, 1)
	assert.Nil(t, fake.gotArgs[0].UserEmail, "no user filter must be sent when unset")

	elems := got.Flags.Elements()
	require.Len(t, elems, 3)
	first := elems[0].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("Alpha.Flag"), first["name"])
	assert.Equal(t, types.StringValue("first"), first["description"])
	assert.Equal(t, types.StringValue("On"), first["effective_state"])
	assert.Equal(t, types.StringValue("On"), first["explicit_state"])
	sparse := elems[1].(types.Object).Attributes()
	assert.Equal(t, types.StringValue("Sparse.Flag"), sparse["name"])
	assert.Equal(t, types.StringValue(""), sparse["explicit_state"])
	assert.Equal(t, types.StringValue("Zeta.Flag"), elems[2].(types.Object).Attributes()["name"])
	assert.Equal(t, "Zeta.Flag", *flags[0].Name, "the API result must not be reordered in place")
}

func TestFeatureAvailabilityFlagsDataSource_Read_userEmailFilter(t *testing.T) {
	flags := []featureavailabilityapi.FeatureFlag{{Name: converter.String("A.Flag")}}
	fake := &featureAvailabilityFlagsListFakeClient{flags: &flags}

	resp, got := featureAvailabilityFlagsListRead(t, fake, types.StringValue("someone@example.invalid"))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, fake.gotArgs, 1)
	require.NotNil(t, fake.gotArgs[0].UserEmail)
	assert.Equal(t, "someone@example.invalid", *fake.gotArgs[0].UserEmail)
	assert.Equal(t, "someone@example.invalid", got.ID.ValueString())
	assert.Equal(t, "someone@example.invalid", got.UserEmail.ValueString())
}

func TestFeatureAvailabilityFlagsDataSource_Read_emptyResult(t *testing.T) {
	fake := &featureAvailabilityFlagsListFakeClient{flags: nil}
	resp, got := featureAvailabilityFlagsListRead(t, fake, types.StringNull())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.False(t, got.Flags.IsNull())
	assert.Empty(t, got.Flags.Elements())
}

func TestFeatureAvailabilityFlagsDataSource_Read_apiError(t *testing.T) {
	fake := &featureAvailabilityFlagsListFakeClient{err: errors.New("boom")}
	resp, _ := featureAvailabilityFlagsListRead(t, fake, types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	detail := resp.Diagnostics.Errors()[0].Detail()
	assert.Contains(t, detail, "boom")
	assert.NotContains(t, detail, "View All Feature Flags")
}

func TestFeatureAvailabilityFlagsDataSource_Read_forbiddenNamesThePermission(t *testing.T) {
	status := http.StatusForbidden
	fake := &featureAvailabilityFlagsListFakeClient{err: azuredevops.WrappedError{StatusCode: &status, Message: converter.String("denied")}}
	resp, _ := featureAvailabilityFlagsListRead(t, fake, types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "View All Feature Flags")
}

func TestFeatureAvailabilityFlagsDataSource_Read_clientNotConfigured(t *testing.T) {
	resp, _ := featureAvailabilityFlagsListRead(t, nil, types.StringNull())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Client not configured", resp.Diagnostics.Errors()[0].Summary())
}
