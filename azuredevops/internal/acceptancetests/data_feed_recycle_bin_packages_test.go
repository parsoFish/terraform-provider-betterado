//go:build (all || data_feed_recycle_bin_packages) && !exclude_data_feed_recycle_bin_packages

package acceptancetests

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The recycle bin only holds what was published and then deleted, and no
// Terraform resource does either, so the test does both over the NuGet routes of
// a feed it created itself, with the personal access token the provider uses.

const (
	feedRecycleBinSupportTimeout = 60 * time.Second
	feedRecycleBinSupportVisible = 120 * time.Second
)

// feedRecycleBinSupportPkgsBase returns https://pkgs.<host>/<org>/<project>/_apis/packaging/feeds/<feed>.
func feedRecycleBinSupportPkgsBase(projectID, feedID string) (string, error) {
	u, err := url.Parse(feedListSupportOrgURL())
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("AZDO_ORG_SERVICE_URL is not a URL")
	}
	org := strings.Trim(u.Path, "/")
	if org == "" || strings.Contains(org, "/") {
		return "", fmt.Errorf("cannot derive the organisation from AZDO_ORG_SERVICE_URL")
	}
	return "https://pkgs." + u.Host + "/" + org + "/" + projectID + "/_apis/packaging/feeds/" + feedID, nil
}

func feedRecycleBinSupportDo(method, target, contentType string, body []byte, extra map[string]string) error {
	req, err := http.NewRequest(method, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: feedRecycleBinSupportTimeout}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s %s: HTTP %d: %s", method, strings.SplitN(target, "?", 2)[0], resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	return nil
}

