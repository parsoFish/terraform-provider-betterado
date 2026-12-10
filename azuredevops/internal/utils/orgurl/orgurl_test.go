package orgurl

import (
	"errors"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    Org
		wantURL string
	}{
		{"modern", "https://dev.azure.com/contoso", Org{Name: "contoso", Form: Modern}, "https://dev.azure.com/contoso"},
		{"modern with trailing slash", "https://dev.azure.com/contoso/", Org{Name: "contoso", Form: Modern}, "https://dev.azure.com/contoso"},
		{"modern with several trailing slashes", "https://dev.azure.com/contoso///", Org{Name: "contoso", Form: Modern}, "https://dev.azure.com/contoso"},
		{"modern upper case", "HTTPS://DEV.AZURE.COM/Contoso", Org{Name: "Contoso", Form: Modern}, "https://dev.azure.com/Contoso"},
		{"modern with a project path", "https://dev.azure.com/contoso/Fabrikam/_apis", Org{Name: "contoso", Form: Modern, Path: "Fabrikam/_apis"}, "https://dev.azure.com/contoso"},
		{"modern with surrounding space", "  https://dev.azure.com/contoso \n", Org{Name: "contoso", Form: Modern}, "https://dev.azure.com/contoso"},
		{"modern vssps host", "https://vssps.dev.azure.com/contoso", Org{Name: "contoso", Form: Modern, Sub: "vssps"}, "https://dev.azure.com/contoso"},
		{"legacy", "https://contoso.visualstudio.com", Org{Name: "contoso", Form: Legacy}, "https://contoso.visualstudio.com"},
		{"legacy with trailing slash", "https://contoso.visualstudio.com/", Org{Name: "contoso", Form: Legacy}, "https://contoso.visualstudio.com"},
		{"legacy upper case", "https://Contoso.VisualStudio.com", Org{Name: "contoso", Form: Legacy}, "https://contoso.visualstudio.com"},
		{"legacy with a path", "https://contoso.visualstudio.com/Fabrikam", Org{Name: "contoso", Form: Legacy, Path: "Fabrikam"}, "https://contoso.visualstudio.com"},
		{"legacy vssps host", "https://contoso.vssps.visualstudio.com/", Org{Name: "contoso", Form: Legacy, Sub: "vssps"}, "https://contoso.visualstudio.com"},
		{"http scheme is read", "http://contoso.visualstudio.com", Org{Name: "contoso", Form: Legacy}, "https://contoso.visualstudio.com"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.raw)
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("Parse(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
			if got.URL() != tc.wantURL {
				t.Errorf("URL() = %q, want %q", got.URL(), tc.wantURL)
			}
		})
	}
}

func TestParse_Rejected(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		wantMsg string
	}{
		{"empty", "", "empty"},
		{"no scheme", "dev.azure.com/contoso", "scheme"},
		{"ftp scheme", "ftp://dev.azure.com/contoso", "scheme"},
		{"modern without an organization", "https://dev.azure.com/", "it names no organization"},
		{"modern bare host", "https://dev.azure.com", "it names no organization"},
		{"legacy bare suffix", "https://visualstudio.com/contoso", "Azure DevOps Server"},
		{"legacy with two labels before the suffix and a third", "https://a.b.c.visualstudio.com", "not of the form"},
		{"global vssps host", "https://app.vssps.visualstudio.com", "no organization"},
		{"on premises server", "https://tfs.contoso.example/tfs/DefaultCollection", "Azure DevOps Server"},
		{"other cloud host", "https://example.com/contoso", "Azure DevOps Server"},
		{"look-alike suffix", "https://evildev.azure.com/contoso", "Azure DevOps Server"},
		{"look-alike host", "https://dev.azure.com.evil.example/contoso", "Azure DevOps Server"},
		{"unparsable", "https://dev.azure.com/%zz", "parsing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.raw)
			if err == nil {
				t.Fatalf("Parse(%q) succeeded, want an error", tc.raw)
			}
			if !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("Parse(%q) error = %q, want it to contain %q", tc.raw, err, tc.wantMsg)
			}
		})
	}
}

func TestParse_OtherHostSaysOnPremisesIsOutOfScope(t *testing.T) {
	_, err := Parse("https://tfs.contoso.example/tfs/DefaultCollection")
	var notServices *NotServicesError
	if !errors.As(err, &notServices) {
		t.Fatalf("error %v is not a *NotServicesError", err)
	}
	if !strings.Contains(err.Error(), "on-premises") || !strings.Contains(err.Error(), "cloud") {
		t.Errorf("the diagnostic must say on-premises is out of scope for cloud-only APIs: %q", err)
	}
}

