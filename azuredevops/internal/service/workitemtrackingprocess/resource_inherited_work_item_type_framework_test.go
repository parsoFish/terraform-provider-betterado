//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	inheritedWitTestProcessID = "11111111-2222-3333-4444-555555555555"
	inheritedWitTestRefName   = "Microsoft.VSTS.WorkItemTypes.Epic"
	inheritedWitTestTypeName  = "betterado_workitemtrackingprocess_inherited_workitemtype"
	// The process-specific reference name of the inherited type a customization of the system type creates.
	inheritedWitTestInheritedRef = "Custom.Epic"
)

// ── a real provider server around the resource ───────────────────────────────
//
// The private state (where the original values are recorded) cannot be built outside the
// framework, so create / update / delete are driven through the framework's protocol server.

type inheritedWitTestProvider struct{ agg *client.AggregatedClient }

func (p *inheritedWitTestProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "betterado"
}

func (p *inheritedWitTestProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{}
}

func (p *inheritedWitTestProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.agg
}

func (p *inheritedWitTestProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewInheritedWorkItemTypeResource}
}

func (p *inheritedWitTestProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return nil
}

type inheritedWitHarness struct {
	t       *testing.T
	server  tfprotov6.ProviderServer
	objType tftypes.Object
	mock    *azdosdkmocks.MockWorkitemtrackingprocessClient
}

func newInheritedWitHarness(t *testing.T) *inheritedWitHarness {
	t.Helper()
	ctx := context.Background()
	mock := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
	agg := &client.AggregatedClient{WorkItemTrackingProcessClient: mock}
	server := providerserver.NewProtocol6(&inheritedWitTestProvider{agg: agg})()

	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)
	require.Empty(t, schemaResp.Diagnostics)
	resourceSchema, ok := schemaResp.ResourceSchemas[inheritedWitTestTypeName]
	require.True(t, ok)
	objType, ok := resourceSchema.ValueType().(tftypes.Object)
	require.True(t, ok)

	providerType := schemaResp.Provider.ValueType()
	providerCfg, err := tfprotov6.NewDynamicValue(providerType, tftypes.NewValue(providerType, map[string]tftypes.Value{}))
	require.NoError(t, err)
	cfgResp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerCfg})
	require.NoError(t, err)
	require.Empty(t, cfgResp.Diagnostics)

	return &inheritedWitHarness{t: t, server: server, objType: objType, mock: mock}
}

func (h *inheritedWitHarness) dyn(v tftypes.Value) *tfprotov6.DynamicValue {
	h.t.Helper()
	d, err := tfprotov6.NewDynamicValue(h.objType, v)
	require.NoError(h.t, err)
	return &d
}

func (h *inheritedWitHarness) null() tftypes.Value { return tftypes.NewValue(h.objType, nil) }

func (h *inheritedWitHarness) config(vals map[string]tftypes.Value) tftypes.Value {
	return rawObject(h.t, h.objType, vals)
}

func inheritedWitTestConfig(extra map[string]tftypes.Value) map[string]tftypes.Value {
	cfg := map[string]tftypes.Value{
		"process_id":     tftypes.NewValue(tftypes.String, inheritedWitTestProcessID),
		"reference_name": tftypes.NewValue(tftypes.String, inheritedWitTestRefName),
	}
	for k, v := range extra {
		cfg[k] = v
	}
	return cfg
}

func inheritedWitDiagSummaries(diags []*tfprotov6.Diagnostic) []string {
	out := []string{}
	for _, d := range diags {
		out = append(out, d.Summary)
	}
	return out
}

