//go:build all || resource_repositorypolicy_secrets_scanning

package repository

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// ── typed fixtures: the state of the resources as the tests write it ─────────

// secretsScanningModel is the state model of the secrets scanning resources
// and data sources.
type secretsScanningModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Blocking            types.Bool   `tfsdk:"blocking"`
	RepositoryIDs       types.List   `tfsdk:"repository_ids"`
	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

// secretsScanningFlavour names one of the two secrets scanning policy types.
type secretsScanningFlavour struct {
	typeName string // the Terraform type name, shared by resource and data source
	typeID   uuid.UUID
	label    string // used in diagnostics
}

var (
	secretsScanningPrimary = secretsScanningFlavour{
		typeName: "betterado_repository_policy_secrets_scanning",
		typeID:   SecretsScanning,
		label:    "repository policy secrets scanning",
	}
	secretsScanningAlternate = secretsScanningFlavour{
		typeName: "betterado_repository_policy_secrets_scanning_alt",
		typeID:   SecretsScanningAlt,
		label:    "repository policy secrets scanning (alt)",
	}
)

const (
	secretsScanningTestProject = "11111111-1111-1111-1111-111111111111"
	secretsScanningTestRepo    = "22222222-2222-2222-2222-222222222222"
)

// secretsScanningTestFlavours runs a test body once for each of the two policy types.
func secretsScanningTestFlavours(t *testing.T, body func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, newDataSource func() datasource.DataSource)) {
	t.Helper()
	t.Run("primary", func(t *testing.T) {
		body(t, secretsScanningPrimary, NewSecretsScanningResource, NewSecretsScanningDataSource)
	})
	t.Run("alt", func(t *testing.T) {
		body(t, secretsScanningAlternate, NewSecretsScanningAltResource, NewSecretsScanningAltDataSource)
	})
}

// secretsScanningTestAPI is the configuration the service returns after a write.
func secretsScanningTestAPI(flavour secretsScanningFlavour, id, revision int, enabled bool) *policy.PolicyConfiguration {
	typeID := flavour.typeID
	name := "Ada Lovelace"
	return &policy.PolicyConfiguration{
		Id:                  &id,
		Revision:            &revision,
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           &enabled,
		IsBlocking:          boolPtr(true),
		IsEnterpriseManaged: boolPtr(false),
		CreatedBy:           &webapi.IdentityRef{DisplayName: &name},
		CreatedDate:         &azuredevops.Time{Time: time.Date(2026, 12, 4, 9, 30, 0, 0, time.UTC)},
		Settings: map[string]interface{}{
			"scope": []interface{}{map[string]interface{}{"repositoryId": secretsScanningTestRepo}},
		},
	}
}

func secretsScanningTestPlan(enabled bool) secretsScanningModel {
	return secretsScanningModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(secretsScanningTestProject),
		Enabled:             types.BoolValue(enabled),
		Blocking:            types.BoolValue(true),
		RepositoryIDs:       types.ListValueMust(types.StringType, []attr.Value{types.StringValue(secretsScanningTestRepo)}),
		IsEnterpriseManaged: types.BoolUnknown(),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
	}
}

type secretsScanningTestHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema schema.Schema
}

func newSecretsScanningTestHarness(t *testing.T, newResource func() resource.Resource) secretsScanningTestHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	r := newResource()
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{
		ProviderData: &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()},
	}, &resource.ConfigureResponse{})
	var sresp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sresp)
	require.False(t, sresp.Diagnostics.HasError(), "%v", sresp.Diagnostics)
	return secretsScanningTestHarness{r: r, mock: mock, schema: sresp.Schema}
}

func (h secretsScanningTestHarness) state(t *testing.T, m secretsScanningModel) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema}
	require.False(t, st.Set(context.Background(), m).HasError())
	return st
}

func TestUnitSecretsScanning_Metadata(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, newDataSource func() datasource.DataSource) {
		var rmeta resource.MetadataResponse
		newResource().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &rmeta)
		var dmeta datasource.MetadataResponse
		newDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &dmeta)
		assert.Equal(t, flavour.typeName, rmeta.TypeName)
		assert.Equal(t, flavour.typeName, dmeta.TypeName)
	})
}

func TestUnitSecretsScanning_Create_BuildsStateFromTheWriteResponse(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, _ func() datasource.DataSource) {
		h := newSecretsScanningTestHarness(t, newResource)
		var sent *policy.PolicyConfiguration
		h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a policy.CreatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				sent = a.Configuration
				assert.Equal(t, secretsScanningTestProject, *a.Project)
				return secretsScanningTestAPI(flavour, 41, 1, true), nil
			},
		)
		// A read straight after the write can serve the previous revision, so Create must not issue one.
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

		plan := h.state(t, secretsScanningTestPlan(true))
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
		h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		require.NotNil(t, sent)
		assert.Equal(t, flavour.typeID, *sent.Type.Id)
		assert.True(t, *sent.IsEnabled)
		assert.True(t, *sent.IsBlocking)
		assert.Nil(t, sent.IsEnterpriseManaged, "an unset is_enterprise_managed is not sent")
		scope := sent.Settings.(map[string]interface{})["scope"].([]map[string]interface{})
		require.Len(t, scope, 1)
		assert.Equal(t, secretsScanningTestRepo, scope[0]["repositoryId"])

		var got secretsScanningModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "41", got.ID.ValueString())
		assert.Equal(t, int64(1), got.Revision.ValueInt64())
		assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())
		assert.Equal(t, "2026-12-04T09:30:00Z", got.CreatedDate.ValueString())
		assert.False(t, got.IsEnterpriseManaged.ValueBool())
		var ids []string
		require.False(t, got.RepositoryIDs.ElementsAs(context.Background(), &ids, false).HasError())
		assert.Equal(t, []string{secretsScanningTestRepo}, ids)
	})
}

