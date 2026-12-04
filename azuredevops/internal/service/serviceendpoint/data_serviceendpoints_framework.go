package serviceendpoint

import (
	"context"
	"fmt"
	"regexp"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ServiceEndpointsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ServiceEndpointsDataSource)(nil)

	_ datasource.DataSourceWithConfigValidators = (*ServiceEndpointsDataSource)(nil)
)

var serviceEndpointsUUIDRegexp = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// NewServiceEndpointsDataSource is the constructor for the framework provider.
func NewServiceEndpointsDataSource() datasource.DataSource {
	return &ServiceEndpointsDataSource{}
}

// ServiceEndpointsDataSource is the terraform-plugin-framework implementation
// of the betterado_serviceendpoints data source: it lists the service
// endpoints (service connections) of a project, optionally filtered.
type ServiceEndpointsDataSource struct {
	client *client.AggregatedClient
}

// serviceEndpointsDataModel is the data source state model.
type serviceEndpointsDataModel struct {
	ProjectID     types.String `tfsdk:"project_id"`
	Type          types.String `tfsdk:"type"`
	Owner         types.String `tfsdk:"owner"`
	AuthSchemes   types.Set    `tfsdk:"auth_schemes"`
	EndpointIDs   types.Set    `tfsdk:"endpoint_ids"`
	IncludeFailed types.Bool   `tfsdk:"include_failed"`
	ActionFilter  types.String `tfsdk:"action_filter"`
	Endpoints     types.List   `tfsdk:"endpoints"`
}

// serviceEndpointsItemModel is one entry of the computed endpoints list.
type serviceEndpointsItemModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	URL         types.String `tfsdk:"url"`
	Owner       types.String `tfsdk:"owner"`
	IsReady     types.Bool   `tfsdk:"is_ready"`
	IsShared    types.Bool   `tfsdk:"is_shared"`
	Description types.String `tfsdk:"description"`
}

func serviceEndpointsItemAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":          types.StringType,
		"name":        types.StringType,
		"type":        types.StringType,
		"url":         types.StringType,
		"owner":       types.StringType,
		"is_ready":    types.BoolType,
		"is_shared":   types.BoolType,
		"description": types.StringType,
	}
}

func (d *ServiceEndpointsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoints"
}

func (d *ServiceEndpointsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the service endpoints (service connections) of a project, " +
			"optionally filtered by type, owner, authorization scheme, id, readiness or the action the caller can perform. " +
			"The list is ordered by name, then id.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The project ID or project name.",
				Validators:  nonEmpty,
			},
			"type": schema.StringAttribute{
				Optional:    true,
				Description: "Only list service endpoints of this type, for example `generic` or `azurerm`. Cannot be combined with `owner`.",
				Validators:  nonEmpty,
			},
			"owner": schema.StringAttribute{
				Optional: true,
				Description: "Only list service endpoints with this owner, for example `library` or `agentcloud`. " +
					"Cannot be combined with `type`: the service refuses that request.",
				Validators: nonEmpty,
			},
			"auth_schemes": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only list service endpoints that use one of these authorization schemes, for example `UsernamePassword`.",
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"endpoint_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only list the service endpoints with these IDs.",
				Validators: []validator.Set{setvalidator.ValueStringsAre(
					stringvalidator.RegexMatches(serviceEndpointsUUIDRegexp, "value must be a valid UUID (xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx)"),
				)},
			},
			"include_failed": schema.BoolAttribute{
				Optional: true,
				Description: "Also list service endpoints the service flags as failed (not ready, for instance a connection " +
					"whose credentials it could not validate). The service leaves those out unless asked.",
			},
			"action_filter": schema.StringAttribute{
				Optional: true,
				Description: "Only list service endpoints on which the caller can perform this action. " +
					"One of `none`, `manage`, `use`, `view`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(serviceendpoint.ServiceEndpointActionFilterValues.None),
					string(serviceendpoint.ServiceEndpointActionFilterValues.Manage),
					string(serviceendpoint.ServiceEndpointActionFilterValues.Use),
					string(serviceendpoint.ServiceEndpointActionFilterValues.View),
				)},
			},
			"endpoints": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The matching service endpoints, ordered by name, then id.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":          schema.StringAttribute{Computed: true, Description: "The service endpoint ID."},
						"name":        schema.StringAttribute{Computed: true, Description: "The service endpoint name."},
						"type":        schema.StringAttribute{Computed: true, Description: "The service endpoint type."},
						"url":         schema.StringAttribute{Computed: true, Description: "The URL of the service endpoint."},
						"owner":       schema.StringAttribute{Computed: true, Description: "The owner of the service endpoint as the service reports it, for example `Library`."},
						"is_ready":    schema.BoolAttribute{Computed: true, Description: "Whether the service endpoint is ready for use."},
						"is_shared":   schema.BoolAttribute{Computed: true, Description: "Whether the service endpoint is shared with other projects."},
						"description": schema.StringAttribute{Computed: true, Description: "The description of the service endpoint."},
					},
				},
			},
		},
	}
}