// apply plans and applies a change from prior (null for a create) to config, returning the new
// state and the private state, as Terraform would.
func (h *inheritedWitHarness) apply(prior tftypes.Value, privatePrior []byte, config tftypes.Value) (tftypes.Value, []byte, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	ctx := context.Background()
	proposed := h.proposedNew(prior, config)
	plan, err := h.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: inheritedWitTestTypeName, PriorState: h.dyn(prior), ProposedNewState: h.dyn(proposed), Config: h.dyn(config), PriorPrivate: privatePrior,
	})
	require.NoError(h.t, err)
	require.Empty(h.t, plan.Diagnostics)
	applied, err := h.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: inheritedWitTestTypeName, PriorState: h.dyn(prior), PlannedState: plan.PlannedState, Config: h.dyn(config), PlannedPrivate: plan.PlannedPrivate,
	})
	require.NoError(h.t, err)
	if len(applied.Diagnostics) > 0 {
		return prior, privatePrior, applied.Diagnostics
	}
	newState, err := applied.NewState.Unmarshal(h.objType)
	require.NoError(h.t, err)
	return newState, applied.Private, nil
}

// proposedNew approximates Terraform core's proposed new state: configured values, and the
// prior value for every unconfigured attribute.
func (h *inheritedWitHarness) proposedNew(prior, config tftypes.Value) tftypes.Value {
	h.t.Helper()
	cfg := map[string]tftypes.Value{}
	require.NoError(h.t, config.As(&cfg))
	merged := map[string]tftypes.Value{}
	var priorVals map[string]tftypes.Value
	if !prior.IsNull() {
		require.NoError(h.t, prior.As(&priorVals))
	}
	for name, typ := range h.objType.AttributeTypes {
		switch {
		case !cfg[name].IsNull():
			merged[name] = cfg[name]
		case priorVals != nil:
			merged[name] = priorVals[name]
		default:
			merged[name] = tftypes.NewValue(typ, nil)
		}
	}
	return tftypes.NewValue(h.objType, merged)
}

func (h *inheritedWitHarness) destroy(prior tftypes.Value, privatePrior []byte) []*tfprotov6.Diagnostic {
	h.t.Helper()
	applied, err := h.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: inheritedWitTestTypeName, PriorState: h.dyn(prior), PlannedState: h.dyn(h.null()), Config: h.dyn(h.null()), PlannedPrivate: privatePrior,
	})
	require.NoError(h.t, err)
	return applied.Diagnostics
}

// inheritedWitTestWIT is a work item type as the service shows it: the system type, or (with
// inheritedRef set) the inherited type a customization of it creates.
func inheritedWitTestWIT(color, description, icon string, disabled *bool, customization workitemtrackingprocess.CustomizationType) *workitemtrackingprocess.ProcessWorkItemType {
	wit := &workitemtrackingprocess.ProcessWorkItemType{
		ReferenceName: strPtr(inheritedWitTestRefName), Name: strPtr("Epic"), Color: strPtr(color), Icon: strPtr(icon),
		IsDisabled: disabled, Customization: &customization, Url: strPtr("https://example.invalid/wit"),
	}
	if description != "" {
		wit.Description = strPtr(description)
	}
	return wit
}

func inheritedWitTestInherited(color, description, icon string, disabled *bool) *workitemtrackingprocess.ProcessWorkItemType {
	wit := inheritedWitTestWIT(color, description, icon, disabled, workitemtrackingprocess.CustomizationTypeValues.Inherited)
	wit.ReferenceName = strPtr(inheritedWitTestInheritedRef)
	wit.Inherits = strPtr(inheritedWitTestRefName)
	return wit
}

func inheritedWitTestSystem() *workitemtrackingprocess.ProcessWorkItemType {
	return inheritedWitTestWIT("E06C00", "orig description", "icon_crown", nil, workitemtrackingprocess.CustomizationTypeValues.System)
}

func inheritedWitStr(t *testing.T, state tftypes.Value, name string) string {
	t.Helper()
	attrs := map[string]tftypes.Value{}
	require.NoError(t, state.As(&attrs))
	var s string
	if !attrs[name].IsNull() {
		require.NoError(t, attrs[name].As(&s))
	}
	return s
}

func inheritedWitBool(t *testing.T, state tftypes.Value, name string) bool {
	t.Helper()
	attrs := map[string]tftypes.Value{}
	require.NoError(t, state.As(&attrs))
	var b bool
	require.NoError(t, attrs[name].As(&b))
	return b
}

