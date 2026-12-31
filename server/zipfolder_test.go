package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Folder zip: nested files, Arabic names, an empty sub-folder and a
// symlink (must be skipped + reported, never followed). The zip
// content is read back and compared byte for byte.
func TestZipFolder(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "مجلد الاختبار")
	files := map[string]string{
		"ملف عربي.txt":        "محتوى عربي",
		"sub/inner.txt":       "inner",
		"sub/deep/بيانات.bin": strings.Repeat("x", 100000),
		"sub/empty-note.txt":  "",
	}
	for rel, content := range files {
		p := filepath.Join(src, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(src, "فارغ"), 0755); err != nil {
		t.Fatal(err)
	}
	// A symlink pointing outside the folder must not be followed.
	outside := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(src, "link.txt"))

	outDir := filepath.Join(root, "Downloads", "Ym_Bridge", "outgoing")
	var lastDone, lastTotal int64
	zipPath, skipped, err := zipFolder(src, outDir, func(done, total int64, name string) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("zipFolder: %v", err)
	}
	if filepath.Base(zipPath) != "مجلد الاختبار.zip" {
		t.Fatalf("zip name = %q, want folder name + .zip", filepath.Base(zipPath))
	}
	if lastTotal == 0 || lastDone != lastTotal {
		t.Fatalf("progress ended at %d/%d", lastDone, lastTotal)
	}
	foundLink := false
	for _, s := range skipped {
		if strings.Contains(s, "link.txt") {
			foundLink = true
		}
	}
	if !foundLink {
		t.Fatalf("symlink not reported as skipped: %v", skipped)
	}

	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	defer r.Close()
	got := map[string]string{}
	dirs := map[string]bool{}
	for _, f := range r.File {
		if strings.HasSuffix(f.Name, "/") {
			dirs[f.Name] = true
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		got[f.Name] = string(data)
	}
	base := "مجلد الاختبار/"
	for rel, content := range files {
		if got[base+rel] != content {
			t.Errorf("zip entry %q = %q..., want %q...", base+rel,
				got[base+rel][:min(20, len(got[base+rel]))], content[:min(20, len(content))])
		}
	}
	if _, ok := got[base+"link.txt"]; ok {
		t.Error("symlink target was zipped; symlinks must be skipped")
	}
	if !dirs[base+"فارغ/"] {
		t.Errorf("empty sub-folder not preserved; dirs=%v", dirs)
	}

	// Second zip of the same folder must not overwrite the first.
	zipPath2, _, err := zipFolder(src, outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if zipPath2 == zipPath || !strings.HasSuffix(zipPath2, "(1).zip") {
		t.Fatalf("second zip = %q, want uniquified name", zipPath2)
	}
}

// Empty folder still produces a valid zip with just its own entry.
func TestZipEmptyFolder(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "empty")
	if err := os.MkdirAll(src, 0755); err != nil {
		t.Fatal(err)
	}
	zipPath, skipped, err := zipFolder(src, filepath.Join(root, "out"), nil)
	if err != nil {
		t.Fatalf("zipFolder empty: %v", err)
	}
	if len(skipped) != 0 {
		t.Fatalf("skipped = %v, want none", skipped)
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if len(r.File) != 1 || r.File[0].Name != "empty/" {
		t.Fatalf("entries = %+v, want just empty/", r.File)
	}
}

// Zipping a parent of the outgoing folder must not include the
// outgoing folder (or the zip being written) in itself.
func TestZipFolderExcludesOutgoing(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "save")
	outDir := filepath.Join(src, "outgoing")
	if err := os.MkdirAll(outDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "old.zip"), []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	zipPath, _, err := zipFolder(src, outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, f := range r.File {
		if strings.Contains(f.Name, "outgoing") {
			t.Fatalf("zip contains its own outgoing folder: %s", f.Name)
		}
	}
}