func TestUnitSecretsScanning_Create_ProjectWideScopeAndServiceErrors(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, _ func() datasource.DataSource) {
		h := newSecretsScanningTestHarness(t, newResource)
		h.mock.EXPECT().CreatePolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF402455: licence required"))

		m := secretsScanningTestPlan(true)
		m.RepositoryIDs = types.ListValueMust(types.StringType, nil)
		plan := h.state(t, m)
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: h.schema}}
		h.r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "licence required", "the service's message reaches the user")
		assert.True(t, resp.State.Raw.IsNull(), "a failed create leaves no state")
	})
}

func TestUnitSecretsScanning_Update_BuildsStateFromTheWriteResponse(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, _ func() datasource.DataSource) {
		h := newSecretsScanningTestHarness(t, newResource)
		var sent *policy.PolicyConfiguration
		h.mock.EXPECT().UpdatePolicyConfiguration(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a policy.UpdatePolicyConfigurationArgs) (*policy.PolicyConfiguration, error) {
				sent = a.Configuration
				assert.Equal(t, 41, *a.ConfigurationId)
				return secretsScanningTestAPI(flavour, 41, 2, false), nil
			},
		)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Times(0)

		prior := secretsScanningTestPlan(true)
		prior.ID = types.StringValue("41")
		prior.IsEnterpriseManaged = types.BoolValue(false)
		prior.Revision = types.Int64Value(1)
		prior.CreatedBy = types.StringValue("Ada Lovelace")
		prior.CreatedDate = types.StringValue("2026-12-04T09:00:00Z")
		state := h.state(t, prior)

		next := secretsScanningTestPlan(false)
		next.IsEnterpriseManaged = types.BoolValue(false)
		plan := h.state(t, next)

		resp := &resource.UpdateResponse{State: state}
		h.r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: h.schema, Raw: plan.Raw}, State: state}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

		require.NotNil(t, sent)
		assert.Equal(t, 41, *sent.Id)
		assert.False(t, *sent.IsEnabled)
		var got secretsScanningModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.False(t, got.Enabled.ValueBool(), "the new value comes from the write response")
		assert.Equal(t, int64(2), got.Revision.ValueInt64())
	})
}

func TestUnitSecretsScanning_Read_NotFoundAndDeletedRemoveTheResource(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, _ func() datasource.DataSource) {
		status := http.StatusNotFound
		deleted := secretsScanningTestAPI(flavour, 41, 1, true)
		deleted.IsDeleted = boolPtr(true)
		for name, tc := range map[string]struct {
			pc  *policy.PolicyConfiguration
			err error
		}{
			"404":     {nil, azuredevops.WrappedError{StatusCode: &status}},
			"deleted": {deleted, nil},
		} {
			t.Run(name, func(t *testing.T) {
				h := newSecretsScanningTestHarness(t, newResource)
				h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(tc.pc, tc.err)
				m := secretsScanningTestPlan(true)
				m.ID = types.StringValue("41")
				state := h.state(t, m)
				resp := &resource.ReadResponse{State: state}
				h.r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
				require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull(), "the resource is dropped from state")
			})
		}
	})
}

func TestUnitSecretsScanning_Read_OtherErrorsAreNotTreatedAsGone(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, _ func() datasource.DataSource) {
		h := newSecretsScanningTestHarness(t, newResource)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		m := secretsScanningTestPlan(true)
		m.ID = types.StringValue("41")
		state := h.state(t, m)
		resp := &resource.ReadResponse{State: state}
		h.r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestUnitSecretsScanning_Read_RefusesAConfigurationOfAnotherPolicyType(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, _ func() datasource.DataSource) {
		other := secretsScanningAlternate
		if flavour == secretsScanningAlternate {
			other = secretsScanningPrimary
		}
		h := newSecretsScanningTestHarness(t, newResource)
		h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(secretsScanningTestAPI(other, 41, 1, true), nil)
		m := secretsScanningTestPlan(true)
		m.ID = types.StringValue("41")
		state := h.state(t, m)
		resp := &resource.ReadResponse{State: state}
		h.r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Unexpected policy type", resp.Diagnostics.Errors()[0].Summary())
	})
}

