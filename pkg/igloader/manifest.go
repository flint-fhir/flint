package igloader

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"
)

type rawManifestJSON struct {
	Name            string            `json:"name"`
	Version         string            `json:"version"`
	FHIRVersions    []string          `json:"fhirVersions"`
	FHIRVersionList []string          `json:"fhir-version-list"`
	Canonical       string            `json:"canonical"`
	URL             string            `json:"url"`
	Title           string            `json:"title"`
	Description     string            `json:"description"`
	Type            string            `json:"type"`
	Author          string            `json:"author"`
	License         string            `json:"license"`
	Dependencies    map[string]string `json:"dependencies"`
}

func parseAndValidateManifest(data []byte) (Manifest, error) {
	var raw rawManifestJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrInvalidManifest, err)
	}
	name := strings.TrimSpace(raw.Name)
	ver := strings.TrimSpace(raw.Version)
	if name == "" {
		return Manifest{}, fmt.Errorf("%w: missing required 'name' field", ErrInvalidManifest)
	}
	if ver == "" {
		return Manifest{}, fmt.Errorf("%w: missing required 'version' field for %q", ErrInvalidManifest, name)
	}

	var versions []string
	seenVer := make(map[string]bool)
	for _, v := range append(raw.FHIRVersions, raw.FHIRVersionList...) {
		tv := strings.TrimSpace(v)
		if tv != "" && !seenVer[tv] {
			seenVer[tv] = true
			versions = append(versions, tv)
		}
	}

	if len(versions) > 0 {
		hasR4 := false
		for _, v := range versions {
			if isR4VersionToken(v) {
				hasR4 = true
				break
			}
		}
		if !hasR4 {
			return Manifest{}, fmt.Errorf("%w: package %s#%s targets %v", ErrIncompatibleFHIRVersion, name, ver, versions)
		}
	} else {
		if hasNonR4CoreDependencyOnly(raw.Dependencies) {
			return Manifest{}, fmt.Errorf("%w: package %s#%s depends on non-R4 FHIR core", ErrIncompatibleFHIRVersion, name, ver)
		}
		versions = []string{"4.0.1"}
	}

	deps := make(map[string]string, len(raw.Dependencies))
	for k, v := range raw.Dependencies {
		tk := strings.TrimSpace(k)
		if tk != "" {
			deps[tk] = strings.TrimSpace(v)
		}
	}

	canonical := strings.TrimSpace(raw.Canonical)
	if canonical == "" {
		canonical = strings.TrimSpace(raw.URL)
	}

	return Manifest{
		Name:         name,
		Version:      ver,
		FHIRVersions: versions,
		Canonical:    canonical,
		URL:          strings.TrimSpace(raw.URL),
		Title:        strings.TrimSpace(raw.Title),
		Description:  strings.TrimSpace(raw.Description),
		Type:         strings.TrimSpace(raw.Type),
		Author:       strings.TrimSpace(raw.Author),
		License:      strings.TrimSpace(raw.License),
		Dependencies: deps,
	}, nil
}

func isR4VersionToken(v string) bool {
	lv := strings.ToLower(strings.TrimSpace(v))
	if lv == "4.0" || lv == "4.0.x" || lv == "r4" {
		return true
	}
	return strings.HasPrefix(lv, "4.0.")
}

func hasNonR4CoreDependencyOnly(deps map[string]string) bool {
	if len(deps) == 0 {
		return false
	}
	hasR4 := false
	hasOtherMajor := false
	for k := range deps {
		lk := strings.ToLower(strings.TrimSpace(k))
		switch {
		case strings.HasPrefix(lk, "hl7.fhir.r4."):
			hasR4 = true
		case strings.HasPrefix(lk, "hl7.fhir.r2."),
			strings.HasPrefix(lk, "hl7.fhir.r3."),
			strings.HasPrefix(lk, "hl7.fhir.r4b."),
			strings.HasPrefix(lk, "hl7.fhir.r5."),
			strings.HasPrefix(lk, "hl7.fhir.r6."):
			hasOtherMajor = true
		}
	}
	return hasOtherMajor && !hasR4
}