// ── schema ───────────────────────────────────────────────────────────────────

func TestUnitInheritedWorkItemTypeResource_Schema(t *testing.T) {
	r := NewInheritedWorkItemTypeResource()
	schemaResp, _ := resourceSchemaType(t, r)
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"process_id", "reference_name"} {
		assert.True(t, schemaResp.Schema.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"color", "description", "icon", "is_enabled"} {
		a := schemaResp.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s is optional and computed", name)
	}
	for _, name := range []string{"id", "name", "customization", "url"} {
		a := schemaResp.Schema.Attributes[name]
		assert.True(t, a.IsComputed() && !a.IsOptional(), "%s is computed only", name)
	}
}

func TestUnitInheritedWorkItemTypeResource_ColorMustBeHex(t *testing.T) {
	h := newInheritedWitHarness(t)
	validate := func(color string) []string {
		validated, err := h.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: inheritedWitTestTypeName,
			Config:   h.dyn(h.config(inheritedWitTestConfig(map[string]tftypes.Value{"color": tftypes.NewValue(tftypes.String, color)}))),
		})
		require.NoError(t, err)
		return inheritedWitDiagSummaries(validated.Diagnostics)
	}
	assert.Contains(t, validate("red"), "Invalid color")
	assert.Empty(t, validate("#ff0000"))
}

// ── create ───────────────────────────────────────────────────────────────────

// A system type is customized by creating an inherited type of the same name that inherits from
// it. The values the configuration leaves unset are carried over, and the state comes from the
// response to that write: the type is read once before it and never after.
func TestUnitInheritedWorkItemTypeResource_CreateAdoptsASystemTypeAndStateComesFromTheWriteResponse(t *testing.T) {
	h := newInheritedWitHarness(t)
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestSystem(), nil).Times(1)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)
	h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.CreateProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			assert.Equal(t, inheritedWitTestProcessID, args.ProcessId.String())
			r := args.WorkItemType
			assert.Equal(t, "Epic", *r.Name, "the inherited type keeps the name of the system type")
			assert.Equal(t, inheritedWitTestRefName, *r.InheritsFrom)
			assert.Equal(t, "ff0000", *r.Color, "the # is stripped for the API")
			assert.Equal(t, "new description", *r.Description)
			assert.Equal(t, "icon_crown", *r.Icon, "an unset attribute carries the system type's value over")
			assert.True(t, *r.IsDisabled)
			return inheritedWitTestInherited("ff0000", "new description", "icon_crown", boolPtr(true)), nil
		},
	).Times(1)

	state, private, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color":       tftypes.NewValue(tftypes.String, "#ff0000"),
		"description": tftypes.NewValue(tftypes.String, "new description"),
		"is_enabled":  tftypes.NewValue(tftypes.Bool, false),
	})))
	require.Empty(t, inheritedWitDiagSummaries(diags))

	assert.Equal(t, inheritedWitTestInheritedRef, inheritedWitStr(t, state, "id"), "id is the reference name of the type in the process")
	assert.Equal(t, inheritedWitTestRefName, inheritedWitStr(t, state, "reference_name"), "reference_name stays what was configured")
	assert.Equal(t, "#ff0000", inheritedWitStr(t, state, "color"))
	assert.Equal(t, "new description", inheritedWitStr(t, state, "description"))
	assert.Equal(t, "icon_crown", inheritedWitStr(t, state, "icon"))
	assert.False(t, inheritedWitBool(t, state, "is_enabled"))
	assert.Equal(t, "inherited", inheritedWitStr(t, state, "customization"))
	assert.Equal(t, "Epic", inheritedWitStr(t, state, "name"))
	assert.NotEmpty(t, private, "what Delete needs is recorded in private state")
}

