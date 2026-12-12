//go:build (all || resource_feed_cargo_package_version_yank) && !exclude_resource_feed_cargo_package_version_yank

package acceptancetests

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/cargo"
)

// feedCargoYankCrate builds the .crate archive of an empty library: a gzipped
// tarball with a manifest and a source file under "<name>-<version>/".
func feedCargoYankCrate(name, version string) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	manifest := fmt.Sprintf("[package]\nname = %q\nversion = %q\nedition = \"2021\"\ndescription = \"betterado acceptance test crate\"\nlicense = \"MIT\"\n", name, version)
	for path, body := range map[string]string{
		name + "-" + version + "/Cargo.toml": manifest,
		name + "-" + version + "/src/lib.rs": "",
	} {
		if err := tw.WriteHeader(&tar.Header{Name: path, Mode: 0o644, Size: int64(len(body)), ModTime: time.Unix(0, 0)}); err != nil {
			return nil, err
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// feedCargoYankPublish publishes an empty crate to the feed over the Cargo
// registry protocol: a little-endian length-prefixed JSON manifest followed by
// a length-prefixed .crate archive.
func feedCargoYankPublish(ctx context.Context, feedID, projectID, name, version string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the API client: %w", err)
	}
	impl, ok := clients.CargoClient.(*cargo.ClientImpl)
	if !ok {
		return fmt.Errorf("unexpected Cargo client %T", clients.CargoClient)
	}
	target, err := impl.RegistryURL(ctx, cargo.PackageRef{Project: projectID, FeedID: feedID, Name: name}, "api/v1/crates/new")
	if err != nil {
		return err
	}
	crate, err := feedCargoYankCrate(name, version)
	if err != nil {
		return err
	}
	meta, err := json.Marshal(map[string]any{
		"name": name, "vers": version, "deps": []any{}, "features": map[string]any{}, "authors": []string{},
		"description": "betterado acceptance test crate", "license": "MIT", "keywords": []string{}, "categories": []string{},
		"badges": map[string]any{},
	})
	if err != nil {
		return err
	}
	var body bytes.Buffer
	for _, part := range [][]byte{meta, crate} {
		if err := binary.Write(&body, binary.LittleEndian, uint32(len(part))); err != nil {
			return err
		}
		body.Write(part)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, &body)
	if err != nil {
		return err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	reply, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return fmt.Errorf("reading the publish reply: %w", readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("publishing crate %s %s: HTTP %d: %s", name, version, resp.StatusCode, strings.TrimSpace(string(reply)))
	}
	return nil
}

// feedCargoYankLive reads the yank flag from the sparse index until it matches want.
func feedCargoYankLive(feedID, projectID, name, version string, want bool) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the API client: %w", err)
	}
	ref := cargo.VersionRef{PackageRef: cargo.PackageRef{Project: projectID, FeedID: feedID, Name: name}, Version: version}
	return testutils.EventuallyGone(func() error {
		yanked, found, gerr := clients.CargoClient.IsYanked(context.Background(), ref)
		if gerr != nil {
			return fmt.Errorf("reading the index: %w", gerr)
		}
		if !found {
			return fmt.Errorf("version %s of crate %s is not in the index", version, name)
		}
		if yanked != want {
			return fmt.Errorf("the index reports yanked=%t for %s %s, want %t", yanked, name, version, want)
		}
		return nil
	})
}

// feedCargoYankDestroyed asserts, once the whole configuration is destroyed, that the feed is gone.
// What destroying the resource did to the version is checked while the feed still exists: the step
// that removes the resource reads the flag back and compares it with the one the version had before
// Terraform managed it (feedCargoYankPrior).
func feedCargoYankDestroyed(s *terraform.State) error {
	return testutils.EventuallyGone(func() error { return checkFeedFrameworkDestroyed(s) })
}

// feedCargoYankPrior yanks the published version through the API, so that the resource adopts a
// version that is not in the state of a freshly published one, and waits until the index shows it.
func feedCargoYankPrior(feedID, projectID, name, version string) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("building the API client: %w", err)
	}
	ref := cargo.VersionRef{PackageRef: cargo.PackageRef{Project: projectID, FeedID: feedID, Name: name}, Version: version}
	if err := clients.CargoClient.Yank(context.Background(), ref); err != nil {
		return fmt.Errorf("yanking %s %s before the resource adopts it: %w", name, version, err)
	}
	return feedCargoYankLive(feedID, projectID, name, version, true)
}

