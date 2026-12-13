//go:build all

package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/policy/policybase/policytest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The cases every repository policy shares, because they are behaviour of
// policybase and not of any one policy type. A type's own file keeps what
// depends on its settings: expand, flatten and the settings of its writes.

const sharedTestProject = "11111111-1111-1111-1111-111111111111"

// sharedPolicy describes one repository policy type to the shared cases.
type sharedPolicy struct {
	name  string
	spec  policybase.Spec
	model func() any
	api   func(id, revision int) *policy.PolicyConfiguration
}

func sharedPolicies() []sharedPolicy {
	return []sharedPolicy{
		{
			name: "AuthorEmailPatterns", spec: authorEmailPatternsSpec,
			model: func() any { return authorEmailTestModel("*@example.com") },
			api:   func(id, rev int) *policy.PolicyConfiguration { return authorEmailTestAPI(id, rev, "*@example.com") },
		},
		{
			name: "CheckCredentials", spec: checkCredentialsSpec,
			model: func() any { return checkCredentialsTestModel() },
			api:   checkCredentialsTestAPI,
		},
		{
			name: "EnforceConsistentCase", spec: enforceConsistentCaseSpec,
			model: func() any { return enforceCaseTestModel(true) },
			api:   func(id, rev int) *policy.PolicyConfiguration { return enforceCaseTestAPI(id, rev, true) },
		},
		{
			name: "FilePathPatterns", spec: filePathPatternsSpec,
			model: func() any { return filePathPatternTestModel("*.exe") },
			api:   func(id, rev int) *policy.PolicyConfiguration { return filePathPatternTestAPI(id, rev, "*.exe") },
		},
		{
			name: "MaxFileSize", spec: maxFileSizeSpec,
			model: func() any { return maxFileSizeTestModel(1) },
			api:   func(id, rev int) *policy.PolicyConfiguration { return maxFileSizeTestAPI(id, rev, 1048576) },
		},
		{
			name: "MaxPathLength", spec: maxPathLengthSpec,
			model: func() any { return maxPathLengthTestModel(260) },
			api:   func(id, rev int) *policy.PolicyConfiguration { return maxPathLengthTestAPI(id, rev, 260) },
		},
		{
			name: "ReservedNames", spec: reservedNamesSpec,
			model: func() any { return reservedNamesTestModel() },
			api:   func(id, rev int) *policy.PolicyConfiguration { return reservedNamesTestAPI(id, rev, true) },
		},
	}
}

// forEachSharedPolicy runs one subtest per policy type.
func forEachSharedPolicy(t *testing.T, fn func(t *testing.T, p sharedPolicy)) {
	t.Helper()
	for _, p := range sharedPolicies() {
		t.Run(p.name, func(t *testing.T) { fn(t, p) })
	}
}

type sharedHarness struct {
	r      resource.Resource
	mock   *azdosdkmocks.MockPolicyClient
	schema resource.SchemaResponse
}

func newSharedHarness(t *testing.T, p sharedPolicy) sharedHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	r := policytest.NewResource(p.spec, &client.AggregatedClient{PolicyClient: mock})
	h := sharedHarness{r: r, mock: mock}
	r.Schema(context.Background(), resource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

// state is model as a state, with overrides applied to top-level attributes.
func (h sharedHarness) state(t *testing.T, model any, overrides map[string]attr.Value) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: h.schema.Schema}
	require.False(t, st.Set(context.Background(), model).HasError())
	for name, v := range overrides {
		require.False(t, st.SetAttribute(context.Background(), path.Root(name), v).HasError(), name)
	}
	return st
}

func statusError(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func TestUnitRepositoryPolicy_Read_NotFoundRemovesAndOtherErrorsSurface(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		id := map[string]attr.Value{"id": types.StringValue("41")}
		t.Run("404 removes the resource", func(t *testing.T) {
			h := newSharedHarness(t, p)
			h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, statusError(404))
			resp := &resource.ReadResponse{State: h.state(t, p.model(), id)}
			h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, p.model(), id)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
		t.Run("a 500 is a diagnostic and keeps the state", func(t *testing.T) {
			h := newSharedHarness(t, p)
			h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, statusError(500))
			resp := &resource.ReadResponse{State: h.state(t, p.model(), id)}
			h.r.Read(context.Background(), resource.ReadRequest{State: h.state(t, p.model(), id)}, resp)
			require.True(t, resp.Diagnostics.HasError())
			assert.False(t, resp.State.Raw.IsNull())
		})
	})
}

