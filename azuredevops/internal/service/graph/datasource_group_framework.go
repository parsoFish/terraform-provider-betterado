package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	graphapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = &groupDataSource{}
	_ datasource.DataSourceWithConfigValidators = &groupDataSource{}
)

// groupDataSource is the terraform-plugin-framework data source for
// betterado_group.
type groupDataSource struct {
	client *client.AggregatedClient
}

// NewGroupDataSource returns a new framework data source for betterado_group.
func NewGroupDataSource() datasource.DataSource {
	return &groupDataSource{}
}

// groupDataSourceModel is the tfsdk model for the data source.
type groupDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	ProjectID  types.String `tfsdk:"project_id"`
	Descriptor types.String `tfsdk:"descriptor"`
	Origin     types.String `tfsdk:"origin"`
	OriginID   types.String `tfsdk:"origin_id"`
	GroupID    types.String `tfsdk:"group_id"`
	// Attributes read from the group.
	Description   types.String `tfsdk:"description"`
	Mail          types.String `tfsdk:"mail"`
	Domain        types.String `tfsdk:"domain"`
	PrincipalName types.String `tfsdk:"principal_name"`
	SubjectKind   types.String `tfsdk:"subject_kind"`
	IsDeleted     types.Bool   `tfsdk:"is_deleted"`
}

func (d *groupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_group"
}

func (d *groupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up an Azure DevOps group by name (and optionally project), or by descriptor, origin_id or group_id. Exactly one of name, descriptor, origin_id and group_id must be set.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor of the group (used as the data source ID).",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The display name of the group. Looks the group up by name.",
			},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID of the project the group belongs to. If omitted, collection-level groups are searched. Applies to lookups by name and origin_id; it cannot be combined with descriptor or group_id.",
			},
			"descriptor": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The descriptor of the group. Looks the group up by descriptor.",
			},
			"origin": schema.StringAttribute{
				Computed:    true,
				Description: "The origin of the group (e.g. vsts, aad).",
			},
			"origin_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The origin-specific identifier of the group. Looks the group up by origin id.",
			},
			"group_id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Validators: []validator.String{
					validate.UUIDString(),
				},
				Description: "The storage key UUID of the group. Looks the group up by storage key.",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the group.",
			},
			"mail": schema.StringAttribute{
				Computed:    true,
				Description: "The mail address of the group.",
			},
			"domain": schema.StringAttribute{
				Computed:    true,
				Description: "The domain of the group: the container of origin (the project scope for a project group, the tenant id for an Entra group).",
			},
			"principal_name": schema.StringAttribute{
				Computed:    true,
				Description: "The principal name of the group.",
			},
			"subject_kind": schema.StringAttribute{
				Computed:    true,
				Description: "The subject kind of the group (group).",
			},
			"is_deleted": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the group has been deleted.",
			},
		},
	}
}

func (d *groupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

// ConfigValidators requires exactly one lookup key and keeps project_id to the
// lookups it scopes.
func (d *groupDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("name"),
			path.MatchRoot("descriptor"),
			path.MatchRoot("origin_id"),
			path.MatchRoot("group_id"),
		),
		datasourcevalidator.Conflicting(path.MatchRoot("project_id"), path.MatchRoot("descriptor")),
		datasourcevalidator.Conflicting(path.MatchRoot("project_id"), path.MatchRoot("group_id")),
	}
}

