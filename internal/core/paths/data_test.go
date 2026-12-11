package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocation(t *testing.T) {
	base := t.TempDir()
	l, err := Resolve(base, "dev")
	if err != nil {
		t.Fatal(err)
	}
	custom := l.CustomRoot(t.TempDir())
	if err = l.PrepareTarget(custom); err != nil {
		t.Fatal(err)
	}
	if _, err = l.Activate(custom); err != nil {
		t.Fatal(err)
	}
	next, err := Resolve(base, "dev")
	if err != nil || next.Root != custom {
		t.Fatal(next, err)
	}
	prod, err := Resolve(base, "prod")
	if err != nil || prod.Root == custom || prod.PrepareTarget(custom) == nil {
		t.Fatal(prod, err)
	}
	if err = os.Remove(filepath.Join(custom, identityFile)); err != nil {
		t.Fatal(err)
	}
	next, err = Resolve(base, "dev")
	if err != nil || next.Root != l.Anchor {
		t.Fatal(next, err)
	}
}
