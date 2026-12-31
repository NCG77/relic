package starter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/NCG77/relic/engine/internal/skill"
)

func TestCopyTo_ProducesValidBrain(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "my-brain")
	created, err := CopyTo(dest)
	if err != nil {
		t.Fatalf("CopyTo() error: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected embedded files to be created")
	}

	brain, valErrs, err := skill.ValidateBrainDir(dest)
	if err != nil || len(valErrs) > 0 {
		t.Fatalf("embedded starter-brain failed validation: err=%v valErrs=%v", err, valErrs)
	}
	if _, strictErrs, strictErr := skill.ValidateBrainDirStrict(dest, skill.DefaultStrictOptions()); strictErr != nil || len(strictErrs) > 0 {
		t.Fatalf("embedded starter-brain failed strict validation: err=%v valErrs=%v", strictErr, strictErrs)
	}
	if len(brain.Skills) != 3 {
		t.Fatalf("expected 3 skills, got %d", len(brain.Skills))
	}

	// Second call must not overwrite existing files.
	createdAgain, err := CopyTo(dest)
	if err != nil {
		t.Fatalf("second CopyTo() error: %v", err)
	}
	if len(createdAgain) != 0 {
		t.Fatalf("expected no files overwritten on second CopyTo, got %v", createdAgain)
	}
}

func TestEmbeddedMatchesRootStarterBrain(t *testing.T) {
	rootStarter := filepath.Clean(filepath.Join("..", "..", "..", "starter-brain"))
	if _, err := os.Stat(rootStarter); os.IsNotExist(err) {
		t.Skip("root starter-brain not present")
	}

	dest := t.TempDir()
	created, err := CopyTo(dest)
	if err != nil {
		t.Fatalf("CopyTo() error: %v", err)
	}

	for _, rel := range created {
		want, err := os.ReadFile(filepath.Join(rootStarter, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read root starter-brain/%s: %v", rel, err)
		}
		got, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("read embedded/%s: %v", rel, err)
		}
		if string(got) != string(want) {
			t.Errorf("embedded %s drifted from starter-brain/%s", rel, rel)
		}
	}
}
