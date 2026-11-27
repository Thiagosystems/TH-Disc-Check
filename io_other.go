//go:build !windows

// Implementação para desenvolvimento/testes fora do Windows.
// As "unidades" são pastas definidas em THDC_DIRS (separadas por vírgula).
package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

type osFile struct{ f *os.File }

func (o *osFile) Write(p []byte) error { _, err := o.f.Write(p); return err }
func (o *osFile) Read(p []byte) (int, error) {
	n, err := o.f.Read(p)
	if errors.Is(err, io.EOF) {
		return n, nil
	}
	return n, err
}
func (o *osFile) SeekTo(off int64) error { _, err := o.f.Seek(off, 0); return err }
func (o *osFile) Close() error         { o.f.Sync(); return o.f.Close() }

func createTestFile(path string) (testWriter, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &osFile{f}, nil
}

func openTestFile(path string) (testReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	return &osFile{f}, nil
}

func isDiskFull(err error) bool { return errors.Is(err, syscall.ENOSPC) }

func diskFree(root string) (free, total uint64, err error) {
	var st syscall.Statfs_t
	if err = syscall.Statfs(root, &st); err != nil {
		return
	}
	free, total = st.Bavail*uint64(st.Bsize), st.Blocks*uint64(st.Bsize)
	if v, e := strconv.ParseUint(os.Getenv("THDC_FREE"), 10, 64); e == nil {
		free = v // permite simular uma unidade pequena nos testes
		total = v + 100<<20
	}
	return
}

func listDrives() []DriveInfo {
	var out []DriveInfo
	for _, p := range strings.Split(os.Getenv("THDC_DIRS"), ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		free, total, err := diskFree(p)
		if err != nil {
			continue
		}
		out = append(out, DriveInfo{
			Root: p + "/", Letter: p, Label: filepath.Base(p), FS: "dev", Type: "Pasta (teste)", Bus: "DEV",
			Model: "Unidade simulada", Total: total, Free: free,
			HasTestFiles: len(listTestFiles(filepath.Join(p, testDirName))) > 0,
		})
	}
	return out
}

func launchUI(url string) (func(), bool) {
	println("Abra no navegador:", url)
	return nil, false
}
