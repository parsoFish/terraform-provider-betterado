package workitemtrackingprocess

// data_state_framework.go — terraform-plugin-framework implementation of the
// betterado_workitemtrackingprocess_state data source: one state definition of a work item
// type, found by id or by name, so the id of a system or inherited state can be looked up.

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

var (
	_ datasource.DataSource                     = &stateDefinitionDataSource{}
	_ datasource.DataSourceWithConfigure        = &stateDefinitionDataSource{}
	_ datasource.DataSourceWithConfigValidators = &stateDefinitionDataSource{}
)

type stateDefinitionDataSource struct {
	client *client.AggregatedClient
}

// NewStateDataSource returns the single work item state data source.
func NewStateDataSource() datasource.DataSource {
	return &stateDefinitionDataSource{}
}

type stateDefinitionDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	ProcessID         types.String `tfsdk:"process_id"`
	WorkItemTypeID    types.String `tfsdk:"work_item_type_id"`
	Name              types.String `tfsdk:"name"`
	Color             types.String `tfsdk:"color"`
	StateCategory     types.String `tfsdk:"state_category"`
	Order             types.Int64  `tfsdk:"order"`
	Hidden            types.Bool   `tfsdk:"hidden"`
	CustomizationType types.String `tfsdk:"customization_type"`
	URL               types.String `tfsdk:"url"`
}

func (d *stateDefinitionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_state"
}

func (d *stateDefinitionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one state of a work item type in a process, system and inherited states included. " +
			"Set exactly one of `id` or `name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The ID of the state. Set either `id` or `name`.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"work_item_type_id": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the work item type, for example `Microsoft.VSTS.WorkItemTypes.Bug`.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Name of the state. Set either `id` or `name`; the name is matched case-insensitively.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"color": schema.StringAttribute{
				Computed:    true,
				Description: "Color of the state as a hexadecimal code with a leading `#`.",
			},
			"state_category": schema.StringAttribute{
				Computed:    true,
				Description: "Category of the state (Proposed, InProgress, Resolved, Completed or Removed).",
			},
			"order": schema.Int64Attribute{
				Computed:    true,
				Description: "Order of the state within its category.",
			},
			"hidden": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the state is hidden. The service omits the property for a visible state, which reads as `false`.",
			},
			"customization_type": schema.StringAttribute{
				Computed:    true,
				Description: "Whether the state is a `system`, `inherited` or `custom` state.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "URL of the state.",
			},
		},
	}
}

func (d *stateDefinitionDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *stateDefinitionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *stateDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_state data source Read: provider client not configured")
		return
	}

	var model stateDefinitionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}
	witRefName := model.WorkItemTypeID.ValueString()

	var found *workitemtrackingprocess.WorkItemStateResultModel
	if !model.ID.IsNull() && !model.ID.IsUnknown() {
		stateID, idErr := parseDataSourceUUID("id", model.ID.ValueString())
		if idErr != nil {
			resp.Diagnostics.AddError("Invalid state id", idErr.Error())
			return
		}
		found, err = d.client.WorkItemTrackingProcessClient.GetStateDefinition(ctx, workitemtrackingprocess.GetStateDefinitionArgs{
			ProcessId:  &processID,
			WitRefName: &witRefName,
			StateId:    &stateID,
		})
		if err != nil {
			d.addReadError(resp, err, fmt.Sprintf("state %s of work item type %s in process %s", stateID, witRefName, processID))
			return
		}
		if found == nil {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("state %s of work item type %s not found in process %s", stateID, witRefName, processID))
			return
		}
	} else {
		name := model.Name.ValueString()
		states, listErr := d.client.WorkItemTrackingProcessClient.GetStateDefinitions(ctx, workitemtrackingprocess.GetStateDefinitionsArgs{
			ProcessId:  &processID,
			WitRefName: &witRefName,
		})
		if listErr != nil {
			d.addReadError(resp, listErr, fmt.Sprintf("states of work item type %s in process %s", witRefName, processID))
			return
		}
		found = stateDefinitionByName(states, name)
		if found == nil {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("state %q not found in work item type %s of process %s", name, witRefName, processID))
			return
		}
	}

	// process_id, work_item_type_id and whichever of id / name was configured stay as given:
	// a data source must not change a value it was handed.
	if found.Id != nil {
		model.ID = types.StringValue(found.Id.String())
	}
	if found.Name != nil && model.Name.IsNull() {
		model.Name = types.StringValue(*found.Name)
	}
	model.Color = types.StringNull()
	if found.Color != nil {
		model.Color = types.StringValue(stateColorFromAPI(*found.Color))
	}
	model.StateCategory = optionalString(found.StateCategory)
	model.Order = types.Int64Null()
	if found.Order != nil {
		model.Order = types.Int64Value(int64(*found.Order))
	}
	model.Hidden = types.BoolValue(found.Hidden != nil && *found.Hidden)
	model.CustomizationType = types.StringNull()
	if found.CustomizationType != nil {
		model.CustomizationType = types.StringValue(string(*found.CustomizationType))
	}
	model.URL = optionalString(found.Url)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (d *stateDefinitionDataSource) addReadError(resp *datasource.ReadResponse, err error, what string) {
	if utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Not found", fmt.Sprintf("%s not found", what))
		return
	}
	resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading %s: %s", what, err))
}

// stateDefinitionByName returns the state with the given name, compared case-insensitively.
func stateDefinitionByName(states *[]workitemtrackingprocess.WorkItemStateResultModel, name string) *workitemtrackingprocess.WorkItemStateResultModel {
	if states == nil {
		return nil
	}
	for i := range *states {
		s := (*states)[i]
		if s.Name != nil && strings.EqualFold(*s.Name, name) {
			return &s
		}
	}
	return nil
}
