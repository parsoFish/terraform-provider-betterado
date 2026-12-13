//go:build all || data_feed_pypi_package_version || data_feed_recycle_bin_package || data_feed_recycle_bin_package_version || data_feed_recycle_bin_package_versions

package acceptancetests

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/pypiapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The recycle bin and PyPI acceptance tests need a package version in a feed,
// and then a deleted one. No Terraform resource can publish or delete a
// package, so these helpers publish a minimal sdist over the PyPI upload
// endpoint of a feed the test created itself (with the personal access token
// the provider uses) and delete it through the PyPI packaging API. They only
// ever write into a feed the test created.

const (
	feedBinPushTimeout = 60 * time.Second
	feedBinWaitTimeout = 3 * time.Minute
	feedBinWaitPoll    = 3 * time.Second
)

// feedBinFeedRef remembers the feed a test created, read from its state.
type feedBinFeedRef struct {
	mu        sync.Mutex
	feedID    string
	projectID string
}

// capture returns a check that stores the id and project of the feed at node.
func (r *feedBinFeedRef) capture(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.feedID, r.projectID = rs.Primary.ID, rs.Primary.Attributes["project_id"]
		if r.feedID == "" {
			return fmt.Errorf("%s has no id", node)
		}
		return nil
	}
}

func (r *feedBinFeedRef) get() (feedID, projectID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.feedID, r.projectID
}

// feedBinPyPiDeleteAndFind pushes a one-version package into the feed, moves it
// to the recycle bin and returns the ids the recycle bin knows it by.
func feedBinPyPiDeleteAndFind(ref *feedBinFeedRef, name, version string) (packageID, versionID uuid.UUID, err error) {
	if err := feedBinPyPiPush(ref, name, version); err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("publishing %s %s: %w", name, version, err)
	}
	if err := feedBinWait(name+" "+version+" published", func() error {
		_, getErr := feedBinPyPiGet(ref, name, version, false)
		return getErr
	}); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if err := feedBinPyPiDelete(ref, name, version); err != nil {
		return uuid.Nil, uuid.Nil, fmt.Errorf("deleting %s %s: %w", name, version, err)
	}
	clients, err := getDirectClient()
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	feedID, projectID := ref.get()
	err = feedBinWait(name+" "+version+" in the recycle bin", func() error {
		pkgs, listErr := clients.FeedClient.GetRecycleBinPackages(context.Background(), feedapi.GetRecycleBinPackagesArgs{
			FeedId: &feedID, Project: feedBinNilIfEmpty(projectID),
		})
		if listErr != nil {
			return listErr
		}
		for _, p := range *pkgs {
			if p.Name == nil || !strings.EqualFold(*p.Name, name) || p.Id == nil {
				continue
			}
			vers, verErr := clients.FeedClient.GetRecycleBinPackageVersions(context.Background(), feedapi.GetRecycleBinPackageVersionsArgs{
				FeedId: &feedID, Project: feedBinNilIfEmpty(projectID), PackageId: p.Id,
			})
			if verErr != nil {
				return verErr
			}
			for _, v := range *vers {
				if v.Id != nil && v.Version != nil && *v.Version == version {
					packageID, versionID = *p.Id, *v.Id
					return nil
				}
			}
		}
		return fmt.Errorf("%s %s is not in the recycle bin yet", name, version)
	})
	return packageID, versionID, err
}

func feedBinNilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func feedBinPyPiClient() (pypiapi.Client, error) {
	conn := azuredevops.NewPatConnection(os.Getenv("AZDO_ORG_SERVICE_URL"), os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	return pypiapi.NewClient(context.Background(), conn)
}

func feedBinPyPiGet(ref *feedBinFeedRef, name, version string, showDeleted bool) (*pypiapi.Package, error) {
	cl, err := feedBinPyPiClient()
	if err != nil {
		return nil, err
	}
	feedID, projectID := ref.get()
	return cl.GetPackageVersion(context.Background(), pypiapi.GetPackageVersionArgs{
		FeedId: &feedID, Project: feedBinNilIfEmpty(projectID), PackageName: &name, PackageVersion: &version, ShowDeleted: &showDeleted,
	})
}

func feedBinPyPiDelete(ref *feedBinFeedRef, name, version string) error {
	cl, err := feedBinPyPiClient()
	if err != nil {
		return err
	}
	feedID, projectID := ref.get()
	_, err = cl.DeletePackageVersion(context.Background(), pypiapi.DeletePackageVersionArgs{
		FeedId: &feedID, Project: feedBinNilIfEmpty(projectID), PackageName: &name, PackageVersion: &version,
	})
	return err
}

// feedBinWait retries check until it succeeds or the wait times out.
func feedBinWait(what string, check func() error) error {
	deadline := time.Now().Add(feedBinWaitTimeout)
	for {
		err := check()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("waiting for %s: %w", what, err)
		}
		time.Sleep(feedBinWaitPoll)
	}
}

