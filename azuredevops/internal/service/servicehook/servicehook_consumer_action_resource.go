package servicehook

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// consumerActionInput describes one input of a service hooks consumer action
// as a typed Terraform attribute. The service keeps the inputs of a consumer
// and of its action in one map on the subscription; each input is one
// attribute of the typed resource.
type consumerActionInput struct {
	Attr        string // Terraform attribute name, snake_case
	Key         string // input id the service uses, e.g. webHookId
	Description string
	Required    bool
	Sensitive   bool // secret: never returned by the service, kept from the configuration
	Bool        bool // a check box input: Terraform bool, sent as "true" / "false"
	Validators  []validator.String
}

// consumerActionSpec describes one consumer action: the typed resource
// betterado_servicehook_<TypeSuffix> is a subscription whose consumer and
// action are fixed and whose consumer inputs are the typed attributes.
type consumerActionSpec struct {
	TypeSuffix  string
	ConsumerID  string
	ActionID    string
	Description string
	// EventTypes are the event types the action supports. Empty means any event type.
	EventTypes []string
	Inputs     []consumerActionInput
}

// Names of the attributes every consumer action resource has.
const (
	consumerActionAttrID                = "id"
	consumerActionAttrPublisherID       = "publisher_id"
	consumerActionAttrEventType         = "event_type"
	consumerActionAttrPublisherInputs   = "publisher_inputs"
	consumerActionAttrStatus            = "status"
	consumerActionAttrResourceVersion   = "resource_version"
	consumerActionAttrEventDescription  = "event_description"
	consumerActionAttrActionDescription = "action_description"
)

// consumerActionAttributeGetter is what tfsdk.Plan, tfsdk.State and tfsdk.Config share.
type consumerActionAttributeGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target interface{}) diag.Diagnostics
}

// consumerActionResource is the resource behind every typed consumer action.
type consumerActionResource struct {
	spec   consumerActionSpec
	client *client.AggregatedClient
}

var (
	_ resource.Resource                = &consumerActionResource{}
	_ resource.ResourceWithConfigure   = &consumerActionResource{}
	_ resource.ResourceWithImportState = &consumerActionResource{}
)

func newConsumerActionResource(spec consumerActionSpec) resource.Resource {
	return &consumerActionResource{spec: spec}
}

func (r *consumerActionResource) typeName() string {
	return "betterado_servicehook_" + r.spec.TypeSuffix
}

func (r *consumerActionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_" + r.spec.TypeSuffix
}

