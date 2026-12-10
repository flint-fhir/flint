package validation_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flint-fhir/flint/fhirkit/validation"
	fhirxml "github.com/flint-fhir/flint/fhirkit/xml"
)

type negativeHL7Vector struct {
	Name             string          `json:"name"`
	File             string          `json:"file,omitempty"`
	ResourceType     string          `json:"resourceType"`
	ExpectCode       string          `json:"expectCode"`
	ExpectExprPrefix string          `json:"expectExprPrefix"`
	Resource         json.RawMessage `json:"resource,omitempty"`
}

func TestOfficialHL7R4ValidationVectors_Stdlib(t *testing.T) {
	engine := validation.NewEngine(validation.DefaultOptions())

	t.Run("PositiveJSON", func(t *testing.T) {
		posDir := filepath.Join("testdata", "hl7-r4", "positive")
		entries, err := os.ReadDir(posDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) < 45 {
			t.Fatalf("expected >= 45 positive examples, got %d", len(entries))
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
				continue
			}
			t.Run(ent.Name(), func(t *testing.T) {
				rawJSON, err := os.ReadFile(filepath.Join(posDir, ent.Name()))
				if err != nil {
					t.Fatal(err)
				}
				var hdr struct {
					ResourceType string `json:"resourceType"`
				}
				if err := json.Unmarshal(rawJSON, &hdr); err != nil || hdr.ResourceType == "" {
					t.Fatalf("invalid header: %v", err)
				}
				outcome := engine.ValidateJSON(hdr.ResourceType, rawJSON)
				if !outcome.IsValid() {
					t.Fatalf("expected valid %s (%s), got issues: %+v", ent.Name(), hdr.ResourceType, outcome.Issues)
				}
			})
		}
	})

	t.Run("PositiveFromXML", func(t *testing.T) {
		xmlDir := filepath.Join("..", "xml", "testdata", "hl7-r4")
		entries, err := os.ReadDir(xmlDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".xml") {
				continue
			}
			t.Run(ent.Name(), func(t *testing.T) {
				rawXML, err := os.ReadFile(filepath.Join(xmlDir, ent.Name()))
				if err != nil {
					t.Fatal(err)
				}
				rawJSON, err := fhirxml.UnmarshalFHIRJSON(rawXML)
				if err != nil {
					t.Fatal(err)
				}
				var hdr struct {
					ResourceType string `json:"resourceType"`
				}
				if err := json.Unmarshal(rawJSON, &hdr); err != nil {
					t.Fatal(err)
				}
				outcome := engine.ValidateJSON(hdr.ResourceType, rawJSON)
				if !outcome.IsValid() {
					t.Fatalf("expected valid XML %s (%s), got issues: %+v", ent.Name(), hdr.ResourceType, outcome.Issues)
				}
			})
		}
	})

	t.Run("NegativeVectors", func(t *testing.T) {
		negDir := filepath.Join("testdata", "hl7-r4", "negative")
		rawManifest, err := os.ReadFile(filepath.Join(negDir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var cases []negativeHL7Vector
		if err := json.Unmarshal(rawManifest, &cases); err != nil {
			t.Fatal(err)
		}
		if len(cases) < 15 {
			t.Fatalf("expected >= 15 negative vectors, got %d", len(cases))
		}
		for _, tc := range cases {
			t.Run(tc.Name, func(t *testing.T) {
				payload := tc.Resource
				if tc.File != "" {
					var readErr error
					payload, readErr = os.ReadFile(filepath.Join(negDir, tc.File))
					if readErr != nil {
						t.Fatal(readErr)
					}
				}
				outcome := engine.ValidateJSON(tc.ResourceType, payload)
				if outcome.IsValid() {
					t.Fatalf("expected negative vector %s to fail", tc.Name)
				}
				matched := false
				for _, iss := range outcome.Issues {
					if iss.Severity != validation.SeverityError && iss.Severity != validation.SeverityFatal {
						continue
					}
					codeMatch := tc.ExpectCode == "" || string(iss.Code) == tc.ExpectCode
					exprMatch := tc.ExpectExprPrefix == ""
					if !exprMatch {
						for _, expr := range iss.Expression {
							if strings.HasPrefix(expr, tc.ExpectExprPrefix) {
								exprMatch = true
								break
							}
						}
					}
					if codeMatch && exprMatch {
						matched = true
						break
					}
				}
				if !matched {
					t.Fatalf("expected issue code=%q exprPrefix=%q, got %+v", tc.ExpectCode, tc.ExpectExprPrefix, outcome.Issues)
				}
			})
		}
	})
}
