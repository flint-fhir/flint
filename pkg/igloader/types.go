package igloader

import (
	"errors"
	"strings"
	"time"
)

var (
	// ErrEmptyArchive is returned when a compressed IG stream is empty.
	ErrEmptyArchive = errors.New("igloader: archive payload is empty")
	// ErrArchiveTooLarge is returned when the compressed archive exceeds Limits.MaxArchiveBytes.
	ErrArchiveTooLarge = errors.New("igloader: compressed archive exceeds maximum size")
	// ErrDecompressedSizeExceeded is returned when cumulative unpacked bytes exceed Limits.MaxDecompressedBytes.
	ErrDecompressedSizeExceeded = errors.New("igloader: decompressed archive exceeds maximum size")
	// ErrFileTooLarge is returned when a single archive or directory file exceeds Limits.MaxSingleFileBytes.
	ErrFileTooLarge = errors.New("igloader: single file exceeds maximum size")
	// ErrTooManyEntries is returned when an archive or directory exceeds Limits.MaxEntries.
	ErrTooManyEntries = errors.New("igloader: package exceeds maximum entry count")
	// ErrUnsafeArchivePath is returned when an archive entry contains path traversal or absolute segments.
	ErrUnsafeArchivePath = errors.New("igloader: unsafe archive entry path")
	// ErrUnsafeTarEntry is returned when an archive contains symlinks, hardlinks, or special device files.
	ErrUnsafeTarEntry = errors.New("igloader: unsafe non-regular tar entry type")
	// ErrUnsafeSymlink is returned when an unpacked IG directory contains a symbolic link.
	ErrUnsafeSymlink = errors.New("igloader: symbolic links are not permitted inside IG directory")
	// ErrMissingManifest is returned when package/package.json (or package.json) is absent.
	ErrMissingManifest = errors.New("igloader: missing package.json manifest")
	// ErrInvalidManifest is returned when package.json is malformed or missing required fields.
	ErrInvalidManifest = errors.New("igloader: invalid package.json manifest")
	// ErrIncompatibleFHIRVersion is returned when a package does not support FHIR R4 (4.0.x).
	ErrIncompatibleFHIRVersion = errors.New("igloader: package FHIR version is incompatible with R4 (4.0.x)")
	// ErrDependencyCycle is returned when a set of IG packages has a circular dependency graph.
	ErrDependencyCycle = errors.New("igloader: circular package dependency detected")
)

// Limits bounds resource consumption when unpacking .tgz archives or scanning directories.
type Limits struct {
	MaxArchiveBytes      int64
	MaxDecompressedBytes int64
	MaxSingleFileBytes   int64
	MaxEntries           int
}

// DefaultLimits returns production-safe decompression and entry limits for FHIR NPM packages.
func DefaultLimits() Limits {
	return Limits{
		MaxArchiveBytes:      128 << 20, // 128 MiB compressed
		MaxDecompressedBytes: 256 << 20, // 256 MiB decompressed total
		MaxSingleFileBytes:   32 << 20,  // 32 MiB single JSON file
		MaxEntries:           10000,
	}
}

func normalizeLimits(l Limits) Limits {
	def := DefaultLimits()
	if l.MaxArchiveBytes <= 0 {
		l.MaxArchiveBytes = def.MaxArchiveBytes
	}
	if l.MaxDecompressedBytes <= 0 {
		l.MaxDecompressedBytes = def.MaxDecompressedBytes
	}
	if l.MaxSingleFileBytes <= 0 {
		l.MaxSingleFileBytes = def.MaxSingleFileBytes
	}
	if l.MaxEntries <= 0 {
		l.MaxEntries = def.MaxEntries
	}
	return l
}

// Options configures FHIR NPM package loading behavior.
type Options struct {
	// LoadExamples includes clinical example instances (such as package/examples/*.json
	// or non-conformance sample resources) alongside conformance artifacts.
	LoadExamples bool
	// Limits overrides default archive and directory size caps when positive.
	Limits Limits
}

