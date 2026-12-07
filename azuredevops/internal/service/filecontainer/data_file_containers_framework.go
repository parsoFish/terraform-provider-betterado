package filecontainer

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/filecontainers"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FileContainersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FileContainersDataSource)(nil)
)

// NewFileContainersDataSource is the constructor for the framework provider.
func NewFileContainersDataSource() datasource.DataSource {
	return &FileContainersDataSource{}
}

// FileContainersDataSource is the terraform-plugin-framework implementation of
// the betterado_file_containers data source: the file containers of the
// organisation (build and pipeline artifact stores), as read-only metadata.
type FileContainersDataSource struct {
	client *client.AggregatedClient
}

type fileContainersDataModel struct {
	Scope        types.String         `tfsdk:"scope"`
	ArtifactURIs types.List           `tfsdk:"artifact_uris"`
	Containers   []fileContainerEntry `tfsdk:"containers"`
}

type fileContainerEntry struct {
	ID              types.Int64  `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	ArtifactURI     types.String `tfsdk:"artifact_uri"`
	ScopeIdentifier types.String `tfsdk:"scope_identifier"`
	Size            types.Int64  `tfsdk:"size"`
	CreatedBy       types.String `tfsdk:"created_by"`
	DateCreated     types.String `tfsdk:"date_created"`
	Description     types.String `tfsdk:"description"`
	Options         types.String `tfsdk:"options"`
	SecurityToken   types.String `tfsdk:"security_token"`
	SigningKeyID    types.String `tfsdk:"signing_key_id"`
	LocatorPath     types.String `tfsdk:"locator_path"`
}

func (d *FileContainersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_file_containers"
}

func (d *FileContainersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the file containers of the organisation: the stores that hold build and pipeline artifacts and logs. Only metadata is read; file content is not downloaded.",
		Attributes: map[string]schema.Attribute{
			"scope": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the containers of this scope, which is the ID of the project the container belongs to.",
			},
			"artifact_uris": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only list the containers of these artifact URIs, for example `vstfs:///Build/Build/17`.",
			},
			"containers": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The containers, ordered by ID.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               schema.Int64Attribute{Computed: true, Description: "The ID of the container."},
						"name":             schema.StringAttribute{Computed: true, Description: "The name of the container."},
						"artifact_uri":     schema.StringAttribute{Computed: true, Description: "The URI of the artifact the container belongs to."},
						"scope_identifier": schema.StringAttribute{Computed: true, Description: "The scope of the container, which is the ID of its project (all zeros for the organisation)."},
						"size":             schema.Int64Attribute{Computed: true, Description: "The total size of the files in bytes; `-1` when the service does not track it."},
						"created_by":       schema.StringAttribute{Computed: true, Description: "The ID of the identity that created the container."},
						"date_created":     schema.StringAttribute{Computed: true, Description: "When the container was created, as an RFC 3339 timestamp."},
						"description":      schema.StringAttribute{Computed: true, Description: "The description of the container."},
						"options":          schema.StringAttribute{Computed: true, Description: "The options of the container."},
						"security_token":   schema.StringAttribute{Computed: true, Description: "The security token of the artifact the container belongs to."},
						"signing_key_id":   schema.StringAttribute{Computed: true, Description: "The ID of the optional encryption key."},
						"locator_path":     schema.StringAttribute{Computed: true, Description: "The item store locator of the container."},
					},
				},
			},
		},
	}
}

func (d *FileContainersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureFileContainerDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *FileContainersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.FileContainersClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config fileContainersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var uris []string
	if !config.ArtifactURIs.IsNull() && !config.ArtifactURIs.IsUnknown() {
		resp.Diagnostics.Append(config.ArtifactURIs.ElementsAs(ctx, &uris, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	found, err := d.client.FileContainersClient.ListContainers(ctx, filecontainers.ListContainersArgs{
		Scope:        config.Scope.ValueString(),
		ArtifactURIs: strings.Join(uris, ","),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading file containers", err.Error())
		return
	}

	config.Containers = fileContainersFlatten(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// fileContainersFlatten converts the containers to state, ordered by ID so the
// result is stable between reads.
func fileContainersFlatten(found []filecontainers.Container) []fileContainerEntry {
	entries := make([]fileContainerEntry, 0, len(found))
	for _, c := range found {
		entries = append(entries, fileContainerEntry{
			ID:              types.Int64Value(int64(c.ID)),
			Name:            fileContainerString(c.Name),
			ArtifactURI:     fileContainerString(c.ArtifactURI),
			ScopeIdentifier: fileContainerString(c.ScopeIdentifier),
			Size:            fileContainerInt64(c.Size),
			CreatedBy:       fileContainerString(c.CreatedBy),
			DateCreated:     fileContainerString(c.DateCreated),
			Description:     fileContainerString(c.Description),
			Options:         fileContainerString(c.Options),
			SecurityToken:   fileContainerString(c.SecurityToken),
			SigningKeyID:    fileContainerString(c.SigningKeyID),
			LocatorPath:     fileContainerString(c.LocatorPath),
		})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].ID.ValueInt64() < entries[j].ID.ValueInt64() })
	return entries
}

func configureFileContainerDataSource(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return nil
	}
	return c
}

func fileContainerString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func fileContainerInt64(v *int64) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(*v)
}