// feedRecycleBinSupportNupkg builds the smallest NuGet package the service accepts.
func feedRecycleBinSupportNupkg(name, version string) ([]byte, error) {
	nuspec := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://schemas.microsoft.com/packaging/2013/05/nuspec.xsd"><metadata><id>%s</id><version>%s</version><authors>betterado</authors><description>betterado acceptance fixture</description></metadata></package>`, name, version)
	files := []struct{ name, content string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="utf-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="nuspec" ContentType="application/octet"/><Default Extension="_" ContentType="application/octet"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="utf-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Type="http://schemas.microsoft.com/packaging/2010/07/manifest" Target="/` + name + `.nuspec" Id="R1"/></Relationships>`},
		{name + ".nuspec", nuspec},
		{"lib/netstandard2.0/_._", ""},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f.content)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// feedRecycleBinSupportPublishAndDelete publishes a NuGet package version into
// the feed and deletes it again, which moves it to the feed's recycle bin.
func feedRecycleBinSupportPublishAndDelete(projectID, feedID, name string, versions []string) error {
	base, err := feedRecycleBinSupportPkgsBase(projectID, feedID)
	if err != nil {
		return err
	}
	for _, version := range versions {
		nupkg, err := feedRecycleBinSupportNupkg(name, version)
		if err != nil {
			return err
		}
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		part, err := mw.CreateFormFile("package", "package.nupkg")
		if err != nil {
			return err
		}
		if _, err := part.Write(nupkg); err != nil {
			return err
		}
		if err := mw.Close(); err != nil {
			return err
		}
		// The NuGet v2 push route of the feed.
		push := strings.Replace(base, "/_apis/packaging/feeds/", "/_packaging/", 1) + "/nuget/v2"
		if err := feedRecycleBinSupportDo(http.MethodPut, push, mw.FormDataContentType(), buf.Bytes(), map[string]string{"X-NuGet-ApiKey": "az"}); err != nil {
			return fmt.Errorf("pushing %s %s: %w", name, version, err)
		}
		del := base + "/nuget/packages/" + url.PathEscape(name) + "/versions/" + url.PathEscape(version) + "?api-version=7.1-preview.1"
		// The feed index follows the push by a few seconds: delete once it knows the version.
		deadline := time.Now().Add(feedRecycleBinSupportVisible)
		for {
			err := feedRecycleBinSupportDo(http.MethodDelete, del, "", nil, nil)
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("deleting %s %s: %w", name, version, err)
			}
			time.Sleep(3 * time.Second)
		}
	}
	return nil
}

// feedRecycleBinSupportWaitListed waits until the recycle bin lists every version.
func feedRecycleBinSupportWaitListed(projectID, feedID, name string, versions []string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %v", err)
	}
	all := true
	deadline := time.Now().Add(feedRecycleBinSupportVisible)
	for {
		all = true
		got, listErr := clients.FeedClient.GetRecycleBinPackages(context.Background(), feedapi.GetRecycleBinPackagesArgs{
			FeedId: &feedID, Project: feedListSupportNilIfEmpty(projectID), PackageNameQuery: &name,
			IncludeAllVersions: func() *bool { b := true; return &b }(),
		})
		if listErr == nil && got != nil {
			seen := map[string]bool{}
			for _, p := range *got {
				if p.Name == nil || !strings.EqualFold(*p.Name, name) || p.Versions == nil {
					continue
				}
				for _, v := range *p.Versions {
					if v.Version != nil {
						seen[*v.Version] = true
					}
				}
			}
			for _, v := range versions {
				all = all && seen[v]
			}
			if all {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("package %s %v did not reach the recycle bin of feed %s (last error: %v)", name, versions, feedID, listErr)
		}
		time.Sleep(3 * time.Second)
	}
}

// TestAccFeedRecycleBinPackagesDataSource_lists publishes a package with two
// versions into a new feed, deletes both, and lists them from the recycle bin:
// by feed id, by name filter with all versions, for another protocol (nothing),
// and with only the latest version.
func TestAccFeedRecycleBinPackagesDataSource_lists(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	pkgName := strings.ToLower(strings.ReplaceAll(testutils.GenerateResourceName(), "-", "."))
	versions := []string{"1.0.0", "1.1.0"}
	feedOnly := feedListSupportFeedHCL(feedName)
	cfg := feedOnly + fmt.Sprintf(`
data "betterado_feed_recycle_bin_packages" "all" {
  feed_id              = betterado_feed.test.id
  project_id           = data.betterado_project.test.id
  protocol_type        = "NuGet"
  package_name_query   = %[1]q
  include_all_versions = true
}

data "betterado_feed_recycle_bin_packages" "latest" {
  feed_id            = betterado_feed.test.id
  project_id         = data.betterado_project.test.id
  package_name_query = %[1]q
}

data "betterado_feed_recycle_bin_packages" "npm" {
  feed_id       = betterado_feed.test.id
  project_id    = data.betterado_project.test.id
  protocol_type = "npm"
}
`, pkgName)
	const all, latest, npm = "data.betterado_feed_recycle_bin_packages.all", "data.betterado_feed_recycle_bin_packages.latest", "data.betterado_feed_recycle_bin_packages.npm"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedListSupportFeedDestroyed,
		Steps: []resource.TestStep{
			{
				Config: feedOnly,
				Check: func(s *terraform.State) error {
					res := s.RootModule().Resources["betterado_feed.test"]
					feedID, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
					if err := feedRecycleBinSupportPublishAndDelete(projectID, feedID, pkgName, versions); err != nil {
						return err
					}
					return feedRecycleBinSupportWaitListed(projectID, feedID, pkgName, versions)
				},
			},
			{
				Config: cfg,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(all, "id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(all, "packages.#", "1"),
					resource.TestCheckResourceAttr(all, "packages.0.name", pkgName),
					resource.TestCheckResourceAttr(all, "packages.0.normalized_name", pkgName),
					resource.TestCheckResourceAttr(all, "packages.0.protocol_type", "NuGet"),
					resource.TestCheckResourceAttrSet(all, "packages.0.id"),
					resource.TestCheckResourceAttr(all, "packages.0.versions.#", "2"),
					func(s *terraform.State) error {
						for _, v := range versions {
							i, err := feedListSupportIndexOf(s, all, "packages.0.versions", "version", v)
							if err != nil {
								return err
							}
							p := fmt.Sprintf("packages.0.versions.%d.", i)
							for _, key := range []string{"id", "normalized_version", "publish_date"} {
								if got, _ := feedListSupportAttr(s, all, p+key); got == "" {
									return fmt.Errorf("version %s has an empty %s", v, key)
								}
							}
						}
						return nil
					},
					resource.TestCheckResourceAttr(latest, "packages.#", "1"),
					resource.TestCheckResourceAttr(latest, "packages.0.versions.#", "1"),
					resource.TestCheckResourceAttr(latest, "packages.0.versions.0.version", "1.1.0"),
					resource.TestCheckResourceAttr(npm, "packages.#", "0"),
					feedRecycleBinDataSourceEvidence("betterado_feed.test", pkgName),
				),
			},
			{Config: cfg, PlanOnly: true, ExpectNonEmptyPlan: false},
		},
	})
}

// feedRecycleBinDataSourceEvidence records the service's own answer for the recycle bin.
func feedRecycleBinDataSourceEvidence(feedNode, pkgName string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[feedNode]
		if !ok {
			return nil
		}
		feedID, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
		clients, err := getDirectClient()
		if err != nil {
			return nil // best-effort
		}
		all := true
		pkgs, err := clients.FeedClient.GetRecycleBinPackages(context.Background(), feedapi.GetRecycleBinPackagesArgs{
			FeedId: &feedID, Project: feedListSupportNilIfEmpty(projectID), PackageNameQuery: &pkgName, IncludeAllVersions: &all,
		})
		if err != nil || pkgs == nil {
			return nil
		}
		_ = testutils.CaptureLiveEvidence("acceptance-data-feed-recycle-bin-packages",
			feedListSupportFeedsURL(projectID)+"/"+feedID+"/recyclebin/packages?api-version=7.1", pkgs)
		return nil
	}
}