func TestUnitRepositoryPolicy_Expand_SendsEnterpriseFlagOnlyWhenSet(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		h := newSharedHarness(t, p)
		expand := func(flag types.Bool) *policy.PolicyConfiguration {
			var obj types.Object
			st := h.state(t, p.model(), map[string]attr.Value{"is_enterprise_managed": flag})
			require.False(t, st.Get(context.Background(), &obj).HasError())
			pc, _, diags := policytest.Expand(context.Background(), p.spec, obj)
			require.False(t, diags.HasError(), "%v", diags)
			return pc
		}

		assert.Nil(t, expand(types.BoolUnknown()).IsEnterpriseManaged, "an unset flag keeps the service's value")

		pc := expand(types.BoolValue(false))
		require.NotNil(t, pc.IsEnterpriseManaged)
		assert.False(t, *pc.IsEnterpriseManaged)
	})
}

func TestUnitRepositoryPolicy_Schema_NewAttributes(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		attrs := newSharedHarness(t, p).schema.Schema.Attributes
		for _, name := range []string{"revision", "created_by", "created_date"} {
			a := attrs[name]
			require.NotNil(t, a, name)
			assert.True(t, a.IsComputed(), name)
			assert.False(t, a.IsOptional(), name)
		}
		a := attrs["is_enterprise_managed"]
		require.NotNil(t, a)
		assert.True(t, a.IsOptional() && a.IsComputed())
	})
}

type sharedDataHarness struct {
	d      datasource.DataSource
	mock   *azdosdkmocks.MockPolicyClient
	schema datasource.SchemaResponse
}

func newSharedDataHarness(t *testing.T, p sharedPolicy) sharedDataHarness {
	t.Helper()
	mock := azdosdkmocks.NewMockPolicyClient(gomock.NewController(t))
	d := policytest.NewDataSource(p.spec, &client.AggregatedClient{PolicyClient: mock})
	h := sharedDataHarness{d: d, mock: mock}
	d.Schema(context.Background(), datasource.SchemaRequest{}, &h.schema)
	require.False(t, h.schema.Diagnostics.HasError(), "%v", h.schema.Diagnostics)
	return h
}

// read runs the data source with only id and project_id configured.
func (h sharedDataHarness) read(t *testing.T, id string) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	st := tfsdk.State{Schema: h.schema.Schema, Raw: tftypes.NewValue(h.schema.Schema.Type().TerraformType(ctx), nil)}
	require.False(t, st.SetAttribute(ctx, path.Root("id"), types.StringValue(id)).HasError())
	require.False(t, st.SetAttribute(ctx, path.Root("project_id"), types.StringValue(sharedTestProject)).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: h.schema.Schema}}
	h.d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: h.schema.Schema, Raw: st.Raw}}, resp)
	return resp
}

func TestUnitRepositoryPolicyDataSource_RefusesBadInput(t *testing.T) {
	forEachSharedPolicy(t, func(t *testing.T, p sharedPolicy) {
		other := p.api(41, 1)
		otherType := uuid.MustParse("00000000-0000-4000-8000-000000000001") // a type no spec uses
		other.Type = &policy.PolicyTypeRef{Id: &otherType}
		untyped := p.api(41, 1)
		untyped.Type = nil
		deleted := p.api(41, 1)
		deleted.IsDeleted = boolPtr(true)

		for name, pc := range map[string]*policy.PolicyConfiguration{
			"another policy type": other, "no type": untyped, "deleted": deleted, "nil": nil,
		} {
			t.Run(name, func(t *testing.T) {
				h := newSharedDataHarness(t, p)
				h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(pc, nil)
				assert.True(t, h.read(t, "41").Diagnostics.HasError())
			})
		}
		t.Run("not found", func(t *testing.T) {
			h := newSharedDataHarness(t, p)
			h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, statusError(404))
			resp := h.read(t, "41")
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
		})
		t.Run("server error", func(t *testing.T) {
			h := newSharedDataHarness(t, p)
			h.mock.EXPECT().GetPolicyConfiguration(gomock.Any(), gomock.Any()).Return(nil, statusError(500))
			assert.True(t, h.read(t, "41").Diagnostics.HasError())
		})
		t.Run("id is not an integer", func(t *testing.T) {
			assert.True(t, newSharedDataHarness(t, p).read(t, "abc").Diagnostics.HasError())
		})
	})
}