func TestUnitInheritedWorkItemTypeResource_CreateWithoutConfiguredAttributesCarriesEverythingOver(t *testing.T) {
	h := newInheritedWitHarness(t)
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestSystem(), nil)
	h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.CreateProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			r := args.WorkItemType
			assert.Equal(t, "E06C00", *r.Color)
			assert.Equal(t, "orig description", *r.Description)
			assert.Equal(t, "icon_crown", *r.Icon)
			assert.False(t, *r.IsDisabled)
			return inheritedWitTestInherited("E06C00", "orig description", "icon_crown", nil), nil
		},
	)

	state, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(nil)))
	require.Empty(t, inheritedWitDiagSummaries(diags))
	assert.Equal(t, "#E06C00", inheritedWitStr(t, state, "color"))
	assert.True(t, inheritedWitBool(t, state, "is_enabled"), "an omitted isDisabled is enabled")
}

// A type that is already an inherited type is patched, not created again.
func TestUnitInheritedWorkItemTypeResource_CreateOnAnInheritedTypePatchesIt(t *testing.T) {
	h := newInheritedWitHarness(t)
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestInherited("E06C00", "orig", "icon_crown", nil), nil)
	h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			assert.Equal(t, inheritedWitTestInheritedRef, *args.WitRefName, "the patch goes to the type in the process")
			require.NotNil(t, args.WorkItemTypeUpdate.Color)
			assert.Equal(t, "ff0000", *args.WorkItemTypeUpdate.Color)
			assert.Nil(t, args.WorkItemTypeUpdate.Icon, "an unset attribute is not sent")
			return inheritedWitTestInherited("ff0000", "orig", "icon_crown", nil), nil
		},
	)

	state, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#ff0000"),
	})))
	require.Empty(t, inheritedWitDiagSummaries(diags))
	assert.Equal(t, "#ff0000", inheritedWitStr(t, state, "color"))
	assert.Equal(t, inheritedWitTestInheritedRef, inheritedWitStr(t, state, "id"))
}

func TestUnitInheritedWorkItemTypeResource_CreateRejectsACustomType(t *testing.T) {
	h := newInheritedWitHarness(t)
	custom := workitemtrackingprocess.CustomizationTypeValues.Custom
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestWIT("009ccc", "", "icon_clipboard", nil, custom), nil)
	h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)

	_, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#ff0000"),
	})))
	assert.Equal(t, []string{"Create error"}, inheritedWitDiagSummaries(diags))
}

func TestUnitInheritedWorkItemTypeResource_CreateErrors(t *testing.T) {
	cfg := map[string]tftypes.Value{"color": tftypes.NewValue(tftypes.String, "#ff0000")}
	t.Run("type not found", func(t *testing.T) {
		h := newInheritedWitHarness(t)
		h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		_, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(cfg)))
		assert.Equal(t, []string{"Create error"}, inheritedWitDiagSummaries(diags))
	})
	t.Run("read fails", func(t *testing.T) {
		h := newInheritedWitHarness(t)
		h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		_, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(cfg)))
		assert.Equal(t, []string{"Create error"}, inheritedWitDiagSummaries(diags))
	})
	t.Run("adoption fails", func(t *testing.T) {
		h := newInheritedWitHarness(t)
		h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestSystem(), nil)
		h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		_, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(cfg)))
		assert.Equal(t, []string{"Create error"}, inheritedWitDiagSummaries(diags))
	})
	t.Run("adoption returns no reference name", func(t *testing.T) {
		h := newInheritedWitHarness(t)
		h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestSystem(), nil)
		h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).Return(&workitemtrackingprocess.ProcessWorkItemType{}, nil)
		_, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(cfg)))
		assert.Equal(t, []string{"Create error"}, inheritedWitDiagSummaries(diags))
	})
	t.Run("patch of an inherited type fails", func(t *testing.T) {
		h := newInheritedWitHarness(t)
		h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestInherited("E06C00", "", "icon_crown", nil), nil)
		h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		_, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(cfg)))
		assert.Equal(t, []string{"Create error"}, inheritedWitDiagSummaries(diags))
	})
}

