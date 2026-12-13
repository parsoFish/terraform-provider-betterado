package taskagent

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*VariableGroupDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*VariableGroupDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*VariableGroupDataSource)(nil)
)

// VariableGroupDataSource is the terraform-plugin-framework implementation of betterado_variable_group data source.
type VariableGroupDataSource struct {
	client *client.AggregatedClient
}

// NewVariableGroupDataSource returns a new datasource.DataSource for betterado_variable_group.
func NewVariableGroupDataSource() datasource.DataSource {
	return &VariableGroupDataSource{}
}

// variableGroupDataModel is the Terraform state model for the betterado_variable_group data source.
type variableGroupDataModel struct {
	ID              types.String `tfsdk:"id"`
	VariableGroupID types.Int64  `tfsdk:"variable_group_id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	AllowAccess     types.Bool   `tfsdk:"allow_access"`
	Variable        types.List   `tfsdk:"variable"`
	KeyVault        types.List   `tfsdk:"key_vault"`
	Type            types.String `tfsdk:"type"`
	IsShared        types.Bool   `tfsdk:"is_shared"`
	CreatedBy       types.String `tfsdk:"created_by"`
	CreatedOn       types.String `tfsdk:"created_on"`
	ModifiedBy      types.String `tfsdk:"modified_by"`
	ModifiedOn      types.String `tfsdk:"modified_on"`
}

// keyVaultDataModel is the state model of the data source key_vault block.
type keyVaultDataModel struct {
	Name              types.String `tfsdk:"name"`
	ServiceEndpointID types.String `tfsdk:"service_endpoint_id"`
	LastRefreshedOn   types.String `tfsdk:"last_refreshed_on"`
}

// variableDataAttrTypes mirrors variableAttrTypes but for the data source (no secret_value sensitivity difference in schema type).
var variableDataAttrTypes = map[string]attr.Type{
	"name":         types.StringType,
	"value":        types.StringType,
	"secret_value": types.StringType,
	"is_secret":    types.BoolType,
	"is_read_only": types.BoolType,
	"content_type": types.StringType,
	"enabled":      types.BoolType,
	"expires":      types.StringType,
}

// keyVaultDataAttrTypes for the data source key_vault block (no search_depth in data source).
var keyVaultDataAttrTypes = map[string]attr.Type{
	"name":                types.StringType,
	"service_endpoint_id": types.StringType,
	"last_refreshed_on":   types.StringType,
}

func (d *VariableGroupDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_variable_group"
}

func (d *VariableGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access information about an existing Variable Group within Azure DevOps.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the variable group.",
			},
			"variable_group_id": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "The numeric ID of the variable group to look up. Exactly one of `variable_group_id` and `name` must be set.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the variable group to look up. Exactly one of `variable_group_id` and `name` must be set.",
				Validators:  []validator.String{variableGroupNonBlankValidator()},
			},
			"description": schema.StringAttribute{
				Computed:    true,
				Description: "The description of the variable group.",
			},
			"allow_access": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether this variable group is shared by all pipelines in the project.",
			},
			// variable uses ListNestedAttribute (not Set) for consistency with the resource
			// schema and to avoid the set-hash/sensitive-attribute bug.  Since all attributes
			// are Computed-only there is no Default-in-set issue, but using List also gives
			// a stable alphabetical ordering that users can rely on.
			"variable": schema.ListNestedAttribute{
				Computed:    true,
				Description: "One or more variable blocks.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The key or name of the variable.",
						},
						"value": schema.StringAttribute{
							Computed:    true,
							Description: "The value of the variable.",
						},
						"secret_value": schema.StringAttribute{
							Computed:    true,
							Sensitive:   true,
							Description: "The secret value of the variable. Always empty: the service does not return the value of a secret variable.",
						},
						"is_secret": schema.BoolAttribute{
							Computed:    true,
							Description: "If `true`, the variable is a secret.",
						},
						"is_read_only": schema.BoolAttribute{
							Computed:    true,
							Description: "If `true`, the variable cannot be changed at pipeline runtime.",
						},
						"content_type": schema.StringAttribute{
							Computed:    true,
							Description: "The content type of the variable (for key vault variables).",
						},
						"enabled": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the variable is enabled (for key vault variables).",
						},
						"expires": schema.StringAttribute{
							Computed:    true,
							Description: "The expiry date of the variable (for key vault variables).",
						},
					},
				},
			},
			"key_vault": schema.ListNestedAttribute{
				Computed:    true,
				Description: "A key_vault block if this variable group is backed by an Azure Key Vault.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "The name of the Azure Key Vault.",
						},
						"service_endpoint_id": schema.StringAttribute{
							Computed:    true,
							Description: "The ID of the Azure RM service endpoint.",
						},
						"last_refreshed_on": schema.StringAttribute{
							Computed:    true,
							Description: "The time the Key Vault secrets of this group were last refreshed (RFC 3339).",
						},
					},
				},
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "The type of the variable group: `Vsts` or `AzureKeyVault`.",
			},
			"is_shared": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the variable group is shared with other projects.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that created the variable group.",
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "The time the variable group was created (RFC 3339).",
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last modified the variable group.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "The time the variable group was last modified (RFC 3339).",
			},
		},
	}
}

// ConfigValidators requires exactly one lookup key.
func (d *VariableGroupDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("variable_group_id"), path.MatchRoot("name")),
	}
}

func (d *VariableGroupDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected DataSource Configure Type",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *VariableGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config variableGroupDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := config.ProjectID.ValueString()
	vg, err := d.lookup(ctx, projectID, config)
	if err != nil {
		resp.Diagnostics.AddError("Error reading variable group", err.Error())
		return
	}

	state, diags := d.flattenToDataModel(ctx, vg, projectID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	allowAccess, err := d.readAllowAccess(ctx, projectID, *vg.Id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading allow_access", err.Error())
		return
	}
	state.AllowAccess = types.BoolValue(allowAccess)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// lookup finds the variable group by numeric id, or by exact name. A name that
// matches no group, or more than one, is an error rather than a silent first match.
func (d *VariableGroupDataSource) lookup(ctx context.Context, projectID string, config variableGroupDataModel) (*taskagent.VariableGroup, error) {
	if !config.VariableGroupID.IsNull() && !config.VariableGroupID.IsUnknown() {
		id := int(config.VariableGroupID.ValueInt64())
		vg, err := d.client.TaskAgentClient.GetVariableGroup(ctx, taskagent.GetVariableGroupArgs{
			GroupId: &id,
			Project: &projectID,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil, fmt.Errorf("variable group %d not found in project %s", id, projectID)
			}
			return nil, err
		}
		if vg == nil || vg.Id == nil {
			return nil, fmt.Errorf("variable group %d not found in project %s", id, projectID)
		}
		return vg, nil
	}

	name := config.Name.ValueString()
	groups, err := d.client.TaskAgentClient.GetVariableGroups(ctx, taskagent.GetVariableGroupsArgs{
		Project:   &projectID,
		GroupName: &name,
	})
	if err != nil {
		return nil, err
	}
	var matches []*taskagent.VariableGroup
	if groups != nil {
		for i := range *groups {
			g := &(*groups)[i]
			if g.Id != nil && g.Name != nil && strings.EqualFold(*g.Name, name) {
				matches = append(matches, g)
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("unable to find variable group with name: %s", name)
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("%d variable groups are named %q in project %s; look it up by variable_group_id", len(matches), name, projectID)
	}
}

// readAllowAccess reports whether the group is authorised for all pipelines of the project.
func (d *VariableGroupDataSource) readAllowAccess(ctx context.Context, projectID string, groupID int) (bool, error) {
	resourceRefType := "variablegroup"
	groupIDStr := strconv.Itoa(groupID)
	refs, err := d.client.BuildClient.GetProjectResources(ctx, build.GetProjectResourcesArgs{
		Project: &projectID,
		Type:    &resourceRefType,
		Id:      &groupIDStr,
	})
	if err != nil {
		return false, err
	}
	return extractAllowAccess(refs, groupIDStr), nil
}

// flattenToDataModel converts an AzDO VariableGroup into the data source state model.
// Variables are sorted by name for a stable canonical list ordering.
func (d *VariableGroupDataSource) flattenToDataModel(ctx context.Context, vg *taskagent.VariableGroup, projectID string) (variableGroupDataModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	meta := flattenVariableGroupMeta(vg)
	model := variableGroupDataModel{
		ID:              types.StringValue(strconv.Itoa(*vg.Id)),
		VariableGroupID: types.Int64Value(int64(*vg.Id)),
		ProjectID:       types.StringValue(projectID),
		Name:            types.StringValue(converter.ToString(vg.Name, "")),
		Description:     types.StringValue(converter.ToString(vg.Description, "")),
		AllowAccess:     types.BoolValue(false), // filled by the caller
		Type:            types.StringValue(meta.Type),
		IsShared:        types.BoolValue(meta.IsShared),
		CreatedBy:       types.StringValue(meta.CreatedBy),
		CreatedOn:       types.StringValue(meta.CreatedOn),
		ModifiedBy:      types.StringValue(meta.ModifiedBy),
		ModifiedOn:      types.StringValue(meta.ModifiedOn),
	}

	// Sort variable names for stable list ordering.
	varNames := make([]string, 0, len(*vg.Variables))
	for varName := range *vg.Variables {
		varNames = append(varNames, varName)
	}
	sort.Strings(varNames)

	isKeyVault := isKeyVaultVariableGroupType(vg.Type)
	varObjects := make([]attr.Value, 0, len(*vg.Variables))
	for _, varName := range varNames {
		varVal := (*vg.Variables)[varName]
		vm, err := flattenVariable(varName, varVal, isKeyVault, "")
		if err != nil {
			diags.AddError("Error reading variable", err.Error())
			return model, diags
		}

		obj, d := types.ObjectValueFrom(ctx, variableDataAttrTypes, vm)
		diags.Append(d...)
		if diags.HasError() {
			return model, diags
		}
		varObjects = append(varObjects, obj)
	}

	varList, dList := types.ListValue(types.ObjectType{AttrTypes: variableDataAttrTypes}, varObjects)
	diags.Append(dList...)
	if diags.HasError() {
		return model, diags
	}
	model.Variable = varList

	// Key vault block
	if isKeyVault {
		providerDataJSON, err := json.Marshal(vg.ProviderData)
		if err != nil {
			diags.AddError("Error marshaling key vault provider data", err.Error())
			return model, diags
		}
		var pd taskagent.AzureKeyVaultVariableGroupProviderData
		if err := json.Unmarshal(providerDataJSON, &pd); err != nil {
			diags.AddError("Error unmarshaling key vault provider data", err.Error())
			return model, diags
		}
		seID := ""
		if pd.ServiceEndpointId != nil {
			seID = pd.ServiceEndpointId.String()
		}
		vaultName := converter.ToString(pd.Vault, "")

		kvObj, d2 := types.ObjectValueFrom(ctx, keyVaultDataAttrTypes, keyVaultDataModel{
			Name:              types.StringValue(vaultName),
			ServiceEndpointID: types.StringValue(seID),
			LastRefreshedOn:   types.StringValue(timeString(pd.LastRefreshedOn)),
		})
		diags.Append(d2...)
		if diags.HasError() {
			return model, diags
		}
		kvList, d3 := types.ListValue(types.ObjectType{AttrTypes: keyVaultDataAttrTypes}, []attr.Value{kvObj})
		diags.Append(d3...)
		if diags.HasError() {
			return model, diags
		}
		model.KeyVault = kvList
	} else {
		// Data source key_vault is Computed, so empty list is fine here
		// (no user-planned value to mismatch against).
		model.KeyVault = types.ListValueMust(types.ObjectType{AttrTypes: keyVaultDataAttrTypes}, []attr.Value{})
	}

	return model, diags
}
