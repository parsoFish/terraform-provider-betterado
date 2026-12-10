package approvalsandchecks

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ datasource.DataSource                   = (*ExclusiveLockDataSource)(nil)
	_ datasource.DataSourceWithConfigure      = (*ExclusiveLockDataSource)(nil)
	_ datasource.DataSourceWithValidateConfig = (*ExclusiveLockDataSource)(nil)
)

// ExclusiveLockDataSource reads an existing exclusive lock check, by id or by its target resource.
type ExclusiveLockDataSource struct {
	client *client.AggregatedClient
}

func NewExclusiveLockDataSource() datasource.DataSource {
	return &ExclusiveLockDataSource{}
}

func (d *ExclusiveLockDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_exclusive_lock"
}

func (d *ExclusiveLockDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func exclusiveLockDataComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func (d *ExclusiveLockDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing exclusive lock check, either by its id or by the resource it is configured on.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the project.",
				Validators:  exclusiveLockProjectIDValidators(),
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the check configuration. Set it, or set `target_resource_id` and `target_resource_type`.",
			},
			"target_resource_id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The id of the resource the check is configured on.",
				Validators:  exclusiveLockNonBlankValidators(),
			},
			"target_resource_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The type of the resource the check is configured on: endpoint, environment, queue, repository, securefile or variablegroup.",
				Validators:  exclusiveLockTargetResourceTypeValidators(),
			},
			"timeout":              schema.Int64Attribute{Computed: true, Description: "Minutes before the check times out."},
			"lock_behavior":        exclusiveLockDataComputedString("What happens to runs waiting for the lock: `sequential` or `runLatest`."),
			"version":              schema.Int64Attribute{Computed: true, Description: "The version of the check configuration, incremented on every write."},
			"target_resource_name": exclusiveLockDataComputedString("The display name the service gives the target resource."),
			"check_type_name":      exclusiveLockDataComputedString("The name of the check type, assigned by the service."),
			"created_by":           exclusiveLockDataComputedString("The display name of the identity that configured the check."),
			"created_on":           exclusiveLockDataComputedString("The time the check was configured (RFC 3339, UTC)."),
			"modified_by":          exclusiveLockDataComputedString("The display name of the identity that last modified the check."),
			"modified_on":          exclusiveLockDataComputedString("The time the check was last modified (RFC 3339, UTC)."),
			"issue": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "The error or warning the service reports for the check configuration; null when it reports none.",
				Attributes: map[string]schema.Attribute{
					"type":             exclusiveLockDataComputedString("The severity, `error` or `warning`."),
					"message":          exclusiveLockDataComputedString("A description of the issue."),
					"detailed_message": exclusiveLockDataComputedString("A more detailed description of the issue."),
				},
			},
		},
	}
}

// ValidateConfig requires a lookup key: the check id, or the target resource (id and type).
func (d *ExclusiveLockDataSource) ValidateConfig(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var id, targetID, targetType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("target_resource_id"), &targetID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("target_resource_type"), &targetType)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if msg := exclusiveLockLookupConflict(id, targetID, targetType); msg != "" {
		resp.Diagnostics.AddError("Invalid lookup", msg)
	}
}

// exclusiveLockLookupConflict returns the error text for an unusable combination of lookup
// attributes, or "" when the combination is usable or cannot be judged (unknown values).
func exclusiveLockLookupConflict(id, targetID, targetType types.String) string {
	if id.IsUnknown() || targetID.IsUnknown() || targetType.IsUnknown() {
		return ""
	}
	byID := !id.IsNull()
	byTarget := !targetID.IsNull() || !targetType.IsNull()
	switch {
	case byID && byTarget:
		return "Set either id, or target_resource_id and target_resource_type, not both."
	case !byID && (targetID.IsNull() || targetType.IsNull()):
		return "Set id, or both target_resource_id and target_resource_type."
	}
	return ""
}

func (d *ExclusiveLockDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model exclusiveLockModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	var check *pipelineschecksextras.CheckConfiguration
	var err error
	if !model.ID.IsNull() {
		check, err = d.readByID(ctx, projectID, model.ID.ValueString())
	} else {
		check, err = d.readByTarget(ctx, projectID, model.TargetResourceID.ValueString(), model.TargetResourceType.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading exclusive lock check", err.Error())
		return
	}
	if err := flattenExclusiveLockFW(&model, check); err != nil {
		resp.Diagnostics.AddError("Error flattening exclusive lock check", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (d *ExclusiveLockDataSource) readByID(ctx context.Context, projectID, rawID string) (*pipelineschecksextras.CheckConfiguration, error) {
	id, err := strconv.Atoi(rawID)
	if err != nil {
		return nil, fmt.Errorf("check id must be an integer, got %q", rawID)
	}
	check, notFound, err := readCheckFromAPI(ctx, d.client, projectID, id)
	if err != nil {
		return nil, err
	}
	if notFound {
		return nil, fmt.Errorf("check configuration %d was not found in project %s", id, projectID)
	}
	if !exclusiveLockIsExclusiveLock(check) {
		return nil, fmt.Errorf("check configuration %d is not an exclusive lock check", id)
	}
	return check, nil
}

func (d *ExclusiveLockDataSource) readByTarget(ctx context.Context, projectID, targetID, targetType string) (*pipelineschecksextras.CheckConfiguration, error) {
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	checks, err := d.client.PipelinesChecksClientExtras.GetCheckConfigurationsOnResource(ctx, pipelineschecksextras.GetCheckConfigurationsOnResourceArgs{
		Project: &projectID, ResourceType: &targetType, ResourceId: &targetID, Expand: &expand,
	})
	if err != nil {
		return nil, err
	}
	if checks == nil {
		return nil, fmt.Errorf("the service returned no check list for %s %s", targetType, targetID)
	}
	var matches []*pipelineschecksextras.CheckConfiguration
	for i := range *checks {
		if check := &(*checks)[i]; exclusiveLockIsExclusiveLock(check) {
			matches = append(matches, check)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return nil, fmt.Errorf("no exclusive lock check is configured on %s %s in project %s", targetType, targetID, projectID)
	default:
		return nil, fmt.Errorf("%d exclusive lock checks are configured on %s %s in project %s; set id to pick one", len(matches), targetType, targetID, projectID)
	}
}

// exclusiveLockIsExclusiveLock reports whether the check is of the exclusive lock check type.
func exclusiveLockIsExclusiveLock(check *pipelineschecksextras.CheckConfiguration) bool {
	return check != nil && check.Type != nil && check.Type.Id != nil &&
		*check.Type.Id == *approvalAndCheckType.ExclusiveLock.Id
}