func buildPackageFromEntries(files []rawFileEntry, source string, opts Options) (*Package, error) {
	var manifestEntry *rawFileEntry
	manifestRootPrefix := ""
	for i := range files {
		if files[i].cleanPath == "package/package.json" {
			manifestEntry = &files[i]
			manifestRootPrefix = "package/"
			break
		}
	}
	if manifestEntry == nil {
		for i := range files {
			if files[i].cleanPath == "package.json" {
				manifestEntry = &files[i]
				manifestRootPrefix = ""
				break
			}
		}
	}
	if manifestEntry == nil {
		return nil, ErrMissingManifest
	}

	manifest, err := parseAndValidateManifest(manifestEntry.data)
	if err != nil {
		return nil, err
	}

	var artifacts []Artifact
	for _, f := range files {
		if f.cleanPath == manifestEntry.cleanPath {
			continue
		}
		var rel string
		if manifestRootPrefix != "" {
			var ok bool
			rel, ok = strings.CutPrefix(f.cleanPath, manifestRootPrefix)
			if !ok {
				continue
			}
		} else {
			rel = f.cleanPath
		}

		if shouldSkipPackageRelativePath(rel) {
			continue
		}
		inExampleDir := isExampleRelativePath(rel)
		if inExampleDir && !opts.LoadExamples {
			continue
		}

		var parsed map[string]any
		if err := json.Unmarshal(f.data, &parsed); err != nil {
			return nil, fmt.Errorf("igloader: parse %q in %s#%s: %w", f.cleanPath, manifest.Name, manifest.Version, err)
		}
		rt, _ := parsed["resourceType"].(string)
		rt = strings.TrimSpace(rt)
		if rt == "" {
			continue
		}

		isEx := inExampleDir || !IsConformanceResourceType(rt)
		if isEx && !opts.LoadExamples {
			continue
		}

		art := Artifact{
			Filename:     f.cleanPath,
			ResourceType: rt,
			ID:           stringField(parsed, "id"),
			URL:          stringField(parsed, "url"),
			Version:      stringField(parsed, "version"),
			Name:         stringField(parsed, "name"),
			Status:       stringField(parsed, "status"),
			Kind:         stringField(parsed, "kind"),
			Type:         stringField(parsed, "type"),
			Abstract:     boolField(parsed, "abstract"),
			IsExample:    isEx,
			RawJSON:      bytes.Clone(f.data),
			Parsed:       parsed,
		}
		artifacts = append(artifacts, art)
	}

	sortArtifactsForRegistration(artifacts)

	return &Package{
		Manifest:  manifest,
		Source:    source,
		LoadedAt:  time.Now().UTC(),
		Artifacts: artifacts,
	}, nil
}

func shouldSkipPackageRelativePath(rel string) bool {
	if rel == "" || rel == "." {
		return true
	}
	lower := strings.ToLower(rel)
	if !strings.HasSuffix(lower, ".json") {
		return true
	}
	segments := strings.Split(rel, "/")
	base := segments[len(segments)-1]
	lowerBase := strings.ToLower(base)
	if strings.HasPrefix(base, ".") || lowerBase == "package.json" || lowerBase == ".index.json" {
		return true
	}
	for _, seg := range segments[:len(segments)-1] {
		ls := strings.ToLower(seg)
		if strings.HasPrefix(seg, ".") || ls == "other" || ls == "xml" || ls == "openapi" || ls == "rdf" {
			return true
		}
	}
	return false
}

func isExampleRelativePath(rel string) bool {
	segments := strings.Split(rel, "/")
	for _, seg := range segments[:len(segments)-1] {
		ls := strings.ToLower(seg)
		if ls == "example" || ls == "examples" {
			return true
		}
	}
	return false
}

// IsConformanceResourceType reports whether rt is an HL7 FHIR R4 conformance,
// terminology, or definitional artifact type registered during IG installation.
func IsConformanceResourceType(rt string) bool {
	switch strings.TrimSpace(rt) {
	case "CodeSystem",
		"ValueSet",
		"ConceptMap",
		"NamingSystem",
		"TerminologyCapabilities",
		"StructureDefinition",
		"SearchParameter",
		"OperationDefinition",
		"CapabilityStatement",
		"CompartmentDefinition",
		"StructureMap",
		"GraphDefinition",
		"MessageDefinition",
		"ImplementationGuide",
		"ExampleScenario",
		"Questionnaire",
		"PlanDefinition",
		"ActivityDefinition",
		"Measure",
		"Library":
		return true
	default:
		return false
	}
}

