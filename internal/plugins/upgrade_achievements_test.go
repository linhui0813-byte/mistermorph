package plugins

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreviousAchievementsInstall(t *testing.T) {
	old := builtinsInTests
	builtinsInTests = true
	defer func() { builtinsInTests = old }()
	if !hasBash() {
		t.Skip("requires bash")
	}
	for _, mode := range []string{"implicit", "enabled", "disabled", "external"} {
		t.Run(mode, func(t *testing.T) {
			s := NewStore(t.TempDir())
			name := "achievements"
			dir := s.DataDir(name)
			data := filepath.Join(dir, "progress")
			writeFile(t, filepath.Join(s.builtinDir(), "achievements.sum"), previousAchievements)
			writeFile(t, data, "kept")
			if mode != "implicit" {
				if err := s.save([]Record{{Name: name, Builtin: mode != "external", Enabled: mode != "disabled"}}); err != nil {
					t.Fatal(err)
				}
			}
			for i := 0; i < 2; i++ {
				r, err := s.List()
				if err != nil {
					t.Fatal(err)
				}
				// Upgrades may also bring unrelated built-in channel plugins.
				var matching []Record
				for _, record := range r {
					if record.Name == name {
						matching = append(matching, record)
					}
				}
				r = matching
				if len(r) != 1 || r[0].Enabled != (mode != "disabled") || r[0].Builtin != (mode != "external") {
					t.Fatalf("%+v %v", r, err)
				}
				if r[0].Builtin && r[0].Enabled {
					if _, err := s.Load(r[0]); err != nil {
						t.Fatal(err)
					}
				}
			}
			if b, err := os.ReadFile(data); err != nil || string(b) != "kept" {
				t.Fatal("lost progress")
			}
		})
	}
}
