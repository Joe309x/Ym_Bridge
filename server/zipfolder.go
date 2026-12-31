package main

// Sending a whole folder: it is zipped (streaming, never loaded into
// memory) into <saveDir>/outgoing/<folder>.zip and then attached as
// an ordinary file note, so the phone downloads it with the normal
// resumable transfer. The folder name is the top entry inside the
// zip; empty sub-folders are preserved; Arabic names are written as
// UTF-8 (archive/zip sets the UTF-8 flag for non-ASCII names).
//
// Safety: symlinks are never followed (skipped and reported, so a
// link cannot smuggle files from outside the folder), unreadable /
// locked files are skipped and reported instead of aborting the
// whole zip, and the outgoing folder itself is excluded when the
// user zips a parent of it (no zip-inside-itself recursion).

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// zipProgress reports source bytes consumed so far; total is the sum
// of regular-file sizes found in the pre-scan (0 for an empty folder).
type zipProgress func(done, total int64, name string)

// outgoingDir is where zipped folders land: under the save folder.
func outgoingDir(saveDir string) string { return filepath.Join(saveDir, "outgoing") }

// isWithin reports whether path is dir itself or inside it.
func isWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	if err != nil {
		return false
	}
	return rel == "." || !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".."
}

// zipFolder streams srcDir into a new zip in outDir named after the
// folder ("name.zip", "name (1).zip", ... when taken — never
// overwriting). It returns the zip path and the list of skipped
// entries (symlinks, unreadable files) with reasons, in walk order.
// A hard failure (source missing, cannot create/write the zip)
// removes the partial zip and returns err.
func zipFolder(srcDir, outDir string, progress zipProgress) (string, []string, error) {
	srcAbs, err := filepath.Abs(srcDir)
	if err != nil {
		srcAbs = srcDir
	}
	info, err := os.Stat(srcAbs)
	if err != nil {
		return "", nil, err
	}
	if !info.IsDir() {
		return "", nil, fmt.Errorf("%s: not a folder", filepath.Base(srcAbs))
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return "", nil, err
	}
	outAbs, err := filepath.Abs(outDir)
	if err != nil {
		outAbs = outDir
	}

	base := filepath.Base(srcAbs)
	if base == string(filepath.Separator) || base == "." || base == "" {
		base = "folder" // zipping a drive root: name it something sane
	}

	// Pre-scan: total bytes for progress, and collect nothing else.
	// Errors here are not fatal; the real walk reports them.
	var total int64
	_ = filepath.WalkDir(srcAbs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() && path != srcAbs && isWithin(path, outAbs) {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		return nil
	})

	// Create the zip file exclusively, uniquifying the name.
	zipName := safeName(base) + ".zip"
	var out *os.File
	var zipPath string
	for i := 0; ; i++ {
		name := zipName
		if i > 0 {
			name = fmt.Sprintf("%s (%d).zip", strings.TrimSuffix(zipName, ".zip"), i)
		}
		zipPath = filepath.Join(outAbs, name)
		out, err = os.OpenFile(zipPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err == nil {
			break
		}
		if !os.IsExist(err) {
			return "", nil, err
		}
	}

	zw := zip.NewWriter(out)
	var skipped []string
	var done int64
	buf := make([]byte, 256*1024)

	fail := func(err error) (string, []string, error) {
		_ = zw.Close()
		_ = out.Close()
		_ = os.Remove(zipPath) // never leave a partial zip behind
		return "", skipped, err
	}

	walkErr := filepath.WalkDir(srcAbs, func(path string, d fs.DirEntry, err error) error {
		rel, rerr := filepath.Rel(srcAbs, path)
		if rerr != nil {
			rel = d.Name()
		}
		entry := base
		if rel != "." {
			entry = base + "/" + filepath.ToSlash(rel)
		}
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("%s (%v)", entry, err))
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		// Never include the outgoing folder (or the zip itself).
		if path == zipPath {
			return nil
		}
		if d.IsDir() && path != srcAbs && isWithin(path, outAbs) {
			return filepath.SkipDir
		}
		if d.Type()&fs.ModeSymlink != 0 {
			skipped = append(skipped, entry+" (symlink)")
			return nil // WalkDir does not follow dir symlinks anyway
		}
		if d.IsDir() {
			hdr := &zip.FileHeader{Name: entry + "/", Method: zip.Store}
			if fi, ferr := d.Info(); ferr == nil {
				hdr.Modified = fi.ModTime()
				hdr.SetMode(fi.Mode())
			}
			if _, werr := zw.CreateHeader(hdr); werr != nil {
				return werr
			}
			return nil
		}
		if !d.Type().IsRegular() {
			skipped = append(skipped, entry+" (not a regular file)")
			return nil
		}
		fi, ferr := d.Info()
		if ferr != nil {
			skipped = append(skipped, fmt.Sprintf("%s (%v)", entry, ferr))
			return nil
		}
		in, oerr := os.Open(path)
		if oerr != nil {
			// Locked / no permission: skip it, keep zipping the rest.
			skipped = append(skipped, fmt.Sprintf("%s (%v)", entry, oerr))
			done += fi.Size()
			if progress != nil {
				progress(done, total, entry)
			}
			return nil
		}
		hdr := &zip.FileHeader{Name: entry, Method: zip.Deflate, Modified: fi.ModTime()}
		hdr.SetMode(fi.Mode())
		w, werr := zw.CreateHeader(hdr)
		if werr != nil {
			_ = in.Close()
			return werr
		}
		// Stream in chunks so progress moves on huge files too.
		for {
			n, rerr := in.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					_ = in.Close()
					return werr
				}
				done += int64(n)
				if progress != nil {
					progress(done, total, entry)
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				// Read error mid-file (e.g. file locked/grew): the
				// partial entry stays; report it and move on. The
				// zip itself remains valid.
				skipped = append(skipped, fmt.Sprintf("%s (read error: %v)", entry, rerr))
				break
			}
		}
		_ = in.Close()
		return nil
	})
	if walkErr != nil {
		return fail(walkErr)
	}
	if err := zw.Close(); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(zipPath)
		return "", skipped, err
	}
	if progress != nil {
		progress(total, total, zipName)
	}
	return zipPath, skipped, nil
}
