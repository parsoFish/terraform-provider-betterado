package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*ProxyResource)(nil)
	_ resource.ResourceWithConfigure   = (*ProxyResource)(nil)
	_ resource.ResourceWithImportState = (*ProxyResource)(nil)
)

// ProxyResource is the terraform-plugin-framework implementation of betterado_proxy.
type ProxyResource struct {
	client *client.AggregatedClient
	// settleCfg overrides defaultWriteSettle; the zero value means the default.
	settleCfg writeSettleConfig
}

// NewProxyResource returns a new resource.Resource.
func NewProxyResource() resource.Resource {
	return &ProxyResource{}
}

// proxyModel is the Terraform state model for betterado_proxy.
type proxyModel struct {
	ID            types.String `tfsdk:"id"`
	URL           types.String `tfsdk:"url"`
	FriendlyName  types.String `tfsdk:"friendly_name"`
	Description   types.String `tfsdk:"description"`
	Site          types.String `tfsdk:"site"`
	SiteDefault   types.Bool   `tfsdk:"site_default"`
	GlobalDefault types.Bool   `tfsdk:"global_default"`
}

func (r *ProxyResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_proxy"
}

func (r *ProxyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a proxy registration of the Azure DevOps organisation. The registration is keyed by its URL.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The URL of the proxy, which identifies the registration.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"url": schema.StringAttribute{
				Required:      true,
				Description:   "The URL of the proxy server. Changing it registers a different proxy.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"friendly_name": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The friendly name of the proxy server.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The description of the proxy.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"site": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The site the proxy server is located in, for example `NA-WA-RED`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"site_default": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the proxy is the default for its site.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"global_default": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Whether the proxy is the global default.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *ProxyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

// expandProxy builds the request body from the planned model; unknown and null values are left out.
func expandProxy(m proxyModel) adocore.Proxy {
	str := func(v types.String) *string {
		if v.IsNull() || v.IsUnknown() {
			return nil
		}
		s := v.ValueString()
		return &s
	}
	boolean := func(v types.Bool) *bool {
		if v.IsNull() || v.IsUnknown() {
			return nil
		}
		b := v.ValueBool()
		return &b
	}
	return adocore.Proxy{
		Url:           str(m.URL),
		FriendlyName:  str(m.FriendlyName),
		Description:   str(m.Description),
		Site:          str(m.Site),
		SiteDefault:   boolean(m.SiteDefault),
		GlobalDefault: boolean(m.GlobalDefault),
	}
}

// proxyStateFromWrite builds the state after a write from the plan and the proxy
// the service answered with: a value the plan leaves unknown is taken from the
// answer (empty when the service omits it), a planned value is kept as planned.
func proxyStateFromWrite(plan proxyModel, written *adocore.Proxy) proxyModel {
	out := plan
	out.ID = out.URL
	var answer proxyListItemModel
	if written != nil {
		answer = flattenProxy(*written)
	}
	if out.FriendlyName.IsUnknown() {
		out.FriendlyName = proxyStringOrEmpty(answer.FriendlyName)
	}
	if out.Description.IsUnknown() {
		out.Description = proxyStringOrEmpty(answer.Description)
	}
	if out.Site.IsUnknown() {
		out.Site = proxyStringOrEmpty(answer.Site)
	}
	if out.SiteDefault.IsUnknown() {
		out.SiteDefault = proxyBoolOrFalse(answer.SiteDefault)
	}
	if out.GlobalDefault.IsUnknown() {
		out.GlobalDefault = proxyBoolOrFalse(answer.GlobalDefault)
	}
	return out
}

func proxyStringOrEmpty(v types.String) types.String {
	if v.IsNull() || v.IsUnknown() {
		return types.StringValue("")
	}
	return v
}

func proxyBoolOrFalse(v types.Bool) types.Bool {
	if v.IsNull() || v.IsUnknown() {
		return types.BoolValue(false)
	}
	return v
}

func (r *ProxyResource) write(ctx context.Context, plan proxyModel) (*proxyModel, error) {
	body := expandProxy(plan)
	written, err := r.client.CoreClient.CreateOrUpdateProxy(ctx, adocore.CreateOrUpdateProxyArgs{Proxy: &body})
	if err != nil {
		return nil, err
	}
	state := proxyStateFromWrite(plan, written)
	return &state, nil
}

func (r *ProxyResource) settleConfig() writeSettleConfig {
	if r.settleCfg.timeout > 0 {
		return r.settleCfg
	}
	return defaultWriteSettle
}

// settle waits until the proxy list shows the registration as written, so that the
// refresh that follows the apply does not see it as it was before the write.
func (r *ProxyResource) settle(ctx context.Context, want proxyModel) error {
	return settleAfterWrite(ctx, "the proxy list", r.settleConfig(), func(ctx context.Context) (string, error) {
		found, err := findProxyByURL(ctx, r.client, want.URL.ValueString())
		if err != nil {
			return "", err
		}
		return proxyDifference(found, want), nil
	})
}

// proxyDifference says how the listed proxy differs from the written one; it is empty when they agree.
func proxyDifference(listed *adocore.Proxy, want proxyModel) string {
	if listed == nil {
		return "the proxy is not listed"
	}
	got := flattenProxy(*listed)
	switch {
	case proxyStringOrEmpty(got.FriendlyName).ValueString() != want.FriendlyName.ValueString():
		return "friendly_name differs"
	case proxyStringOrEmpty(got.Description).ValueString() != want.Description.ValueString():
		return "description differs"
	case proxyStringOrEmpty(got.Site).ValueString() != want.Site.ValueString():
		return "site differs"
	case proxyBoolOrFalse(got.SiteDefault).ValueBool() != want.SiteDefault.ValueBool():
		return "site_default differs"
	case proxyBoolOrFalse(got.GlobalDefault).ValueBool() != want.GlobalDefault.ValueBool():
		return "global_default differs"
	}
	return ""
}

func (r *ProxyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan proxyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("creating proxy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	if err := r.settle(ctx, *state); err != nil {
		// The proxy is registered: the state stays, so that it is tainted rather than orphaned.
		resp.Diagnostics.AddError("creating proxy", err.Error())
	}
}

func (r *ProxyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state proxyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := findProxyByURL(ctx, r.client, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("reading proxy", err.Error())
		return
	}
	if found == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	item := flattenProxy(*found)
	state.URL = types.StringValue(state.ID.ValueString())
	state.FriendlyName = proxyStringOrEmpty(item.FriendlyName)
	state.Description = proxyStringOrEmpty(item.Description)
	state.Site = proxyStringOrEmpty(item.Site)
	state.SiteDefault = proxyBoolOrFalse(item.SiteDefault)
	state.GlobalDefault = proxyBoolOrFalse(item.GlobalDefault)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ProxyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan proxyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.write(ctx, plan)
	if err != nil {
		resp.Diagnostics.AddError("updating proxy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	if err := r.settle(ctx, *state); err != nil {
		resp.Diagnostics.AddError("updating proxy", err.Error())
	}
}

func (r *ProxyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state proxyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	proxyURL := state.ID.ValueString()
	if err := r.client.CoreClient.DeleteProxy(ctx, adocore.DeleteProxyArgs{ProxyUrl: &proxyURL}); err != nil {
		resp.Diagnostics.AddError("deleting proxy", err.Error())
	}
}

// ImportState imports a proxy by its URL.
func (r *ProxyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("url"), req.ID)...)
}
