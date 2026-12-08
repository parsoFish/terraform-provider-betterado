package taskagent

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securefiles"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = (*SecureFileDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*SecureFileDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*SecureFileDataSource)(nil)
)

// SecureFileDataSource is the terraform-plugin-framework data source for betterado_secure_file.
type SecureFileDataSource struct {
	client *client.AggregatedClient
}

// NewSecureFileDataSource returns a new framework data source for betterado_secure_file.
func NewSecureFileDataSource() datasource.DataSource {
	return &SecureFileDataSource{}
}

// secureFileDataModel is the tfsdk model of the data source.
type secureFileDataModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	Properties  types.Map    `tfsdk:"properties"`
	AllowAccess types.Bool   `tfsdk:"allow_access"`
	CreatedBy   types.String `tfsdk:"created_by"`
	CreatedOn   types.String `tfsdk:"created_on"`
	ModifiedBy  types.String `tfsdk:"modified_by"`
	ModifiedOn  types.String `tfsdk:"modified_on"`
}

// ConfigValidators requires exactly one lookup key: the secure file id or its name.
func (d *SecureFileDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *SecureFileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_secure_file"
}

func (d *SecureFileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to access an existing secure file of an Azure DevOps project. The content of a secure file is never readable.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Validators:  []validator.String{validate.UUIDStringOrEmpty()},
				Computed:    true,
				Description: "The ID of the secure file to look up. Exactly one of id and name must be set.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The name of the secure file to look up. Exactly one of id and name must be set.",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Key/value properties stored with the secure file.",
			},
			"allow_access": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether every pipeline of the project may use the secure file.",
			},
			"created_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that uploaded the secure file.",
			},
			"created_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the secure file was uploaded (RFC 3339).",
			},
			"modified_by": schema.StringAttribute{
				Computed:    true,
				Description: "The display name of the identity that last changed the secure file.",
			},
			"modified_on": schema.StringAttribute{
				Computed:    true,
				Description: "When the secure file was last changed (RFC 3339).",
			},
		},
	}
}

func (d *SecureFileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *SecureFileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model secureFileDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	var file *taskagent.SecureFile
	if !model.ID.IsNull() && !model.ID.IsUnknown() && model.ID.ValueString() != "" {
		fileID, err := uuid.Parse(model.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Invalid secure file ID", err.Error())
			return
		}
		found, err := d.client.SecureFilesClient.GetSecureFile(ctx, &securefiles.GetSecureFileArgs{
			Project: &projectID, SecureFileID: &fileID,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				resp.Diagnostics.AddError("Secure file not found",
					fmt.Sprintf("no secure file %s in project %s", fileID, projectID))
				return
			}
			resp.Diagnostics.AddError("Error reading secure file", err.Error())
			return
		}
		file = found
	} else {
		name := model.Name.ValueString()
		found, err := d.client.SecureFilesClient.GetSecureFilesByName(ctx, &securefiles.GetSecureFilesByNameArgs{
			Project: &projectID, Name: &name,
		})
		if err != nil {
			resp.Diagnostics.AddError("Error looking up secure file", err.Error())
			return
		}
		if found == nil || len(*found) == 0 {
			resp.Diagnostics.AddError("Secure file not found",
				fmt.Sprintf("no secure file named %q in project %s", name, projectID))
			return
		}
		if len(*found) > 1 {
			resp.Diagnostics.AddError("Ambiguous secure file name",
				fmt.Sprintf("%d secure files are named %q in project %s", len(*found), name, projectID))
			return
		}
		file = &(*found)[0]
	}
	if file == nil || file.Id == nil {
		resp.Diagnostics.AddError("Error reading secure file", "the service returned no secure file id")
		return
	}

	described, diags := secureFileDescribe(ctx, file)
	resp.Diagnostics.Append(diags...)
	allow, err := readSecureFileAuthorization(ctx, d.client, projectID, file.Id.String())
	if err != nil {
		resp.Diagnostics.AddError("Error reading secure file authorization", err.Error())
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(file.Id.String())
	model.Name, model.Properties = described.Name, described.Properties
	model.CreatedBy, model.CreatedOn = described.CreatedBy, described.CreatedOn
	model.ModifiedBy, model.ModifiedOn = described.ModifiedBy, described.ModifiedOn
	model.AllowAccess = types.BoolValue(allow)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
