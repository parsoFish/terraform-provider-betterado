//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthconfiguration"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var se28OAuthConfigID = uuid.MustParse("66666666-6666-6666-6666-666666666666")

// se28FakeOAuthClient is an oauthconfiguration.Client whose calls are recorded
// and answered by the test. Every call the test does not expect fails it.
type se28FakeOAuthClient struct {
	t      *testing.T
	create func(oauthconfiguration.CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
	update func(oauthconfiguration.UpdateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
	get    func(oauthconfiguration.GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
	list   func(oauthconfiguration.ListOAuthConfigurationsArgs) (*[]serviceendpoint.OAuthConfiguration, error)
	del    func(oauthconfiguration.DeleteOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error)
}

func (f *se28FakeOAuthClient) CreateOAuthConfiguration(_ context.Context, a oauthconfiguration.CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	require.NotNil(f.t, f.create, "unexpected Create call")
	return f.create(a)
}

func (f *se28FakeOAuthClient) UpdateOAuthConfiguration(_ context.Context, a oauthconfiguration.UpdateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	require.NotNil(f.t, f.update, "unexpected Update call")
	return f.update(a)
}

func (f *se28FakeOAuthClient) GetOAuthConfiguration(_ context.Context, a oauthconfiguration.GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	require.NotNil(f.t, f.get, "unexpected Get call")
	return f.get(a)
}

func (f *se28FakeOAuthClient) ListOAuthConfigurations(_ context.Context, a oauthconfiguration.ListOAuthConfigurationsArgs) (*[]serviceendpoint.OAuthConfiguration, error) {
	require.NotNil(f.t, f.list, "unexpected List call")
	return f.list(a)
}

func (f *se28FakeOAuthClient) DeleteOAuthConfiguration(_ context.Context, a oauthconfiguration.DeleteOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
	require.NotNil(f.t, f.del, "unexpected Delete call")
	return f.del(a)
}

func se28OAuthAnswer(name string) *serviceendpoint.OAuthConfiguration {
	created := azuredevops.Time{Time: time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)}
	modified := azuredevops.Time{Time: time.Date(2026, 12, 5, 1, 2, 3, 0, time.UTC)}
	return &serviceendpoint.OAuthConfiguration{
		Id: &se28OAuthConfigID, Name: converter.String(name), EndpointType: converter.String("githubenterprise"),
		Url: converter.String("https://ghe.example.com"), ClientId: converter.String("client-1"),
		CreatedBy: &webapi.IdentityRef{Id: converter.String("creator-id")}, CreatedOn: &created,
		ModifiedBy: &webapi.IdentityRef{Id: converter.String("modifier-id")}, ModifiedOn: &modified,
	}
}

var se28OAuthConfigured = map[string]string{
	"name": "cfg", "endpoint_type": "githubenterprise", "url": "https://ghe.example.com", "client_id": "client-1", "client_secret": "s3cret",
}

func se28OAuthResource(t *testing.T, fake *se28FakeOAuthClient) resource.Resource {
	t.Helper()
	fake.t = t
	r := NewServiceEndpointOAuthConfigurationResource()
	r.(*ServiceEndpointOAuthConfigurationResource).client = &client.AggregatedClient{OAuthConfigurationClient: fake, Ctx: context.Background()}
	return r
}

func se28OAuthValues(t *testing.T, r resource.Resource, values map[string]string, unknown []string) tftypes.Value {
	t.Helper()
	return se28ValuesFor(t, r, values, unknown, "authorization-not-in-schema")
}

func se28OAuthPlan(t *testing.T, r resource.Resource, values map[string]string, unknown []string) tfsdk.Plan {
	t.Helper()
	sResp, _ := resourceSchemaAndType(t, r)
	return tfsdk.Plan{Schema: sResp.Schema, Raw: se28OAuthValues(t, r, values, unknown)}
}

func se28OAuthState(t *testing.T, r resource.Resource, values map[string]string) tfsdk.State {
	t.Helper()
	sResp, _ := resourceSchemaAndType(t, r)
	full := se28Merge2(values, map[string]string{
		"id": se28OAuthConfigID.String(), "created_by": "creator-id", "created_on": "2026-12-04T01:02:03Z",
		"modified_by": "modifier-id", "modified_on": "2026-12-05T01:02:03Z",
	})
	return tfsdk.State{Schema: sResp.Schema, Raw: se28OAuthValues(t, r, full, nil)}
}

func TestSE28OAuthConfiguration_SchemaIsValid(t *testing.T) {
	ctx := context.Background()
	rs := resource.SchemaResponse{}
	NewServiceEndpointOAuthConfigurationResource().Schema(ctx, resource.SchemaRequest{}, &rs)
	require.False(t, rs.Diagnostics.HasError(), "%v", rs.Diagnostics)
	assert.False(t, rs.Schema.ValidateImplementation(ctx).HasError())
	assert.True(t, rs.Schema.Attributes["client_secret"].IsSensitive())

	ds := datasource.SchemaResponse{}
	NewServiceEndpointOAuthConfigurationDataSource().Schema(ctx, datasource.SchemaRequest{}, &ds)
	require.False(t, ds.Diagnostics.HasError(), "%v", ds.Diagnostics)
	assert.False(t, ds.Schema.ValidateImplementation(ctx).HasError())
	assert.NotContains(t, ds.Schema.Attributes, "client_secret")
}

func TestSE28OAuthConfiguration_CreateSendsParamsAndBuildsStateWithoutARead(t *testing.T) {
	var sent *serviceendpoint.OAuthConfigurationParams
	// No Get is expected: a read straight after the write may be stale.
	r := se28OAuthResource(t, &se28FakeOAuthClient{create: func(a oauthconfiguration.CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
		sent = a.ConfigurationParams
		return se28OAuthAnswer("cfg"), nil
	}})

	sResp, typ := resourceSchemaAndType(t, r)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(context.Background(), resource.CreateRequest{
		Plan: se28OAuthPlan(t, r, se28OAuthConfigured, []string{"id", "created_by", "created_on", "modified_by", "modified_on"}),
	}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, "cfg", *sent.Name)
	assert.Equal(t, "githubenterprise", *sent.EndpointType)
	assert.Equal(t, "https://ghe.example.com", *sent.Url)
	assert.Equal(t, "client-1", *sent.ClientId)
	assert.Equal(t, "s3cret", *sent.ClientSecret)

	assert.Equal(t, se28OAuthConfigID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "s3cret", stringAttr(t, resp.State, "client_secret").ValueString())
	assert.Equal(t, "creator-id", stringAttr(t, resp.State, "created_by").ValueString())
	assert.Equal(t, "2026-12-04T01:02:03Z", stringAttr(t, resp.State, "created_on").ValueString())
	assert.Equal(t, "modifier-id", stringAttr(t, resp.State, "modified_by").ValueString())
}

func TestSE28OAuthConfiguration_CreateFailures(t *testing.T) {
	for name, answer := range map[string]func(oauthconfiguration.CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error){
		"service error": func(oauthconfiguration.CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
			return nil, errors.New("boom")
		},
		"no id in the answer": func(oauthconfiguration.CreateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
			return &serviceendpoint.OAuthConfiguration{}, nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := se28OAuthResource(t, &se28FakeOAuthClient{create: answer})
			sResp, typ := resourceSchemaAndType(t, r)
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
			r.Create(context.Background(), resource.CreateRequest{
				Plan: se28OAuthPlan(t, r, se28OAuthConfigured, []string{"id", "created_by", "created_on", "modified_by", "modified_on"}),
			}, resp)
			assert.True(t, resp.Diagnostics.HasError())
			assert.True(t, resp.State.Raw.IsNull())
		})
	}
}

// The service refuses an update that carries the URL, client ID or client
// secret, so an update sends the name (and the unchanged type) only.
func TestSE28OAuthConfiguration_UpdateSendsOnlyTheNameAndIgnoresAStaleRead(t *testing.T) {
	var sent *serviceendpoint.OAuthConfigurationParams
	var sentID uuid.UUID
	r := se28OAuthResource(t, &se28FakeOAuthClient{update: func(a oauthconfiguration.UpdateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
		sent = a.ConfigurationParams
		sentID = *a.ConfigurationId
		answer := se28OAuthAnswer("renamed")
		answer.ModifiedBy = &webapi.IdentityRef{Id: converter.String("new-modifier")}
		return answer, nil
	}})

	renamed := se28Merge2(se28OAuthConfigured, map[string]string{"name": "renamed"})
	plan := se28OAuthPlan(t, r, se28Merge2(renamed, map[string]string{
		"id": se28OAuthConfigID.String(), "created_by": "creator-id", "created_on": "2026-12-04T01:02:03Z",
	}), []string{"modified_by", "modified_on"})
	resp := &resource.UpdateResponse{State: se28OAuthState(t, r, se28OAuthConfigured)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: se28OAuthState(t, r, se28OAuthConfigured)}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.NotNil(t, sent)
	assert.Equal(t, se28OAuthConfigID, sentID)
	assert.Equal(t, "renamed", *sent.Name)
	assert.Nil(t, sent.Url)
	assert.Nil(t, sent.ClientId)
	assert.Nil(t, sent.ClientSecret)
	assert.Equal(t, "renamed", stringAttr(t, resp.State, "name").ValueString())
	assert.Equal(t, "new-modifier", stringAttr(t, resp.State, "modified_by").ValueString())
}

func TestSE28OAuthConfiguration_UpdateReportsAFailedWrite(t *testing.T) {
	r := se28OAuthResource(t, &se28FakeOAuthClient{update: func(oauthconfiguration.UpdateOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
		return nil, errors.New("boom")
	}})
	plan := se28OAuthPlan(t, r, se28Merge2(se28OAuthConfigured, map[string]string{
		"id": se28OAuthConfigID.String(), "created_by": "creator-id", "created_on": "2026-12-04T01:02:03Z",
		"modified_by": "modifier-id", "modified_on": "2026-12-05T01:02:03Z",
	}), nil)
	resp := &resource.UpdateResponse{State: se28OAuthState(t, r, se28OAuthConfigured)}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: se28OAuthState(t, r, se28OAuthConfigured)}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestSE28OAuthConfiguration_ReadFollowsTheServiceAndKeepsTheSecret(t *testing.T) {
	answer := se28OAuthAnswer("renamed-outside")
	answer.ClientId = converter.String("rotated-client")
	r := se28OAuthResource(t, &se28FakeOAuthClient{get: func(a oauthconfiguration.GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
		assert.Equal(t, se28OAuthConfigID, *a.ConfigurationId)
		return answer, nil
	}})
	resp := runReadFrom(t, r, se28OAuthState(t, r, se28OAuthConfigured))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "renamed-outside", stringAttr(t, resp.State, "name").ValueString())
	assert.Equal(t, "rotated-client", stringAttr(t, resp.State, "client_id").ValueString())
	assert.Equal(t, "s3cret", stringAttr(t, resp.State, "client_secret").ValueString())
}

