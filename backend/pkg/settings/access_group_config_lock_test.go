package settings

import "testing"

func TestAccessGroupBindingLocked(t *testing.T) {
	prevSources := Config.Server.Sources
	prevLocks := Env.ConfigAccessGroupLocks
	t.Cleanup(func() {
		Config.Server.Sources = prevSources
		Env.ConfigAccessGroupLocks = prevLocks
	})

	Config.Server.Sources = []*Source{
		{
			Path: "/data",
			Name: "Files",
			Config: SourceConfig{
				AccessGroups: map[string]AccessGroupActions{
					"Administrators": {Read: true},
				},
			},
		},
	}
	RecordConfigAccessGroupLocks()

	if !AccessGroupBindingLocked("Files", "Administrators") {
		t.Fatal("expected Files+Administrators locked")
	}
	if !AccessGroupBindingLocked("/data", "administrators") {
		t.Fatal("expected path and case-insensitive group lock")
	}
	if AccessGroupBindingLocked("Files", "staff") {
		t.Fatal("unlisted group must not be locked")
	}

	Config.Server.Sources[0].Config.AccessGroups = nil
	RecordConfigAccessGroupLocks()
	if AccessGroupBindingLocked("Files", "Administrators") {
		t.Fatal("lock should lift after removing YAML accessGroups")
	}
}