func TestParseExact(t *testing.T) {
	for _, raw := range []string{"https://dev.azure.com/contoso", "https://dev.azure.com/contoso/", "https://contoso.visualstudio.com/"} {
		if _, err := ParseExact(raw); err != nil {
			t.Errorf("ParseExact(%q) error: %v", raw, err)
		}
	}
	for _, raw := range []string{"https://dev.azure.com/contoso/Fabrikam", "https://contoso.visualstudio.com/Fabrikam"} {
		if _, err := ParseExact(raw); err == nil || !strings.Contains(err.Error(), "has a path") {
			t.Errorf("ParseExact(%q) = %v, want an error about the path", raw, err)
		}
	}
}

func TestParseAddress(t *testing.T) {
	for _, raw := range []string{"https://dev.azure.com/contoso", "https://contoso.visualstudio.com/"} {
		if _, err := ParseAddress(raw); err != nil {
			t.Errorf("ParseAddress(%q) error: %v", raw, err)
		}
	}
	for _, raw := range []string{"https://vssps.dev.azure.com/contoso", "https://contoso.vsrm.visualstudio.com", "https://dev.azure.com/contoso/project", "https://a.b.c.visualstudio.com"} {
		if _, err := ParseAddress(raw); err == nil {
			t.Errorf("ParseAddress(%q) succeeded, want an error", raw)
		}
	}
}

func TestOrg_ServiceURL(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		sub     string
		want    string
		wantErr string
	}{
		{"modern organisation host keeps the written name", "https://dev.azure.com/Contoso", "", "https://dev.azure.com/Contoso", ""},
		{"modern vssps", "https://dev.azure.com/contoso/", "vssps", "https://vssps.dev.azure.com/contoso", ""},
		{"modern vsrm", "https://dev.azure.com/contoso", "vsrm", "https://vsrm.dev.azure.com/contoso", ""},
		{"modern vsaex", "https://dev.azure.com/contoso", "vsaex", "https://vsaex.dev.azure.com/contoso", ""},
		{"modern advsec", "https://dev.azure.com/contoso", "advsec", "https://advsec.dev.azure.com/contoso", ""},
		{"legacy organisation host", "https://Contoso.visualstudio.com", "", "https://contoso.visualstudio.com", ""},
		{"legacy vssps", "https://contoso.visualstudio.com/", "vssps", "https://contoso.vssps.visualstudio.com", ""},
		{"legacy vsrm", "https://contoso.visualstudio.com", "vsrm", "https://contoso.vsrm.visualstudio.com", ""},
		{"legacy vsaex", "https://contoso.visualstudio.com", "vsaex", "https://contoso.vsaex.visualstudio.com", ""},
		{"legacy feeds", "https://contoso.visualstudio.com", "feeds", "https://contoso.feeds.visualstudio.com", ""},
		{"vssps input gives the vsrm host", "https://contoso.vssps.visualstudio.com", "vsrm", "https://contoso.vsrm.visualstudio.com", ""},
		{"modern vssps input gives the organisation host", "https://vssps.dev.azure.com/contoso", "", "https://dev.azure.com/contoso", ""},
		{"legacy advsec", "https://contoso.visualstudio.com", "advsec", "https://contoso.advsec.visualstudio.com", ""},
		{"legacy auditservice", "https://contoso.visualstudio.com", "auditservice", "https://contoso.auditservice.visualstudio.com", ""},
		{"sub-host that is not a label", "https://dev.azure.com/contoso", "vssps.evil", "", "not a valid"},
		{"empty-looking sub-host with a slash", "https://dev.azure.com/contoso", "a/b", "", "not a valid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			org, err := Parse(tc.raw)
			if err != nil {
				t.Fatalf("Parse(%q) error: %v", tc.raw, err)
			}
			got, err := org.ServiceURL(tc.sub)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("ServiceURL(%q) = %q, %v; want an error containing %q", tc.sub, got, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ServiceURL(%q) error: %v", tc.sub, err)
			}
			if got != tc.want {
				t.Errorf("ServiceURL(%q) = %q, want %q", tc.sub, got, tc.want)
			}
		})
	}
}
