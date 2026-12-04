package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ConfigValidators ties the configuration blocks to authorization_type.
func (r *ServiceEndpointKubernetesResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{seKubernetesAuthBlockValidator{}}
}

// seKubernetesAuthBlockValidator requires exactly one block of the kind named
// by authorization_type (azure_subscription, kubeconfig or service_account)
// and none of the others, so a mismatch fails at plan rather than at apply.
type seKubernetesAuthBlockValidator struct{}

func (seKubernetesAuthBlockValidator) Description(_ context.Context) string {
	return "exactly one of the azure_subscription, kubeconfig and service_account blocks, matching authorization_type"
}

func (v seKubernetesAuthBlockValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (seKubernetesAuthBlockValidator) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var authType types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("authorization_type"), &authType)...)
	if resp.Diagnostics.HasError() || authType.IsNull() || authType.IsUnknown() {
		return
	}

	blocks := []struct {
		authType string
		name     string
		count    func(context.Context, resource.ValidateConfigRequest) (int, bool, error)
	}{
		{seKubernetesAuthAzureSubscription, "azure_subscription", func(ctx context.Context, r resource.ValidateConfigRequest) (int, bool, error) {
			var v types.List
			if d := r.Config.GetAttribute(ctx, path.Root("azure_subscription"), &v); d.HasError() {
				return 0, false, fmt.Errorf("%v", d)
			}
			return seKubernetesBlockCount(v)
		}},
		{seKubernetesAuthKubeconfig, "kubeconfig", func(ctx context.Context, r resource.ValidateConfigRequest) (int, bool, error) {
			var v types.List
			if d := r.Config.GetAttribute(ctx, path.Root("kubeconfig"), &v); d.HasError() {
				return 0, false, fmt.Errorf("%v", d)
			}
			return seKubernetesBlockCount(v)
		}},
		{seKubernetesAuthServiceAccount, "service_account", func(ctx context.Context, r resource.ValidateConfigRequest) (int, bool, error) {
			var v types.List
			if d := r.Config.GetAttribute(ctx, path.Root("service_account"), &v); d.HasError() {
				return 0, false, fmt.Errorf("%v", d)
			}
			return seKubernetesBlockCount(v)
		}},
	}

	for _, b := range blocks {
		n, known, err := b.count(ctx, req)
		if err != nil {
			resp.Diagnostics.AddError("Error reading the configuration", err.Error())
			return
		}
		if !known {
			continue
		}
		switch {
		case b.authType == authType.ValueString() && n != 1:
			resp.Diagnostics.AddAttributeError(path.Root(b.name),
				"Missing or repeated block",
				fmt.Sprintf("authorization_type %q requires exactly one %s block, found %d.", authType.ValueString(), b.name, n))
		case b.authType != authType.ValueString() && n > 0:
			resp.Diagnostics.AddAttributeError(path.Root(b.name),
				"Block does not match authorization_type",
				fmt.Sprintf("a %s block can only be used with authorization_type %q, not %q.", b.name, b.authType, authType.ValueString()))
		}
	}
}

// seKubernetesBlockCount returns the number of elements of a block collection; known is
// false while the collection is not yet known.
func seKubernetesBlockCount(v interface {
	IsUnknown() bool
	IsNull() bool
	Elements() []attr.Value
},
) (n int, known bool, err error) {
	if v.IsUnknown() {
		return 0, false, nil
	}
	return len(v.Elements()), true, nil
}
