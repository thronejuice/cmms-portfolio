// Package storage keeps uploaded files. The database holds their names, owners and access rules.
package storage

import (
	"crypto/rand"
	"io"
	"os"
	"path/filepath"
)

// Store can be replaced by an S3-compatible service without touching the callers.
type Store interface {
	// Put saves the data and returns the key to find it again.
	Put(data []byte) (key string, err error)
	Open(key string) (io.ReadCloser, error)
	Delete(key string) error
}

// Disk keeps files in one directory on the server. Back it up together with the database.
type Disk struct{ root *os.Root }

// NewDisk fails when the directory cannot be written, so a bad setup shows at boot and not at the first upload.
func NewDisk(dir string) (*Disk, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	d := &Disk{root}
	key, err := d.Put([]byte("write test"))
	if err != nil {
		return nil, err
	}
	return d, d.Delete(key)
}

func (d *Disk) Put(data []byte) (string, error) {
	key := rand.Text()
	// Spread over subdirectories, and rename at the end so that a half-written file is never served.
	if err := d.root.Mkdir(key[:2], 0o750); err != nil && !os.IsExist(err) {
		return "", err
	}
	tmp := key + ".tmp"
	f, err := d.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = d.root.Rename(tmp, path(key))
	}
	if err != nil {
		_ = d.root.Remove(tmp)
		return "", err
	}
	return key, nil
}

func (d *Disk) Open(key string) (io.ReadCloser, error) { return d.root.Open(path(key)) }

func (d *Disk) Delete(key string) error { return d.root.Remove(path(key)) }

func path(key string) string {
	if len(key) < 3 {
		return "invalid"
	}
	return filepath.Join(key[:2], key)
}