// ConfigValidators rejects what the service rejects: a list request that sets
// both type and owner is refused with "The calling identity does not have
// access to this API. Only certain 1P service identities have access".
func (d *ServiceEndpointsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(path.MatchRoot("type"), path.MatchRoot("owner")),
	}
}

func (d *ServiceEndpointsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args, err := serviceEndpointsListArgs(ctx, config)
	if err != nil {
		resp.Diagnostics.AddError("Invalid service endpoint filter", err.Error())
		return
	}
	eps, err := d.client.ServiceEndpointClient.GetServiceEndpoints(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error listing service endpoints",
			fmt.Sprintf("listing service endpoints in project %q: %s", config.ProjectID.ValueString(), err))
		return
	}

	items := serviceEndpointsItems(eps)
	elems := make([]attr.Value, 0, len(items))
	for _, item := range items {
		obj, diags := types.ObjectValueFrom(ctx, serviceEndpointsItemAttrTypes(), item)
		resp.Diagnostics.Append(diags...)
		elems = append(elems, obj)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: serviceEndpointsItemAttrTypes()}, elems)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Endpoints = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// serviceEndpointsListArgs turns the configuration into the list request. Set
// elements are sorted so the request does not depend on set iteration order.
func serviceEndpointsListArgs(ctx context.Context, config serviceEndpointsDataModel) (serviceendpoint.GetServiceEndpointsArgs, error) {
	project := config.ProjectID.ValueString()
	args := serviceendpoint.GetServiceEndpointsArgs{Project: &project}

	if !config.Type.IsNull() {
		v := config.Type.ValueString()
		args.Type = &v
	}
	if !config.Owner.IsNull() {
		v := config.Owner.ValueString()
		args.Owner = &v
	}
	if !config.IncludeFailed.IsNull() {
		v := config.IncludeFailed.ValueBool()
		args.IncludeFailed = &v
	}
	if !config.ActionFilter.IsNull() {
		v := serviceendpoint.ServiceEndpointActionFilter(config.ActionFilter.ValueString())
		args.ActionFilter = &v
	}
	if !config.AuthSchemes.IsNull() {
		var schemes []string
		if diags := config.AuthSchemes.ElementsAs(ctx, &schemes, false); diags.HasError() {
			return args, fmt.Errorf("reading auth_schemes: %s", diags)
		}
		sort.Strings(schemes)
		args.AuthSchemes = &schemes
	}
	if !config.EndpointIDs.IsNull() {
		var raw []string
		if diags := config.EndpointIDs.ElementsAs(ctx, &raw, false); diags.HasError() {
			return args, fmt.Errorf("reading endpoint_ids: %s", diags)
		}
		sort.Strings(raw)
		ids := make([]uuid.UUID, 0, len(raw))
		for _, r := range raw {
			id, err := uuid.Parse(r)
			if err != nil {
				return args, fmt.Errorf("invalid service endpoint ID %q: %w", r, err)
			}
			ids = append(ids, id)
		}
		args.EndpointIds = &ids
	}
	return args, nil
}

// serviceEndpointsItems maps the API list to state entries ordered by name,
// then id. The service omits what is unset, so unset fields stay null rather
// than becoming an empty string or false. An entry without an ID cannot be
// addressed and is dropped.
func serviceEndpointsItems(eps *[]serviceendpoint.ServiceEndpoint) []serviceEndpointsItemModel {
	if eps == nil {
		return nil
	}
	items := make([]serviceEndpointsItemModel, 0, len(*eps))
	for i := range *eps {
		ep := &(*eps)[i]
		if ep.Id == nil {
			continue
		}
		items = append(items, serviceEndpointsItemModel{
			ID:          types.StringValue(ep.Id.String()),
			Name:        types.StringPointerValue(ep.Name),
			Type:        types.StringPointerValue(ep.Type),
			URL:         types.StringPointerValue(ep.Url),
			Owner:       types.StringPointerValue(ep.Owner),
			IsReady:     types.BoolPointerValue(ep.IsReady),
			IsShared:    types.BoolPointerValue(ep.IsShared),
			Description: types.StringPointerValue(ep.Description),
		})
	}
	sort.SliceStable(items, func(a, b int) bool {
		if items[a].Name.ValueString() != items[b].Name.ValueString() {
			return items[a].Name.ValueString() < items[b].Name.ValueString()
		}
		return items[a].ID.ValueString() < items[b].ID.ValueString()
	})
	return items
}
