package storage

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestDisk(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "secret"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := NewDisk(filepath.Join(dir, "files"))
	if err != nil {
		t.Fatal(err)
	}
	key, err := d.Put([]byte("รูป"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := d.Open(key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f)
	f.Close()
	if string(got) != "รูป" {
		t.Errorf("read %q", got)
	}
	if err := d.Delete(key); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{key, "", "../secret", "..//../secret"} {
		if _, err := d.Open(bad); err == nil {
			t.Errorf("opened %q", bad)
		}
	}
	if _, err := NewDisk("/proc/nowhere"); err == nil {
		t.Error("an unusable directory was accepted")
	}
}
