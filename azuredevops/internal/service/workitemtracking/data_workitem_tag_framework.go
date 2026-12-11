package workitemtracking

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*WorkItemTagDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*WorkItemTagDataSource)(nil)
)

// WorkItemTagDataSource is the framework implementation of the betterado_workitem_tag data source.
type WorkItemTagDataSource struct {
	client *client.AggregatedClient
}

// NewWorkItemTagDataSource returns a new datasource.DataSource for betterado_workitem_tag.
func NewWorkItemTagDataSource() datasource.DataSource {
	return &WorkItemTagDataSource{}
}

// workItemTagDataModel is the model of the betterado_workitem_tag data source.
type workItemTagDataModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	LastUpdated types.String `tfsdk:"last_updated"`
}

func (d *WorkItemTagDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitem_tag"
}

func (d *WorkItemTagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads a work item tag definition of an Azure DevOps project by name or by ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the tag definition. Exactly one of `id` or `name` must be set.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
					stringvalidator.ExactlyOneOf(path.MatchRoot("name")),
				},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the tag belongs to.",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the tag (case-insensitive). Exactly one of `id` or `name` must be set.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(witMiscNonBlankRegexp, witMiscBlankMessage),
				},
			},
			"last_updated": schema.StringAttribute{
				Computed:    true,
				Description: "When the tag definition was last updated (RFC 3339).",
			},
		},
	}
}

func (d *WorkItemTagDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	c, diags := witMiscClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if c != nil {
		d.client = c
	}
}

func (d *WorkItemTagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitem_tag data source Read: provider client not configured")
		return
	}
	var model workItemTagDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project := model.ProjectID.ValueString()

	// One tag is read directly: the route takes an id or a name, and unlike the
	// project listing (served by replicas that lag a write and answer
	// inconsistently) a direct read finds a tag that was just created.
	var ref, notFound string
	byName := false
	if !model.ID.IsNull() && !model.ID.IsUnknown() {
		id, parseErr := uuid.Parse(model.ID.ValueString())
		if parseErr != nil {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Invalid tag ID", parseErr.Error())
			return
		}
		ref, notFound = id.String(), fmt.Sprintf("project %s has no tag with id %s", project, id)
	} else {
		name := model.Name.ValueString()
		ref, notFound = name, fmt.Sprintf("project %s has no tag named %q", project, name)
		byName = true
	}

	tag, err := d.client.WorkItemTrackingClient.GetTag(ctx, workitemtracking.GetTagArgs{
		Project:     &project,
		TagIdOrName: &ref,
	})
	if err != nil && byName {
		// A name travels in the path of the direct read, and the service may not
		// resolve every name there. The listing matches any name, so a tag it
		// shows is still found.
		if tags, listErr := witTagList(ctx, d.client.WorkItemTrackingClient, project); listErr == nil {
			if found := witTagFind(tags, ref); found != nil {
				tag, err = found, nil
			}
		}
	}
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Work item tag not found", notFound)
			return
		}
		resp.Diagnostics.AddError("Error reading work item tag", fmt.Sprintf("GetTag(%s) in project %s: %v", ref, project, err))
		return
	}

	f, err := witTagFlatten(tag)
	if err != nil {
		resp.Diagnostics.AddError("Error reading work item tag", err.Error())
		return
	}
	model.ID = f.ID
	model.Name = f.Name
	model.LastUpdated = f.LastUpdated
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
