package workitemtrackingprocess

// data_process_field_framework.go — terraform-plugin-framework implementation
// of the betterado_workitemtrackingprocess_process_field data source (one
// field of the process-level field catalogue, by reference name).

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witprocessfield"
)

var (
	_ datasource.DataSource              = &processFieldDataSource{}
	_ datasource.DataSourceWithConfigure = &processFieldDataSource{}
)

type processFieldDataSource struct {
	client *client.AggregatedClient
}

// NewProcessFieldDataSource returns the process field data source.
func NewProcessFieldDataSource() datasource.DataSource {
	return &processFieldDataSource{}
}

type processFieldDataSourceModel struct {
	ID            types.String `tfsdk:"id"`
	ProcessID     types.String `tfsdk:"process_id"`
	ReferenceName types.String `tfsdk:"reference_name"`
	Name          types.String `tfsdk:"name"`
	Type          types.String `tfsdk:"type"`
	Description   types.String `tfsdk:"description"`
	IsIdentity    types.Bool   `tfsdk:"is_identity"`
	IsLocked      types.Bool   `tfsdk:"is_locked"`
	URL           types.String `tfsdk:"url"`
}

func (d *processFieldDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workitemtrackingprocess_process_field"
}

func (d *processFieldDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one field of a process's field catalogue by reference name, for example `System.Title`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source, `<process_id>/<reference_name>`.",
			},
			"process_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the process.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"reference_name": schema.StringAttribute{
				Required:    true,
				Description: "The reference name of the field, for example `System.Title`.",
				Validators:  []validator.String{processNonWhiteSpaceValidator},
			},
			"name": schema.StringAttribute{
				Computed:    true,
				Description: "Display name of the field.",
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "Type of the field (string, integer, dateTime, plainText, html, treePath, history, double, guid, boolean, identity, picklistString, picklistInteger, picklistDouble).",
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "Description of the field.",
			},
			"is_identity": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the field holds an identity.",
			},
			"is_locked": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the field is locked (cannot be changed).",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "URL of the field.",
			},
		},
	}
}

func (d *processFieldDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = configureDataSourceClient(req, resp)
}

func (d *processFieldDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.WitProcessFieldClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_workitemtrackingprocess_process_field data source Read: provider client not configured")
		return
	}

	var model processFieldDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	processID, err := parseDataSourceUUID("process_id", model.ProcessID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid process id", err.Error())
		return
	}
	refName := model.ReferenceName.ValueString()

	field, err := d.client.WitProcessFieldClient.GetProcessField(ctx, &witprocessfield.GetProcessFieldArgs{
		ProcessId:    &processID,
		FieldRefName: &refName,
	})
	if err != nil {
		switch {
		case errors.Is(err, witprocessfield.ErrFieldNotFound):
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("field %s not found in process %s", refName, processID))
		case utils.ResponseWasNotFound(err):
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("process %s not found", processID))
		default:
			resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading field %s of process %s: %s", refName, processID, err))
		}
		return
	}

	// reference_name stays as configured: the match is case-insensitive and a
	// data source must not change a value it was given.
	model.ID = types.StringValue(processID.String() + "/" + refName)
	model.Name = optionalString(field.Name)
	model.Type = types.StringNull()
	if field.Type != nil {
		model.Type = types.StringValue(string(*field.Type))
	}
	model.Description = optionalString(field.Description)
	model.IsIdentity = optionalBool(field.IsIdentity)
	model.IsLocked = optionalBool(field.IsLocked)
	model.URL = optionalString(field.Url)

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
