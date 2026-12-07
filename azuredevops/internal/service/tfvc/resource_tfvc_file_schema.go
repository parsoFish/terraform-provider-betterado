package tfvc

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// tfvcFileDefaultEncoding is the code page of UTF-8, the encoding a file is checked in with unless told otherwise.
const tfvcFileDefaultEncoding = 65001

// tfvcFilePathRE matches the server path of a file: the root, then at least one name, and no trailing slash.
var tfvcFilePathRE = regexp.MustCompile(`^\$/[^/](.*[^/])?$`)

// tfvcFileModel is the Terraform state model of betterado_tfvc_file.
type tfvcFileModel struct {
	ID                types.String `tfsdk:"id"`
	ProjectID         types.String `tfsdk:"project_id"`
	Path              types.String `tfsdk:"path"`
	Content           types.String `tfsdk:"content"`
	Comment           types.String `tfsdk:"comment"`
	Encoding          types.Int64  `tfsdk:"encoding"`
	OverwriteOnCreate types.Bool   `tfsdk:"overwrite_on_create"`
	ChangesetID       types.Int64  `tfsdk:"changeset_id"`
}

func (r *tfvcFileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one text file of a Team Foundation Version Control (TFVC) repository. Every change is a changeset " +
			"checked in on the service: creating the file adds it, changing `content` checks in an edit, and destroying it checks in a delete. " +
			"The history keeps every one of them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "`<project_id>/<path>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID or name of the project that uses TFVC. Changing it replaces the file.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    tfvcNonEmpty(),
			},
			"path": schema.StringAttribute{
				Required:      true,
				Description:   "The server path of the file, such as `$/Project/folder/file.txt`. Changing it replaces the file.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(tfvcFilePathRE, "must be the server path of a file below the root, such as $/Project/file.txt"),
				},
			},
			"content": schema.StringAttribute{
				Required:    true,
				Description: "The text of the file.",
			},
			"comment": schema.StringAttribute{
				Optional: true,
				Description: "The comment of the changeset that creates or changes the file. Without it the comment is `Add <path>` " +
					"or `Update <path>`. The service keeps it on the changeset, not on the file, so it is not read back.",
				Validators: tfvcNonEmpty(),
			},
			"encoding": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(tfvcFileDefaultEncoding),
				Description: "The code page the file is checked in with. Defaults to 65001 (UTF-8).",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"overwrite_on_create": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Check an edit in when the file already exists at creation, instead of refusing. Defaults to `false`.",
			},
			"changeset_id": schema.Int64Attribute{
				Computed:    true,
				Description: "The changeset that last wrote the file.",
			},
		},
	}
}
