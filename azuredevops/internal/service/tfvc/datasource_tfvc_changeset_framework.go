package tfvc

// datasource_tfvc_changeset_framework.go — terraform-plugin-framework
// implementation of the betterado_tfvc_changeset data source: one TFVC
// changeset with its changes and associated work items.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

var (
	_ datasource.DataSource              = (*ChangesetDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ChangesetDataSource)(nil)
)

// tfvcChangesetMaxChanges is the most changes the service returns for one
// changeset (documented as "maximum 100 changes").
const tfvcChangesetMaxChanges = 100

// ChangesetDataSource is the data source for betterado_tfvc_changeset.
type ChangesetDataSource struct {
	client *client.AggregatedClient
}

// NewChangesetDataSource returns the TFVC changeset data source.
func NewChangesetDataSource() datasource.DataSource { return &ChangesetDataSource{} }

type tfvcChangesetDSModel struct {
	ID               types.String `tfsdk:"id"`
	ChangesetID      types.Int64  `tfsdk:"changeset_id"`
	ProjectID        types.String `tfsdk:"project_id"`
	IncludeDetails   types.Bool   `tfsdk:"include_details"`
	IncludeWorkItems types.Bool   `tfsdk:"include_work_items"`
	MaxChangeCount   types.Int64  `tfsdk:"max_change_count"`
	MaxCommentLength types.Int64  `tfsdk:"max_comment_length"`

	Author           types.Object `tfsdk:"author"`
	CheckedInBy      types.Object `tfsdk:"checked_in_by"`
	Comment          types.String `tfsdk:"comment"`
	CommentTruncated types.Bool   `tfsdk:"comment_truncated"`
	CreatedDate      types.String `tfsdk:"created_date"`
	AccountID        types.String `tfsdk:"account_id"`
	CollectionID     types.String `tfsdk:"collection_id"`
	HasMoreChanges   types.Bool   `tfsdk:"has_more_changes"`
	TeamProjectIDs   types.List   `tfsdk:"team_project_ids"`
	CheckinNotes     types.List   `tfsdk:"checkin_notes"`
	PolicyOverride   types.String `tfsdk:"policy_override_comment"`
	PolicyFailures   types.List   `tfsdk:"policy_failures"`
	Changes          types.List   `tfsdk:"changes"`
	WorkItems        types.List   `tfsdk:"work_items"`
}

var (
	tfvcCheckinNoteTypes = map[string]attr.Type{"name": types.StringType, "value": types.StringType}
	tfvcPolicyFailTypes  = map[string]attr.Type{"policy_name": types.StringType, "message": types.StringType}
	tfvcMergeSourceTypes = map[string]attr.Type{
		"server_item":  types.StringType,
		"is_rename":    types.BoolType,
		"version_from": types.Int64Type,
		"version_to":   types.Int64Type,
	}
	tfvcChangeTypes = map[string]attr.Type{
		"change_type":        types.StringType,
		"item_path":          types.StringType,
		"item_version":       types.Int64Type,
		"is_folder":          types.BoolType,
		"source_server_item": types.StringType,
		"pending_version":    types.Int64Type,
		"merge_sources":      types.ListType{ElemType: types.ObjectType{AttrTypes: tfvcMergeSourceTypes}},
	}
	tfvcWorkItemTypes = map[string]attr.Type{
		"id":             types.Int64Type,
		"title":          types.StringType,
		"state":          types.StringType,
		"work_item_type": types.StringType,
		"assigned_to":    types.StringType,
		"web_url":        types.StringType,
	}
)

func (d *ChangesetDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_changeset"
}