// feedBinPyPiPush publishes a minimal sdist into the feed.
func feedBinPyPiPush(ref *feedBinFeedRef, name, version string) error {
	feedID, projectID := ref.get()
	u, err := url.Parse(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
	if err != nil || u.Host == "" {
		return fmt.Errorf("AZDO_ORG_SERVICE_URL is not a URL")
	}
	org := strings.Trim(u.Path, "/")
	if org == "" || strings.Contains(org, "/") {
		return fmt.Errorf("cannot derive the organisation from AZDO_ORG_SERVICE_URL")
	}
	target := "https://pkgs." + u.Host + "/" + org
	if projectID != "" {
		target += "/" + projectID
	}
	target += "/_packaging/" + feedID + "/pypi/upload/"

	root := name + "-" + version
	pkgInfo := fmt.Sprintf("Metadata-Version: 2.1\nName: %s\nVersion: %s\nSummary: betterado acceptance fixture\n", name, version)
	setup := fmt.Sprintf("from setuptools import setup\nsetup(name=%q, version=%q)\n", name, version)
	var tarball bytes.Buffer
	gz := gzip.NewWriter(&tarball)
	tw := tar.NewWriter(gz)
	for _, f := range [][2]string{{root + "/PKG-INFO", pkgInfo}, {root + "/setup.py", setup}} {
		if err := tw.WriteHeader(&tar.Header{Name: f[0], Mode: 0o644, Size: int64(len(f[1])), ModTime: time.Unix(0, 0)}); err != nil {
			return err
		}
		if _, err := tw.Write([]byte(f[1])); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	digest := sha256.Sum256(tarball.Bytes())

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, f := range [][2]string{
		{":action", "file_upload"},
		{"protocol_version", "1"},
		{"metadata_version", "2.1"},
		{"name", name},
		{"version", version},
		{"filetype", "sdist"},
		{"pyversion", "source"},
		{"summary", "betterado acceptance fixture"},
		{"sha256_digest", hex.EncodeToString(digest[:])},
	} {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return err
		}
	}
	part, err := mw.CreateFormFile("content", root+".tar.gz")
	if err != nil {
		return err
	}
	if _, err := part.Write(tarball.Bytes()); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, target, &body)
	if err != nil {
		return err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := (&http.Client{Timeout: feedBinPushTimeout}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("upload: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	return nil
}

// feedBinCheckFeedsGone asserts that every betterado_feed of the test is gone
// or in the feed recycle bin after destroy, asking the service, and waiting for
// it to settle.
func feedBinCheckFeedsGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %w", err)
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "betterado_feed" {
			continue
		}
		id, projectID := rs.Primary.ID, rs.Primary.Attributes["project_id"]
		if err := testutils.EventuallyGone(func() error {
			got, getErr := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{FeedId: &id, Project: feedBinNilIfEmpty(projectID)})
			if getErr != nil {
				return nil // a 404 (or any refusal) means the feed is gone
			}
			if got != nil && got.DeletedDate != nil {
				return nil // soft-deleted into the feed recycle bin
			}
			return fmt.Errorf("feed %s still exists after destroy", id)
		}); err != nil {
			return err
		}
	}
	return nil
}

// feedBinSetVar makes value the input variable name of the test's HCL: the
// Terraform CLI reads TF_VAR_<name> from its environment. The variable is
// removed when the test ends; its name carries the test's random suffix, so
// parallel tests do not share one.
func feedBinSetVar(name, value string, cleanup func(func())) {
	_ = os.Setenv("TF_VAR_"+name, value)
	cleanup(func() { _ = os.Unsetenv("TF_VAR_" + name) })
}

// feedBinVarName derives a unique, valid Terraform variable name.
func feedBinVarName(prefix, fixtureName string) string {
	suffix := fixtureName[strings.LastIndex(fixtureName, "-")+1:]
	return prefix + "_" + strings.ToLower(suffix)
}

const feedBinFeedHCL = `
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id
}
`
