package workitemtracking

// data_workitem_relation_types_framework.go — terraform-plugin-framework
// implementation of the betterado_workitem_relation_types data source: the
// link types work items can be related by.

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &WorkItemRelationTypesDataSource{}
	_ datasource.DataSourceWithConfigure = &WorkItemRelationTypesDataSource{}
)

// WorkItemRelationTypesDataSource is the data source for betterado_workitem_relation_types.
type WorkItemRelationTypesDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemRelationTypesDataSource returns the work item relation types data source.
func NewWorkItemRelationTypesDataSource() datasource.DataSource {
	return &WorkItemRelationTypesDataSource{}
}

type workItemRelationTypesModel struct {
	ID            types.String                     `tfsdk:"id"`
	ReferenceName types.String                     `tfsdk:"reference_name"`
	RelationTypes []workItemRelationTypesTypeModel `tfsdk:"relation_types"`
}

type workItemRelationTypesTypeModel struct {
	ReferenceName            types.String `tfsdk:"reference_name"`
	Name                     types.String `tfsdk:"name"`
	URL                      types.String `tfsdk:"url"`
	Usage                    types.String `tfsdk:"usage"`
	Topology                 types.String `tfsdk:"topology"`
	Directional              types.Bool   `tfsdk:"directional"`
	Editable                 types.Bool   `tfsdk:"editable"`
	Enabled                  types.Bool   `tfsdk:"enabled"`
	Acyclic                  types.Bool   `tfsdk:"acyclic"`
	SingleTarget             types.Bool   `tfsdk:"single_target"`
	Remote                   types.Bool   `tfsdk:"remote"`
	IsForward                types.Bool   `tfsdk:"is_forward"`
	OppositeEndReferenceName types.String `tfsdk:"opposite_end_reference_name"`
}

func (d *WorkItemRelationTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_relation_types"
}

func (d *WorkItemRelationTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the work item link (relation) types of the organization, or one by reference name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the reference name when `reference_name` is set, `all` otherwise.",
			},
			"reference_name": schema.StringAttribute{
				Optional:    true,
				Description: "Reference name of one link type, for example `System.LinkTypes.Hierarchy-Forward`. When set, `relation_types` holds only that link type.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"relation_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The link types, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reference_name": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name of the link type, the value of a relation's `rel`.",
						},
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The display name of the link type.",
						},
						"url": schema.StringAttribute{
							Computed:    true,
							Description: "The REST URL of the link type.",
						},
						"usage": schema.StringAttribute{
							Computed:    true,
							Description: "What the link type relates: `workItemLink` or `resourceLink`.",
						},
						"topology": schema.StringAttribute{
							Computed:    true,
							Description: "The topology of the link type: `network`, `dependency`, `tree` or `noCycles`.",
						},
						"directional": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the link type has a direction.",
						},
						"editable": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether links of this type can be created and removed by users.",
						},
						"enabled": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the link type is enabled.",
						},
						"acyclic": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the link type forbids cycles.",
						},
						"single_target": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether a work item can have only one link of this type in this direction.",
						},
						"remote": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the link type reaches work items of another organization.",
						},
						"is_forward": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether this is the forward end of a directional link type.",
						},
						"opposite_end_reference_name": schema.StringAttribute{
							Computed:    true,
							Description: "The reference name of the opposite end of a directional link type.",
						},
					},
				},
			},
		},
	}
}

func (d *WorkItemRelationTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = witCatalogClient(req, resp)
}

func (d *WorkItemRelationTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_relation_types data source Read: provider client not configured")
		return
	}

	var model workItemRelationTypesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var relationTypes []workitemtracking.WorkItemRelationType
	if refName := model.ReferenceName.ValueString(); !model.ReferenceName.IsNull() {
		relationType, err := d.client.WorkItemTrackingClient.GetRelationType(d.client.Ctx, workitemtracking.GetRelationTypeArgs{Relation: &refName})
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading work item relation type %q: %+v", refName, err))
			return
		}
		if relationType == nil {
			resp.Diagnostics.AddError("Work item relation type not found", fmt.Sprintf("the service returned no relation type %q", refName))
			return
		}
		relationTypes = []workitemtracking.WorkItemRelationType{*relationType}
		model.ID = types.StringValue(refName)
	} else {
		list, err := d.client.WorkItemTrackingClient.GetRelationTypes(d.client.Ctx, workitemtracking.GetRelationTypesArgs{})
		if err != nil {
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing work item relation types: %+v", err))
			return
		}
		if list != nil {
			relationTypes = *list
		}
		model.ID = types.StringValue("all")
	}

	model.RelationTypes = make([]workItemRelationTypesTypeModel, 0, len(relationTypes))
	for _, relationType := range relationTypes {
		flat, err := workItemRelationTypesFlatten(relationType)
		if err != nil {
			resp.Diagnostics.AddError("Read error", err.Error())
			return
		}
		model.RelationTypes = append(model.RelationTypes, flat)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// workItemRelationTypesFlatten maps an API relation type, whose
// usage/topology/direction properties arrive as an untyped attribute map, to
// the schema model. A property the service omits is null; one of an
// unexpected type is an error.
func workItemRelationTypesFlatten(in workitemtracking.WorkItemRelationType) (workItemRelationTypesTypeModel, error) {
	attrs := map[string]interface{}{}
	if in.Attributes != nil {
		attrs = *in.Attributes
	}
	out := workItemRelationTypesTypeModel{
		ReferenceName: witCatalogString(in.ReferenceName),
		Name:          witCatalogString(in.Name),
		URL:           witCatalogString(in.Url),
	}
	name := ""
	if in.ReferenceName != nil {
		name = *in.ReferenceName
	}

	strAttr := func(key string) (types.String, error) {
		raw, ok := attrs[key]
		if !ok || raw == nil {
			return types.StringNull(), nil
		}
		s, isString := raw.(string)
		if !isString {
			return types.StringNull(), fmt.Errorf("relation type %q: attribute %q is %T, expected a string", name, key, raw)
		}
		return types.StringValue(s), nil
	}
	boolAttr := func(key string) (types.Bool, error) {
		raw, ok := attrs[key]
		if !ok || raw == nil {
			return types.BoolNull(), nil
		}
		b, isBool := raw.(bool)
		if !isBool {
			return types.BoolNull(), fmt.Errorf("relation type %q: attribute %q is %T, expected a bool", name, key, raw)
		}
		return types.BoolValue(b), nil
	}

	var err error
	for _, target := range []struct {
		key string
		dst *types.String
	}{
		{"usage", &out.Usage},
		{"topology", &out.Topology},
		{"oppositeEndReferenceName", &out.OppositeEndReferenceName},
	} {
		if *target.dst, err = strAttr(target.key); err != nil {
			return out, err
		}
	}
	for _, target := range []struct {
		key string
		dst *types.Bool
	}{
		{"directional", &out.Directional},
		{"editable", &out.Editable},
		{"enabled", &out.Enabled},
		{"acyclic", &out.Acyclic},
		{"singleTarget", &out.SingleTarget},
		{"remote", &out.Remote},
		{"isForward", &out.IsForward},
	} {
		if *target.dst, err = boolAttr(target.key); err != nil {
			return out, err
		}
	}
	return out, nil
}