func (r *consumerActionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}

	eventValidators := nonEmpty
	eventDescription := "The event type of the publisher, for example `git.push`. Changing it replaces the subscription."
	if len(r.spec.EventTypes) > 0 {
		eventValidators = []validator.String{stringvalidator.OneOf(r.spec.EventTypes...)}
		eventDescription = fmt.Sprintf("The event type of the publisher. This action supports: %s. Changing it replaces the subscription.", strings.Join(r.spec.EventTypes, ", "))
	}

	attrs := map[string]schema.Attribute{
		consumerActionAttrID: schema.StringAttribute{
			Computed:      true,
			Description:   "The subscription ID.",
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		consumerActionAttrPublisherID: schema.StringAttribute{
			Required:      true,
			Description:   "The publisher of the event, for example `tfs`. Changing it replaces the subscription.",
			PlanModifiers: replace,
			Validators:    nonEmpty,
		},
		consumerActionAttrEventType: schema.StringAttribute{
			Required:      true,
			Description:   eventDescription,
			PlanModifiers: replace,
			Validators:    eventValidators,
		},
		consumerActionAttrPublisherInputs: schema.MapAttribute{
			Optional:    true,
			ElementType: types.StringType,
			Description: "Inputs of the publisher event type, for example `projectId` or `branch`. Only the keys set here are tracked: inputs the service defaults on its own are not read back into this map.",
		},
		consumerActionAttrStatus: schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "The status of the subscription: " + strings.Join(subscriptionStatuses, ", ") + ". The service sets `enabled` on creation; a user can set `enabled` or `disabledByUser`.",
			Validators:    []validator.String{stringvalidator.OneOf(subscriptionStatuses...)},
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		consumerActionAttrResourceVersion: schema.StringAttribute{
			Optional:      true,
			Computed:      true,
			Description:   "The version of the event payload resource the consumer receives. The service picks the event type's version when unset.",
			Validators:    nonEmpty,
			PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		consumerActionAttrEventDescription: schema.StringAttribute{
			Computed:    true,
			Description: "The service's description of the event the subscription listens to.",
		},
		consumerActionAttrActionDescription: schema.StringAttribute{
			Computed:    true,
			Description: "The service's description of the action the subscription performs.",
		},
	}
	for _, in := range r.spec.Inputs {
		attrs[in.Attr] = in.schemaAttribute()
	}

	resp.Schema = schema.Schema{Description: r.spec.Description, Attributes: attrs}
}

func (in consumerActionInput) schemaAttribute() schema.Attribute {
	description := in.Description
	if in.Sensitive {
		description += " The service never returns it, so it is kept from the configuration and drift in it is not detected."
	}
	if in.Bool {
		return schema.BoolAttribute{Required: in.Required, Optional: !in.Required, Description: description}
	}
	return schema.StringAttribute{
		Required:    in.Required,
		Optional:    !in.Required,
		Sensitive:   in.Sensitive,
		Description: description,
		Validators:  in.Validators,
	}
}

func (r *consumerActionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

// load reads every attribute of the resource from a plan or state.
func (r *consumerActionResource) load(ctx context.Context, g consumerActionAttributeGetter) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics
	values := map[string]attr.Value{}
	for _, name := range []string{consumerActionAttrID, consumerActionAttrPublisherID, consumerActionAttrEventType, consumerActionAttrStatus, consumerActionAttrResourceVersion, consumerActionAttrEventDescription, consumerActionAttrActionDescription} {
		var v types.String
		diags.Append(g.GetAttribute(ctx, path.Root(name), &v)...)
		values[name] = v
	}
	var publisherInputs types.Map
	diags.Append(g.GetAttribute(ctx, path.Root(consumerActionAttrPublisherInputs), &publisherInputs)...)
	values[consumerActionAttrPublisherInputs] = publisherInputs
	for _, in := range r.spec.Inputs {
		if in.Bool {
			var v types.Bool
			diags.Append(g.GetAttribute(ctx, path.Root(in.Attr), &v)...)
			values[in.Attr] = v
			continue
		}
		var v types.String
		diags.Append(g.GetAttribute(ctx, path.Root(in.Attr), &v)...)
		values[in.Attr] = v
	}
	return values, diags
}

// asModel turns loaded attributes into the subscription model the shared
// expand and flatten code works on.
func (r *consumerActionResource) asModel(values map[string]attr.Value) (subscriptionModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	plain := map[string]attr.Value{}
	secret := map[string]attr.Value{}
	for _, in := range r.spec.Inputs {
		v := values[in.Attr]
		if v.IsNull() || v.IsUnknown() {
			continue
		}
		var s string
		switch typed := v.(type) {
		case types.Bool:
			s = strconv.FormatBool(typed.ValueBool())
		case types.String:
			s = typed.ValueString()
		default:
			diags.AddError("Unexpected attribute type", fmt.Sprintf("attribute %s has type %T", in.Attr, v))
			continue
		}
		if in.Sensitive {
			secret[in.Key] = types.StringValue(s)
		} else {
			plain[in.Key] = types.StringValue(s)
		}
	}
	toMap := func(m map[string]attr.Value) types.Map {
		if len(m) == 0 {
			return types.MapNull(types.StringType)
		}
		out, d := types.MapValue(types.StringType, m)
		diags.Append(d...)
		return out
	}
	return subscriptionModel{
		ID:                      values[consumerActionAttrID].(types.String),
		PublisherID:             values[consumerActionAttrPublisherID].(types.String),
		EventType:               values[consumerActionAttrEventType].(types.String),
		ConsumerID:              types.StringValue(r.spec.ConsumerID),
		ConsumerActionID:        types.StringValue(r.spec.ActionID),
		PublisherInputs:         values[consumerActionAttrPublisherInputs].(types.Map),
		ConsumerInputs:          toMap(plain),
		SensitiveConsumerInputs: toMap(secret),
		Status:                  values[consumerActionAttrStatus].(types.String),
		ResourceVersion:         values[consumerActionAttrResourceVersion].(types.String),
		EventDescription:        values[consumerActionAttrEventDescription].(types.String),
		ActionDescription:       values[consumerActionAttrActionDescription].(types.String),
	}, diags
}

// store writes the flattened subscription and the typed inputs into the state.
// prior holds the attribute values the flatten ran against: an input the
// service did not return keeps its prior value; a secret input is always kept.
func (r *consumerActionResource) store(ctx context.Context, state *tfsdk.State, prior map[string]attr.Value, m subscriptionModel) diag.Diagnostics {
	var diags diag.Diagnostics
	set := func(name string, v attr.Value) { diags.Append(state.SetAttribute(ctx, path.Root(name), v)...) }

	set(consumerActionAttrID, m.ID)
	set(consumerActionAttrPublisherID, m.PublisherID)
	set(consumerActionAttrEventType, m.EventType)
	set(consumerActionAttrPublisherInputs, m.PublisherInputs)
	set(consumerActionAttrStatus, m.Status)
	set(consumerActionAttrResourceVersion, m.ResourceVersion)
	set(consumerActionAttrEventDescription, m.EventDescription)
	set(consumerActionAttrActionDescription, m.ActionDescription)

	returned, d := stringMapFrom(ctx, m.ConsumerInputs)
	diags.Append(d...)
	for _, in := range r.spec.Inputs {
		current := prior[in.Attr]
		if in.Sensitive {
			set(in.Attr, current)
			continue
		}
		raw, ok := returned[in.Key]
		if !ok {
			set(in.Attr, current)
			continue
		}
		if !in.Bool {
			set(in.Attr, types.StringValue(raw))
			continue
		}
		b, err := strconv.ParseBool(strings.ToLower(raw))
		if err != nil {
			diags.AddAttributeError(path.Root(in.Attr), "Unexpected value from the service",
				fmt.Sprintf("the service returned %q for input %s, which is not a boolean", raw, in.Key))
			continue
		}
		set(in.Attr, types.BoolValue(b))
	}
	return diags
}

// unknownToNull replaces the unknown value of an input attribute that was not
// configured, so that it is never stored as unknown.
func (r *consumerActionResource) unknownToNull(values map[string]attr.Value) {
	for _, in := range r.spec.Inputs {
		if values[in.Attr].IsUnknown() {
			if in.Bool {
				values[in.Attr] = types.BoolNull()
			} else {
				values[in.Attr] = types.StringNull()
			}
		}
	}
}

func (r *consumerActionResource) requireClient(diags *diag.Diagnostics, op string) bool {
	if r.client == nil {
		diags.AddError("Client not configured", fmt.Sprintf("%s %s: provider client not configured", r.typeName(), op))
		return false
	}
	return true
}

// Create posts the subscription and builds state from the POST response: the
// service is eventually consistent, so a GET straight after the write is not
// trusted.
func (r *consumerActionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.requireClient(&resp.Diagnostics, "Create") {
		return
	}
	values, diags := r.load(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.unknownToNull(values)
	model, diags := r.asModel(values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := expandSubscription(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	hooks, err := hooksClientFor(r.client, model.PublisherID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Create error", err.Error())
		return
	}
	created, err := hooks.CreateSubscription(r.client.Ctx, servicehooks.CreateSubscriptionArgs{Subscription: body})
	if err != nil {
		resp.Diagnostics.AddError("Create error", fmt.Sprintf("creating %s: %s", r.typeName(), err))
		return
	}

	resp.Diagnostics.Append(flattenSubscription(ctx, created, &model, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.State.Raw = req.Plan.Raw
	resp.Diagnostics.Append(r.store(ctx, &resp.State, values, model)...)
}

func (r *consumerActionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.requireClient(&resp.Diagnostics, "Read") {
		return
	}
	values, diags := r.load(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model, diags := r.asModel(values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := uuid.Parse(model.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("parsing subscription ID %q: %s", model.ID.ValueString(), err))
		return
	}

	// Only an import leaves the publisher unset: that is when every returned
	// input is kept and both hosts may have to be asked.
	importing := model.PublisherID.IsNull()
	sub, err := getSubscription(r.client.Ctx, r.client, id, model.PublisherID.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading %s %s: %s", r.typeName(), id, err))
		return
	}
	if importing {
		if got := consumerActionDeref(sub.ConsumerId); got != r.spec.ConsumerID || consumerActionDeref(sub.ConsumerActionId) != r.spec.ActionID {
			resp.Diagnostics.AddError("Import error", fmt.Sprintf("subscription %s is a %s/%s subscription, not %s/%s; import it as betterado_servicehook_subscription",
				id, got, consumerActionDeref(sub.ConsumerActionId), r.spec.ConsumerID, r.spec.ActionID))
			return
		}
	}

	resp.Diagnostics.Append(flattenSubscription(ctx, sub, &model, importing)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(r.store(ctx, &resp.State, values, model)...)
}

// Update replaces the subscription and builds state from the PUT response.
func (r *consumerActionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !r.requireClient(&resp.Diagnostics, "Update") {
		return
	}
	values, diags := r.load(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	prior, diags := r.load(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	values[consumerActionAttrID] = prior[consumerActionAttrID]
	r.unknownToNull(values)
	model, diags := r.asModel(values)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := expandSubscription(ctx, model)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	hooks, err := hooksClientFor(r.client, model.PublisherID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Update error", err.Error())
		return
	}
	updated, err := hooks.ReplaceSubscription(r.client.Ctx, servicehooks.ReplaceSubscriptionArgs{
		Subscription:   body,
		SubscriptionId: body.Id,
	})
	if err != nil {
		resp.Diagnostics.AddError("Update error", fmt.Sprintf("updating %s %s: %s", r.typeName(), model.ID.ValueString(), err))
		return
	}

	resp.Diagnostics.Append(flattenSubscription(ctx, updated, &model, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.State.Raw = req.Plan.Raw
	resp.Diagnostics.Append(r.store(ctx, &resp.State, values, model)...)
}

func (r *consumerActionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !r.requireClient(&resp.Diagnostics, "Delete") {
		return
	}
	values, diags := r.load(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	idValue, _ := values[consumerActionAttrID].(types.String)
	id, err := uuid.Parse(idValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("parsing subscription ID %q: %s", idValue.ValueString(), err))
		return
	}
	publisher, _ := values[consumerActionAttrPublisherID].(types.String)
	hooks, err := hooksClientFor(r.client, publisher.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Delete error", err.Error())
		return
	}
	if err := hooks.DeleteSubscription(r.client.Ctx, servicehooks.DeleteSubscriptionArgs{SubscriptionId: &id}); err != nil {
		if utils.ResponseWasNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("Delete error", fmt.Sprintf("deleting %s %s: %s", r.typeName(), id, err))
	}
}

// ImportState takes the subscription id; Read fills in the rest. A secret
// input is never returned by the service, so it is null after an import.
func (r *consumerActionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("the import ID must be the subscription id (a UUID), got %q: %s", req.ID, err))
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root(consumerActionAttrID), req, resp)
}

func consumerActionDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
