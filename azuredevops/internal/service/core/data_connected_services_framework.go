package core

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ConnectedServicesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ConnectedServicesDataSource)(nil)
)

// connectedServiceKinds are the kinds the connected services API serves.
func connectedServiceKinds() []string {
	kinds := core.ConnectedServiceKindValues
	return []string{
		string(kinds.Custom),
		string(kinds.AzureSubscription),
		string(kinds.Chef),
		string(kinds.Generic),
	}
}

// ConnectedServicesDataSource is the terraform-plugin-framework implementation
// of data.betterado_connected_services.
type ConnectedServicesDataSource struct {
	client *client.AggregatedClient
}

// NewConnectedServicesDataSource returns a new datasource.DataSource.
func NewConnectedServicesDataSource() datasource.DataSource {
	return &ConnectedServicesDataSource{}
}

type connectedServicesDataModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Kind      types.String `tfsdk:"kind"`
	Services  types.List   `tfsdk:"services"`
}

type connectedServiceRefModel struct {
	Name         types.String `tfsdk:"name"`
	FriendlyName types.String `tfsdk:"friendly_name"`
	Description  types.String `tfsdk:"description"`
	Kind         types.String `tfsdk:"kind"`
	ServiceURI   types.String `tfsdk:"service_uri"`
}

var connectedServiceRefAttrTypes = map[string]attr.Type{
	"name":          types.StringType,
	"friendly_name": types.StringType,
	"description":   types.StringType,
	"kind":          types.StringType,
	"service_uri":   types.StringType,
}

func (d *ConnectedServicesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_connected_services"
}

func (d *ConnectedServicesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the legacy connected services of a project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"kind": schema.StringAttribute{
				Optional:    true,
				Description: "Only list connected services of this kind: `custom`, `azureSubscription`, `chef` or `generic`.",
				Validators:  []validator.String{stringvalidator.OneOf(connectedServiceKinds()...)},
			},
			"services": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The connected services of the project.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":          schema.StringAttribute{Computed: true, Description: "The name (id) of the connected service."},
						"friendly_name": schema.StringAttribute{Computed: true, Description: "The friendly name of the connected service."},
						"description":   schema.StringAttribute{Computed: true, Description: "The description of the connected service."},
						"kind":          schema.StringAttribute{Computed: true, Description: "The kind of the connected service."},
						"service_uri":   schema.StringAttribute{Computed: true, Description: "The URI of the service the connection points to."},
					},
				},
			},
		},
	}
}

func (d *ConnectedServicesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
	d.client = agg
}

func (d *ConnectedServicesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model connectedServicesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := core.GetConnectedServicesArgs{ProjectId: converter.String(model.ProjectID.ValueString())}
	if !model.Kind.IsNull() {
		kind := core.ConnectedServiceKind(model.Kind.ValueString())
		args.Kind = &kind
	}
	services, err := d.client.CoreClient.GetConnectedServices(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("listing connected services", fmt.Sprintf("Error listing connected services of project %q: %v", model.ProjectID.ValueString(), err))
		return
	}

	objs := make([]attr.Value, 0)
	if services != nil {
		for _, svc := range *services {
			obj, diags := types.ObjectValueFrom(ctx, connectedServiceRefAttrTypes, flattenConnectedServiceRef(svc))
			resp.Diagnostics.Append(diags...)
			if resp.Diagnostics.HasError() {
				return
			}
			objs = append(objs, obj)
		}
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: connectedServiceRefAttrTypes}, objs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue("connected-services#" + model.ProjectID.ValueString() + "#" + model.Kind.ValueString())
	model.Services = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenConnectedServiceRef(svc core.WebApiConnectedService) connectedServiceRefModel {
	return connectedServiceRefModel{
		Name:         types.StringPointerValue(svc.Id),
		FriendlyName: types.StringPointerValue(svc.FriendlyName),
		Description:  types.StringPointerValue(svc.Description),
		Kind:         types.StringPointerValue(svc.Kind),
		ServiceURI:   types.StringPointerValue(svc.ServiceUri),
	}
}
