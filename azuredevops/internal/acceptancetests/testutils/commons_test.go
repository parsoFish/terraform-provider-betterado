package testutils

import (
	"regexp"
	"testing"
)

func TestGenerateResourceName_untagged(t *testing.T) {
	t.Setenv(RunTagEnvVar, "")
	name := GenerateResourceName()
	if !regexp.MustCompile(`^test-acc-[a-z0-9]{10}$`).MatchString(name) {
		t.Fatalf("untagged name %q does not match test-acc-<10 alphanumerics>", name)
	}
}

func TestGenerateResourceName_tagged(t *testing.T) {
	t.Setenv(RunTagEnvVar, "p042")
	name := GenerateResourceName()
	if !regexp.MustCompile(`^test-acc-p042-[a-z0-9]{10}$`).MatchString(name) {
		t.Fatalf("tagged name %q does not match test-acc-p042-<10 alphanumerics>", name)
	}
}

func TestGenerateResourceName_invalidTagIsRefused(t *testing.T) {
	for _, tag := range []string{"UPPER", "has-dash", "toolongtag", "sp ace", "a/b"} {
		t.Run(tag, func(t *testing.T) {
			t.Setenv(RunTagEnvVar, tag)
			defer func() {
				if recover() == nil {
					t.Fatalf("run tag %q must be refused, not silently dropped or used", tag)
				}
			}()
			_ = GenerateResourceName()
		})
	}
}
