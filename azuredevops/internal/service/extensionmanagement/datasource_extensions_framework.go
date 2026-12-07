package extensionmanagement

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/extensionmanagement"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/gallery"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// extensionsDataSourceID is the fixed id of the (organisation-wide) list.
const extensionsDataSourceID = "extensions"

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ExtensionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ExtensionsDataSource)(nil)
)

// ExtensionsDataSource is the terraform-plugin-framework implementation of the
// betterado_extensions data source: every extension installed in the organisation.
type ExtensionsDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionsDataSource returns a new datasource.DataSource for betterado_extensions.
func NewExtensionsDataSource() datasource.DataSource {
	return &ExtensionsDataSource{}
}

// extensionsFileModel is one file of an installed extension.
type extensionsFileModel struct {
	AssetType types.String `tfsdk:"asset_type"`
	Language  types.String `tfsdk:"language"`
	Source    types.String `tfsdk:"source"`
}

// extensionsInstallStateModel is the installation state of an installed extension.
type extensionsInstallStateModel struct {
	Flags              types.String               `tfsdk:"flags"`
	LastUpdated        types.String               `tfsdk:"last_updated"`
	InstallationIssues []extensionReadsIssueModel `tfsdk:"installation_issues"`
}

// extensionsItemModel is one installed extension.
type extensionsItemModel struct {
	ExtensionID         types.String                 `tfsdk:"extension_id"`
	ExtensionName       types.String                 `tfsdk:"extension_name"`
	PublisherID         types.String                 `tfsdk:"publisher_id"`
	PublisherName       types.String                 `tfsdk:"publisher_name"`
	Version             types.String                 `tfsdk:"version"`
	RegistrationID      types.String                 `tfsdk:"registration_id"`
	ManifestVersion     types.Float64                `tfsdk:"manifest_version"`
	BaseURI             types.String                 `tfsdk:"base_uri"`
	FallbackBaseURI     types.String                 `tfsdk:"fallback_base_uri"`
	Language            types.String                 `tfsdk:"language"`
	ServiceInstanceType types.String                 `tfsdk:"service_instance_type"`
	Flags               types.String                 `tfsdk:"flags"`
	LastPublished       types.String                 `tfsdk:"last_published"`
	Scopes              []types.String               `tfsdk:"scopes"`
	Demands             []types.String               `tfsdk:"demands"`
	RestrictedTo        []types.String               `tfsdk:"restricted_to"`
	InstallState        *extensionsInstallStateModel `tfsdk:"install_state"`
	Files               []extensionsFileModel        `tfsdk:"files"`
}

// extensionsDataModel is the Terraform state model of the data source.
type extensionsDataModel struct {
	ID                        types.String          `tfsdk:"id"`
	IncludeDisabled           types.Bool            `tfsdk:"include_disabled_extensions"`
	IncludeErrors             types.Bool            `tfsdk:"include_errors"`
	IncludeInstallationIssues types.Bool            `tfsdk:"include_installation_issues"`
	AssetTypes                []types.String        `tfsdk:"asset_types"`
	Extensions                []extensionsItemModel `tfsdk:"extensions"`
}

func (d *ExtensionsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_extensions"
}

