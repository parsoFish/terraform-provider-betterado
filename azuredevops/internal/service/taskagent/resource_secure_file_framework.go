package taskagent

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/securefiles"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*SecureFileResource)(nil)
	_ resource.ResourceWithConfigure   = (*SecureFileResource)(nil)
	_ resource.ResourceWithImportState = (*SecureFileResource)(nil)
)

// SecureFileResource is the terraform-plugin-framework implementation of betterado_secure_file.
type SecureFileResource struct {
	client *client.AggregatedClient
}

// NewSecureFileResource returns a new resource.Resource for betterado_secure_file.
func NewSecureFileResource() resource.Resource {
	return &SecureFileResource{}
}

// secureFileModel is the Terraform state model for betterado_secure_file.
type secureFileModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	Name          types.String `tfsdk:"name"`
	ContentBase64 types.String `tfsdk:"content_base64"`
	Properties    types.Map    `tfsdk:"properties"`
	AllowAccess   types.Bool   `tfsdk:"allow_access"`
	CreatedBy     types.String `tfsdk:"created_by"`
	CreatedOn     types.String `tfsdk:"created_on"`
	ModifiedBy    types.String `tfsdk:"modified_by"`
	ModifiedOn    types.String `tfsdk:"modified_on"`
}

func (r *SecureFileResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "betterado_secure_file"
}

