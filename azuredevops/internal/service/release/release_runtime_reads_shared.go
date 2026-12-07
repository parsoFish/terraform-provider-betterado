package release

import (
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// The data sources that read the runtime data of a release (history, tags, manual interventions,
// task attachments, build issues) share the helpers of this file.

// releaseRuntimeConfigure returns the aggregated client from the provider data. A nil value is the
// pre-configure call and returns nil without a diagnostic.
func releaseRuntimeConfigure(providerData any, diags *diag.Diagnostics) *client.AggregatedClient {
	if providerData == nil {
		return nil
	}
	c, ok := providerData.(*client.AggregatedClient)
	if !ok {
		diags.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", providerData),
		)
		return nil
	}
	return c
}

// releaseRuntimeIdentityName is the display name of an identity reference, empty when absent.
func releaseRuntimeIdentityName(ref *webapi.IdentityRef) string {
	if ref == nil || ref.DisplayName == nil {
		return ""
	}
	return *ref.DisplayName
}

// releaseRuntimeTime formats a service time as RFC3339, empty when absent.
func releaseRuntimeTime(t *azuredevops.Time) string {
	if t == nil {
		return ""
	}
	return t.Time.Format(time.RFC3339)
}

func releaseRuntimeIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Computed:    true,
		Description: "A stable ID for this data source.",
	}
}

func releaseRuntimeProjectIDAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		Required:    true,
		Description: "The ID or name of the project.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

// releaseRuntimeRequiredIDAttribute is a required numeric id the service starts counting at 1.
func releaseRuntimeRequiredIDAttribute(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Required:    true,
		Description: description,
		Validators:  []validator.Int64{int64validator.AtLeast(1)},
	}
}

func releaseRuntimeComputedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, Description: description}
}

func releaseRuntimeComputedInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{Computed: true, Description: description}
}