func (d *ExtensionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	stringList := func(description string) schema.Attribute {
		return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: description}
	}
	computedString := func(description string) schema.Attribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Lists the extensions installed in the organisation.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("Fixed identifier of the list."),
			"include_disabled_extensions": schema.BoolAttribute{
				Optional:    true,
				Description: "Include disabled extensions. The service default is true.",
			},
			"include_errors": schema.BoolAttribute{
				Optional:    true,
				Description: "Include installed extensions that are in an error state.",
			},
			"include_installation_issues": schema.BoolAttribute{
				Optional:    true,
				Description: "Include the installation issues of each extension.",
			},
			"asset_types": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Asset types whose files are returned in each extension's files; use * for all.",
			},
			"extensions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The installed extensions, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"extension_id":          computedString("Extension id, unique within its publisher."),
						"extension_name":        computedString("Display name of the extension."),
						"publisher_id":          computedString("Id of the extension's publisher."),
						"publisher_name":        computedString("Display name of the publisher."),
						"version":               computedString("Installed version."),
						"registration_id":       computedString("Unique id of the extension, shared by all its versions."),
						"manifest_version":      schema.Float64Attribute{Computed: true, Description: "Version of the extension manifest format."},
						"base_uri":              computedString("Base URI of the extension's relative URIs."),
						"fallback_base_uri":     computedString("Secondary base URI of the extension's relative URIs."),
						"language":              computedString("Language culture name set by the gallery."),
						"service_instance_type": computedString("Service instance type id that must be available for the extension to be installed."),
						"flags":                 computedString("Extension flags relevant to contribution consumers, for example builtIn, trusted."),
						"last_published":        computedString("When the extension was last published to the gallery (RFC 3339)."),
						"scopes":                stringList("OAuth scopes the extension requires."),
						"demands":               stringList("Explicit demands the extension requires."),
						"restricted_to":         stringList("Default user claims that restrict the extension's contributions."),
						"install_state": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "Installation state of this extension.",
							Attributes: map[string]schema.Attribute{
								"flags":        computedString("Installation state flags, for example none or disabled."),
								"last_updated": computedString("When this installation was last updated (RFC 3339)."),
								"installation_issues": schema.ListNestedAttribute{
									Computed:    true,
									Description: "Installation issues; populated only when include_installation_issues is true.",
									NestedObject: schema.NestedAttributeObject{
										Attributes: extensionReadsIssueAttributes(),
									},
								},
							},
						},
						"files": schema.ListNestedAttribute{
							Computed:    true,
							Description: "Files of the extension; populated only for the requested asset_types.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"asset_type": computedString("Asset type of the file."),
									"language":   computedString("Language of the file."),
									"source":     computedString("Source location of the file."),
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *ExtensionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *ExtensionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := extensionmanagement.GetInstalledExtensionsArgs{
		IncludeDisabledExtensions: extensionReadsBool(model.IncludeDisabled),
		IncludeErrors:             extensionReadsBool(model.IncludeErrors),
		IncludeInstallationIssues: extensionReadsBool(model.IncludeInstallationIssues),
	}
	if model.AssetTypes != nil {
		assetTypes := make([]string, 0, len(model.AssetTypes))
		for _, a := range model.AssetTypes {
			assetTypes = append(assetTypes, a.ValueString())
		}
		args.AssetTypes = &assetTypes
	}
	installed, err := d.client.ExtensionManagementClient.GetInstalledExtensions(d.client.Ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading installed extensions", err.Error())
		return
	}

	model.ID = types.StringValue(extensionsDataSourceID)
	model.Extensions = extensionsFlatten(installed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// extensionsStrings maps an API string list to the state model; an absent list
// is an empty one.
func extensionsStrings(values *[]string) []types.String {
	out := make([]types.String, 0)
	if values == nil {
		return out
	}
	for _, v := range *values {
		out = append(out, types.StringValue(v))
	}
	return out
}

// extensionsFlatten maps the API list to the state model; a nil list is an empty one.
func extensionsFlatten(installed *[]extensionmanagement.InstalledExtension) []extensionsItemModel {
	out := make([]extensionsItemModel, 0)
	if installed == nil {
		return out
	}
	for _, e := range *installed {
		item := extensionsItemModel{
			ExtensionID:         types.StringPointerValue(e.ExtensionId),
			ExtensionName:       types.StringPointerValue(e.ExtensionName),
			PublisherID:         types.StringPointerValue(e.PublisherId),
			PublisherName:       types.StringPointerValue(e.PublisherName),
			Version:             types.StringPointerValue(e.Version),
			RegistrationID:      types.StringNull(),
			ManifestVersion:     types.Float64PointerValue(e.ManifestVersion),
			BaseURI:             types.StringPointerValue(e.BaseUri),
			FallbackBaseURI:     types.StringPointerValue(e.FallbackBaseUri),
			Language:            types.StringPointerValue(e.Language),
			ServiceInstanceType: types.StringNull(),
			Flags:               types.StringNull(),
			LastPublished:       extensionReadsTime(e.LastPublished),
			Scopes:              extensionsStrings(e.Scopes),
			Demands:             extensionsStrings(e.Demands),
			RestrictedTo:        extensionsStrings(e.RestrictedTo),
			Files:               extensionsFlattenFiles(e.Files),
		}
		if e.RegistrationId != nil {
			item.RegistrationID = types.StringValue(e.RegistrationId.String())
		}
		if e.ServiceInstanceType != nil {
			item.ServiceInstanceType = types.StringValue(e.ServiceInstanceType.String())
		}
		if e.Flags != nil {
			item.Flags = types.StringValue(string(*e.Flags))
		}
		if e.InstallState != nil {
			item.InstallState = &extensionsInstallStateModel{
				Flags:              extensionReadsFlags(e.InstallState.Flags),
				LastUpdated:        extensionReadsTime(e.InstallState.LastUpdated),
				InstallationIssues: extensionReadsFlattenIssues(e.InstallState.InstallationIssues),
			}
		}
		out = append(out, item)
	}
	return out
}

func extensionsFlattenFiles(files *[]gallery.ExtensionFile) []extensionsFileModel {
	out := make([]extensionsFileModel, 0)
	if files == nil {
		return out
	}
	for _, f := range *files {
		out = append(out, extensionsFileModel{
			AssetType: types.StringPointerValue(f.AssetType),
			Language:  types.StringPointerValue(f.Language),
			Source:    types.StringPointerValue(f.Source),
		})
	}
	return out
}
