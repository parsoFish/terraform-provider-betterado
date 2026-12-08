package taskagent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*SecureFilesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*SecureFilesDataSource)(nil)
)

// SecureFilesDataSource is the terraform-plugin-framework data source for betterado_secure_files.
type SecureFilesDataSource struct {
	client *client.AggregatedClient
}

// NewSecureFilesDataSource returns a new framework data source for betterado_secure_files.
func NewSecureFilesDataSource() datasource.DataSource {
	return &SecureFilesDataSource{}
}

// secureFilesDataModel is the state model of betterado_secure_files.
type secureFilesDataModel struct {
	ID           types.String           `tfsdk:"id"`
	ProjectID    types.String           `tfsdk:"project_id"`
	Names        []types.String         `tfsdk:"names"`
	IDs          []types.String         `tfsdk:"ids"`
	ActionFilter types.String           `tfsdk:"action_filter"`
	SecureFiles  []secureFilesItemModel `tfsdk:"secure_files"`
}

// secureFilesItemModel is one secure file of the list. It never carries a download ticket or the
// content of the file.
type secureFilesItemModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Properties types.Map    `tfsdk:"properties"`
	CreatedBy  types.String `tfsdk:"created_by"`
	CreatedOn  types.String `tfsdk:"created_on"`
	ModifiedBy types.String `tfsdk:"modified_by"`
	ModifiedOn types.String `tfsdk:"modified_on"`
}

func (d *SecureFilesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_secure_files"
}

func (d *SecureFilesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the secure files of an Azure DevOps project, optionally narrowed by name, by id or by what the caller may do with them. The content of a file and its download ticket are never returned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source: the project id.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project whose secure files are listed.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"names": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Keeps the secure files with one of these names (compared without regard to case).",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueStringsAre(variableGroupNonBlankValidator()),
				},
			},
			"ids": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Keeps the secure files with one of these ids.",
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueStringsAre(validate.UUIDStringCanonical()),
				},
			},
			"action_filter": schema.StringAttribute{
				Optional:    true,
				Description: "Keeps the secure files the caller may `manage` or `use`; `none` applies no filter.",
				Validators: []validator.String{
					stringvalidator.OneOf(
						string(taskagent.SecureFileActionFilterValues.None),
						string(taskagent.SecureFileActionFilterValues.Manage),
						string(taskagent.SecureFileActionFilterValues.Use),
					),
				},
			},
			"secure_files": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The secure files, sorted by name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":   schema.StringAttribute{Computed: true, Description: "The ID of the secure file."},
						"name": schema.StringAttribute{Computed: true, Description: "The name of the secure file."},
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The properties of the secure file.",
						},
						"created_by":  schema.StringAttribute{Computed: true, Description: "The display name of the identity that uploaded the secure file."},
						"created_on":  schema.StringAttribute{Computed: true, Description: "When the secure file was uploaded."},
						"modified_by": schema.StringAttribute{Computed: true, Description: "The display name of the identity that last modified the secure file."},
						"modified_on": schema.StringAttribute{Computed: true, Description: "When the secure file was last modified."},
					},
				},
			},
		},
	}
}

func (d *SecureFilesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *SecureFilesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model secureFilesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	args := &taskagentlibrary.ListSecureFilesArgs{Project: &projectID}
	if !model.ActionFilter.IsNull() {
		filter := taskagent.SecureFileActionFilter(model.ActionFilter.ValueString())
		args.ActionFilter = &filter
	}
	files, err := d.client.TaskAgentLibraryClient.ListSecureFiles(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading secure files", fmt.Sprintf("listing the secure files of project %s: %v", projectID, err))
		return
	}

	var kept []taskagent.SecureFile
	if files != nil {
		kept = secureFilesKeep(*files, model.Names, model.IDs)
	}
	items, diags := flattenSecureFilesList(ctx, kept)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(projectID)
	model.SecureFiles = items
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// secureFilesKeep keeps the files whose name is in names and whose id is in ids; an empty filter keeps all.
func secureFilesKeep(files []taskagent.SecureFile, names, ids []types.String) []taskagent.SecureFile {
	wantName := map[string]bool{}
	for _, n := range names {
		wantName[strings.ToLower(n.ValueString())] = true
	}
	wantID := map[string]bool{}
	for _, id := range ids {
		wantID[strings.ToLower(id.ValueString())] = true
	}
	kept := make([]taskagent.SecureFile, 0, len(files))
	for _, file := range files {
		if file.Id == nil {
			continue
		}
		if len(wantName) > 0 && (file.Name == nil || !wantName[strings.ToLower(*file.Name)]) {
			continue
		}
		if len(wantID) > 0 && !wantID[strings.ToLower(file.Id.String())] {
			continue
		}
		kept = append(kept, file)
	}
	return kept
}

// flattenSecureFilesList converts the API files into list items, sorted by name then id so the
// order does not depend on the service.
func flattenSecureFilesList(ctx context.Context, files []taskagent.SecureFile) ([]secureFilesItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	sorted := append([]taskagent.SecureFile(nil), files...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ni, nj := secureFileSortName(sorted[i]), secureFileSortName(sorted[j])
		if ni != nj {
			return ni < nj
		}
		return sorted[i].Id.String() < sorted[j].Id.String()
	})

	items := make([]secureFilesItemModel, 0, len(sorted))
	for _, file := range sorted {
		properties := map[string]string{}
		if file.Properties != nil {
			properties = *file.Properties
		}
		propertyMap, d := types.MapValueFrom(ctx, types.StringType, properties)
		diags.Append(d...)
		name := ""
		if file.Name != nil {
			name = *file.Name
		}
		items = append(items, secureFilesItemModel{
			ID:         types.StringValue(file.Id.String()),
			Name:       types.StringValue(name),
			Properties: propertyMap,
			CreatedBy:  types.StringValue(identityDisplayName(file.CreatedBy)),
			CreatedOn:  types.StringValue(timeString(file.CreatedOn)),
			ModifiedBy: types.StringValue(identityDisplayName(file.ModifiedBy)),
			ModifiedOn: types.StringValue(timeString(file.ModifiedOn)),
		})
	}
	return items, diags
}

func secureFileSortName(file taskagent.SecureFile) string {
	if file.Name == nil {
		return ""
	}
	return strings.ToLower(*file.Name)
}
