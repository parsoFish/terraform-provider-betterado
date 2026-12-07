package build

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &BuildRunPropertiesDataSource{}
	_ datasource.DataSourceWithConfigure = &BuildRunPropertiesDataSource{}
)

// BuildRunPropertiesDataSource is the framework data source for betterado_build_run_properties. It
// reads the property bag of one run (a build).
type BuildRunPropertiesDataSource struct {
	client *client.AggregatedClient
}

// NewBuildRunPropertiesDataSource returns a new framework datasource.DataSource for
// betterado_build_run_properties.
func NewBuildRunPropertiesDataSource() datasource.DataSource {
	return &BuildRunPropertiesDataSource{}
}

type buildRunPropertiesModel struct {
	ID         types.String      `tfsdk:"id"`
	ProjectID  types.String      `tfsdk:"project_id"`
	BuildID    types.Int64       `tfsdk:"build_id"`
	Filter     []string          `tfsdk:"filter"`
	Properties map[string]string `tfsdk:"properties"`
}

func (d *BuildRunPropertiesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_run_properties"
}

func (d *BuildRunPropertiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the properties of one run (a build): the name and value pairs that tasks and " +
			"extensions store on it. Values that are not text are returned as their JSON form.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the run belongs to.",
				Validators:  build06NonEmptyValidators(),
			},
			"build_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the run.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"filter": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Property names to return. When unset every property of the run is returned.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The properties of the run by name; empty when it has none.",
			},
		},
	}
}

func (d *BuildRunPropertiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = build06ConfigureClient(req, resp, "betterado_build_run_properties")
}

func (d *BuildRunPropertiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_run_properties Read: provider client not configured")
		return
	}
	var model buildRunPropertiesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := build.GetBuildPropertiesArgs{
		Project: converter.String(model.ProjectID.ValueString()),
		BuildId: converter.Int(int(model.BuildID.ValueInt64())),
	}
	if len(model.Filter) > 0 {
		filter := append([]string{}, model.Filter...)
		args.Filter = &filter
	}
	collection, err := d.client.BuildClient.GetBuildProperties(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build run properties", err.Error())
		return
	}
	properties, err := buildRunPropertiesFlatten(collection)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build run properties", err.Error())
		return
	}

	model.ID = types.StringValue(fmt.Sprintf("%s/%d", model.ProjectID.ValueString(), model.BuildID.ValueInt64()))
	model.Properties = properties
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// buildRunPropertiesFlatten reads the properties collection the service returns: an object whose
// "value" member maps each property name to its value. The service wraps each value with its type
// ({"$type": "System.String", "$value": "..."}); the wrapper is removed. A value that is not text
// is kept as JSON.
// A response of any other shape is an error, never an empty result.
func buildRunPropertiesFlatten(collection interface{}) (map[string]string, error) {
	properties := map[string]string{}
	body, ok := collection.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("the service returned %T instead of a properties collection", collection)
	}
	raw, present := body["value"]
	if !present || raw == nil {
		return properties, nil
	}
	values, ok := raw.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("the properties collection holds %T instead of an object of values", raw)
	}
	for name, value := range values {
		text, err := buildRunPropertyText(value)
		if err != nil {
			return nil, fmt.Errorf("encoding the value of property %q: %w", name, err)
		}
		properties[name] = text
	}
	return properties, nil
}

// buildRunPropertyText returns the text of one property value. The service sends each value as
// {"$type": ..., "$value": ...}; a bare value (older routes send them) is read as it is.
func buildRunPropertyText(value interface{}) (string, error) {
	if typed, ok := value.(map[string]interface{}); ok {
		if inner, wrapped := typed["$value"]; wrapped {
			value = inner
		}
	}
	if text, isText := value.(string); isText {
		return text, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
