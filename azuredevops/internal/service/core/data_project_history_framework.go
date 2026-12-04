package core

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectHistoryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectHistoryDataSource)(nil)
)

// ProjectHistoryDataSource is the terraform-plugin-framework implementation of
// data.betterado_project_history.
type ProjectHistoryDataSource struct {
	client *client.AggregatedClient
}

// NewProjectHistoryDataSource returns a new datasource.DataSource for data.betterado_project_history.
func NewProjectHistoryDataSource() datasource.DataSource {
	return &ProjectHistoryDataSource{}
}

type projectHistoryDataModel struct {
	ID          types.String `tfsdk:"id"`
	MinRevision types.Int64  `tfsdk:"min_revision"`
	Projects    types.List   `tfsdk:"projects"`
}

type projectHistoryEntryModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	Abbreviation   types.String `tfsdk:"abbreviation"`
	State          types.String `tfsdk:"state"`
	Visibility     types.String `tfsdk:"visibility"`
	Revision       types.Int64  `tfsdk:"revision"`
	Version        types.Int64  `tfsdk:"version"`
	LastUpdateTime types.String `tfsdk:"last_update_time"`
	Properties     types.Map    `tfsdk:"properties"`
}

var projectHistoryEntryAttrTypes = map[string]attr.Type{
	"id":               types.StringType,
	"name":             types.StringType,
	"description":      types.StringType,
	"abbreviation":     types.StringType,
	"state":            types.StringType,
	"visibility":       types.StringType,
	"revision":         types.Int64Type,
	"version":          types.Int64Type,
	"last_update_time": types.StringType,
	"properties":       types.MapType{ElemType: types.StringType},
}

func (d *ProjectHistoryDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_history"
}

func (d *ProjectHistoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the revision history of the organisation's projects: one row for every " +
			"create, update, delete or restore of a project, including projects that no longer exist. An organisation " +
			"that has created many projects returns thousands of rows, so set `min_revision` to bound the result.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the `min_revision` it was read with.",
			},
			"min_revision": schema.Int64Attribute{
				Optional:    true,
				Description: "Return only the revisions at or after this revision number. Omit to return the whole history.",
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
			"projects": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The project revisions, in the order the service returns them (ascending revision).",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               schema.StringAttribute{Computed: true, Description: "The id of the project."},
						"name":             schema.StringAttribute{Computed: true, Description: "The name of the project at this revision."},
						"description":      schema.StringAttribute{Computed: true, Description: "The description of the project at this revision."},
						"abbreviation":     schema.StringAttribute{Computed: true, Description: "The abbreviated name of the project."},
						"state":            schema.StringAttribute{Computed: true, Description: "The state of the project at this revision, for example `wellFormed` or `deleting`."},
						"visibility":       schema.StringAttribute{Computed: true, Description: "Who the project is visible to, for example `private`."},
						"revision":         schema.Int64Attribute{Computed: true, Description: "The revision number."},
						"version":          schema.Int64Attribute{Computed: true, Description: "The version number of the project."},
						"last_update_time": schema.StringAttribute{Computed: true, Description: "When the project was last updated, RFC 3339."},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "Name-value pairs of additional project property data; values are rendered as strings.",
						},
					},
				},
			},
		},
	}
}

func (d *ProjectHistoryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectHistoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectHistoryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var minRevision *int64
	id := "project-history"
	if !model.MinRevision.IsNull() && !model.MinRevision.IsUnknown() {
		v := model.MinRevision.ValueInt64()
		minRevision = &v
		id = fmt.Sprintf("project-history-%d", v)
	}

	history, err := d.client.ProjectHistoryClient.GetProjectHistory(ctx, minRevision)
	if err != nil {
		resp.Diagnostics.AddError("reading project history", err.Error())
		return
	}

	entries := make([]projectHistoryEntryModel, 0, len(history))
	for _, info := range history {
		entry, diags := flattenProjectHistoryEntry(ctx, info)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		entries = append(entries, entry)
	}

	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: projectHistoryEntryAttrTypes}, entries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Projects = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenProjectHistoryEntry maps one revision. A value the service omits is
// null, except the properties map, which is empty.
func flattenProjectHistoryEntry(ctx context.Context, info adocore.ProjectInfo) (projectHistoryEntryModel, diag.Diagnostics) {
	entry := projectHistoryEntryModel{
		ID:             types.StringNull(),
		Name:           types.StringPointerValue(info.Name),
		Description:    types.StringPointerValue(info.Description),
		Abbreviation:   types.StringPointerValue(info.Abbreviation),
		State:          types.StringNull(),
		Visibility:     types.StringNull(),
		Revision:       types.Int64Null(),
		Version:        types.Int64Null(),
		LastUpdateTime: types.StringNull(),
	}
	if info.Id != nil {
		entry.ID = types.StringValue(info.Id.String())
	}
	if info.State != nil {
		entry.State = types.StringValue(string(*info.State))
	}
	if info.Visibility != nil {
		entry.Visibility = types.StringValue(string(*info.Visibility))
	}
	if info.Revision != nil {
		entry.Revision = types.Int64Value(int64(*info.Revision))
	}
	if info.Version != nil {
		entry.Version = types.Int64Value(int64(*info.Version))
	}
	if info.LastUpdateTime != nil {
		entry.LastUpdateTime = types.StringValue(info.LastUpdateTime.Time.UTC().Format(time.RFC3339Nano))
	}

	properties := map[string]string{}
	if info.Properties != nil {
		for _, p := range *info.Properties {
			if p.Name == nil {
				continue
			}
			properties[*p.Name] = projectHistoryPropertyValue(p.Value)
		}
	}
	m, diags := types.MapValueFrom(ctx, types.StringType, properties)
	entry.Properties = m
	return entry, diags
}

func projectHistoryPropertyValue(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
