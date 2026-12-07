package filecontainer

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/filecontainers"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*FileContainerItemsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*FileContainerItemsDataSource)(nil)
)

// NewFileContainerItemsDataSource is the constructor for the framework provider.
func NewFileContainerItemsDataSource() datasource.DataSource {
	return &FileContainerItemsDataSource{}
}

// FileContainerItemsDataSource is the terraform-plugin-framework implementation
// of the betterado_file_container_items data source: the metadata of the files
// and folders in one file container.
type FileContainerItemsDataSource struct {
	client *client.AggregatedClient
}

type fileContainerItemsDataModel struct {
	ContainerID         types.Int64         `tfsdk:"container_id"`
	Scope               types.String        `tfsdk:"scope"`
	ItemPath            types.String        `tfsdk:"item_path"`
	IsShallow           types.Bool          `tfsdk:"is_shallow"`
	IncludeBlobMetadata types.Bool          `tfsdk:"include_blob_metadata"`
	Items               []fileContainerItem `tfsdk:"items"`
}

type fileContainerItem struct {
	ContainerID      types.Int64              `tfsdk:"container_id"`
	ScopeIdentifier  types.String             `tfsdk:"scope_identifier"`
	Path             types.String             `tfsdk:"path"`
	ItemType         types.String             `tfsdk:"item_type"`
	Status           types.String             `tfsdk:"status"`
	FileLength       types.Int64              `tfsdk:"file_length"`
	FileHash         types.String             `tfsdk:"file_hash"`
	FileID           types.Int64              `tfsdk:"file_id"`
	FileType         types.Int64              `tfsdk:"file_type"`
	FileEncoding     types.Int64              `tfsdk:"file_encoding"`
	DateCreated      types.String             `tfsdk:"date_created"`
	DateLastModified types.String             `tfsdk:"date_last_modified"`
	CreatedBy        types.String             `tfsdk:"created_by"`
	LastModifiedBy   types.String             `tfsdk:"last_modified_by"`
	ContentID        types.String             `tfsdk:"content_id"`
	ArtifactID       types.Int64              `tfsdk:"artifact_id"`
	BlobMetadata     *fileContainerItemBlobMD `tfsdk:"blob_metadata"`
}

type fileContainerItemBlobMD struct {
	ArtifactHash    types.String `tfsdk:"artifact_hash"`
	ArtifactID      types.Int64  `tfsdk:"artifact_id"`
	CompressionType types.String `tfsdk:"compression_type"`
	ScopeIdentifier types.String `tfsdk:"scope_identifier"`
	SessionID       types.String `tfsdk:"session_id"`
}

func (d *FileContainerItemsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_file_container_items"
}

func (d *FileContainerItemsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the files and folders of one file container. Only metadata is read; file content is not downloaded.",
		Attributes: map[string]schema.Attribute{
			"container_id": schema.Int64Attribute{
				Required:    true,
				Description: "The ID of the container, for example from the `betterado_file_containers` data source.",
			},
			"scope": schema.StringAttribute{
				Optional:    true,
				Description: "The scope of the container, which is the ID of the project it belongs to.",
			},
			"item_path": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the item at this path and the items below it.",
			},
			"is_shallow": schema.BoolAttribute{
				Optional:    true,
				Description: "Only list the direct children of `item_path`.",
			},
			"include_blob_metadata": schema.BoolAttribute{
				Optional:    true,
				Description: "Fill `blob_metadata` of the file items.",
			},
			"items": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The items, ordered by path.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"container_id":       schema.Int64Attribute{Computed: true, Description: "The ID of the container."},
						"scope_identifier":   schema.StringAttribute{Computed: true, Description: "The scope of the item, which is the ID of its project."},
						"path":               schema.StringAttribute{Computed: true, Description: "The path that identifies the item in the container."},
						"item_type":          schema.StringAttribute{Computed: true, Description: "The type of the item: `file` or `folder`."},
						"status":             schema.StringAttribute{Computed: true, Description: "The status of the item: `created` or `pendingUpload`."},
						"file_length":        schema.Int64Attribute{Computed: true, Description: "The length of the file in bytes; zero for a folder."},
						"file_hash":          schema.StringAttribute{Computed: true, Description: "The hash of the file, as the service reports it."},
						"file_id":            schema.Int64Attribute{Computed: true, Description: "The ID of the file content."},
						"file_type":          schema.Int64Attribute{Computed: true, Description: "The type of the file; zero for a folder."},
						"file_encoding":      schema.Int64Attribute{Computed: true, Description: "The encoding of the file; zero for a folder."},
						"date_created":       schema.StringAttribute{Computed: true, Description: "When the item was created, as an RFC 3339 timestamp."},
						"date_last_modified": schema.StringAttribute{Computed: true, Description: "When the item was last modified, as an RFC 3339 timestamp."},
						"created_by":         schema.StringAttribute{Computed: true, Description: "The ID of the identity that created the item."},
						"last_modified_by":   schema.StringAttribute{Computed: true, Description: "The ID of the identity that last modified the item."},
						"content_id":         schema.StringAttribute{Computed: true, Description: "The content ID of the item, as the service reports it."},
						"artifact_id":        schema.Int64Attribute{Computed: true, Description: "The blob store ID of the file."},
						"blob_metadata": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The blob store reference of the file; set only when `include_blob_metadata` is true.",
							Attributes: map[string]schema.Attribute{
								"artifact_hash":    schema.StringAttribute{Computed: true, Description: "The hash of the blob."},
								"artifact_id":      schema.Int64Attribute{Computed: true, Description: "The blob store ID of the blob."},
								"compression_type": schema.StringAttribute{Computed: true, Description: "How the blob is compressed: `none` or `gZip`."},
								"scope_identifier": schema.StringAttribute{Computed: true, Description: "The scope of the blob."},
								"session_id":       schema.StringAttribute{Computed: true, Description: "The ID of the upload session of the blob."},
							},
						},
					},
				},
			},
		},
	}
}