func (r *SecureFileResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a secure file (a certificate, key or provisioning profile) of an Azure DevOps project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the secure file.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "The ID of the project the secure file belongs to.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The name of the secure file. Renaming does not re-upload the file.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"content_base64": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				Description: "The content of the file, base64 encoded (for example filebase64(\"cert.pfx\")). " +
					"The service never returns the content, so it is kept as configured; changing it " +
					"uploads the file again as a new secure file. An imported file adopts the configured " +
					"content without uploading it.",
				Validators:    []validator.String{secureFileContentValidator{}},
				PlanModifiers: []planmodifier.String{secureFileContentReplaceModifier{}},
			},
			"properties": schema.MapAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "Key/value properties stored with the secure file; pipeline tasks read them.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"allow_access": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Description: "Whether every pipeline of the project may use the secure file. " +
					"When omitted the file is uploaded unauthorized and the current setting is tracked.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"created_by": schema.StringAttribute{
				Computed:      true,
				Description:   "The display name of the identity that uploaded the secure file.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_on": schema.StringAttribute{
				Computed:      true,
				Description:   "When the secure file was uploaded (RFC 3339).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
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

func (r *SecureFileResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	r.client = agg
}

// applyDescribed writes the server-described fields of a secure file into the model.
func (m *secureFileModel) applyDescribed(ctx context.Context, f *taskagent.SecureFile) diag.Diagnostics {
	d, diags := secureFileDescribe(ctx, f)
	m.Name, m.Properties = d.Name, d.Properties
	m.CreatedBy, m.CreatedOn, m.ModifiedBy, m.ModifiedOn = d.CreatedBy, d.CreatedOn, d.ModifiedBy, d.ModifiedOn
	if f.Id != nil {
		m.ID = types.StringValue(f.Id.String())
	}
	return diags
}

func (r *SecureFileResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var model secureFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	content, err := base64.StdEncoding.DecodeString(model.ContentBase64.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("content_base64"), "Invalid content", err.Error())
		return
	}
	props, diags := secureFilePropertiesFromMap(ctx, model.Properties)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	upload := &securefiles.UploadSecureFileArgs{
		Project: &projectID, Name: converter.String(model.Name.ValueString()), Content: content,
	}
	allowKnown := !model.AllowAccess.IsNull() && !model.AllowAccess.IsUnknown()
	if allowKnown {
		upload.AuthorizePipelines = converter.Bool(model.AllowAccess.ValueBool())
	}
	created, err := r.client.SecureFilesClient.UploadSecureFile(ctx, upload)
	if err != nil {
		resp.Diagnostics.AddError("Error uploading secure file", err.Error())
		return
	}
	if created == nil || created.Id == nil {
		resp.Diagnostics.AddError("Error uploading secure file", "the service returned no secure file id")
		return
	}
	fileID := *created.Id

	// The upload cannot carry properties: set them in a second call.
	var wantProps map[string]string
	if len(props) > 0 {
		wantProps = props
		if _, err := r.client.SecureFilesClient.UpdateSecureFile(ctx, &securefiles.UpdateSecureFileArgs{
			Project: &projectID, SecureFileID: &fileID,
			SecureFile: &taskagent.SecureFile{Name: converter.String(model.Name.ValueString()), Properties: &props},
		}); err != nil {
			resp.Diagnostics.AddError("Error setting secure file properties", err.Error())
			r.rollbackCreate(ctx, projectID, fileID, resp)
			return
		}
	}
	// The responses of the upload and the patch lack the modification stamps: state is built
	// from a read that has caught up with the write.
	settled, err := secureFileSettle(ctx, r.client, projectID, fileID, model.Name.ValueString(), wantProps)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the uploaded secure file", err.Error())
		r.rollbackCreate(ctx, projectID, fileID, resp)
		return
	}
	resp.Diagnostics.Append(model.applyDescribed(ctx, settled)...)

	if allowKnown && model.AllowAccess.ValueBool() {
		if err := waitForSecureFileAuthorization(ctx, r.client, projectID, fileID.String(), true); err != nil {
			resp.Diagnostics.AddError("Error authorizing pipelines for secure file", err.Error())
			r.rollbackCreate(ctx, projectID, fileID, resp)
			return
		}
	} else if !allowKnown {
		got, err := readSecureFileAuthorization(ctx, r.client, projectID, fileID.String())
		if err != nil {
			resp.Diagnostics.AddError("Error reading secure file authorization", err.Error())
			r.rollbackCreate(ctx, projectID, fileID, resp)
			return
		}
		model.AllowAccess = types.BoolValue(got)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// rollbackCreate removes a file whose creation failed half way, so the failed apply does
// not leave an object that is in neither state nor configuration.
func (r *SecureFileResource) rollbackCreate(ctx context.Context, projectID string, fileID uuid.UUID, resp *resource.CreateResponse) {
	// A cancelled apply still removes what it half made: the cleanup does not run on the request's
	// cancellation, only on its own bound.
	cleanup, done := utils.CleanupContext(ctx)
	defer done()
	if err := r.client.SecureFilesClient.DeleteSecureFile(cleanup, &securefiles.DeleteSecureFileArgs{
		Project: &projectID, SecureFileID: &fileID,
	}); err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddWarning("Secure file left behind",
			fmt.Sprintf("secure file %s was uploaded but could not be removed after the failure: %v", fileID, err))
	}
}

func (r *SecureFileResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var model secureFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	gone, diags := r.readIntoModel(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readIntoModel refreshes the model from the service. gone is true when the file no longer exists.
func (r *SecureFileResource) readIntoModel(ctx context.Context, model *secureFileModel) (gone bool, diags diag.Diagnostics) {
	fileID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		diags.AddError("Invalid secure file ID", fmt.Sprintf("parse secure file ID %q: %v", model.ID.ValueString(), err))
		return false, diags
	}
	projectID := model.ProjectID.ValueString()
	file, err := r.client.SecureFilesClient.GetSecureFile(ctx, &securefiles.GetSecureFileArgs{
		Project: &projectID, SecureFileID: &fileID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			return true, diags
		}
		diags.AddError("Error reading secure file", err.Error())
		return false, diags
	}
	if file == nil || file.Id == nil {
		return true, diags
	}
	diags.Append(model.applyDescribed(ctx, file)...)
	allow, err := readSecureFileAuthorization(ctx, r.client, projectID, fileID.String())
	if err != nil {
		diags.AddError("Error reading secure file authorization", err.Error())
		return false, diags
	}
	model.AllowAccess = types.BoolValue(allow)
	return false, diags
}

func (r *SecureFileResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var model, prior secureFileModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &model)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	fileID, err := uuid.Parse(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid secure file ID", err.Error())
		return
	}
	projectID := model.ProjectID.ValueString()

	// Carry what the plan leaves unknown over from the prior state; a write replaces the
	// parts it changes.
	model.ID = prior.ID
	model.CreatedBy, model.CreatedOn = prior.CreatedBy, prior.CreatedOn
	model.ModifiedBy, model.ModifiedOn = prior.ModifiedBy, prior.ModifiedOn
	if model.Properties.IsUnknown() {
		model.Properties = prior.Properties
	}

	if !model.Name.Equal(prior.Name) || !model.Properties.Equal(prior.Properties) {
		props, diags := secureFilePropertiesFromMap(ctx, model.Properties)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if _, err := r.client.SecureFilesClient.UpdateSecureFile(ctx, &securefiles.UpdateSecureFileArgs{
			Project: &projectID, SecureFileID: &fileID,
			SecureFile: &taskagent.SecureFile{Name: converter.String(model.Name.ValueString()), Properties: &props},
		}); err != nil {
			resp.Diagnostics.AddError("Error updating secure file", err.Error())
			return
		}
		// A read straight after the write can still return the old name or properties, and the
		// patch response lacks the modification stamps: wait for a read that has caught up.
		settled, err := secureFileSettle(ctx, r.client, projectID, fileID, model.Name.ValueString(), props)
		if err != nil {
			resp.Diagnostics.AddError("Error reading the updated secure file", err.Error())
			return
		}
		resp.Diagnostics.Append(model.applyDescribed(ctx, settled)...)
		model.CreatedBy, model.CreatedOn = prior.CreatedBy, prior.CreatedOn
	}

	if !model.AllowAccess.IsUnknown() && !model.AllowAccess.IsNull() && !model.AllowAccess.Equal(prior.AllowAccess) {
		want := model.AllowAccess.ValueBool()
		if err := writeSecureFileAuthorization(ctx, r.client, projectID, fileID.String(), want); err != nil {
			resp.Diagnostics.AddError("Error updating secure file authorization", err.Error())
			return
		}
		if err := waitForSecureFileAuthorization(ctx, r.client, projectID, fileID.String(), want); err != nil {
			resp.Diagnostics.AddError("Error updating secure file authorization", err.Error())
			return
		}
	} else {
		model.AllowAccess = prior.AllowAccess
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *SecureFileResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var model secureFileModel
	resp.Diagnostics.Append(req.State.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	fileID, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid secure file ID", err.Error())
		return
	}
	projectID := model.ProjectID.ValueString()
	// A cancelled apply still removes what it half made: the cleanup does not run on the request's
	// cancellation, only on its own bound.
	cleanup, done := utils.CleanupContext(ctx)
	defer done()
	if err := r.client.SecureFilesClient.DeleteSecureFile(cleanup, &securefiles.DeleteSecureFileArgs{
		Project: &projectID, SecureFileID: &fileID,
	}); err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting secure file", err.Error())
	}
}

// ImportState imports by "<project_id>/<secure_file_id>".
func (r *SecureFileResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, fileIDStr, err := splitProjectQualifiedID(req.ID)
	if err != nil || strings.TrimSpace(projectID) == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("expected <project_id>/<secure_file_id>, got %q", req.ID))
		return
	}
	if _, err := uuid.Parse(fileIDStr); err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("expected <project_id>/<secure_file_id> with a GUID secure file id, got %q", req.ID))
		return
	}
	model := secureFileModel{
		ID: types.StringValue(fileIDStr), ProjectID: types.StringValue(projectID),
		ContentBase64: types.StringNull(), Properties: types.MapNull(types.StringType),
	}
	gone, diags := r.readIntoModel(ctx, &model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone {
		resp.Diagnostics.AddError("Secure file not found", fmt.Sprintf("no secure file %s in project %s", fileIDStr, projectID))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