func artifactTypePriority(a Artifact) int {
	if a.IsExample {
		return 100
	}
	switch a.ResourceType {
	case "CodeSystem":
		return 10
	case "ValueSet":
		return 20
	case "ConceptMap":
		return 30
	case "NamingSystem", "TerminologyCapabilities":
		return 35
	case "StructureDefinition":
		// Register Extension and datatype StructureDefinitions before Resource profiles
		if a.Type == "Extension" || a.Kind == "complex-type" || a.Kind == "primitive-type" {
			return 40
		}
		return 45
	case "SearchParameter":
		return 50
	case "OperationDefinition", "CompartmentDefinition", "StructureMap", "GraphDefinition", "MessageDefinition":
		return 60
	case "CapabilityStatement":
		return 70
	case "Questionnaire", "PlanDefinition", "ActivityDefinition", "Measure", "Library":
		return 75
	case "ImplementationGuide":
		return 80
	default:
		return 90
	}
}

func sortArtifactsForRegistration(artifacts []Artifact) {
	sort.SliceStable(artifacts, func(i, j int) bool {
		pi, pj := artifactTypePriority(artifacts[i]), artifactTypePriority(artifacts[j])
		if pi != pj {
			return pi < pj
		}
		if artifacts[i].URL != artifacts[j].URL {
			return artifacts[i].URL < artifacts[j].URL
		}
		return artifacts[i].Filename < artifacts[j].Filename
	})
}

// SortByDependencies returns a new slice of packages sorted in deterministic topological
// dependency order so every dependency present in pkgs is installed before its dependents.
// External base dependencies not present in pkgs (such as hl7.fhir.r4.core) are ignored.
// Returns ErrDependencyCycle if a circular dependency exists among pkgs.
func SortByDependencies(pkgs []*Package) ([]*Package, error) {
	n := len(pkgs)
	if n <= 1 {
		out := make([]*Package, n)
		copy(out, pkgs)
		return out, nil
	}

	byName := make(map[string][]int, n)
	for idx, pkg := range pkgs {
		if pkg == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(pkg.Manifest.Name))
		byName[key] = append(byName[key], idx)
	}

	adj := make([][]int, n)
	inDegree := make([]int, n)
	for idx, pkg := range pkgs {
		if pkg == nil {
			continue
		}
		seenDep := make(map[int]bool)
		for depName := range pkg.Manifest.Dependencies {
			depKey := strings.ToLower(strings.TrimSpace(depName))
			for _, depIdx := range byName[depKey] {
				if depIdx == idx || seenDep[depIdx] {
					continue
				}
				seenDep[depIdx] = true
				adj[depIdx] = append(adj[depIdx], idx)
				inDegree[idx]++
			}
		}
	}

	// Ready queue ordered deterministically by PackageCoord() then original index.
	var ready []int
	for i := range n {
		if inDegree[i] == 0 {
			ready = append(ready, i)
		}
	}
	sortReady := func() {
		sort.Slice(ready, func(a, b int) bool {
			ca := strings.ToLower(pkgs[ready[a]].PackageCoord())
			cb := strings.ToLower(pkgs[ready[b]].PackageCoord())
			if ca != cb {
				return ca < cb
			}
			return ready[a] < ready[b]
		})
	}
	sortReady()

	sorted := make([]*Package, 0, n)
	for len(ready) > 0 {
		curr := ready[0]
		ready = ready[1:]
		sorted = append(sorted, pkgs[curr])

		added := false
		for _, next := range adj[curr] {
			inDegree[next]--
			if inDegree[next] == 0 {
				ready = append(ready, next)
				added = true
			}
		}
		if added {
			sortReady()
		}
	}

	if len(sorted) != n {
		var cycleNames []string
		for i := range n {
			if inDegree[i] > 0 && pkgs[i] != nil {
				cycleNames = append(cycleNames, pkgs[i].PackageCoord())
			}
		}
		sort.Strings(cycleNames)
		return nil, fmt.Errorf("%w: involving %s", ErrDependencyCycle, strings.Join(cycleNames, " <-> "))
	}

	return sorted, nil
}

func stringField(m map[string]any, key string) string {
	if s, ok := m[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func boolField(m map[string]any, key string) bool {
	b, _ := m[key].(bool)
	return b
}

// Ensure fs is referenced for documentation/interface parity if needed.
var _ fs.DirEntry