func (d *ChangesetDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one Team Foundation Version Control (TFVC) changeset by its number: who checked it in, when, its comment, the changes it made and the work items it is associated with. Changesets are numbered across the whole organisation, so the project is optional.",
		Attributes: map[string]schema.Attribute{
			"id": tfvcDSComputedString("The changeset number as text."),
			"changeset_id": schema.Int64Attribute{
				Required:    true,
				Description: "The changeset number.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The project ID or name the changeset is read through.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"include_details": schema.BoolAttribute{
				Optional:    true,
				Description: "Read the check-in notes and policy override of the changeset. Default `false`.",
			},
			"include_work_items": schema.BoolAttribute{
				Optional:    true,
				Description: "Read the work items associated with the changeset. Default `false`.",
			},
			"max_change_count": schema.Int64Attribute{
				Optional:    true,
				Description: fmt.Sprintf("The number of changes to read, at most %d. Default `%d`: the changes are not read.", tfvcChangesetMaxChanges, 0),
				Validators:  []validator.Int64{int64validator.Between(0, tfvcChangesetMaxChanges)},
			},
			"max_comment_length": schema.Int64Attribute{
				Optional:    true,
				Description: "Truncate the comment to this many characters.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"author":                  tfvcIdentityDSAttribute("Who authored the changeset."),
			"checked_in_by":           tfvcIdentityDSAttribute("Who checked the changeset in."),
			"comment":                 tfvcDSComputedString("The comment of the changeset."),
			"comment_truncated":       schema.BoolAttribute{Computed: true, Description: "Whether the comment was truncated."},
			"created_date":            tfvcDSComputedString("When the changeset was created, RFC 3339."),
			"account_id":              tfvcDSComputedString("The identifier of the organisation (account) the changeset belongs to."),
			"collection_id":           tfvcDSComputedString("The identifier of the collection the changeset belongs to."),
			"has_more_changes":        schema.BoolAttribute{Computed: true, Description: "Whether the changeset has more changes than `changes` lists."},
			"team_project_ids":        schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The identifiers of the projects the changeset touches."},
			"policy_override_comment": tfvcDSComputedString("The comment of the policy override, when `include_details` is set and the changeset overrode a policy."),
			"checkin_notes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The check-in notes, when `include_details` is set.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":  tfvcDSComputedString("The name of the note."),
					"value": tfvcDSComputedString("The text of the note."),
				}},
			},
			"policy_failures": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The policy failures that were overridden, when `include_details` is set.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"policy_name": tfvcDSComputedString("The name of the policy."),
					"message":     tfvcDSComputedString("The failure message."),
				}},
			},
			"changes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The changes of the changeset, when `max_change_count` is greater than 0.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"change_type":        tfvcDSComputedString("The type of change, for example `add, edit`."),
					"item_path":          tfvcDSComputedString("The server path of the changed item."),
					"item_version":       schema.Int64Attribute{Computed: true, Description: "The version of the changed item."},
					"is_folder":          schema.BoolAttribute{Computed: true, Description: "Whether the changed item is a folder."},
					"source_server_item": tfvcDSComputedString("The server path the item came from, for a rename or branch."),
					"pending_version":    schema.Int64Attribute{Computed: true, Description: "The version a shelved change was pended against."},
					"merge_sources": schema.ListNestedAttribute{
						Computed:    true,
						Description: "The merge sources of a rename or branch.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"server_item":  tfvcDSComputedString("The server item of the merge source."),
							"is_rename":    schema.BoolAttribute{Computed: true, Description: "Whether the source is a rename source rather than a merge source."},
							"version_from": schema.Int64Attribute{Computed: true, Description: "The start of the version range."},
							"version_to":   schema.Int64Attribute{Computed: true, Description: "The end of the version range."},
						}},
					},
				}},
			},
			"work_items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The work items associated with the changeset, when `include_work_items` is set.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":             schema.Int64Attribute{Computed: true, Description: "The work item ID."},
					"title":          tfvcDSComputedString("The title."),
					"state":          tfvcDSComputedString("The state."),
					"work_item_type": tfvcDSComputedString("The work item type."),
					"assigned_to":    tfvcDSComputedString("Who the work item is assigned to."),
					"web_url":        tfvcDSComputedString("The web URL of the work item."),
				}},
			},
		},
	}
}

func (d *ChangesetDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	agg, diags := tfvcClientFrom(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = agg
}

func (d *ChangesetDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.TfvcClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_tfvc_changeset data source Read: provider client not configured")
		return
	}
	var model tfvcChangesetDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := int(model.ChangesetID.ValueInt64())
	args := tfvc.GetChangesetArgs{
		Id:               &id,
		IncludeDetails:   tfvcOptionalBool(model.IncludeDetails),
		IncludeWorkItems: tfvcOptionalBool(model.IncludeWorkItems),
		MaxChangeCount:   tfvcOptionalInt(model.MaxChangeCount),
		MaxCommentLength: tfvcOptionalInt(model.MaxCommentLength),
	}
	if !model.ProjectID.IsNull() {
		project := model.ProjectID.ValueString()
		args.Project = &project
	}
	changeset, err := d.client.TfvcClient.GetChangeset(ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("TFVC changeset not found",
				fmt.Sprintf("changeset %d does not exist, or the project has no TFVC source control: %s", id, err))
			return
		}
		resp.Diagnostics.AddError("Error reading TFVC changeset", err.Error())
		return
	}
	if changeset == nil || changeset.ChangesetId == nil {
		resp.Diagnostics.AddError("TFVC changeset not found", fmt.Sprintf("the service returned no changeset %d", id))
		return
	}

	diags := tfvcFlattenChangeset(&model, changeset)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// tfvcOptionalInt returns a pointer to the value, nil when it is not configured.
func tfvcOptionalInt(i types.Int64) *int {
	if i.IsNull() || i.IsUnknown() {
		return nil
	}
	v := int(i.ValueInt64())
	return &v
}

