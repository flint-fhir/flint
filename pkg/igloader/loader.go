// Package igloader loads HL7 FHIR R4 Implementation Guide (IG) NPM packages
// from compressed .tgz / .tar.gz archives and unpacked directories.
//
// It implements the HL7 FHIR NPM Package Specification in pure Go with strict
// archive security bounds (path-traversal rejection, symlink/device rejection,
// entry count caps, and decompression bomb byte limits) and deterministic
// topological dependency ordering across multi-package installations.
package igloader

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// LoadTGZBytes parses and validates an HL7 FHIR NPM .tgz archive from an in-memory byte slice.
func LoadTGZBytes(raw []byte, opts Options) (*Package, error) {
	if len(raw) == 0 {
		return nil, ErrEmptyArchive
	}
	limits := normalizeLimits(opts.Limits)
	if int64(len(raw)) > limits.MaxArchiveBytes {
		return nil, fmt.Errorf("%w: got %d bytes, limit %d", ErrArchiveTooLarge, len(raw), limits.MaxArchiveBytes)
	}
	return LoadTGZReader(bytes.NewReader(raw), opts)
}

// LoadTGZFile reads, parses, and validates an HL7 FHIR NPM .tgz / .tar.gz file on disk.
func LoadTGZFile(filePath string, opts Options) (*Package, error) {
	limits := normalizeLimits(opts.Limits)
	info, err := os.Stat(filePath)
	if err != nil {
		return nil, fmt.Errorf("igloader: stat %q: %w", filePath, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("igloader: expected .tgz file at %q, got directory", filePath)
	}
	if info.Size() == 0 {
		return nil, ErrEmptyArchive
	}
	if info.Size() > limits.MaxArchiveBytes {
		return nil, fmt.Errorf("%w: %q is %d bytes, limit %d", ErrArchiveTooLarge, filePath, info.Size(), limits.MaxArchiveBytes)
	}
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("igloader: open %q: %w", filePath, err)
	}
	defer func() { _ = f.Close() }()

	pkg, err := LoadTGZReader(f, opts)
	if err != nil {
		return nil, err
	}
	pkg.Source = filePath
	return pkg, nil
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// LoadTGZReader streams, unpacks, and validates an HL7 FHIR NPM .tgz archive from r.
func LoadTGZReader(r io.Reader, opts Options) (*Package, error) {
	if r == nil {
		return nil, ErrEmptyArchive
	}
	limits := normalizeLimits(opts.Limits)

	cr := &countingReader{r: io.LimitReader(r, limits.MaxArchiveBytes+1)}
	gz, err := gzip.NewReader(cr)
	if err != nil {
		if cr.n == 0 && errors.Is(err, io.EOF) {
			return nil, ErrEmptyArchive
		}
		if cr.n > limits.MaxArchiveBytes {
			return nil, fmt.Errorf("%w: limit %d bytes", ErrArchiveTooLarge, limits.MaxArchiveBytes)
		}
		return nil, fmt.Errorf("igloader: open gzip stream: %w", err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	var files []rawFileEntry
	var totalDecompressed int64
	entryCount := 0

	for {
		hdr, err := tr.Next()
		if cr.n > limits.MaxArchiveBytes {
			return nil, fmt.Errorf("%w: limit %d bytes", ErrArchiveTooLarge, limits.MaxArchiveBytes)
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("igloader: read tar header: %w", err)
		}

		if hdr.Typeflag == tar.TypeXHeader || hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}

		entryCount++
		if entryCount > limits.MaxEntries {
			return nil, fmt.Errorf("%w: limit %d entries", ErrTooManyEntries, limits.MaxEntries)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if _, err := sanitizeArchivePath(hdr.Name); err != nil {
				return nil, err
			}
			continue
		case tar.TypeReg, 0:
			// Regular file — validated below
		default:
			return nil, fmt.Errorf("%w: %q has disallowed tar type %d", ErrUnsafeTarEntry, hdr.Name, hdr.Typeflag)
		}

		cleanPath, err := sanitizeArchivePath(hdr.Name)
		if err != nil {
			return nil, err
		}

		if hdr.Size < 0 {
			return nil, fmt.Errorf("%w: negative tar size %d for %q", ErrFileTooLarge, hdr.Size, cleanPath)
		}
		if hdr.Size > limits.MaxSingleFileBytes {
			return nil, fmt.Errorf("%w: %q is %d bytes, limit %d", ErrFileTooLarge, cleanPath, hdr.Size, limits.MaxSingleFileBytes)
		}

		data, err := io.ReadAll(io.LimitReader(tr, limits.MaxSingleFileBytes+1))
		if err != nil {
			return nil, fmt.Errorf("igloader: read %q from archive: %w", cleanPath, err)
		}
		if cr.n > limits.MaxArchiveBytes {
			return nil, fmt.Errorf("%w: limit %d bytes", ErrArchiveTooLarge, limits.MaxArchiveBytes)
		}
		if int64(len(data)) > limits.MaxSingleFileBytes {
			return nil, fmt.Errorf("%w: %q exceeds limit %d bytes", ErrFileTooLarge, cleanPath, limits.MaxSingleFileBytes)
		}
		totalDecompressed += int64(len(data))
		if totalDecompressed > limits.MaxDecompressedBytes {
			return nil, fmt.Errorf("%w: exceeds limit %d bytes", ErrDecompressedSizeExceeded, limits.MaxDecompressedBytes)
		}

		files = append(files, rawFileEntry{
			cleanPath: cleanPath,
			data:      data,
		})
	}

	return buildPackageFromEntries(files, "tgz", opts)
}

// LoadDir loads an unpacked HL7 FHIR NPM package directory containing either
// <dirPath>/package/package.json or <dirPath>/package.json.
func LoadDir(dirPath string, opts Options) (*Package, error) {
	limits := normalizeLimits(opts.Limits)
	info, err := os.Stat(dirPath)
	if err != nil {
		return nil, fmt.Errorf("igloader: stat directory %q: %w", dirPath, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("igloader: expected directory at %q", dirPath)
	}

	var files []rawFileEntry
	var totalBytes int64
	entryCount := 0

	var walk func(absDir, relPrefix string) error
	walk = func(absDir, relPrefix string) error {
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return fmt.Errorf("igloader: read directory %q: %w", absDir, err)
		}
		for _, d := range entries {
			entryCount++
			if entryCount > limits.MaxEntries {
				return fmt.Errorf("%w: limit %d entries", ErrTooManyEntries, limits.MaxEntries)
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: %q", ErrUnsafeSymlink, filepath.Join(absDir, d.Name()))
			}
			relName := d.Name()
			if relPrefix != "" {
				relName = relPrefix + "/" + d.Name()
			}
			cleanRel, err := sanitizeArchivePath(relName)
			if err != nil {
				return err
			}
			childAbs := filepath.Join(absDir, d.Name())
			if d.IsDir() {
				if err := walk(childAbs, cleanRel); err != nil {
					return err
				}
				continue
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("%w: non-regular file %q", ErrUnsafeTarEntry, childAbs)
			}
			fInfo, err := d.Info()
			if err != nil {
				return fmt.Errorf("igloader: stat %q: %w", childAbs, err)
			}
			if fInfo.Size() > limits.MaxSingleFileBytes {
				return fmt.Errorf("%w: %q is %d bytes, limit %d", ErrFileTooLarge, cleanRel, fInfo.Size(), limits.MaxSingleFileBytes)
			}
			f, err := os.Open(childAbs)
			if err != nil {
				return fmt.Errorf("igloader: open %q: %w", childAbs, err)
			}
			data, readErr := io.ReadAll(io.LimitReader(f, limits.MaxSingleFileBytes+1))
			_ = f.Close()
			if readErr != nil {
				return fmt.Errorf("igloader: read %q: %w", childAbs, readErr)
			}
			if int64(len(data)) > limits.MaxSingleFileBytes {
				return fmt.Errorf("%w: %q exceeds limit %d bytes", ErrFileTooLarge, cleanRel, limits.MaxSingleFileBytes)
			}
			totalBytes += int64(len(data))
			if totalBytes > limits.MaxDecompressedBytes {
				return fmt.Errorf("%w: exceeds limit %d bytes", ErrDecompressedSizeExceeded, limits.MaxDecompressedBytes)
			}
			files = append(files, rawFileEntry{
				cleanPath: cleanRel,
				data:      data,
			})
		}
		return nil
	}

	if err := walk(dirPath, ""); err != nil {
		return nil, err
	}

	pkg, err := buildPackageFromEntries(files, dirPath, opts)
	if err != nil {
		return nil, err
	}
	pkg.Source = dirPath
	return pkg, nil
}

// LoadPath loads one or more FHIR R4 NPM packages from targetPath, which may be:
//   - a single .tgz / .tar.gz archive file,
//   - an unpacked IG directory (containing package/package.json or package.json), or
//   - a directory containing multiple .tgz / .tar.gz archives and/or unpacked IG subdirectories.
//
// Loaded packages are returned in deterministic topological dependency order.
func LoadPath(targetPath string, opts Options) ([]*Package, error) {
	trimmed := strings.TrimSpace(targetPath)
	if trimmed == "" {
		return nil, errors.New("igloader: empty target path")
	}
	info, err := os.Stat(trimmed)
	if err != nil {
		return nil, fmt.Errorf("igloader: stat %q: %w", trimmed, err)
	}
	if !info.IsDir() {
		pkg, err := LoadTGZFile(trimmed, opts)
		if err != nil {
			return nil, err
		}
		return []*Package{pkg}, nil
	}

	if hasManifestFile(trimmed) {
		pkg, err := LoadDir(trimmed, opts)
		if err != nil {
			return nil, err
		}
		return []*Package{pkg}, nil
	}

	entries, err := os.ReadDir(trimmed)
	if err != nil {
		return nil, fmt.Errorf("igloader: read bundle directory %q: %w", trimmed, err)
	}
	var pkgs []*Package
	for _, d := range entries {
		if strings.HasPrefix(d.Name(), ".") {
			continue
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("%w: %q", ErrUnsafeSymlink, filepath.Join(trimmed, d.Name()))
		}
		childPath := filepath.Join(trimmed, d.Name())
		if d.IsDir() {
			if hasManifestFile(childPath) {
				pkg, err := LoadDir(childPath, opts)
				if err != nil {
					return nil, err
				}
				pkgs = append(pkgs, pkg)
			}
			continue
		}
		lower := strings.ToLower(d.Name())
		if strings.HasSuffix(lower, ".tgz") || strings.HasSuffix(lower, ".tar.gz") {
			pkg, err := LoadTGZFile(childPath, opts)
			if err != nil {
				return nil, err
			}
			pkgs = append(pkgs, pkg)
		}
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("%w: no package.json or .tgz archives found in %q", ErrMissingManifest, trimmed)
	}
	return SortByDependencies(pkgs)
}

// LoadPaths loads FHIR R4 NPM packages from multiple file or directory paths (supporting
// comma-separated entries), deduplicates identical name#version coordinates, and returns
// them in deterministic topological dependency order.
func LoadPaths(paths []string, opts Options) ([]*Package, error) {
	var expanded []string
	for _, raw := range paths {
		for part := range strings.SplitSeq(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				expanded = append(expanded, trimmed)
			}
		}
	}
	if len(expanded) == 0 {
		return nil, nil
	}

	var all []*Package
	seenCoord := make(map[string]int)
	for _, p := range expanded {
		loaded, err := LoadPath(p, opts)
		if err != nil {
			return nil, err
		}
		for _, pkg := range loaded {
			coord := strings.ToLower(pkg.PackageCoord())
			if idx, exists := seenCoord[coord]; exists {
				all[idx] = pkg
			} else {
				seenCoord[coord] = len(all)
				all = append(all, pkg)
			}
		}
	}
	return SortByDependencies(all)
}

func hasManifestFile(dirPath string) bool {
	for _, rel := range []string{filepath.Join("package", "package.json"), "package.json"} {
		st, err := os.Stat(filepath.Join(dirPath, rel))
		if err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

func sanitizeArchivePath(raw string) (string, error) {
	if raw == "" || strings.ContainsRune(raw, '\x00') || strings.ContainsRune(raw, '\\') {
		return "", fmt.Errorf("%w: %q", ErrUnsafeArchivePath, raw)
	}
	trimmed := raw
	for strings.HasPrefix(trimmed, "./") {
		trimmed = strings.TrimPrefix(trimmed, "./")
	}
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" || trimmed == "." {
		return ".", nil
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("%w: absolute path %q", ErrUnsafeArchivePath, raw)
	}
	segments := strings.Split(trimmed, "/")
	if len(segments[0]) >= 2 && segments[0][1] == ':' {
		return "", fmt.Errorf("%w: volume prefix in %q", ErrUnsafeArchivePath, raw)
	}
	for _, seg := range segments {
		if seg == ".." {
			return "", fmt.Errorf("%w: parent traversal in %q", ErrUnsafeArchivePath, raw)
		}
	}
	cleaned := path.Clean(trimmed)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("%w: %q", ErrUnsafeArchivePath, raw)
	}
	return cleaned, nil
}