// ── update ───────────────────────────────────────────────────────────────────

func inheritedWitCreated(t *testing.T, h *inheritedWitHarness) (tftypes.Value, []byte) {
	t.Helper()
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestSystem(), nil).Times(1)
	h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("ff0000", "orig description", "icon_crown", nil), nil).Times(1)
	state, private, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#ff0000"),
	})))
	require.Empty(t, inheritedWitDiagSummaries(diags))
	return state, private
}

// The service can answer a read with the pre-write values for a while: update sends the change
// to the type in the process and keeps the response of that write, and never reads it back.
func TestUnitInheritedWorkItemTypeResource_UpdateUsesTheWriteResponseNotARead(t *testing.T) {
	h := newInheritedWitHarness(t)
	state, private := inheritedWitCreated(t, h)

	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			assert.Equal(t, inheritedWitTestInheritedRef, *args.WitRefName)
			u := args.WorkItemTypeUpdate
			require.NotNil(t, u.Icon)
			assert.Equal(t, "icon_star", *u.Icon)
			assert.Nil(t, u.Color, "unchanged attributes are not sent")
			assert.Nil(t, u.Description)
			assert.Nil(t, u.IsDisabled)
			return inheritedWitTestInherited("ff0000", "orig description", "icon_star", nil), nil
		},
	).Times(1)

	updated, _, diags := h.apply(state, private, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#ff0000"),
		"icon":  tftypes.NewValue(tftypes.String, "icon_star"),
	})))
	require.Empty(t, inheritedWitDiagSummaries(diags))
	assert.Equal(t, "icon_star", inheritedWitStr(t, updated, "icon"))
	assert.Equal(t, "#ff0000", inheritedWitStr(t, updated, "color"))
	assert.Equal(t, inheritedWitTestInheritedRef, inheritedWitStr(t, updated, "id"))
}

func TestUnitInheritedWorkItemTypeResource_UpdateWriteErrorIsReported(t *testing.T) {
	h := newInheritedWitHarness(t)
	state, private := inheritedWitCreated(t, h)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	_, _, diags := h.apply(state, private, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#00ff00"),
	})))
	assert.Equal(t, []string{"Update error"}, inheritedWitDiagSummaries(diags))
}

// ── delete ───────────────────────────────────────────────────────────────────

// Removing the inherited type brings the system type back as it was.
func TestUnitInheritedWorkItemTypeResource_DeleteRemovesTheInheritedTypeItCreated(t *testing.T) {
	h := newInheritedWitHarness(t)
	state, private := inheritedWitCreated(t, h)

	h.mock.EXPECT().DeleteProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.DeleteProcessWorkItemTypeArgs) error {
			assert.Equal(t, inheritedWitTestProcessID, args.ProcessId.String())
			assert.Equal(t, inheritedWitTestInheritedRef, *args.WitRefName, "the type in the process is deleted, never the system type")
			return nil
		},
	).Times(1)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)
	assert.Empty(t, inheritedWitDiagSummaries(h.destroy(state, private)))
}

func TestUnitInheritedWorkItemTypeResource_DeleteRestoresTheValuesOfAnAlreadyInheritedType(t *testing.T) {
	h := newInheritedWitHarness(t)
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("E06C00", "orig description", "icon_crown", nil), nil)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("ff0000", "orig description", "icon_crown", nil), nil).Times(1)
	state, private, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#ff0000"),
	})))
	require.Empty(t, inheritedWitDiagSummaries(diags))

	h.mock.EXPECT().DeleteProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.UpdateProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			assert.Equal(t, inheritedWitTestInheritedRef, *args.WitRefName)
			u := args.WorkItemTypeUpdate
			assert.Equal(t, "E06C00", *u.Color)
			assert.Equal(t, "orig description", *u.Description)
			assert.Equal(t, "icon_crown", *u.Icon)
			assert.False(t, *u.IsDisabled)
			return inheritedWitTestInherited("E06C00", "orig description", "icon_crown", nil), nil
		},
	).Times(1)
	assert.Empty(t, inheritedWitDiagSummaries(h.destroy(state, private)))
}

