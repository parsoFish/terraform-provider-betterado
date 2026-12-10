//go:build all || data_feature

package client

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFeatureManagementHostURL(t *testing.T) {
	cases := []struct {
		name, orgURL, host, want, wantErr string
	}{
		{name: "org host", orgURL: "https://dev.azure.com/contoso", host: "dev", want: "https://dev.azure.com/contoso"},
		{name: "vsaex host", orgURL: "https://dev.azure.com/contoso", host: "vsaex", want: "https://vsaex.dev.azure.com/contoso"},
		{name: "trailing slash", orgURL: "https://dev.azure.com/contoso/", host: "vsrm", want: "https://vsrm.dev.azure.com/contoso"},
		{name: "every host", orgURL: "https://dev.azure.com/contoso", host: "auditservice", want: "https://auditservice.dev.azure.com/contoso"},
		{name: "unknown host", orgURL: "https://dev.azure.com/contoso", host: "bogus", wantErr: "unknown service host"},
		{name: "empty host", orgURL: "https://dev.azure.com/contoso", host: "", wantErr: "unknown service host"},
		{name: "legacy org url", orgURL: "https://contoso.visualstudio.com", host: "vsrm", want: "https://contoso.vsrm.visualstudio.com"},
		{name: "legacy org url, org host", orgURL: "https://Contoso.visualstudio.com/", host: "dev", want: "https://contoso.visualstudio.com"},
		{name: "on premises server", orgURL: "https://tfs.fabrikam.example/tfs/DefaultCollection", host: "vsrm", wantErr: "Azure DevOps Server"},
		{name: "no org segment", orgURL: "https://dev.azure.com", host: "vsrm", wantErr: "must be of the form"},
		{name: "a path after the organization is ignored", orgURL: "https://contoso.visualstudio.com/DefaultCollection", host: "vsrm", want: "https://contoso.vsrm.visualstudio.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := featureManagementHostURL(tc.orgURL, tc.host)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestFeatureManagementHostClientFactory(t *testing.T) {
	factory := newFeatureManagementHostClientFactory(nil, "https://dev.azure.com/contoso")
	c, err := factory(context.Background(), "vsaex")
	require.NoError(t, err)
	assert.NotNil(t, c)

	_, err = factory(context.Background(), "bogus")
	require.Error(t, err)
}
