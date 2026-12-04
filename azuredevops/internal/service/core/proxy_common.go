package core

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// proxyListItemModel is one proxy registration as the betterado_proxies data
// source lists it.
type proxyListItemModel struct {
	URL           types.String `tfsdk:"url"`
	FriendlyName  types.String `tfsdk:"friendly_name"`
	Description   types.String `tfsdk:"description"`
	Site          types.String `tfsdk:"site"`
	SiteDefault   types.Bool   `tfsdk:"site_default"`
	GlobalDefault types.Bool   `tfsdk:"global_default"`
}

var proxyListItemAttrTypes = map[string]attr.Type{
	"url":            types.StringType,
	"friendly_name":  types.StringType,
	"description":    types.StringType,
	"site":           types.StringType,
	"site_default":   types.BoolType,
	"global_default": types.BoolType,
}

// flattenProxy maps a proxy returned by the service. A value the service omits is null.
func flattenProxy(p adocore.Proxy) proxyListItemModel {
	return proxyListItemModel{
		URL:           types.StringPointerValue(p.Url),
		FriendlyName:  types.StringPointerValue(p.FriendlyName),
		Description:   types.StringPointerValue(p.Description),
		Site:          types.StringPointerValue(p.Site),
		SiteDefault:   types.BoolPointerValue(p.SiteDefault),
		GlobalDefault: types.BoolPointerValue(p.GlobalDefault),
	}
}

// proxyURLMatches reports whether two proxy URLs name the same registration; the
// service compares them case-insensitively and ignores a trailing slash.
func proxyURLMatches(a, b string) bool {
	trim := func(s string) string { return strings.ToLower(strings.TrimRight(s, "/")) }
	return trim(a) == trim(b)
}

// findProxyByURL looks a proxy registration up by its URL in the organisation's proxy list.
// It returns nil, nil when no registration carries that URL.
func findProxyByURL(ctx context.Context, agg *client.AggregatedClient, proxyURL string) (*adocore.Proxy, error) {
	proxies, err := agg.CoreClient.GetProxies(ctx, adocore.GetProxiesArgs{ProxyUrl: &proxyURL})
	if err != nil {
		return nil, fmt.Errorf("listing proxies: %w", err)
	}
	if proxies == nil {
		return nil, nil
	}
	for i := range *proxies {
		p := (*proxies)[i]
		if p.Url != nil && proxyURLMatches(*p.Url, proxyURL) {
			return &p, nil
		}
	}
	return nil, nil
}
