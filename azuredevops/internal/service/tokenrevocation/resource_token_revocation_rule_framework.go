package tokenrevocation

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/tokenrevocationrules"
)

// Compile-time interface checks.
var (
	_ resource.Resource                = (*TokenRevocationRuleResource)(nil)
	_ resource.ResourceWithConfigure   = (*TokenRevocationRuleResource)(nil)
	_ resource.ResourceWithImportState = (*TokenRevocationRuleResource)(nil)
)

// Timing of the wait for a created rule to show in the list. Variables so a
// unit test can shorten them.
var (
	tokenRevocationRuleSettleTimeout  = 60 * time.Second
	tokenRevocationRuleSettleInterval = 2 * time.Second
)

// tokenRevocationRuleScopesPattern accepts one or more scopes separated by
// single spaces, with nothing before the first or after the last.
var tokenRevocationRuleScopesPattern = regexp.MustCompile(`^\S+( \S+)*$`)

// NewTokenRevocationRuleResource is the constructor for the framework provider.
func NewTokenRevocationRuleResource() resource.Resource {
	return &TokenRevocationRuleResource{}
}

// TokenRevocationRuleResource is the terraform-plugin-framework implementation
// of the betterado_token_revocation_rule resource: a rule that rejects the
// OAuth tokens of the organisation that carry one of its scopes and were
// created before its cutoff.
type TokenRevocationRuleResource struct {
	client *client.AggregatedClient
}

type tokenRevocationRuleModel struct {
	ID            types.String `tfsdk:"id"`
	RuleID        types.String `tfsdk:"rule_id"`
	Scopes        types.String `tfsdk:"scopes"`
	CreatedBefore types.String `tfsdk:"created_before"`
}

func (r *TokenRevocationRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_token_revocation_rule"
}

func (r *TokenRevocationRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a token revocation rule of the organisation. " +
			"A rule takes effect at once: every token that carries one of its scopes and was created before its cutoff stops working, " +
			"including the personal access token this provider signs in with when it holds one of the scopes. " +
			"A rule cannot be changed, so any change to it replaces it. Destroying the resource deletes the rule; tokens it rejected are not restored by that unless the service stops matching them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the rule.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"rule_id": schema.StringAttribute{
				Computed:      true,
				Description:   "The ID of the rule, as the service reports it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"scopes": schema.StringAttribute{
				Required:    true,
				Description: "The OAuth scopes of the rule, separated by single spaces (for example `vso.code vso.build`). A token carrying any one of them is rejected. Changing it replaces the rule.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(tokenRevocationRuleScopesPattern, "must be one or more scopes separated by single spaces, with no leading or trailing space"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"created_before": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The cutoff of the rule as an RFC 3339 timestamp: tokens created before this time are rejected. When it is left out the service uses the time the rule was created. Changing it replaces the rule.",
				Validators: []validator.String{
					tokenRevocationRuleTimestampValidator{},
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
		},
	}
}

func (r *TokenRevocationRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	r.client = c
}

func (r *TokenRevocationRuleResource) rules() tokenrevocationrules.Client {
	if r.client == nil {
		return nil
	}
	return r.client.TokenRevocationRulesClient
}