func TestUnitSecretsScanning_Delete_ToleratesAnAlreadyDeletedPolicy(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, newResource func() resource.Resource, _ func() datasource.DataSource) {
		status := http.StatusNotFound
		for name, tc := range map[string]struct {
			err     error
			wantErr bool
		}{
			"ok":        {nil, false},
			"not found": {azuredevops.WrappedError{StatusCode: &status}, false},
			"other":     {errors.New("boom"), true},
		} {
			t.Run(name, func(t *testing.T) {
				h := newSecretsScanningTestHarness(t, newResource)
				h.mock.EXPECT().DeletePolicyConfiguration(gomock.Any(), gomock.Any()).Return(tc.err)
				m := secretsScanningTestPlan(true)
				m.ID = types.StringValue("41")
				state := h.state(t, m)
				resp := &resource.DeleteResponse{State: state}
				h.r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
				assert.Equal(t, tc.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			})
		}
	})
}

func TestUnitSecretsScanning_DataSource_ReadsAndChecksTheType(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, flavour secretsScanningFlavour, _ func() resource.Resource, newDataSource func() datasource.DataSource) {
		read := func(t *testing.T, pc *policy.PolicyConfiguration, err error, id string) (*datasource.ReadResponse, secretsScanningModel) {
			t.Helper()
			mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
			if pc != nil || err != nil {
				mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, err)
			}
			ds := newDataSource()
			ds.(datasource.DataSourceWithConfigure).Configure(context.Background(), datasource.ConfigureRequest{
				ProviderData: &client.AggregatedClient{PolicyClient: mock, Ctx: context.Background()},
			}, &datasource.ConfigureResponse{})
			var sresp datasource.SchemaResponse
			ds.Schema(context.Background(), datasource.SchemaRequest{}, &sresp)
			s := sresp.Schema
			objType := s.Type().TerraformType(context.Background()).(tftypes.Object)
			values := map[string]tftypes.Value{}
			for name, typ := range objType.AttributeTypes {
				values[name] = tftypes.NewValue(typ, nil)
			}
			values["id"] = tftypes.NewValue(tftypes.String, id)
			values["project_id"] = tftypes.NewValue(tftypes.String, secretsScanningTestProject)
			resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(objType, nil)}}
			ds.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: tftypes.NewValue(objType, values)}}, resp)
			var got secretsScanningModel
			if !resp.Diagnostics.HasError() {
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
			}
			return resp, got
		}

		resp, got := read(t, secretsScanningTestAPI(flavour, 41, 4, true), nil, "41")
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "41", got.ID.ValueString())
		assert.Equal(t, int64(4), got.Revision.ValueInt64())
		assert.True(t, got.Enabled.ValueBool())
		assert.Equal(t, "Ada Lovelace", got.CreatedBy.ValueString())

		other := secretsScanningAlternate
		if flavour == secretsScanningAlternate {
			other = secretsScanningPrimary
		}
		resp, _ = read(t, secretsScanningTestAPI(other, 41, 4, true), nil, "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Unexpected policy type", resp.Diagnostics.Errors()[0].Summary())

		status := http.StatusNotFound
		resp, _ = read(t, nil, azuredevops.WrappedError{StatusCode: &status}, "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.Equal(t, "Policy configuration not found", resp.Diagnostics.Errors()[0].Summary())

		resp, _ = read(t, nil, errors.New("boom"), "41")
		require.True(t, resp.Diagnostics.HasError())
		assert.NotEqual(t, "Policy configuration not found", resp.Diagnostics.Errors()[0].Summary())

		resp, _ = read(t, nil, nil, "abc") // no API call is expected
		require.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitSecretsScanning_SchemaMatchesTheOtherRepositoryPolicies(t *testing.T) {
	secretsScanningTestFlavours(t, func(t *testing.T, _ secretsScanningFlavour, newResource func() resource.Resource, newDataSource func() datasource.DataSource) {
		var rs resource.SchemaResponse
		newResource().Schema(context.Background(), resource.SchemaRequest{}, &rs)
		assert.True(t, rs.Schema.Attributes["project_id"].IsRequired())
		for _, n := range []string{"id", "revision", "created_by", "created_date"} {
			assert.True(t, rs.Schema.Attributes[n].IsComputed(), n)
			assert.False(t, rs.Schema.Attributes[n].IsOptional(), n)
		}
		for _, n := range []string{"enabled", "blocking", "repository_ids", "is_enterprise_managed"} {
			assert.True(t, rs.Schema.Attributes[n].IsOptional(), n)
			assert.True(t, rs.Schema.Attributes[n].IsComputed(), n)
		}

		var ds datasource.SchemaResponse
		newDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &ds)
		for _, n := range []string{"id", "project_id"} {
			assert.True(t, ds.Schema.Attributes[n].IsRequired(), n)
		}
		for n := range rs.Schema.Attributes {
			a, ok := ds.Schema.Attributes[n]
			require.True(t, ok, "data source lacks %s", n)
			if n != "id" && n != "project_id" {
				assert.True(t, a.IsComputed() && !a.IsOptional(), n)
			}
		}
	})
}
