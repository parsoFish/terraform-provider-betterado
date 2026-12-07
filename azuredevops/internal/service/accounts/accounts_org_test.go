//go:build (all || data_accounts) && !exclude_data_accounts

package accounts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccountsOrganizationFromURL(t *testing.T) {
	cases := []struct {
		name, url, wantName, wantVSSPS, wantErr string
	}{
		{name: "modern", url: "https://dev.azure.com/Fabrikam", wantName: "fabrikam", wantVSSPS: "https://vssps.dev.azure.com/fabrikam"},
		{name: "modern trailing slash and path", url: "https://dev.azure.com/Fabrikam/some/path/", wantName: "fabrikam", wantVSSPS: "https://vssps.dev.azure.com/fabrikam"},
		{name: "modern upper-case host", url: "https://DEV.AZURE.COM/contoso", wantName: "contoso", wantVSSPS: "https://vssps.dev.azure.com/contoso"},
		{name: "legacy", url: "https://Fabrikam.visualstudio.com", wantName: "fabrikam", wantVSSPS: "https://fabrikam.vssps.visualstudio.com"},
		{name: "legacy trailing slash", url: "https://fabrikam.visualstudio.com/", wantName: "fabrikam", wantVSSPS: "https://fabrikam.vssps.visualstudio.com"},
		{name: "legacy default collection path", url: "https://fabrikam.visualstudio.com/DefaultCollection", wantName: "fabrikam", wantVSSPS: "https://fabrikam.vssps.visualstudio.com"},
		{name: "modern without organization", url: "https://dev.azure.com/", wantErr: "names no organization"},
		{name: "legacy without organization", url: "https://.visualstudio.com", wantErr: "not of the form"},
		{name: "legacy with extra labels", url: "https://a.b.visualstudio.com", wantErr: "not of the form"},
		{name: "on-premises", url: "https://tfs.contoso.example/tfs/DefaultCollection", wantErr: "not an Azure DevOps Services URL"},
		{name: "empty", url: "", wantErr: "not an Azure DevOps Services URL"},
		{name: "unparseable", url: "https://dev.azure.com/%zz", wantErr: "parsing organization URL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := accountsOrganizationFromURL(tc.url)
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantName, got.name)
			assert.Equal(t, tc.wantVSSPS, got.vsspsURL)
		})
	}
}