func feedCargoYankConfig(feedName, name, version string, yanked *bool) string {
	cfg := fmt.Sprintf(`
data "betterado_project" "test" {
  name = %[2]q
}

resource "betterado_feed" "test" {
  name       = %[1]q
  project_id = data.betterado_project.test.id
}
`, feedName, SharedFixtureProjectName)
	if name == "" {
		return cfg
	}
	attr := ""
	if yanked != nil {
		attr = fmt.Sprintf("yanked          = %t", *yanked)
	}
	return cfg + fmt.Sprintf(`
resource "betterado_feed_cargo_package_version_yank" "test" {
  feed_id         = betterado_feed.test.id
  project_id      = data.betterado_project.test.id
  package_name    = %[1]q
  package_version = %[2]q
  %[3]s
}
`, name, version, attr)
}

// TestAccFeedCargoPackageVersionYankResource_basic publishes a crate to a feed
// the test creates, yanks the version through the resource, flips it back and
// forth through the yanked attribute, imports it, and checks the version is
// back in the state it had before the resource adopted it (the test yanks it
// first) once the resource is gone. Every state is read from the feed's
// sparse index, not from Terraform.
func TestAccFeedCargoPackageVersionYankResource_basic(t *testing.T) {
	feedName := testutils.GenerateResourceName()
	name := "crate" + strings.ReplaceAll(strings.TrimPrefix(testutils.GenerateResourceName(), "test-acc-"), "-", "")
	const version = "1.0.0"
	tf := "betterado_feed_cargo_package_version_yank.test"
	yes, no := true, false

	liveCheck := func(want bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			fs, ok := s.RootModule().Resources["betterado_feed.test"]
			if !ok {
				return fmt.Errorf("the feed is not in state")
			}
			return feedCargoYankLive(fs.Primary.ID, fs.Primary.Attributes["project_id"], name, version, want)
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             feedCargoYankDestroyed,
		Steps: []resource.TestStep{
			// The feed alone; the crate is published to it once it exists.
			{
				Config: feedCargoYankConfig(feedName, "", "", nil),
				Check: func(s *terraform.State) error {
					fs := s.RootModule().Resources["betterado_feed.test"]
					if err := feedCargoYankPublish(context.Background(), fs.Primary.ID, fs.Primary.Attributes["project_id"], name, version); err != nil {
						return err
					}
					if err := feedCargoYankLive(fs.Primary.ID, fs.Primary.Attributes["project_id"], name, version, false); err != nil {
						return err
					}
					// The version is yanked before Terraform manages it.
					return feedCargoYankPrior(fs.Primary.ID, fs.Primary.Attributes["project_id"], name, version)
				},
			},
			{
				Config: feedCargoYankConfig(feedName, name, version, nil),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(tf, "feed_id", "betterado_feed.test", "id"),
					resource.TestCheckResourceAttr(tf, "package_name", name),
					resource.TestCheckResourceAttr(tf, "package_version", version),
					resource.TestCheckResourceAttr(tf, "yanked", "true"),
					resource.TestCheckResourceAttrSet(tf, "id"),
					liveCheck(true),
				),
			},
			{Config: feedCargoYankConfig(feedName, name, version, nil), PlanOnly: true, ExpectNonEmptyPlan: false},
			{ResourceName: tf, ImportState: true, ImportStateVerify: true},
			{
				Config: feedCargoYankConfig(feedName, name, version, &no),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "yanked", "false"),
					liveCheck(false),
				),
			},
			{Config: feedCargoYankConfig(feedName, name, version, &no), PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: feedCargoYankConfig(feedName, name, version, &yes),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "yanked", "true"),
					liveCheck(true),
				),
			},
			{
				Config: feedCargoYankConfig(feedName, name, version, &no),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(tf, "yanked", "false"),
					liveCheck(false),
				),
			},
			// The resource leaves the configuration: destroy puts back the yank state the version
			// had when the resource adopted it (yanked), not the state the resource last set.
			{Config: feedCargoYankConfig(feedName, "", "", nil), Check: liveCheck(true)},
		},
	})
}
