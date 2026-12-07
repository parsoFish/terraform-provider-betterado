//go:build all || taskagent_org_extras

package taskagent

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// taskDefinitionTestZip writes a zip with the given entries and returns its path.
func taskDefinitionTestZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	p := filepath.Join(t.TempDir(), "task.zip")
	require.NoError(t, os.WriteFile(p, buf.Bytes(), 0o600))
	return p
}

func taskDefinitionTestManifest(version string) string {
	return `{"id":"` + taskDefinitionTestID.String() + `","name":"Greeter","version":` + version +
		`,"execution":{"Node16":{"target":"index.js"}}}`
}

func TestUnitReadTaskDefinitionPackage(t *testing.T) {
	cases := map[string]struct {
		entries map[string]string
		want    string
		wantErr string
	}{
		"numbers": {
			entries: map[string]string{"task.json": taskDefinitionTestManifest(`{"Major":1,"Minor":2,"Patch":3}`), "index.js": "x"},
			want:    "1.2.3",
		},
		"strings and lower case keys": {
			entries: map[string]string{"task.json": taskDefinitionTestManifest(`{"major":"2","minor":"0","patch":"11"}`)},
			want:    "2.0.11",
		},
		"manifest name is matched without case": {
			entries: map[string]string{"Task.JSON": taskDefinitionTestManifest(`{"Major":0,"Minor":0,"Patch":1}`)},
			want:    "0.0.1",
		},
		"byte order mark": {
			entries: map[string]string{"task.json": "\xef\xbb\xbf" + taskDefinitionTestManifest(`{"Major":1,"Minor":0,"Patch":0}`)},
			want:    "1.0.0",
		},
		"no manifest": {
			entries: map[string]string{"index.js": "x"},
			wantErr: "no task.json at the root",
		},
		"manifest only in a folder": {
			entries: map[string]string{"greeter/task.json": taskDefinitionTestManifest(`{"Major":1,"Minor":0,"Patch":0}`)},
			wantErr: "no task.json at the root",
		},
		"not json": {
			entries: map[string]string{"task.json": "{"},
			wantErr: "not valid JSON",
		},
		"bad id": {
			entries: map[string]string{"task.json": `{"id":"nope","name":"x","version":{"Major":1,"Minor":0,"Patch":0}}`},
			wantErr: "no valid id",
		},
		"no name": {
			entries: map[string]string{"task.json": `{"id":"` + taskDefinitionTestID.String() + `","version":{"Major":1,"Minor":0,"Patch":0}}`},
			wantErr: "no name",
		},
		"incomplete version": {
			entries: map[string]string{"task.json": taskDefinitionTestManifest(`{"Major":1}`)},
			wantErr: "must declare version",
		},
		"negative version": {
			entries: map[string]string{"task.json": taskDefinitionTestManifest(`{"Major":-1,"Minor":0,"Patch":0}`)},
			wantErr: "non-negative",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			pkg, err := readTaskDefinitionPackage(taskDefinitionTestZip(t, tc.entries))
			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, pkg.Version)
			assert.Equal(t, taskDefinitionTestID, pkg.TaskID)
			assert.Equal(t, "Greeter", pkg.Name)
			assert.Len(t, pkg.SHA256, 64)
			assert.NotEmpty(t, pkg.Content)
		})
	}
}

func TestUnitReadTaskDefinitionPackage_NotAZip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "task.zip")
	require.NoError(t, os.WriteFile(p, []byte("plain text"), 0o600))
	_, err := readTaskDefinitionPackage(p)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not a zip file")
}

func TestUnitReadTaskDefinitionPackage_MissingAndDirectory(t *testing.T) {
	_, err := readTaskDefinitionPackage(filepath.Join(t.TempDir(), "absent.zip"))
	require.ErrorIs(t, err, os.ErrNotExist)

	_, err = readTaskDefinitionPackage(t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is a directory")
}

func TestUnitTaskDefinitionPackageHash_ChangesWithContent(t *testing.T) {
	a := taskDefinitionTestZip(t, map[string]string{"task.json": taskDefinitionTestManifest(`{"Major":1,"Minor":0,"Patch":0}`)})
	b := taskDefinitionTestZip(t, map[string]string{"task.json": taskDefinitionTestManifest(`{"Major":1,"Minor":0,"Patch":0}`), "extra.js": "x"})
	ha, err := taskDefinitionPackageHash(a)
	require.NoError(t, err)
	hb, err := taskDefinitionPackageHash(b)
	require.NoError(t, err)
	assert.NotEqual(t, ha, hb)
	again, err := taskDefinitionPackageHash(a)
	require.NoError(t, err)
	assert.Equal(t, ha, again)
}