// tfvcFlattenChangeset fills the computed attributes of the model.
func tfvcFlattenChangeset(model *tfvcChangesetDSModel, c *git.TfvcChangeset) diag.Diagnostics {
	var diags diag.Diagnostics
	var d diag.Diagnostics

	model.ID = types.StringValue(fmt.Sprintf("%d", *c.ChangesetId))
	model.Author, d = tfvcIdentity(c.Author)
	diags.Append(d...)
	model.CheckedInBy, d = tfvcIdentity(c.CheckedInBy)
	diags.Append(d...)
	model.Comment = tfvcString(c.Comment)
	model.CommentTruncated = tfvcBool(c.CommentTruncated)
	model.CreatedDate = tfvcTime(c.CreatedDate)
	model.AccountID = types.StringNull()
	if c.AccountId != nil {
		model.AccountID = types.StringValue(c.AccountId.String())
	}
	model.CollectionID = types.StringNull()
	if c.CollectionId != nil {
		model.CollectionID = types.StringValue(c.CollectionId.String())
	}
	model.HasMoreChanges = tfvcBool(c.HasMoreChanges)

	projectIDs := []string{}
	if c.TeamProjectIds != nil {
		for _, p := range *c.TeamProjectIds {
			projectIDs = append(projectIDs, p.String())
		}
	}
	model.TeamProjectIDs, d = tfvcStringList(projectIDs)
	diags.Append(d...)

	notes := []attr.Value{}
	if c.CheckinNotes != nil {
		for _, n := range *c.CheckinNotes {
			obj, od := types.ObjectValue(tfvcCheckinNoteTypes, map[string]attr.Value{"name": tfvcString(n.Name), "value": tfvcString(n.Value)})
			diags.Append(od...)
			notes = append(notes, obj)
		}
	}
	model.CheckinNotes, d = types.ListValue(types.ObjectType{AttrTypes: tfvcCheckinNoteTypes}, notes)
	diags.Append(d...)

	model.PolicyOverride = types.StringNull()
	failures := []attr.Value{}
	if c.PolicyOverride != nil {
		model.PolicyOverride = tfvcString(c.PolicyOverride.Comment)
		if c.PolicyOverride.PolicyFailures != nil {
			for _, f := range *c.PolicyOverride.PolicyFailures {
				obj, od := types.ObjectValue(tfvcPolicyFailTypes, map[string]attr.Value{"policy_name": tfvcString(f.PolicyName), "message": tfvcString(f.Message)})
				diags.Append(od...)
				failures = append(failures, obj)
			}
		}
	}
	model.PolicyFailures, d = types.ListValue(types.ObjectType{AttrTypes: tfvcPolicyFailTypes}, failures)
	diags.Append(d...)

	changes := []attr.Value{}
	if c.Changes != nil {
		for i := range *c.Changes {
			obj, cd := tfvcFlattenChange(&(*c.Changes)[i])
			diags.Append(cd...)
			changes = append(changes, obj)
		}
	}
	model.Changes, d = types.ListValue(types.ObjectType{AttrTypes: tfvcChangeTypes}, changes)
	diags.Append(d...)

	items := []attr.Value{}
	if c.WorkItems != nil {
		for _, w := range *c.WorkItems {
			obj, wd := types.ObjectValue(tfvcWorkItemTypes, map[string]attr.Value{
				"id": tfvcInt64(w.Id), "title": tfvcString(w.Title), "state": tfvcString(w.State),
				"work_item_type": tfvcString(w.WorkItemType), "assigned_to": tfvcString(w.AssignedTo), "web_url": tfvcString(w.WebUrl),
			})
			diags.Append(wd...)
			items = append(items, obj)
		}
	}
	model.WorkItems, d = types.ListValue(types.ObjectType{AttrTypes: tfvcWorkItemTypes}, items)
	diags.Append(d...)
	return diags
}

// tfvcFlattenChange flattens one change. The item is an untyped JSON object:
// its path, version and folder flag are read when present.
func tfvcFlattenChange(c *git.TfvcChange) (types.Object, diag.Diagnostics) {
	var diags diag.Diagnostics
	changeType := types.StringNull()
	if c.ChangeType != nil {
		changeType = types.StringValue(strings.TrimSpace(string(*c.ChangeType)))
	}
	itemPath, itemVersion, isFolder := types.StringNull(), types.Int64Null(), types.BoolNull()
	if item, ok := c.Item.(map[string]interface{}); ok {
		if p, ok := item["path"].(string); ok {
			itemPath = types.StringValue(p)
		}
		if v, ok := item["version"].(float64); ok {
			itemVersion = types.Int64Value(int64(v))
		}
		if f, ok := item["isFolder"].(bool); ok {
			isFolder = types.BoolValue(f)
		}
	}
	sources := []attr.Value{}
	if c.MergeSources != nil {
		for _, m := range *c.MergeSources {
			obj, d := types.ObjectValue(tfvcMergeSourceTypes, map[string]attr.Value{
				"server_item": tfvcString(m.ServerItem), "is_rename": tfvcBool(m.IsRename),
				"version_from": tfvcInt64(m.VersionFrom), "version_to": tfvcInt64(m.VersionTo),
			})
			diags.Append(d...)
			sources = append(sources, obj)
		}
	}
	sourceList, d := types.ListValue(types.ObjectType{AttrTypes: tfvcMergeSourceTypes}, sources)
	diags.Append(d...)
	obj, d := types.ObjectValue(tfvcChangeTypes, map[string]attr.Value{
		"change_type": changeType, "item_path": itemPath, "item_version": itemVersion, "is_folder": isFolder,
		"source_server_item": tfvcString(c.SourceServerItem), "pending_version": tfvcInt64(c.PendingVersion),
		"merge_sources": sourceList,
	})
	diags.Append(d...)
	return obj, diags
}