// The restore is confirmed by the service's own answer to it: values it does not show are an error
// that names what could not be put back.
func TestUnitInheritedWorkItemTypeResource_DeleteReportsValuesTheServiceDoesNotTakeBack(t *testing.T) {
	h := newInheritedWitHarness(t)
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("E06C00", "orig description", "icon_crown", nil), nil)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("ff0000", "orig description", "icon_crown", nil), nil).Times(1)
	state, private, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#ff0000"),
	})))
	require.Empty(t, inheritedWitDiagSummaries(diags))

	// The restore is accepted but the service still answers the customized colour.
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("ff0000", "orig description", "icon_crown", nil), nil).Times(1)
	destroyed := h.destroy(state, private)
	require.Equal(t, []string{"Delete error"}, inheritedWitDiagSummaries(destroyed))
	assert.Contains(t, destroyed[0].Detail, "E06C00")
}

func TestUnitInheritedWorkItemTypeResource_DeleteOfAnImportedResourceLeavesTheTypeAlone(t *testing.T) {
	h := newInheritedWitHarness(t)
	state, _ := inheritedWitCreated(t, h)
	h.mock.EXPECT().UpdateProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)
	h.mock.EXPECT().DeleteProcessWorkItemType(gomock.Any(), gomock.Any()).Times(0)

	applied, err := h.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: inheritedWitTestTypeName, PriorState: h.dyn(state), PlannedState: h.dyn(h.null()), Config: h.dyn(h.null()),
	})
	require.NoError(t, err)
	require.Len(t, applied.Diagnostics, 1)
	assert.Equal(t, tfprotov6.DiagnosticSeverityWarning, applied.Diagnostics[0].Severity)
}

func TestUnitInheritedWorkItemTypeResource_DeleteToleratesAGoneType(t *testing.T) {
	h := newInheritedWitHarness(t)
	state, private := inheritedWitCreated(t, h)
	h.mock.EXPECT().DeleteProcessWorkItemType(gomock.Any(), gomock.Any()).Return(notFoundErr())
	assert.Empty(t, inheritedWitDiagSummaries(h.destroy(state, private)))
}

func TestUnitInheritedWorkItemTypeResource_DeleteErrorIsReported(t *testing.T) {
	h := newInheritedWitHarness(t)
	state, private := inheritedWitCreated(t, h)
	h.mock.EXPECT().DeleteProcessWorkItemType(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
	assert.Equal(t, []string{"Delete error"}, inheritedWitDiagSummaries(h.destroy(state, private)))
}

// ── read / import ────────────────────────────────────────────────────────────

func inheritedWitReadState(t *testing.T, h *inheritedWitHarness, prior tftypes.Value) (*tfprotov6.ReadResourceResponse, tftypes.Value) {
	t.Helper()
	resp, err := h.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: inheritedWitTestTypeName, CurrentState: h.dyn(prior)})
	require.NoError(t, err)
	if resp.NewState == nil {
		return resp, h.null()
	}
	state, err := resp.NewState.Unmarshal(h.objType)
	require.NoError(t, err)
	return resp, state
}