func (d *groupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_group data source Read: provider client not configured")
		return
	}

	var model groupDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	target, err := d.findGroup(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	storageKey, err := d.client.GraphClient.GetStorageKey(ctx, graphapi.GetStorageKeyArgs{
		SubjectDescriptor: target.Descriptor,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("getting storage key for group %q: %s", converter.ToString(target.DisplayName, ""), err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenGroupDataSource(model, target, storageKey))...)
}

// findGroup resolves the group the configuration names by whichever lookup key
// is set.
func (d *groupDataSource) findGroup(ctx context.Context, model groupDataSourceModel) (*graphapi.GraphGroup, error) {
	switch {
	case isSet(model.Descriptor):
		return d.getGroupByDescriptor(ctx, model.Descriptor.ValueString())
	case isSet(model.GroupID):
		key, err := uuid.Parse(model.GroupID.ValueString())
		if err != nil {
			return nil, fmt.Errorf("parsing group_id: %w", err)
		}
		desc, err := d.client.GraphClient.GetDescriptor(ctx, graphapi.GetDescriptorArgs{StorageKey: &key})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil, fmt.Errorf("could not find group with group_id %q", model.GroupID.ValueString())
			}
			return nil, fmt.Errorf("getting descriptor for group_id %q: %w", model.GroupID.ValueString(), err)
		}
		if desc == nil || desc.Value == nil {
			return nil, fmt.Errorf("no descriptor returned for group_id %q", model.GroupID.ValueString())
		}
		return d.getGroupByDescriptor(ctx, *desc.Value)
	}

	projectID := model.ProjectID.ValueString()
	projectDescriptor, err := getProjectDescriptor(ctx, d.client, projectID)
	if err != nil {
		return nil, fmt.Errorf("getting descriptor for project %q: %w", projectID, err)
	}
	groups, err := getGroupsForDescriptor(ctx, d.client, projectDescriptor)
	if err != nil {
		if projectID != "" {
			return nil, fmt.Errorf("finding groups for project %q: %w", projectID, err)
		}
		return nil, fmt.Errorf("finding groups: %w", err)
	}

	var target *graphapi.GraphGroup
	var key string
	if isSet(model.OriginID) {
		key = fmt.Sprintf("origin_id %q", model.OriginID.ValueString())
		target = selectGroupByOriginID(groups, model.OriginID.ValueString())
	} else {
		key = fmt.Sprintf("name %q", model.Name.ValueString())
		target = selectGroup(groups, model.Name.ValueString())
	}
	if target == nil {
		if projectID != "" {
			return nil, fmt.Errorf("could not find group with %s in project %q", key, projectID)
		}
		return nil, fmt.Errorf("could not find group with %s", key)
	}
	if target.Descriptor == nil {
		return nil, fmt.Errorf("the group with %s has no descriptor", key)
	}
	return target, nil
}

// getGroupByDescriptor reads one group, treating a deleted group as not found.
func (d *groupDataSource) getGroupByDescriptor(ctx context.Context, descriptor string) (*graphapi.GraphGroup, error) {
	grp, err := d.client.GraphClient.GetGroup(ctx, graphapi.GetGroupArgs{
		GroupDescriptor: converter.String(descriptor),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return nil, fmt.Errorf("could not find group with descriptor %q", descriptor)
		}
		return nil, fmt.Errorf("getting group %q: %w", descriptor, err)
	}
	if grp == nil || grp.Descriptor == nil || (grp.IsDeleted != nil && *grp.IsDeleted) {
		return nil, fmt.Errorf("could not find group with descriptor %q", descriptor)
	}
	return grp, nil
}

// flattenGroupDataSource builds the state from the group found. A lookup key
// the configuration set is kept exactly as written; the others are filled from
// the group.
func flattenGroupDataSource(model groupDataSourceModel, grp *graphapi.GraphGroup, storageKey *graphapi.GraphStorageKeyResult) *groupDataSourceModel {
	out := model
	out.ID = types.StringValue(*grp.Descriptor)
	if !isSet(out.Descriptor) {
		out.Descriptor = types.StringValue(*grp.Descriptor)
	}
	if !isSet(out.Name) {
		out.Name = strPtrToStringValue(grp.DisplayName)
	}
	if !isSet(out.OriginID) {
		out.OriginID = strPtrToStringValue(grp.OriginId)
	}
	if !isSet(out.GroupID) {
		out.GroupID = types.StringValue("")
		if storageKey != nil && storageKey.Value != nil {
			out.GroupID = types.StringValue(storageKey.Value.String())
		}
	}
	out.Origin = strPtrToStringValue(grp.Origin)
	out.Description = strPtrToStringValue(grp.Description)
	out.Mail = strPtrToStringValue(grp.MailAddress)
	out.Domain = strPtrToStringValue(grp.Domain)
	out.PrincipalName = strPtrToStringValue(grp.PrincipalName)
	out.SubjectKind = strPtrToStringValue(grp.SubjectKind)
	out.IsDeleted = types.BoolValue(grp.IsDeleted != nil && *grp.IsDeleted)
	return &out
}

// isSet reports whether the configuration gave the attribute a value.
func isSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}

// selectGroupByOriginID finds the first group whose origin id matches.
func selectGroupByOriginID(groups *[]graphapi.GraphGroup, originID string) *graphapi.GraphGroup {
	if groups == nil {
		return nil
	}
	for i := range *groups {
		group := &(*groups)[i]
		if group.OriginId != nil && strings.EqualFold(*group.OriginId, originID) {
			return group
		}
	}
	return nil
}
