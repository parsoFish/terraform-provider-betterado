package commerce

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/commerce"
)

// commerceOfferSubscriptionFields are the attributes of one offer subscription:
// flat in the offer subscription data source, one list element in the package.
type commerceOfferSubscriptionFields struct {
	OfferMeter                 *commerceOfferMeterModel `tfsdk:"offer_meter"`
	OfferSubscriptionID        types.String             `tfsdk:"offer_subscription_id"`
	RenewalGroup               types.String             `tfsdk:"renewal_group"`
	CommittedQuantity          types.Int64              `tfsdk:"committed_quantity"`
	IncludedQuantity           types.Int64              `tfsdk:"included_quantity"`
	MaximumQuantity            types.Int64              `tfsdk:"maximum_quantity"`
	IsUseable                  types.Bool               `tfsdk:"is_useable"`
	IsPaidBillingEnabled       types.Bool               `tfsdk:"is_paid_billing_enabled"`
	DisabledReason             types.String             `tfsdk:"disabled_reason"`
	DisabledResourceActionLink types.String             `tfsdk:"disabled_resource_action_link"`
	ResetDate                  types.String             `tfsdk:"reset_date"`
	AzureSubscriptionID        types.String             `tfsdk:"azure_subscription_id"`
	AzureSubscriptionName      types.String             `tfsdk:"azure_subscription_name"`
	AzureSubscriptionState     types.String             `tfsdk:"azure_subscription_state"`
	IsTrialOrPreview           types.Bool               `tfsdk:"is_trial_or_preview"`
	IsPreview                  types.Bool               `tfsdk:"is_preview"`
	IsPurchaseCanceled         types.Bool               `tfsdk:"is_purchase_canceled"`
	IsPurchasedDuringTrial     types.Bool               `tfsdk:"is_purchased_during_trial"`
	TrialExpiryDate            types.String             `tfsdk:"trial_expiry_date"`
	StartDate                  types.String             `tfsdk:"start_date"`
	AutoAssignOnAccess         types.Bool               `tfsdk:"auto_assign_on_access"`
}

// commerceOfferSubscriptionAttributes is the schema of an offer subscription,
// every attribute Computed.
func commerceOfferSubscriptionAttributes() map[string]schema.Attribute {
	str := func(desc string) schema.Attribute { return schema.StringAttribute{Computed: true, Description: desc} }
	num := func(desc string) schema.Attribute { return schema.Int64Attribute{Computed: true, Description: desc} }
	flag := func(desc string) schema.Attribute { return schema.BoolAttribute{Computed: true, Description: desc} }
	return map[string]schema.Attribute{
		"offer_meter": schema.SingleNestedAttribute{
			Computed:    true,
			Description: "The offer meter the subscription is for.",
			Attributes:  commerceOfferMeterAttributes(),
		},
		"offer_subscription_id":         str("Unique id of the offer subscription."),
		"renewal_group":                 str("The renewal group, for example monthly."),
		"committed_quantity":            num("Quantity committed by the user."),
		"included_quantity":             num("Quantity included for free."),
		"maximum_quantity":              num("Maximum quantity that can be billed; usage above it is not sent to Azure."),
		"is_useable":                    flag("Whether the resource can be used. disabled_reason says why not."),
		"is_paid_billing_enabled":       flag("Whether paid billing is enabled on the resource."),
		"disabled_reason":               str("Why the resource is disabled, or none."),
		"disabled_resource_action_link": str("Link to the action that fixes a disabled resource."),
		"reset_date":                    str("When the quantities next reset (RFC 3339)."),
		"azure_subscription_id":         str("Id of the Azure subscription."),
		"azure_subscription_name":       str("Name of the Azure subscription."),
		"azure_subscription_state":      str("State of the Azure subscription."),
		"is_trial_or_preview":           flag("Whether the subscription is in trial or preview."),
		"is_preview":                    flag("Whether the subscription is in preview."),
		"is_purchase_canceled":          flag("Whether the purchase is canceled."),
		"is_purchased_during_trial":     flag("Whether the meter was purchased while still in trial."),
		"trial_expiry_date":             str("When the trial expires (RFC 3339)."),
		"start_date":                    str("First install date in any state (RFC 3339)."),
		"auto_assign_on_access":         flag("Whether users are assigned this licence on first access."),
	}
}

// commerceOfferSubscriptionFlatten maps an API offer subscription to the state model.
func commerceOfferSubscriptionFlatten(in *commerce.OfferSubscription) commerceOfferSubscriptionFields {
	out := commerceOfferSubscriptionFields{
		OfferSubscriptionID:        types.StringNull(),
		RenewalGroup:               commerceOfferEnum(in.RenewalGroup),
		CommittedQuantity:          commerceOfferInt64(in.CommittedQuantity),
		IncludedQuantity:           commerceOfferInt64(in.IncludedQuantity),
		MaximumQuantity:            commerceOfferInt64(in.MaximumQuantity),
		IsUseable:                  types.BoolPointerValue(in.IsUseable),
		IsPaidBillingEnabled:       types.BoolPointerValue(in.IsPaidBillingEnabled),
		DisabledReason:             commerceOfferEnum(in.DisabledReason),
		DisabledResourceActionLink: types.StringPointerValue(in.DisabledResourceActionLink),
		ResetDate:                  commerceOfferTime(in.ResetDate),
		AzureSubscriptionID:        types.StringNull(),
		AzureSubscriptionName:      types.StringPointerValue(in.AzureSubscriptionName),
		AzureSubscriptionState:     commerceOfferEnum(in.AzureSubscriptionState),
		IsTrialOrPreview:           types.BoolPointerValue(in.IsTrialOrPreview),
		IsPreview:                  types.BoolPointerValue(in.IsPreview),
		IsPurchaseCanceled:         types.BoolPointerValue(in.IsPurchaseCanceled),
		IsPurchasedDuringTrial:     types.BoolPointerValue(in.IsPurchasedDuringTrial),
		TrialExpiryDate:            commerceOfferTime(in.TrialExpiryDate),
		StartDate:                  commerceOfferTime(in.StartDate),
		AutoAssignOnAccess:         types.BoolPointerValue(in.AutoAssignOnAccess),
	}
	if in.OfferSubscriptionId != nil {
		out.OfferSubscriptionID = types.StringValue(in.OfferSubscriptionId.String())
	}
	if in.AzureSubscriptionId != nil {
		out.AzureSubscriptionID = types.StringValue(in.AzureSubscriptionId.String())
	}
	if in.OfferMeter != nil {
		meter := commerceOfferMeterFlatten(in.OfferMeter)
		out.OfferMeter = &meter
	}
	return out
}

// commerceOfferSubscriptionListFlatten maps a list of API offer subscriptions; nil is empty.
func commerceOfferSubscriptionListFlatten(in *[]commerce.OfferSubscription) []commerceOfferSubscriptionFields {
	out := make([]commerceOfferSubscriptionFields, 0)
	if in == nil {
		return out
	}
	for i := range *in {
		out = append(out, commerceOfferSubscriptionFlatten(&(*in)[i]))
	}
	return out
}
