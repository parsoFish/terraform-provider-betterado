package taskagent

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// agentCloudTypesID is the fixed id of the data source: the list is organisation-wide.
const agentCloudTypesID = "agent-cloud-types"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*AgentCloudTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentCloudTypesDataSource)(nil)
)

// AgentCloudTypesDataSource is the terraform-plugin-framework data source for
// betterado_agent_cloud_types.
type AgentCloudTypesDataSource struct {
	client *client.AggregatedClient
}

// NewAgentCloudTypesDataSource returns a new framework data source for betterado_agent_cloud_types.
func NewAgentCloudTypesDataSource() datasource.DataSource {
	return &AgentCloudTypesDataSource{}
}

type agentCloudTypesDataModel struct {
	ID         types.String         `tfsdk:"id"`
	CloudTypes []agentCloudTypeItem `tfsdk:"cloud_types"`
}

type agentCloudTypeItem struct {
	Name             types.String                `tfsdk:"name"`
	DisplayName      types.String                `tfsdk:"display_name"`
	InputDescriptors []agentCloudInputDescriptor `tfsdk:"input_descriptors"`
}

type agentCloudInputDescriptor struct {
	ID                         types.String               `tfsdk:"id"`
	Name                       types.String               `tfsdk:"name"`
	Description                types.String               `tfsdk:"description"`
	GroupName                  types.String               `tfsdk:"group_name"`
	Type                       types.String               `tfsdk:"type"`
	InputMode                  types.String               `tfsdk:"input_mode"`
	IsConfidential             types.Bool                 `tfsdk:"is_confidential"`
	UseInDefaultDescription    types.Bool                 `tfsdk:"use_in_default_description"`
	HasDynamicValueInformation types.Bool                 `tfsdk:"has_dynamic_value_information"`
	ValueHint                  types.String               `tfsdk:"value_hint"`
	DependencyInputIDs         []types.String             `tfsdk:"dependency_input_ids"`
	Validation                 *agentCloudInputValidation `tfsdk:"validation"`
	DefaultValue               types.String               `tfsdk:"default_value"`
	PossibleValues             []agentCloudPossibleValue  `tfsdk:"possible_values"`
}

type agentCloudInputValidation struct {
	DataType                    types.String `tfsdk:"data_type"`
	IsRequired                  types.Bool   `tfsdk:"is_required"`
	MinLength                   types.Int64  `tfsdk:"min_length"`
	MaxLength                   types.Int64  `tfsdk:"max_length"`
	MinValue                    types.String `tfsdk:"min_value"`
	MaxValue                    types.String `tfsdk:"max_value"`
	Pattern                     types.String `tfsdk:"pattern"`
	PatternMismatchErrorMessage types.String `tfsdk:"pattern_mismatch_error_message"`
}

type agentCloudPossibleValue struct {
	Value        types.String `tfsdk:"value"`
	DisplayValue types.String `tfsdk:"display_value"`
}

func (d *AgentCloudTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_cloud_types"
}

