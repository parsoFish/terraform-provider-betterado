package wiki

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/git"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// wikiAttachmentFolder is the folder of the wiki's backing repository that the
// attachments API writes to.
const wikiAttachmentFolder = "/.attachments/"

// Compile-time interface checks.
var (
	_ resource.Resource                = (*WikiAttachmentResource)(nil)
	_ resource.ResourceWithConfigure   = (*WikiAttachmentResource)(nil)
	_ resource.ResourceWithImportState = (*WikiAttachmentResource)(nil)
)

// WikiAttachmentResource is the terraform-plugin-framework implementation of
// betterado_wiki_attachment.
type WikiAttachmentResource struct {
	client *client.AggregatedClient
}

// NewWikiAttachmentResource returns a new resource.Resource for betterado_wiki_attachment.
func NewWikiAttachmentResource() resource.Resource {
	return &WikiAttachmentResource{}
}

// wikiAttachmentModel is the Terraform state model for betterado_wiki_attachment.
type wikiAttachmentModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	WikiID    types.String `tfsdk:"wiki_id"`
	Name      types.String `tfsdk:"name"`
	Content   types.String `tfsdk:"content"`
	Version   types.String `tfsdk:"version"`
	Path      types.String `tfsdk:"path"`
	ETag      types.String `tfsdk:"etag"`
}

func (r *WikiAttachmentResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_wiki_attachment"
}

