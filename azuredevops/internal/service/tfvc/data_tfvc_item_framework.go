package tfvc

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/tfvc"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	tfvcItemRecursionNone     = "none"
	tfvcItemRecursionOneLevel = "one_level"
	tfvcItemRecursionFull     = "full"
)

// tfvcItemVersionNeedsValue are the version types that name a version and so need `version`.
var tfvcItemVersionNeedsValue = []string{"changeset", "shelveset", "change", "date", "mergeSource"}

// Compile-time interface checks.
var (
	_ datasource.DataSource              = &tfvcItemDataSource{}
	_ datasource.DataSourceWithConfigure = &tfvcItemDataSource{}
)

// NewTfvcItemDataSource returns the betterado_tfvc_item data source.
func NewTfvcItemDataSource() datasource.DataSource {
	return &tfvcItemDataSource{}
}

type tfvcItemDataSource struct {
	client *client.AggregatedClient
}

type tfvcItemModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Path            types.String `tfsdk:"path"`
	Version         types.String `tfsdk:"version"`
	VersionType     types.String `tfsdk:"version_type"`
	VersionOption   types.String `tfsdk:"version_option"`
	IncludeContent  types.Bool   `tfsdk:"include_content"`
	RecursionLevel  types.String `tfsdk:"recursion_level"`
	IsFolder        types.Bool   `tfsdk:"is_folder"`
	IsSymLink       types.Bool   `tfsdk:"is_sym_link"`
	IsBranch        types.Bool   `tfsdk:"is_branch"`
	IsPendingChange types.Bool   `tfsdk:"is_pending_change"`
	DeletionID      types.Int64  `tfsdk:"deletion_id"`
	Encoding        types.Int64  `tfsdk:"encoding"`
	HashValue       types.String `tfsdk:"hash_value"`
	Size            types.Int64  `tfsdk:"size"`
	ChangesetID     types.Int64  `tfsdk:"changeset_id"`
	ChangeDate      types.String `tfsdk:"change_date"`
	ContentType     types.String `tfsdk:"content_type"`
	Content         types.String `tfsdk:"content"`
	Items           types.List   `tfsdk:"items"`
}

var tfvcItemChildAttrTypes = map[string]attr.Type{
	"path":         types.StringType,
	"is_folder":    types.BoolType,
	"is_sym_link":  types.BoolType,
	"is_branch":    types.BoolType,
	"deletion_id":  types.Int64Type,
	"encoding":     types.Int64Type,
	"hash_value":   types.StringType,
	"size":         types.Int64Type,
	"changeset_id": types.Int64Type,
	"change_date":  types.StringType,
}

func (d *tfvcItemDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tfvc_item"
}

func (d *tfvcItemDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads one file or folder of a Team Foundation Version Control (TFVC) repository: its metadata, " +
			"optionally its text content, and optionally the items below a folder.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "`<project_id>/<path>`, or the path alone without a project."},
			"project_id": schema.StringAttribute{
				Optional:    true,
				Description: "The ID or name of the project that holds the repository. Without it the path is read from the whole organisation.",
				Validators:  tfvcNonEmpty(),
			},
			"path": schema.StringAttribute{
				Required:    true,
				Description: "The server path of the item, such as `$/Project/folder/file.txt`; `$/` is the root.",
				Validators:  tfvcServerPathValidators(),
			},
			"version": schema.StringAttribute{
				Optional:    true,
				Description: "The version to read, as `version_type` interprets it (a changeset number, a date, a shelveset name). Without a version the latest is read.",
				Validators:  tfvcNonEmpty(),
			},
			"version_type": schema.StringAttribute{
				Optional:    true,
				Description: "What `version` names: `changeset`, `shelveset`, `change`, `date`, `latest`, `tip` or `mergeSource`. Defaults to `latest`.",
				Validators: []validator.String{
					stringvalidator.OneOf("changeset", "shelveset", "change", "date", "latest", "tip", "mergeSource"),
				},
			},
			"version_option": schema.StringAttribute{
				Optional:    true,
				Description: "`none`, `previous` (the version before the one named) or `useRename` (follow a rename).",
				Validators:  []validator.String{stringvalidator.OneOf("none", "previous", "useRename")},
			},
			"include_content": schema.BoolAttribute{
				Optional:    true,
				Description: "Read the text of the file into `content`. A folder has none; binary files are not meaningful as text.",
			},
			"recursion_level": schema.StringAttribute{
				Optional: true,
				Description: "List the items below a folder in `items`: `one_level` for its direct children, `full` for all descendants, " +
					"`none` (the default) for none.",
				Validators: []validator.String{
					stringvalidator.OneOf(tfvcItemRecursionNone, tfvcItemRecursionOneLevel, tfvcItemRecursionFull),
				},
			},
			"is_folder":         schema.BoolAttribute{Computed: true, Description: "Whether the item is a folder."},
			"is_sym_link":       schema.BoolAttribute{Computed: true, Description: "Whether the item is a symbolic link."},
			"is_branch":         schema.BoolAttribute{Computed: true, Description: "Whether the item is a branch root."},
			"is_pending_change": schema.BoolAttribute{Computed: true, Description: "Whether a change is pending on the item."},
			"deletion_id":       schema.Int64Attribute{Computed: true, Description: "Greater than 0 when the item is deleted."},
			"encoding":          schema.Int64Attribute{Computed: true, Description: "The file encoding (a code page); -1 for a binary file."},
			"hash_value":        schema.StringAttribute{Computed: true, Description: "The MD5 hash of the file as a base 64 string; files only."},
			"size":              schema.Int64Attribute{Computed: true, Description: "The size of the file in bytes."},
			"changeset_id":      schema.Int64Attribute{Computed: true, Description: "The changeset that last changed the item at the version read."},
			"change_date":       schema.StringAttribute{Computed: true, Description: "When the item last changed (RFC 3339)."},
			"content_type":      schema.StringAttribute{Computed: true, Description: "The content type of the file, when the service reports it."},
			"content": schema.StringAttribute{
				Computed:    true,
				Description: "The text of the file; set only with `include_content`.",
			},
			"items": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The items below the folder, as far as `recursion_level` reaches; empty without it.",
				NestedObject: tfvcItemChildNested(),
			},
		},
	}
}