func (d *AgentCloudTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	flag := func(desc string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: desc} }
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the agent cloud types the organisation supports. " +
			"The list is empty until an extension that provides an agent cloud is installed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source.",
			},
			"cloud_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The agent cloud types, ordered by name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":         str("The name of the agent cloud type."),
						"display_name": str("The display name of the agent cloud type."),
						"input_descriptors": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The inputs an agent cloud of this type takes.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":                            str("The identifier of the input."),
									"name":                          str("The label of the input."),
									"description":                   str("What the input is used for."),
									"group_name":                    str("The group the input belongs to."),
									"type":                          str("The underlying data type of the input value."),
									"input_mode":                    str("The mode in which the value is entered, for example textbox or combo."),
									"is_confidential":               flag("Whether the input is confidential, such as a password or key."),
									"use_in_default_description":    flag("Whether the input is part of the default generated description."),
									"has_dynamic_value_information": flag("Whether the possible values are fetched when the dependency inputs change."),
									"value_hint":                    str("A hint for the input value, usable as a placeholder."),
									"dependency_input_ids": schema.ListAttribute{
										Computed:    true,
										ElementType: types.StringType,
										Description: "The ids of the inputs this input depends on.",
									},
									"validation": schema.SingleNestedAttribute{
										Computed:    true,
										Description: "How the value of the input is validated.",
										Attributes: map[string]schema.Attribute{
											"data_type":                      str("The data type to validate."),
											"is_required":                    flag("Whether the input is required."),
											"min_length":                     schema.Int64Attribute{Computed: true, Description: "The minimum length."},
											"max_length":                     schema.Int64Attribute{Computed: true, Description: "The maximum length."},
											"min_value":                      str("The minimum value."),
											"max_value":                      str("The maximum value."),
											"pattern":                        str("The pattern the value must match."),
											"pattern_mismatch_error_message": str("The error shown on a pattern mismatch."),
										},
									},
									"default_value": str("The default value of the input."),
									"possible_values": schema.ListNestedAttribute{
										Computed:    true,
										Description: "The values the input can take.",
										NestedObject: schema.NestedAttributeObject{
											Attributes: map[string]schema.Attribute{
												"value":         str("The value stored for the input."),
												"display_value": str("The text shown for the value."),
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *AgentCloudTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = environmentVMConfigure(req.ProviderData, &resp.Diagnostics)
}

func (d *AgentCloudTypesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	cloudTypes, err := d.client.TaskAgentClient.GetAgentCloudTypes(d.client.Ctx, taskagent.GetAgentCloudTypesArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading agent cloud types", fmt.Sprintf("listing agent cloud types: %+v", err))
		return
	}
	model := agentCloudTypesDataModel{
		ID:         types.StringValue(agentCloudTypesID),
		CloudTypes: flattenAgentCloudTypes(cloudTypes),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenAgentCloudTypes turns the API list into the data source model, ordered
// by name so the state does not depend on the service's ordering.
func flattenAgentCloudTypes(input *[]taskagent.TaskAgentCloudType) []agentCloudTypeItem {
	items := []agentCloudTypeItem{}
	if input == nil {
		return items
	}
	for _, cloudType := range *input {
		item := agentCloudTypeItem{
			Name:             agentCloudString(cloudType.Name),
			DisplayName:      agentCloudString(cloudType.DisplayName),
			InputDescriptors: []agentCloudInputDescriptor{},
		}
		if cloudType.InputDescriptors != nil {
			for _, descriptor := range *cloudType.InputDescriptors {
				item.InputDescriptors = append(item.InputDescriptors, flattenAgentCloudInput(descriptor))
			}
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Name.ValueString() < items[j].Name.ValueString() })
	return items
}

func flattenAgentCloudInput(in forminput.InputDescriptor) agentCloudInputDescriptor {
	out := agentCloudInputDescriptor{
		ID:                         agentCloudString(in.Id),
		Name:                       agentCloudString(in.Name),
		Description:                agentCloudString(in.Description),
		GroupName:                  agentCloudString(in.GroupName),
		Type:                       agentCloudString(in.Type),
		IsConfidential:             agentCloudBool(in.IsConfidential),
		UseInDefaultDescription:    agentCloudBool(in.UseInDefaultDescription),
		HasDynamicValueInformation: agentCloudBool(in.HasDynamicValueInformation),
		ValueHint:                  agentCloudString(in.ValueHint),
		DependencyInputIDs:         []types.String{},
		DefaultValue:               types.StringNull(),
		PossibleValues:             []agentCloudPossibleValue{},
		InputMode:                  types.StringNull(),
	}
	if in.InputMode != nil {
		out.InputMode = types.StringValue(string(*in.InputMode))
	}
	if in.DependencyInputIds != nil {
		for _, id := range *in.DependencyInputIds {
			out.DependencyInputIDs = append(out.DependencyInputIDs, types.StringValue(id))
		}
	}
	if v := in.Validation; v != nil {
		validation := &agentCloudInputValidation{
			DataType:                    types.StringNull(),
			IsRequired:                  agentCloudBool(v.IsRequired),
			MinLength:                   types.Int64Null(),
			MaxLength:                   types.Int64Null(),
			MinValue:                    types.StringNull(),
			MaxValue:                    types.StringNull(),
			Pattern:                     agentCloudString(v.Pattern),
			PatternMismatchErrorMessage: agentCloudString(v.PatternMismatchErrorMessage),
		}
		if v.DataType != nil {
			validation.DataType = types.StringValue(string(*v.DataType))
		}
		if v.MinLength != nil {
			validation.MinLength = types.Int64Value(int64(*v.MinLength))
		}
		if v.MaxLength != nil {
			validation.MaxLength = types.Int64Value(int64(*v.MaxLength))
		}
		if v.MinValue != nil {
			validation.MinValue = types.StringValue(strconv.FormatFloat(*v.MinValue, 'f', -1, 64))
		}
		if v.MaxValue != nil {
			validation.MaxValue = types.StringValue(strconv.FormatFloat(*v.MaxValue, 'f', -1, 64))
		}
		out.Validation = validation
	}
	if values := in.Values; values != nil {
		out.DefaultValue = agentCloudString(values.DefaultValue)
		if values.PossibleValues != nil {
			for _, possible := range *values.PossibleValues {
				out.PossibleValues = append(out.PossibleValues, agentCloudPossibleValue{
					Value:        agentCloudString(possible.Value),
					DisplayValue: agentCloudString(possible.DisplayValue),
				})
			}
		}
	}
	return out
}

func agentCloudString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func agentCloudBool(v *bool) types.Bool {
	if v == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*v)
}