func TestUnitInheritedWorkItemTypeResource_ReadRefreshesAndRemovesWhenGone(t *testing.T) {
	h := newInheritedWitHarness(t)
	state, _ := inheritedWitCreated(t, h)

	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args workitemtrackingprocess.GetProcessWorkItemTypeArgs) (*workitemtrackingprocess.ProcessWorkItemType, error) {
			assert.Equal(t, inheritedWitTestInheritedRef, *args.WitRefName, "the type in the process is read")
			return inheritedWitTestInherited("00ff00", "changed outside", "icon_crown", boolPtr(true)), nil
		},
	)
	resp, refreshed := inheritedWitReadState(t, h, state)
	require.Empty(t, inheritedWitDiagSummaries(resp.Diagnostics))
	assert.Equal(t, "#00ff00", inheritedWitStr(t, refreshed, "color"), "drift is read back")
	assert.False(t, inheritedWitBool(t, refreshed, "is_enabled"))
	assert.Equal(t, inheritedWitTestRefName, inheritedWitStr(t, refreshed, "reference_name"))

	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
	resp, gone := inheritedWitReadState(t, h, state)
	require.Empty(t, inheritedWitDiagSummaries(resp.Diagnostics))
	assert.True(t, gone.IsNull(), "a 404 removes the resource from state")

	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp, kept := inheritedWitReadState(t, h, state)
	assert.Equal(t, []string{"Read error"}, inheritedWitDiagSummaries(resp.Diagnostics))
	assert.False(t, kept.IsNull(), "an unrelated error must not drop the resource")
}

func TestUnitInheritedWorkItemTypeResource_ImportDerivesTheSystemReferenceName(t *testing.T) {
	h := newInheritedWitHarness(t)
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("E06C00", "", "icon_crown", nil), nil)

	imported, err := h.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{
		TypeName: inheritedWitTestTypeName, ID: inheritedWitTestProcessID + "/" + inheritedWitTestInheritedRef,
	})
	require.NoError(t, err)
	require.Empty(t, inheritedWitDiagSummaries(imported.Diagnostics))
	require.Len(t, imported.ImportedResources, 1)
	state, err := imported.ImportedResources[0].State.Unmarshal(h.objType)
	require.NoError(t, err)
	assert.Equal(t, inheritedWitTestProcessID, inheritedWitStr(t, state, "process_id"))
	assert.Equal(t, inheritedWitTestInheritedRef, inheritedWitStr(t, state, "id"))

	resp, read := inheritedWitReadState(t, h, state)
	require.Empty(t, inheritedWitDiagSummaries(resp.Diagnostics))
	assert.Equal(t, inheritedWitTestRefName, inheritedWitStr(t, read, "reference_name"), "the system type it inherits from")
	assert.Equal(t, "#E06C00", inheritedWitStr(t, read, "color"))
	assert.Equal(t, "inherited", inheritedWitStr(t, read, "customization"))
}

func TestUnitInheritedWorkItemTypeResource_ImportRejectsMalformedIDs(t *testing.T) {
	h := newInheritedWitHarness(t)
	for _, id := range []string{"no-slash", "not-a-uuid/Microsoft.VSTS.WorkItemTypes.Epic", inheritedWitTestProcessID + "/"} {
		imported, err := h.server.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{TypeName: inheritedWitTestTypeName, ID: id})
		require.NoError(t, err)
		assert.NotEmpty(t, imported.Diagnostics, "id %q", id)
	}
}

// The service reports system colors in upper case; a configured lower-case code is the same
// color and must not produce an "inconsistent result after apply".
func TestUnitInheritedWorkItemTypeResource_ColorCaseIsNotADifference(t *testing.T) {
	h := newInheritedWitHarness(t)
	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).Return(inheritedWitTestSystem(), nil)
	h.mock.EXPECT().CreateProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("FF0000", "orig description", "icon_crown", nil), nil)

	state, _, diags := h.apply(h.null(), nil, h.config(inheritedWitTestConfig(map[string]tftypes.Value{
		"color": tftypes.NewValue(tftypes.String, "#ff0000"),
	})))
	require.Empty(t, inheritedWitDiagSummaries(diags))
	assert.Equal(t, "#ff0000", inheritedWitStr(t, state, "color"))

	h.mock.EXPECT().GetProcessWorkItemType(gomock.Any(), gomock.Any()).
		Return(inheritedWitTestInherited("FF0000", "orig description", "icon_crown", nil), nil)
	resp, refreshed := inheritedWitReadState(t, h, state)
	require.Empty(t, inheritedWitDiagSummaries(resp.Diagnostics))
	assert.Equal(t, "#ff0000", inheritedWitStr(t, refreshed, "color"), "a refresh keeps the configured spelling")
}