// tfvcItemChildNested is the shape of one item in a list of items.
func tfvcItemChildNested() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"path":         schema.StringAttribute{Computed: true, Description: "The server path of the item."},
			"is_folder":    schema.BoolAttribute{Computed: true, Description: "Whether the item is a folder."},
			"is_sym_link":  schema.BoolAttribute{Computed: true, Description: "Whether the item is a symbolic link."},
			"is_branch":    schema.BoolAttribute{Computed: true, Description: "Whether the item is a branch root."},
			"deletion_id":  schema.Int64Attribute{Computed: true, Description: "Greater than 0 when the item is deleted."},
			"encoding":     schema.Int64Attribute{Computed: true, Description: "The file encoding (a code page); -1 for a binary file."},
			"hash_value":   schema.StringAttribute{Computed: true, Description: "The MD5 hash of the file as a base 64 string; files only."},
			"size":         schema.Int64Attribute{Computed: true, Description: "The size of the file in bytes."},
			"changeset_id": schema.Int64Attribute{Computed: true, Description: "The changeset that last changed the item."},
			"change_date":  schema.StringAttribute{Computed: true, Description: "When the item last changed (RFC 3339)."},
		},
	}
}

func (d *tfvcItemDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = tfvcConfigure(req.ProviderData, &resp.Diagnostics)
}

// tfvcItemDescriptor is the version the configuration asks for, nil for the latest.
func tfvcItemDescriptor(config tfvcItemModel, diags *diag.Diagnostics) *git.TfvcVersionDescriptor {
	if config.Version.IsNull() && config.VersionType.IsNull() && config.VersionOption.IsNull() {
		return nil
	}
	versionType := config.VersionType.ValueString()
	if !config.Version.IsNull() && config.VersionType.IsNull() {
		diags.AddAttributeError(path.Root("version_type"), "Missing attribute", "version needs version_type to say what it names.")
	}
	if config.Version.IsNull() && versionType != "" {
		for _, named := range tfvcItemVersionNeedsValue {
			if versionType == named {
				diags.AddAttributeError(path.Root("version"), "Missing attribute", fmt.Sprintf("version_type %q needs version.", versionType))
			}
		}
	}
	descriptor := &git.TfvcVersionDescriptor{Version: tfvcOptionalString(config.Version)}
	if !config.VersionType.IsNull() {
		t := git.TfvcVersionType(versionType)
		descriptor.VersionType = &t
	}
	if !config.VersionOption.IsNull() {
		o := git.TfvcVersionOption(config.VersionOption.ValueString())
		descriptor.VersionOption = &o
	}
	return descriptor
}

func tfvcItemRecursion(level string) git.VersionControlRecursionType {
	if level == tfvcItemRecursionFull {
		return git.VersionControlRecursionTypeValues.Full
	}
	return git.VersionControlRecursionTypeValues.OneLevel
}