// Manifest represents the parsed HL7 FHIR NPM package/package.json metadata.
type Manifest struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	FHIRVersions []string          `json:"fhirVersions,omitempty"`
	Canonical    string            `json:"canonical,omitempty"`
	URL          string            `json:"url,omitempty"`
	Title        string            `json:"title,omitempty"`
	Description  string            `json:"description,omitempty"`
	Type         string            `json:"type,omitempty"`
	Author       string            `json:"author,omitempty"`
	License      string            `json:"license,omitempty"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
}

// Artifact represents a single FHIR R4 JSON resource extracted from an IG package.
type Artifact struct {
	Filename     string         `json:"filename"`
	ResourceType string         `json:"resourceType"`
	ID           string         `json:"id,omitempty"`
	URL          string         `json:"url,omitempty"`
	Version      string         `json:"version,omitempty"`
	Name         string         `json:"name,omitempty"`
	Status       string         `json:"status,omitempty"`
	Kind         string         `json:"kind,omitempty"`
	Type         string         `json:"type,omitempty"`
	Abstract     bool           `json:"abstract,omitempty"`
	IsExample    bool           `json:"isExample,omitempty"`
	RawJSON      []byte         `json:"-"`
	Parsed       map[string]any `json:"-"`
}

// Package represents a loaded and validated HL7 FHIR R4 NPM Implementation Guide package.
type Package struct {
	Manifest  Manifest   `json:"manifest"`
	Source    string     `json:"source,omitempty"`
	LoadedAt  time.Time  `json:"loadedAt"`
	Artifacts []Artifact `json:"artifacts"`
}

// PackageCoord returns the "name#version" coordinate of the package.
func (p *Package) PackageCoord() string {
	if p == nil {
		return ""
	}
	if p.Manifest.Version == "" {
		return p.Manifest.Name
	}
	return p.Manifest.Name + "#" + p.Manifest.Version
}

// CanonicalURI returns the package's canonical URL (falling back to ImplementationGuide.url if present).
func (p *Package) CanonicalURI() string {
	if p == nil {
		return ""
	}
	if c := strings.TrimSpace(p.Manifest.Canonical); c != "" {
		return c
	}
	if u := strings.TrimSpace(p.Manifest.URL); u != "" {
		return u
	}
	for _, a := range p.Artifacts {
		if a.ResourceType == "ImplementationGuide" && strings.TrimSpace(a.URL) != "" {
			return strings.TrimSpace(a.URL)
		}
	}
	return ""
}

// VersionedCanonical returns "canonical|version" when both canonical URL and version are present,
// or CanonicalURI() otherwise.
func (p *Package) VersionedCanonical() string {
	if p == nil {
		return ""
	}
	c := p.CanonicalURI()
	if c == "" {
		return ""
	}
	if strings.Contains(c, "|") || strings.TrimSpace(p.Manifest.Version) == "" {
		return c
	}
	return c + "|" + strings.TrimSpace(p.Manifest.Version)
}

// ConformanceArtifacts returns all non-example conformance artifacts in deterministic registration order.
func (p *Package) ConformanceArtifacts() []Artifact {
	if p == nil {
		return nil
	}
	out := make([]Artifact, 0, len(p.Artifacts))
	for _, a := range p.Artifacts {
		if !a.IsExample {
			out = append(out, a)
		}
	}
	return out
}

// ExampleArtifacts returns all example resources loaded when Options.LoadExamples is enabled.
func (p *Package) ExampleArtifacts() []Artifact {
	if p == nil {
		return nil
	}
	var out []Artifact
	for _, a := range p.Artifacts {
		if a.IsExample {
			out = append(out, a)
		}
	}
	return out
}

// ArtifactsByType returns all loaded artifacts matching resType (case-insensitive).
func (p *Package) ArtifactsByType(resType string) []Artifact {
	if p == nil {
		return nil
	}
	var out []Artifact
	for _, a := range p.Artifacts {
		if strings.EqualFold(a.ResourceType, resType) {
			out = append(out, a)
		}
	}
	return out
}

type rawFileEntry struct {
	cleanPath string
	data      []byte
}
