package daemonruntime

import "testing"

func TestReleaseBuildVersion(t *testing.T) {
	original := releaseVersion
	defer func() { releaseVersion = original }()
	releaseVersion = ""
	fallback := buildVersion()
	if fallback == "" {
		t.Fatal("missing fallback")
	}
	releaseVersion = " 1.2.3+fork.12345678.hui "
	if got := buildVersion(); got != "1.2.3+fork.12345678.hui" {
		t.Fatalf("wrong version: %q", got)
	}
	releaseVersion = " "
	if buildVersion() != fallback {
		t.Fatal("unexpected fallback")
	}
}