// children reads the items below the folder, without the folder itself.
func (d *tfvcItemDataSource) children(ctx context.Context, config tfvcItemModel, descriptor *git.TfvcVersionDescriptor) ([]git.TfvcItem, error) {
	recursion := tfvcItemRecursion(config.RecursionLevel.ValueString())
	found, err := d.client.TfvcClient.GetItems(ctx, tfvc.GetItemsArgs{
		Project:           tfvcProject(config.ProjectID),
		ScopePath:         tfvcOptionalString(config.Path),
		RecursionLevel:    &recursion,
		VersionDescriptor: descriptor,
	})
	if err != nil || found == nil {
		return nil, err
	}
	below := make([]git.TfvcItem, 0, len(*found))
	for _, item := range *found {
		if item.Path != nil && strings.EqualFold(strings.TrimRight(*item.Path, "/"), strings.TrimRight(config.Path.ValueString(), "/")) {
			continue
		}
		below = append(below, item)
	}
	return below, nil
}

func tfvcItemChildObject(item git.TfvcItem, diags *diag.Diagnostics) attr.Value {
	obj, d := types.ObjectValue(tfvcItemChildAttrTypes, map[string]attr.Value{
		"path":         tfvcString(item.Path),
		"is_folder":    tfvcBool(item.IsFolder),
		"is_sym_link":  tfvcBool(item.IsSymLink),
		"is_branch":    tfvcBool(item.IsBranch),
		"deletion_id":  tfvcInt64(item.DeletionId),
		"encoding":     tfvcInt64(item.Encoding),
		"hash_value":   tfvcString(item.HashValue),
		"size":         tfvcUint64Size(item.Size),
		"changeset_id": tfvcInt64(item.Version),
		"change_date":  tfvcTime(item.ChangeDate),
	})
	diags.Append(d...)
	return obj
}

func (d *tfvcItemDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var config tfvcItemModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	descriptor := tfvcItemDescriptor(config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	itemPath := config.Path.ValueString()
	item, err := d.client.TfvcClient.GetItem(ctx, tfvc.GetItemArgs{
		Project:           tfvcProject(config.ProjectID),
		Path:              &itemPath,
		VersionDescriptor: descriptor,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading TFVC item", fmt.Sprintf("Reading %s: %v", itemPath, err))
		return
	}
	if item == nil {
		resp.Diagnostics.AddError("Error reading TFVC item", fmt.Sprintf("The service returned nothing for %s.", itemPath))
		return
	}
	// The service refuses to serve the content of a folder, so the content is asked for only once the
	// metadata has shown the item is a file.
	text := ""
	if config.IncludeContent.ValueBool() && !converter.ToBool(item.IsFolder, false) {
		withContent, err := d.client.TfvcClient.GetItem(ctx, tfvc.GetItemArgs{
			Project:           tfvcProject(config.ProjectID),
			Path:              &itemPath,
			VersionDescriptor: descriptor,
			IncludeContent:    converter.Bool(true),
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading TFVC item content", fmt.Sprintf("Reading the content of %s: %v", itemPath, err))
			return
		}
		if withContent != nil {
			text = converter.ToString(withContent.Content, "")
		}
	}

	below := make([]git.TfvcItem, 0)
	if level := config.RecursionLevel.ValueString(); level == tfvcItemRecursionOneLevel || level == tfvcItemRecursionFull {
		below, err = d.children(ctx, config, descriptor)
		if err != nil {
			resp.Diagnostics.AddError("Error reading TFVC items", fmt.Sprintf("Listing the items below %s: %v", itemPath, err))
			return
		}
	}
	children := make([]attr.Value, 0, len(below))
	for _, child := range below {
		children = append(children, tfvcItemChildObject(child, &resp.Diagnostics))
	}
	list, diags := types.ListValue(types.ObjectType{AttrTypes: tfvcItemChildAttrTypes}, children)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	config.ID = types.StringValue(tfvcListID(config.ProjectID, itemPath))
	config.IsFolder = tfvcBool(item.IsFolder)
	config.IsSymLink = tfvcBool(item.IsSymLink)
	config.IsBranch = tfvcBool(item.IsBranch)
	config.IsPendingChange = tfvcBool(item.IsPendingChange)
	config.DeletionID = tfvcInt64(item.DeletionId)
	config.Encoding = tfvcInt64(item.Encoding)
	config.HashValue = tfvcString(item.HashValue)
	config.Size = tfvcUint64Size(item.Size)
	config.ChangesetID = tfvcInt64(item.Version)
	config.ChangeDate = tfvcTime(item.ChangeDate)
	config.ContentType = types.StringNull()
	if item.ContentMetadata != nil {
		config.ContentType = tfvcString(item.ContentMetadata.ContentType)
	}
	config.Content = types.StringNull()
	if config.IncludeContent.ValueBool() && !converter.ToBool(item.IsFolder, false) {
		config.Content = types.StringValue(text)
	}
	config.Items = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
