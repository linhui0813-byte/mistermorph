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
	const name = "achievements"
	t.Run("unknown stamp", func(t *testing.T) {
		s := NewStore(t.TempDir())
		writeFile(t, filepath.Join(s.builtinDir(), "achievements.sum"), "unknown")
		records, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, record := range records {
			if record.Name == name {
				t.Fatalf("unexpected plugin for an unknown stamp: %+v", record)
			}
		}
	})
	for _, mode := range []string{"implicit", "enabled", "disabled", "external"} {
		for _, stamp := range []string{previousAchievements, achievementsBeforeSchema} {
			t.Run(mode+"/"+stamp[:8], func(t *testing.T) {
				s := NewStore(t.TempDir())
				dir := s.DataDir(name)
				data := filepath.Join(dir, "progress")
				writeFile(t, filepath.Join(s.builtinDir(), "achievements.sum"), stamp)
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
						p, err := s.Load(r[0])
						if err != nil {
							t.Fatal(err)
						}
						if p.Canvas == nil || p.Canvas.Title != "Achievements" || len(p.Skipped) != 0 || len(p.Skills) != 1 ||
							len(p.Hooks[EventUserPromptSubmit]) == 0 || len(p.Hooks[EventPostToolUse]) == 0 {
							t.Fatalf("incomplete upgrade: canvas = %+v, skipped = %v, skills = %d, hooks = %d", p.Canvas, p.Skipped, len(p.Skills), len(p.Hooks))
						}
					}
				}
				if b, err := os.ReadFile(data); err != nil || string(b) != "kept" {
					t.Fatal("lost progress")
				}
			})
		}
	}
}
