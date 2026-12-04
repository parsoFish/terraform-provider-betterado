package workitemtracking

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// witReadConfigure unwraps the provider data of a work item tracking read-only
// data source. It returns nil with no error while the provider is not yet
// configured (the framework calls Configure with nil ProviderData during
// validation).
func witReadConfigure(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *client.AggregatedClient {
	if req.ProviderData == nil {
		return nil
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return nil
	}
	return c
}

// witReadStringify renders a decoded JSON value as a string: strings are kept
// as they are, null becomes the empty string, and numbers, booleans, arrays and
// objects are rendered as their JSON text.
func witReadStringify(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	default:
		b, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprintf("%v", t)
		}
		return string(b)
	}
}

// witReadStableID derives a stable data source id from the parts that
// identify the lookup.
func witReadStableID(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// witReadString returns the pointed-to string, or "" for nil.
func witReadString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// witReadBool returns the pointed-to bool, or false for nil.
func witReadBool(b *bool) bool {
	return b != nil && *b
}