func TestSE28OAuthConfiguration_ReadRemovesADeletedConfigurationAndSurfacesOtherErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg     *serviceendpoint.OAuthConfiguration
		err     error
		removed bool
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}, removed: true},
		"empty body": {cfg: &serviceendpoint.OAuthConfiguration{}, removed: true},
		"500":        {err: azuredevops.WrappedError{StatusCode: converter.Int(500)}},
	} {
		t.Run(name, func(t *testing.T) {
			r := se28OAuthResource(t, &se28FakeOAuthClient{get: func(oauthconfiguration.GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
				return tc.cfg, tc.err
			}})
			resp := runReadFrom(t, r, se28OAuthState(t, r, se28OAuthConfigured))
			if tc.removed {
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull())
				return
			}
			assert.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull(), "an error other than not-found must not drop the state")
		})
	}
}

func TestSE28OAuthConfiguration_Delete(t *testing.T) {
	for name, err := range map[string]error{
		"deleted":         nil,
		"already deleted": azuredevops.WrappedError{StatusCode: converter.Int(404)},
	} {
		t.Run(name, func(t *testing.T) {
			var deleted uuid.UUID
			r := se28OAuthResource(t, &se28FakeOAuthClient{del: func(a oauthconfiguration.DeleteOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
				deleted = *a.ConfigurationId
				return nil, err
			}})
			resp := &resource.DeleteResponse{}
			r.Delete(context.Background(), resource.DeleteRequest{State: se28OAuthState(t, r, se28OAuthConfigured)}, resp)
			assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, se28OAuthConfigID, deleted)
		})
	}
	t.Run("failure", func(t *testing.T) {
		r := se28OAuthResource(t, &se28FakeOAuthClient{del: func(oauthconfiguration.DeleteOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
			return nil, azuredevops.WrappedError{StatusCode: converter.Int(500)}
		}})
		resp := &resource.DeleteResponse{}
		r.Delete(context.Background(), resource.DeleteRequest{State: se28OAuthState(t, r, se28OAuthConfigured)}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestSE28OAuthConfiguration_ImportThenRead(t *testing.T) {
	r := se28OAuthResource(t, &se28FakeOAuthClient{get: func(oauthconfiguration.GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
		return se28OAuthAnswer("cfg"), nil
	}})
	imp := runImport(t, r, se28OAuthConfigID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.Equal(t, se28OAuthConfigID.String(), stringAttr(t, read.State, "id").ValueString())
	assert.Equal(t, "cfg", stringAttr(t, read.State, "name").ValueString())
	assert.Equal(t, "client-1", stringAttr(t, read.State, "client_id").ValueString())
	assert.True(t, stringAttr(t, read.State, "client_secret").IsNull(), "the service never returns the secret")

	for _, bad := range []string{"", "not-a-uuid"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func se28OAuthDataSource(t *testing.T, fake *se28FakeOAuthClient) datasource.DataSource {
	t.Helper()
	fake.t = t
	d := NewServiceEndpointOAuthConfigurationDataSource()
	d.(*ServiceEndpointOAuthConfigurationDataSource).client = &client.AggregatedClient{OAuthConfigurationClient: fake, Ctx: context.Background()}
	return d
}

func se28OAuthDataRead(t *testing.T, d datasource.DataSource, id, name string) (tfsdk.State, bool) {
	t.Helper()
	ctx := context.Background()
	sResp := datasource.SchemaResponse{}
	d.Schema(ctx, datasource.SchemaRequest{}, &sResp)
	typ := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	attrs := map[string]tftypes.Value{}
	for n, at := range typ.AttributeTypes {
		attrs[n] = tftypes.NewValue(at, nil)
	}
	if id != "" {
		attrs["id"] = tftypes.NewValue(tftypes.String, id)
	}
	if name != "" {
		attrs["name"] = tftypes.NewValue(tftypes.String, name)
	}
	cfg := tfsdk.Config{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, attrs)}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(typ, nil)}}
	d.Read(ctx, datasource.ReadRequest{Config: cfg}, resp)
	return resp.State, resp.Diagnostics.HasError()
}

func TestSE28OAuthConfigurationDataSource_ByID(t *testing.T) {
	d := se28OAuthDataSource(t, &se28FakeOAuthClient{get: func(a oauthconfiguration.GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
		assert.Equal(t, se28OAuthConfigID, *a.ConfigurationId)
		return se28OAuthAnswer("cfg"), nil
	}})
	state, failed := se28OAuthDataRead(t, d, se28OAuthConfigID.String(), "")
	require.False(t, failed)
	for attr, want := range map[string]string{
		"id": se28OAuthConfigID.String(), "name": "cfg", "endpoint_type": "githubenterprise", "url": "https://ghe.example.com",
		"client_id": "client-1", "created_by": "creator-id", "created_on": "2026-12-04T01:02:03Z",
		"modified_by": "modifier-id", "modified_on": "2026-12-05T01:02:03Z",
	} {
		assert.Equal(t, want, se28DataString(t, state, attr), attr)
	}
}

func TestSE28OAuthConfigurationDataSource_ByName(t *testing.T) {
	other := se28OAuthAnswer("other")
	otherID := uuid.MustParse("77777777-7777-7777-7777-777777777777")
	other.Id = &otherID
	list := func(configs ...*serviceendpoint.OAuthConfiguration) *se28FakeOAuthClient {
		return &se28FakeOAuthClient{list: func(oauthconfiguration.ListOAuthConfigurationsArgs) (*[]serviceendpoint.OAuthConfiguration, error) {
			out := []serviceendpoint.OAuthConfiguration{}
			for _, c := range configs {
				out = append(out, *c)
			}
			return &out, nil
		}}
	}

	t.Run("one match", func(t *testing.T) {
		state, failed := se28OAuthDataRead(t, se28OAuthDataSource(t, list(other, se28OAuthAnswer("cfg"))), "", "cfg")
		require.False(t, failed)
		assert.Equal(t, se28OAuthConfigID.String(), se28DataString(t, state, "id"))
	})
	t.Run("no match", func(t *testing.T) {
		_, failed := se28OAuthDataRead(t, se28OAuthDataSource(t, list(other)), "", "cfg")
		assert.True(t, failed)
	})
	t.Run("ambiguous", func(t *testing.T) {
		_, failed := se28OAuthDataRead(t, se28OAuthDataSource(t, list(se28OAuthAnswer("cfg"), se28OAuthAnswer("cfg"))), "", "cfg")
		assert.True(t, failed)
	})
	t.Run("list failure", func(t *testing.T) {
		d := se28OAuthDataSource(t, &se28FakeOAuthClient{list: func(oauthconfiguration.ListOAuthConfigurationsArgs) (*[]serviceendpoint.OAuthConfiguration, error) {
			return nil, errors.New("boom")
		}})
		_, failed := se28OAuthDataRead(t, d, "", "cfg")
		assert.True(t, failed)
	})
}

func TestSE28OAuthConfigurationDataSource_ByIDFailures(t *testing.T) {
	notFound := se28OAuthDataSource(t, &se28FakeOAuthClient{get: func(oauthconfiguration.GetOAuthConfigurationArgs) (*serviceendpoint.OAuthConfiguration, error) {
		return nil, azuredevops.WrappedError{StatusCode: converter.Int(404)}
	}})
	_, failed := se28OAuthDataRead(t, notFound, se28OAuthConfigID.String(), "")
	assert.True(t, failed)

	_, failed = se28OAuthDataRead(t, se28OAuthDataSource(t, &se28FakeOAuthClient{}), "not-a-uuid", "")
	assert.True(t, failed, "an ID that is not a UUID never reaches the service")
}

// The GitHub App scheme cannot be created through the API (the service wants
// an installation ID and signature minted by the interactive installation
// handshake), so an endpoint that uses it is read and never rewritten.
func TestSE28GitHubEnterpriseCloud_AppSchemeEndpointIsReadButNotUpdated(t *testing.T) {
	tc := se28Cases()[2]
	appEndpoint := func() *serviceendpoint.ServiceEndpoint {
		return &serviceendpoint.ServiceEndpoint{
			Id: &importTestEndpointID, Name: converter.String("ep-ghec"), Type: converter.String("githubproximapipelines"),
			Description: converter.String("ghec desc"), Url: converter.String("https://acme.ghe.com"),
			Authorization: &serviceendpoint.EndpointAuthorization{
				Scheme:     converter.String("InstallationToken"),
				Parameters: &map[string]string{"installationName": "acme-org", "ConfigurationId": "44444444-4444-4444-4444-444444444444"},
			},
		}
	}

	r, se := se28NewResource(t, tc)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(appEndpoint(), nil)
	read := runReadFrom(t, r, se28State(t, tc, r, tc.config))
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.Equal(t, "acme-org", stringAttr(t, read.State, "installation_name").ValueString())

	// No UpdateServiceEndpoint call is expected.
	state := tfsdk.State{Schema: read.State.Schema, Raw: read.State.Raw}
	resp := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{Plan: se28UpdatePlan(t, tc, r, tc.updated), State: state}, resp)
	assert.True(t, resp.Diagnostics.HasError())
}

func TestSE28GitHubEnterpriseCloud_RequiresAnOAuthConfiguration(t *testing.T) {
	r := NewServiceEndpointGitHubEnterpriseCloudResource()
	sResp, _ := resourceSchemaAndType(t, r)
	assert.True(t, sResp.Schema.Attributes["oauth_configuration_id"].IsRequired())
	assert.True(t, sResp.Schema.Attributes["installation_name"].IsComputed())
	assert.False(t, sResp.Schema.Attributes["installation_name"].IsOptional())
}
