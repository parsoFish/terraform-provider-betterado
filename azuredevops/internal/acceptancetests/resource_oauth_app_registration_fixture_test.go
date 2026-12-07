//go:build (all || resource_oauth_app_registration) && !exclude_resource_oauth_app_registration

package acceptancetests

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/delegatedauthorization"
)

// TestAccOAuthAppRegistration_mediumTrustFixtureValidates needs no live access: it
// runs the key the medium trust acceptance test sends through the validators
// of the resource's own schema, so a fixture the provider would reject at
// validate time fails here and not only against the organisation.
func TestAccOAuthAppRegistration_mediumTrustFixtureValidates(t *testing.T) {
	if _, err := base64.StdEncoding.DecodeString(oauthAppRegistrationMediumTrustKey); err != nil {
		t.Fatalf("the medium trust fixture key is not valid base64: %v", err)
	}

	ctx := context.Background()
	resp := resource.SchemaResponse{}
	delegatedauthorization.NewOAuthAppRegistrationResource().Schema(ctx, resource.SchemaRequest{}, &resp)

	attr, ok := resp.Schema.Attributes["public_key"].(schema.StringAttribute)
	if !ok {
		t.Fatalf("public_key is not a string attribute in the resource schema")
	}
	if len(attr.Validators) == 0 {
		t.Fatalf("public_key carries no validator in the resource schema")
	}
	for _, v := range attr.Validators {
		res := validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{
			Path:           path.Root("public_key"),
			ConfigValue:    types.StringValue(oauthAppRegistrationMediumTrustKey),
			PathExpression: path.MatchRoot("public_key"),
		}, &res)
		if res.Diagnostics.HasError() {
			t.Errorf("the schema rejects the medium trust fixture key: %v", res.Diagnostics)
		}
	}

	// The same validators must still reject what is not certificate data, so
	// this test cannot pass by validating nothing.
	rejected := false
	for _, v := range attr.Validators {
		res := validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{
			Path:           path.Root("public_key"),
			ConfigValue:    types.StringValue(oauthAppRegistrationMediumTrustKey[:len(oauthAppRegistrationMediumTrustKey)-1]),
			PathExpression: path.MatchRoot("public_key"),
		}, &res)
		rejected = rejected || res.Diagnostics.HasError()
	}
	if !rejected {
		t.Errorf("the schema validators accepted a truncated key: the fixture check proves nothing")
	}
}
