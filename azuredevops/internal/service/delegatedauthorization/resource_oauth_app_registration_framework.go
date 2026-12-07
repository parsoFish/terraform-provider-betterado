package delegatedauthorization

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/delegatedauthorization"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/oauthappregistration"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*OAuthAppRegistrationResource)(nil)
	_ resource.ResourceWithConfigure   = (*OAuthAppRegistrationResource)(nil)
	_ resource.ResourceWithImportState = (*OAuthAppRegistrationResource)(nil)
)

// Bounds on waiting for a read to show a write the service answered without
// the registration. Variables so a test can shorten them.
var (
	oauthAppRegistrationPollInterval = 2 * time.Second
	oauthAppRegistrationPollTimeout  = 60 * time.Second
)

// OAuthAppRegistrationResource is the terraform-plugin-framework implementation
// of betterado_oauth_app_registration.
type OAuthAppRegistrationResource struct {
	client *client.AggregatedClient
}

// NewOAuthAppRegistrationResource returns a new resource.Resource.
func NewOAuthAppRegistrationResource() resource.Resource {
	return &OAuthAppRegistrationResource{}
}

func (r *OAuthAppRegistrationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_app_registration"
}

func (r *OAuthAppRegistrationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = oauthAppRegistrationSchema()
}

func (r *OAuthAppRegistrationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// oauthAppRegistrationAwait polls the registration until it shows every value
// the plan fixed. A 404 right after a write is the service not having caught
// up, so it is retried; any other error ends the wait.
func oauthAppRegistrationAwait(ctx context.Context, c oauthappregistration.Client, id uuid.UUID, plan oauthAppRegistrationModel) (*delegatedauthorization.Registration, error) {
	ctx, cancel := context.WithTimeout(ctx, oauthAppRegistrationPollTimeout)
	defer cancel()
	for {
		reg, err := c.GetRegistration(ctx, oauthappregistration.GetRegistrationArgs{RegistrationId: &id})
		switch {
		case err == nil && oauthAppRegistrationMatchesPlan(ctx, plan, reg):
			return reg, nil
		case err != nil && !utils.ResponseWasNotFound(err):
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out after %s waiting for registration %s to show the written values", oauthAppRegistrationPollTimeout, id)
		case <-time.After(oauthAppRegistrationPollInterval):
		}
	}
}

func (r *OAuthAppRegistrationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan oauthAppRegistrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := oauthAppRegistrationExpand(ctx, plan, nil)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The response also carries the client secret the service mints; it is
	// never read from it, kept or logged.
	created, err := r.client.OAuthAppRegistrationClient.CreateRegistration(ctx, oauthappregistration.CreateRegistrationArgs{Registration: body})
	if err != nil {
		resp.Diagnostics.AddError("Error creating OAuth app registration", err.Error())
		return
	}
	if created == nil || created.RegistrationId == nil {
		resp.Diagnostics.AddError("Error creating OAuth app registration", "the service returned no registration id")
		return
	}

	state, diags := oauthAppRegistrationSettle(plan, created)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OAuthAppRegistrationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var prior oauthAppRegistrationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid OAuth app registration ID", err.Error())
		return
	}
	reg, err := r.client.OAuthAppRegistrationClient.GetRegistration(ctx, oauthappregistration.GetRegistrationArgs{RegistrationId: &id})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading OAuth app registration", err.Error())
		return
	}
	if reg == nil || reg.RegistrationId == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	state, diags := oauthAppRegistrationFromAPI(reg, prior)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OAuthAppRegistrationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var plan, prior oauthAppRegistrationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(prior.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid OAuth app registration ID", err.Error())
		return
	}
	body, diags := oauthAppRegistrationExpand(ctx, plan, &id)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	written, err := r.client.OAuthAppRegistrationClient.UpdateRegistration(ctx, oauthappregistration.UpdateRegistrationArgs{Registration: body})
	if err != nil {
		resp.Diagnostics.AddError("Error updating OAuth app registration", err.Error())
		return
	}
	// State is built from the write's own response. When the service answers
	// without the registration, a read taken now could still show the old
	// values, so wait until it shows the written ones.
	if written == nil || written.RegistrationId == nil {
		written, err = oauthAppRegistrationAwait(ctx, r.client.OAuthAppRegistrationClient, id, plan)
		if err != nil {
			resp.Diagnostics.AddError("Error reading OAuth app registration after the update", err.Error())
			return
		}
	}
	state, diags := oauthAppRegistrationSettle(plan, written)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *OAuthAppRegistrationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if r.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var state oauthAppRegistrationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid OAuth app registration ID", err.Error())
		return
	}
	if err := r.client.OAuthAppRegistrationClient.DeleteRegistration(ctx, oauthappregistration.DeleteRegistrationArgs{RegistrationId: &id}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Error deleting OAuth app registration", err.Error())
	}
}

// ImportState adopts an existing registration by its registration (client) id.
func (r *OAuthAppRegistrationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := uuid.Parse(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("unexpected import ID %q, expected the registration id (a UUID)", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id.String())...)
}
