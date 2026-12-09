//go:build all || work

package work

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// The private state that records what a setting held before Terraform adopted
// it cannot be built outside the framework, so the create and destroy of the
// resources that adopt a setting are driven through a real provider server.

type workAdoptionTestProvider struct {
	agg  *client.AggregatedClient
	ctor func() resource.Resource
}

func (p *workAdoptionTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p *workAdoptionTestProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{}
}

func (p *workAdoptionTestProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.agg
	resp.DataSourceData = p.agg
}

func (p *workAdoptionTestProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{p.ctor}
}

func (p *workAdoptionTestProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}

// workAdoptionHarness applies one resource type through the framework server.
type workAdoptionHarness struct {
	t        *testing.T
	server   tfprotov6.ProviderServer
	typeName string
	objType  tftypes.Object
}

func newWorkAdoptionHarness(t *testing.T, typeName string, agg *client.AggregatedClient, ctor func() resource.Resource) *workAdoptionHarness {
	t.Helper()
	ctx := context.Background()
	server := providerserver.NewProtocol6(&workAdoptionTestProvider{agg: agg, ctor: ctor})()
	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)
	resourceSchema, ok := schemaResp.ResourceSchemas[typeName]
	require.True(t, ok, "the provider serves no %s", typeName)
	objType, ok := resourceSchema.ValueType().(tftypes.Object)
	require.True(t, ok)

	providerType := schemaResp.Provider.ValueType()
	providerCfg, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
	require.NoError(t, err)
	cfgResp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerCfg})
	require.NoError(t, err)
	require.Empty(t, cfgResp.Diagnostics)
	return &workAdoptionHarness{t: t, server: server, typeName: typeName, objType: objType}
}

func (h *workAdoptionHarness) dyn(v tftypes.Value) *tfprotov6.DynamicValue {
	h.t.Helper()
	d, err := tfprotov6.NewDynamicValue(h.objType, v)
	require.NoError(h.t, err)
	return &d
}

func (h *workAdoptionHarness) null() tftypes.Value { return tftypes.NewValue(h.objType, nil) }

// create applies planned as a create. It returns the new state (null when the
// provider kept none), the private state and the diagnostics, error or not.
func (h *workAdoptionHarness) create(ctx context.Context, planned tftypes.Value) (tftypes.Value, []byte, diag.Diagnostics) {
	h.t.Helper()
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: h.typeName, PriorState: h.dyn(h.null()), PlannedState: h.dyn(planned), Config: h.dyn(planned),
	})
	require.NoError(h.t, err)
	state := h.null()
	if applied.NewState != nil {
		state, err = applied.NewState.Unmarshal(h.objType)
		require.NoError(h.t, err)
	}
	return state, applied.Private, workAdoptionDiags(applied.Diagnostics)
}

// destroy applies a delete of state with the private state a create returned.
func (h *workAdoptionHarness) destroy(ctx context.Context, state tftypes.Value, private []byte) diag.Diagnostics {
	h.t.Helper()
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: h.typeName, PriorState: h.dyn(state), PlannedState: h.dyn(h.null()),
		Config: h.dyn(h.null()), PlannedPrivate: private,
	})
	require.NoError(h.t, err)
	return workAdoptionDiags(applied.Diagnostics)
}

func workAdoptionDiags(in []*tfprotov6.Diagnostic) diag.Diagnostics {
	var out diag.Diagnostics
	for _, d := range in {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			out.AddError(d.Summary, d.Detail)
		} else {
			out.AddWarning(d.Summary, d.Detail)
		}
	}
	return out
}