func (r *TokenRevocationRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tokenRevocationRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules := r.rules()
	if rules == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	newRule := tokenrevocationrules.NewRule{Scopes: plan.Scopes.ValueString()}
	cutoff := ""
	if !plan.CreatedBefore.IsNull() && !plan.CreatedBefore.IsUnknown() {
		parsed, err := time.Parse(time.RFC3339, plan.CreatedBefore.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("created_before"), "Invalid created_before", err.Error())
			return
		}
		newRule.CreatedBefore = &parsed
		cutoff = plan.CreatedBefore.ValueString()
	}

	// The create call answers no rule, so the rules that exist now are noted
	// first; the new rule is the one that appears afterwards.
	before, err := rules.ListRevocationRules(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing token revocation rules before creating one", err.Error())
		return
	}
	known := make(map[string]bool, len(before))
	for _, rule := range before {
		known[rule.ID] = true
	}

	if err := rules.CreateRevocationRule(ctx, newRule); err != nil {
		resp.Diagnostics.AddError("Error creating token revocation rule", err.Error())
		return
	}

	created, err := tokenRevocationRuleAwait(ctx, rules, func(rule tokenrevocationrules.Rule) bool {
		return !known[rule.ID] && tokenRevocationRuleScopesEqual(rule.Scopes, plan.Scopes.ValueString()) &&
			(cutoff == "" || rule.CreatedBefore == "" || tokenRevocationRuleTimesEqual(rule.CreatedBefore, cutoff))
	})
	if err != nil {
		resp.Diagnostics.AddError("Error creating token revocation rule",
			err.Error()+"; the rule may exist: list the rules with the betterado_token_revocation_rules data source and import it with its ID if it does.")
		return
	}

	state := tokenRevocationRuleFromAPI(created, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *TokenRevocationRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior tokenRevocationRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules := r.rules()
	if rules == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}

	found, err := rules.ListRevocationRules(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading token revocation rule", err.Error())
		return
	}
	for _, rule := range found {
		if rule.ID == prior.ID.ValueString() {
			state := tokenRevocationRuleFromAPI(rule, prior)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	// The list answered and the rule is not in it: deleted outside Terraform.
	resp.State.RemoveResource(ctx)
}

// Update is never called: every attribute that can change replaces the rule.
func (r *TokenRevocationRuleResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Token revocation rules cannot be updated", "Every attribute of a revocation rule forces a new rule; this is a provider defect.")
}

func (r *TokenRevocationRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tokenRevocationRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules := r.rules()
	if rules == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	if err := rules.DeleteRevocationRule(ctx, state.ID.ValueString()); err != nil && !utils.ResponseWasNotFound(err) {
		resp.Diagnostics.AddError("Error deleting token revocation rule", err.Error())
	}
}

// ImportState imports a rule by its ID; Read then fills in the rest.
func (r *TokenRevocationRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if id == "" {
		resp.Diagnostics.AddError("Invalid import ID", "The import ID is the ID of the revocation rule.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// tokenRevocationRuleFromAPI builds the state from a rule the service lists.
// An attribute the service reports in another spelling of the same value (the
// scopes in another order, the cutoff at another precision) keeps the spelling
// of prior, so a plan after the apply is empty.
func tokenRevocationRuleFromAPI(rule tokenrevocationrules.Rule, prior tokenRevocationRuleModel) tokenRevocationRuleModel {
	scopes := rule.Scopes
	if !prior.Scopes.IsNull() && !prior.Scopes.IsUnknown() && tokenRevocationRuleScopesEqual(scopes, prior.Scopes.ValueString()) {
		scopes = prior.Scopes.ValueString()
	}
	createdBefore := rule.CreatedBefore
	if !prior.CreatedBefore.IsNull() && !prior.CreatedBefore.IsUnknown() && prior.CreatedBefore.ValueString() != "" &&
		(createdBefore == "" || tokenRevocationRuleTimesEqual(createdBefore, prior.CreatedBefore.ValueString())) {
		createdBefore = prior.CreatedBefore.ValueString()
	}
	return tokenRevocationRuleModel{
		ID:            types.StringValue(rule.ID),
		RuleID:        types.StringValue(rule.ID),
		Scopes:        types.StringValue(scopes),
		CreatedBefore: types.StringValue(createdBefore),
	}
}

// tokenRevocationRuleAwait lists the rules until one satisfies match: a read
// after the write can still miss it. It waits at most the settle timeout and
// stops when ctx is done.
func tokenRevocationRuleAwait(ctx context.Context, rules tokenrevocationrules.Client, match func(tokenrevocationrules.Rule) bool) (tokenrevocationrules.Rule, error) {
	deadline := time.Now().Add(tokenRevocationRuleSettleTimeout)
	for {
		found, err := rules.ListRevocationRules(ctx)
		if err != nil {
			return tokenrevocationrules.Rule{}, fmt.Errorf("listing the rules after the create: %w", err)
		}
		var hits []tokenrevocationrules.Rule
		for _, rule := range found {
			if rule.ID != "" && match(rule) {
				hits = append(hits, rule)
			}
		}
		if len(hits) > 0 {
			sort.SliceStable(hits, func(i, j int) bool { return hits[i].ID < hits[j].ID })
			return hits[0], nil
		}
		if time.Now().After(deadline) {
			return tokenrevocationrules.Rule{}, fmt.Errorf("the service did not list the new rule within %s", tokenRevocationRuleSettleTimeout)
		}
		select {
		case <-ctx.Done():
			return tokenrevocationrules.Rule{}, fmt.Errorf("waiting for the new rule to be listed: %w", ctx.Err())
		case <-time.After(tokenRevocationRuleSettleInterval):
		}
	}
}

// tokenRevocationRuleScopesEqual compares two scope lists as sets.
func tokenRevocationRuleScopesEqual(a, b string) bool {
	left, right := strings.Fields(a), strings.Fields(b)
	sort.Strings(left)
	sort.Strings(right)
	return strings.Join(left, " ") == strings.Join(right, " ")
}

// tokenRevocationRuleTimesEqual compares two RFC 3339 timestamps as instants;
// text that is not a timestamp is compared as text.
func tokenRevocationRuleTimesEqual(a, b string) bool {
	left, errLeft := time.Parse(time.RFC3339, a)
	right, errRight := time.Parse(time.RFC3339, b)
	if errLeft != nil || errRight != nil {
		return a == b
	}
	return left.Equal(right)
}