func (d *FileContainerItemsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureFileContainerDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *FileContainerItemsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.FileContainersClient == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config fileContainerItemsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.ContainerID.ValueInt64() < 0 {
		resp.Diagnostics.AddAttributeError(fileContainerItemsContainerIDPath, "Invalid container_id", "container_id must not be negative.")
		return
	}

	found, err := d.client.FileContainersClient.ListItems(ctx, filecontainers.ListItemsArgs{
		ContainerID:         uint64(config.ContainerID.ValueInt64()),
		Scope:               config.Scope.ValueString(),
		ItemPath:            config.ItemPath.ValueString(),
		IsShallow:           config.IsShallow.ValueBool(),
		IncludeBlobMetadata: config.IncludeBlobMetadata.ValueBool(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading file container items", err.Error())
		return
	}

	config.Items = fileContainerItemsFlatten(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// fileContainerItemsFlatten converts the items to state, ordered by path so the
// result is stable between reads.
func fileContainerItemsFlatten(found []filecontainers.Item) []fileContainerItem {
	items := make([]fileContainerItem, 0, len(found))
	for _, i := range found {
		item := fileContainerItem{
			ContainerID:      types.Int64Value(int64(i.ContainerID)),
			ScopeIdentifier:  fileContainerString(i.ScopeIdentifier),
			Path:             fileContainerString(i.Path),
			ItemType:         fileContainerString(i.ItemType),
			Status:           fileContainerString(i.Status),
			FileLength:       fileContainerInt64(i.FileLength),
			FileHash:         fileContainerString(i.FileHash),
			FileID:           fileContainerInt64(i.FileID),
			FileType:         fileContainerInt64(i.FileType),
			FileEncoding:     fileContainerInt64(i.FileEncoding),
			DateCreated:      fileContainerString(i.DateCreated),
			DateLastModified: fileContainerString(i.DateLastModified),
			CreatedBy:        fileContainerString(i.CreatedBy),
			LastModifiedBy:   fileContainerString(i.LastModifiedBy),
			ContentID:        fileContainerString(i.ContentID),
			ArtifactID:       fileContainerUint64(i.ArtifactID),
		}
		if b := i.BlobMetadata; b != nil {
			item.BlobMetadata = &fileContainerItemBlobMD{
				ArtifactHash:    fileContainerString(b.ArtifactHash),
				ArtifactID:      fileContainerUint64(b.ArtifactID),
				CompressionType: fileContainerString(b.CompressionType),
				ScopeIdentifier: fileContainerString(b.ScopeIdentifier),
				SessionID:       fileContainerString(b.SessionID),
			}
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].Path.ValueString() < items[b].Path.ValueString() })
	return items
}

func fileContainerUint64(v *uint64) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

var fileContainerItemsContainerIDPath = path.Root("container_id")
