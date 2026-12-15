package projectroot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFind(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	below := filepath.Join(root, "a", "b")
	err = os.MkdirAll(below, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	err = os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(below)
	dir, err := Find()
	if err != nil || dir != root {
		t.Errorf("Find = %q, %v, want %q", dir, err, root)
	}

	Set("/elsewhere")
	t.Cleanup(func() { Set("") })
	dir, err = Find()
	if err != nil || dir != "/elsewhere" {
		t.Errorf("after Set: %q, %v", dir, err)
	}
	dir, err = Nearest()
	if err != nil || dir != root {
		t.Errorf("Nearest after Set = %q, %v, want %q", dir, err, root)
	}
}
