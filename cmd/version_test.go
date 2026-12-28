package cmd

import "testing"

func TestVersionMetadata(t *testing.T) {
	oldVersion, oldBuild, oldOverride := sourceVersion, sourceBuild, buildVersion
	t.Cleanup(func() { sourceVersion, sourceBuild, buildVersion = oldVersion, oldBuild, oldOverride })
	buildVersion = ""
	if err := SetVersionMetadata("26.12.1 1234\n"); err != nil {
		t.Fatal(err)
	}
	if appVersion() != "26.12.1" || appVersionDisplay() != "26.12.1 (build 1234)" {
		t.Fatalf("version = %q, display = %q", appVersion(), appVersionDisplay())
	}
	for _, invalid := range []string{
		"", "26.12.1", "26.00.1 1", "26.13.1 1", "26.1.1 1",
		"26.12.0 1", "26.12.1 -1", "26.12.1 01", "26.12.1 2147483648", "26.12.1 1 extra",
	} {
		if err := SetVersionMetadata(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
		if appVersionDisplay() != "26.12.1 (build 1234)" {
			t.Fatal("invalid metadata changed the current version")
		}
	}
}