func (r *WikiAttachmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Uploads a file to a wiki's `.attachments` folder. The service has no read or delete endpoint for attachments, so the file is read from and removed from the wiki's backing git repository.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<wiki_id>/<name>`.",
				PlanModifiers: []planmodifier.String{
					wikiUseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID or name of the project that owns the wiki. Changing it forces a new attachment.",
				Validators:    []validator.String{wikiPageNotEmptyValidator{}},
				PlanModifiers: []planmodifier.String{wikiRequiresReplace()},
			},
			"wiki_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID or name of the wiki. Changing it forces a new attachment.",
				Validators:    []validator.String{wikiPageNotEmptyValidator{}},
				PlanModifiers: []planmodifier.String{wikiRequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The file name of the attachment, including a file extension the service accepts (images and documents). It must not contain a path separator. Changing it forces a new attachment.",
				Validators:    []validator.String{wikiAttachmentNameValidator{}},
				PlanModifiers: []planmodifier.String{wikiRequiresReplace()},
			},
			"content": schema.StringAttribute{
				Required:      true,
				Description:   "The base64-encoded content of the file. Changing it forces a new attachment.",
				Validators:    []validator.String{wikiAttachmentContentValidator{}},
				PlanModifiers: []planmodifier.String{wikiRequiresReplace()},
			},
			"version": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "The branch of the backing repository the attachment is committed to. Required for code wikis; defaults to the branch of a project wiki. Changing it forces a new attachment.",
				PlanModifiers: []planmodifier.String{wikiRequiresReplace(), wikiUseStateForUnknown()},
			},
			"path": schema.StringAttribute{
				Computed:    true,
				Description: "The path of the attachment inside the wiki's repository, as returned by the service.",
				PlanModifiers: []planmodifier.String{
					wikiUseStateForUnknown(),
				},
			},
			"etag": schema.StringAttribute{
				Computed:    true,
				Description: "The ETag the service returned for the attachment.",
				PlanModifiers: []planmodifier.String{
					wikiUseStateForUnknown(),
				},
			},
		},
	}
}

func (r *WikiAttachmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	r.client = agg
}

func (r *WikiAttachmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var plan wikiAttachmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := azwiki.CreateAttachmentArgs{
		UploadStream:   strings.NewReader(plan.Content.ValueString()),
		Project:        converter.String(plan.ProjectID.ValueString()),
		WikiIdentifier: converter.String(plan.WikiID.ValueString()),
		Name:           converter.String(plan.Name.ValueString()),
	}
	if v := plan.Version.ValueString(); v != "" {
		args.VersionDescriptor = &git.GitVersionDescriptor{
			Version:     converter.String(v),
			VersionType: &git.GitVersionTypeValues.Branch,
		}
	}

	created, err := r.client.WikiClient.CreateAttachment(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error creating wiki attachment", err.Error())
		return
	}

	plan.ID = types.StringValue(attachmentID(plan.ProjectID.ValueString(), plan.WikiID.ValueString(), plan.Name.ValueString()))
	plan.Path = types.StringValue(wikiAttachmentFolder + plan.Name.ValueString())
	plan.ETag = types.StringValue("")
	if created != nil {
		if created.Attachment != nil && created.Attachment.Path != nil && *created.Attachment.Path != "" {
			plan.Path = types.StringValue(*created.Attachment.Path)
		}
		if created.ETag != nil && len(*created.ETag) > 0 {
			plan.ETag = types.StringValue(strings.Trim((*created.ETag)[0], `"`))
		}
	}

	// Resolve the branch the service committed to when the caller left it unset.
	if plan.Version.IsNull() || plan.Version.IsUnknown() {
		wiki, err := r.client.WikiClient.GetWiki(ctx, azwiki.GetWikiArgs{
			WikiIdentifier: converter.String(plan.WikiID.ValueString()),
			Project:        converter.String(plan.ProjectID.ValueString()),
		})
		if err != nil {
			resp.Diagnostics.AddError("Error reading wiki after creating attachment", err.Error())
			return
		}
		plan.Version = types.StringValue(wikiDefaultBranch(wiki))
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *WikiAttachmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var model wikiAttachmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wiki, err := r.client.WikiClient.GetWiki(ctx, azwiki.GetWikiArgs{
		WikiIdentifier: converter.String(model.WikiID.ValueString()),
		Project:        converter.String(model.ProjectID.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading wiki", err.Error())
		return
	}
	if wiki == nil || wiki.RepositoryId == nil || converter.ToBool(wiki.IsDisabled, false) {
		resp.State.RemoveResource(ctx)
		return
	}

	if model.Path.IsNull() || model.Path.ValueString() == "" {
		// After an import the service-returned path is unknown: attachments
		// live in the `.attachments` folder next to the wiki's mapped path.
		model.Path = types.StringValue(defaultAttachmentPath(wiki, model.Name.ValueString()))
	}
	if model.Version.IsNull() || model.Version.ValueString() == "" {
		model.Version = types.StringValue(wikiDefaultBranch(wiki))
	}

	blob, err := readWikiAttachmentBlob(ctx, r.client, wiki.RepositoryId.String(), model.Path.ValueString(), model.Version.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading wiki attachment", err.Error())
		return
	}

	model.ID = types.StringValue(attachmentID(model.ProjectID.ValueString(), model.WikiID.ValueString(), model.Name.ValueString()))
	model.Content = reconcileAttachmentContent(model.Content, blob.content)
	if model.ETag.IsNull() || model.ETag.IsUnknown() {
		model.ETag = types.StringValue(blob.objectID)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// Update is never called: every configurable attribute forces replacement.
func (r *WikiAttachmentResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Wiki attachments cannot be updated", "Every attribute of betterado_wiki_attachment forces a new resource; this is a provider bug.")
}

func (r *WikiAttachmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured with Azure DevOps credentials.")
		return
	}
	var model wikiAttachmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wiki, err := r.client.WikiClient.GetWiki(ctx, azwiki.GetWikiArgs{
		WikiIdentifier: converter.String(model.WikiID.ValueString()),
		Project:        converter.String(model.ProjectID.ValueString()),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error reading wiki before deleting the attachment", err.Error())
		return
	}
	if wiki == nil || wiki.RepositoryId == nil || converter.ToBool(wiki.IsDisabled, false) {
		return
	}

	branch := model.Version.ValueString()
	if branch == "" {
		branch = wikiDefaultBranch(wiki)
	}
	if err := deleteWikiAttachmentFile(ctx, r.client, wiki.RepositoryId.String(), model.Path.ValueString(), branch); err != nil {
		resp.Diagnostics.AddError("Error deleting wiki attachment", err.Error())
	}
}

// ImportState accepts `<project_id>/<wiki_id>/<name>`.
func (r *WikiAttachmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected `<project_id>/<wiki_id>/<name>`, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wiki_id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), parts[2])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

// ── helpers ──────────────────────────────────────────────────────────────────

func attachmentID(projectID, wikiID, name string) string {
	return projectID + "/" + wikiID + "/" + name
}

// defaultAttachmentPath is where the service stores an attachment with the
// given name: in `.attachments` under the wiki's mapped folder.
func defaultAttachmentPath(w *azwiki.WikiV2, name string) string {
	folder := ""
	if w != nil && w.MappedPath != nil {
		folder = strings.Trim(*w.MappedPath, "/")
	}
	if folder == "" {
		return wikiAttachmentFolder + name
	}
	return "/" + folder + wikiAttachmentFolder + name
}

// wikiDefaultBranch returns the first branch the wiki is published from.
func wikiDefaultBranch(w *azwiki.WikiV2) string {
	if w != nil && w.Versions != nil && len(*w.Versions) > 0 && (*w.Versions)[0].Version != nil {
		return *(*w.Versions)[0].Version
	}
	return ""
}

// reconcileAttachmentContent keeps the configured base64 text when it encodes
// the same bytes that are stored, so equivalent encodings never produce a diff.
func reconcileAttachmentContent(configured types.String, stored []byte) types.String {
	if !configured.IsNull() && !configured.IsUnknown() {
		if decoded, err := base64.StdEncoding.DecodeString(configured.ValueString()); err == nil && bytes.Equal(decoded, stored) {
			return configured
		}
	}
	return types.StringValue(base64.StdEncoding.EncodeToString(stored))
}
