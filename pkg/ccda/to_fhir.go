package ccda

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"
)

// Template and LOINC section identifiers for C-CDA R2.1 CCD.
const (
	TemplateCCD             = "2.16.840.1.113883.10.20.22.1.2"
	SectionProblems         = "2.16.840.1.113883.10.20.22.2.5"
	SectionProblemsEntries  = "2.16.840.1.113883.10.20.22.2.5.1"
	SectionAllergies        = "2.16.840.1.113883.10.20.22.2.6"
	SectionAllergiesEntries = "2.16.840.1.113883.10.20.22.2.6.1"
	SectionMeds             = "2.16.840.1.113883.10.20.22.2.1"
	SectionMedsEntries      = "2.16.840.1.113883.10.20.22.2.1.1"
	SectionImmunizations    = "2.16.840.1.113883.10.20.22.2.2"
	SectionImmunEntries     = "2.16.840.1.113883.10.20.22.2.2.1"
	SectionResults          = "2.16.840.1.113883.10.20.22.2.3"
	SectionResultsEntries   = "2.16.840.1.113883.10.20.22.2.3.1"
	SectionVitals           = "2.16.840.1.113883.10.20.22.2.4"
	SectionVitalsEntries    = "2.16.840.1.113883.10.20.22.2.4.1"
	SectionProcedures       = "2.16.840.1.113883.10.20.22.2.7"
	SectionProcEntries      = "2.16.840.1.113883.10.20.22.2.7.1"
	SectionEncounters       = "2.16.840.1.113883.10.20.22.2.22"
	SectionEncEntries       = "2.16.840.1.113883.10.20.22.2.22.1"
)

// ImportOptions controls how C-CDA R2.1 XML is mapped into FHIR R4 resources.
type ImportOptions struct {
	Mode                     string // "transaction" (default) or "document"
	IncludeDocumentReference *bool  // Defaults to true
	Now                      time.Time
}

// ImportResult contains the resulting FHIR R4 Bundle and clinical summary metadata.
type ImportResult struct {
	Bundle              map[string]any
	PatientID           string
	CompositionID       string
	DocumentReferenceID string
	ResourceCounts      map[string]int
	SectionsParsed      []string
}

// ConvertToFHIR parses raw C-CDA R2.1 XML bytes and translates them into a FHIR R4 Bundle.
func ConvertToFHIR(rawXML []byte, opts ImportOptions) (*ImportResult, error) {
	doc, err := Parse(rawXML)
	if err != nil {
		return nil, err
	}
	return DocumentToFHIR(doc, rawXML, opts)
}

// DocumentToFHIR converts a parsed ClinicalDocument into a deterministic, idempotent
// FHIR R4 transaction or document Bundle.
func DocumentToFHIR(doc *ClinicalDocument, rawXML []byte, opts ImportOptions) (*ImportResult, error) {
	if doc == nil {
		return nil, ErrEmptyDocument
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		mode = "transaction"
	}
	includeDocRef := true
	if opts.IncludeDocumentReference != nil {
		includeDocRef = *opts.IncludeDocumentReference
	}

	b := &fhirBuilder{
		entries:    make([]any, 0, 24),
		seenIDs:    make(map[string]int),
		counts:     make(map[string]int),
		isDocument: mode == "document",
	}

	docInstant := FormatCDAInstant(doc.EffectiveTime.Value, now)
	docIDKey := iiKey(doc.ID)
	if docIDKey == "" {
		docIDKey = deterministicToken("doc", doc.Title, docInstant, string(rawXML))
	}

	// Reserve slot 0 for Composition BEFORE inserting any author/custodian/clinical resources
	// when assembling a FHIR document Bundle.
	compID := deterministicID("comp", docIDKey)
	if b.isDocument {
		b.entries = append(b.entries, nil)
		b.seenIDs["Composition/"+compID] = 0
	}

	// 1. Custodian & Provider Organization + Author Practitioner(s)
	var custodianOrgID string
	if doc.Custodian != nil && doc.Custodian.AssignedCustodian != nil && doc.Custodian.AssignedCustodian.RepresentedCustodianOrganization != nil {
		custOrg := doc.Custodian.AssignedCustodian.RepresentedCustodianOrganization
		custodianOrgID, _ = b.addOrganization(custOrg, "custodian")
	}

	var authorRefs []any
	var primaryPractitionerRef string
	for idx, auth := range doc.Authors {
		if auth.AssignedAuthor == nil {
			continue
		}
		if auth.AssignedAuthor.AssignedPerson != nil {
			pID, pMap := mapPersonToPractitioner(auth.AssignedAuthor, idx+1)
			if pMap != nil {
				b.upsert("Practitioner", pID, pMap)
				ref := "Practitioner/" + pID
				authorRefs = append(authorRefs, map[string]any{"reference": ref})
				if primaryPractitionerRef == "" {
					primaryPractitionerRef = ref
				}
			}
		} else if auth.AssignedAuthor.RepresentedOrganization != nil {
			oID, oMap := mapOrganization(auth.AssignedAuthor.RepresentedOrganization, fmt.Sprintf("auth-%d", idx+1))
			if oMap != nil {
				b.upsert("Organization", oID, oMap)
				authorRefs = append(authorRefs, map[string]any{"reference": "Organization/" + oID})
			}
		}
	}
	if len(authorRefs) == 0 && custodianOrgID != "" {
		authorRefs = append(authorRefs, map[string]any{"reference": "Organization/" + custodianOrgID})
	}
	if len(authorRefs) == 0 {
		// Fallback Device author to satisfy HL7 FHIR R4 Composition.author 1..* cardinality
		devID := deterministicID("dev", "flint-ccda-importer")
		b.upsert("Device", devID, map[string]any{
			"resourceType": "Device",
			"id":           devID,
			"status":       "active",
			"deviceName": []any{
				map[string]any{"name": "Flint C-CDA R2.1 Importer", "type": "manufacturer-name"},
			},
		})
		authorRefs = append(authorRefs, map[string]any{"reference": "Device/" + devID})
	}

	// 2. Patient (recordTarget[0])
	if len(doc.RecordTargets) == 0 {
		return nil, fmt.Errorf("%w: missing recordTarget/patientRole", ErrInvalidCCDA)
	}
	pr := doc.RecordTargets[0].PatientRole
	if custodianOrgID == "" && pr.ProviderOrganization != nil {
		custodianOrgID, _ = b.addOrganization(pr.ProviderOrganization, "provider")
	}
	patID, patMap := mapPatientRole(pr, custodianOrgID, docIDKey)
	b.upsert("Patient", patID, patMap)

	// 4. Header EncompassingEncounter
	var headerEncID string
	if doc.ComponentOf != nil && doc.ComponentOf.EncompassingEncounter != nil {
		eID, eMap := mapEncompassingEncounter(doc.ComponentOf.EncompassingEncounter, patID, custodianOrgID, docIDKey)
		if eMap != nil {
			headerEncID = eID
			b.upsert("Encounter", eID, eMap)
		}
	}

	// 5. StructuredBody Clinical Sections
	var compSections []any
	var parsedSectionNames []string

	if doc.Component != nil && doc.Component.StructuredBody != nil {
		for sIdx, bodyComp := range doc.Component.StructuredBody.Components {
			sec := bodyComp.Section
			if sec == nil {
				continue
			}
			sectionKind := classifySection(sec)
			secTitle := firstStr(strings.TrimSpace(sec.Title), sectionDefaultTitle(sectionKind))
			parsedSectionNames = append(parsedSectionNames, sectionKind)

			var secEntryRefs []any
			if strings.TrimSpace(sec.NullFlavor) == "" {
				secEntryRefs = b.mapSectionEntries(sec, sectionKind, patID, headerEncID, custodianOrgID, docInstant, primaryPractitionerRef, sIdx+1)
			}

			secObj := map[string]any{
				"title": secTitle,
				"code":  mapCDToCodeableConcept(sec.Code, "http://loinc.org", sectionDefaultTitle(sectionKind)),
			}
			if nf := strings.TrimSpace(sec.NullFlavor); nf != "" && len(secEntryRefs) == 0 {
				secObj["emptyReason"] = map[string]any{
					"coding": []any{
						map[string]any{
							"system": "http://terminology.hl7.org/CodeSystem/list-empty-reason",
							"code":   "nilknown",
						},
					},
					"text": "NullFlavor " + nf,
				}
			} else if len(secEntryRefs) == 0 {
				secObj["emptyReason"] = map[string]any{
					"coding": []any{
						map[string]any{
							"system": "http://terminology.hl7.org/CodeSystem/list-empty-reason",
							"code":   "unavailable",
						},
					},
				}
			} else {
				secObj["entry"] = secEntryRefs
			}
			if sec.Text != nil && strings.TrimSpace(sec.Text.PlainText) != "" {
				secObj["text"] = map[string]any{
					"status": "generated",
					"div":    wrapXHTMLDiv(sec.Text.PlainText),
				}
			}
			compSections = append(compSections, secObj)
		}
	}

	// 6. Composition resource
	compCode := mapCDToCodeableConcept(doc.Code, "http://loinc.org", "Summarization of Episode Note")
	if len(compCode) == 0 || compCode["coding"] == nil {
		compCode = map[string]any{
			"coding": []any{
				map[string]any{
					"system":  "http://loinc.org",
					"code":    "34133-9",
					"display": "Summarization of Episode Note",
				},
			},
		}
	}
	compMap := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"status":       "final",
		"type":         compCode,
		"subject":      map[string]any{"reference": "Patient/" + patID},
		"date":         docInstant,
		"author":       authorRefs,
		"title":        firstStr(strings.TrimSpace(doc.Title), "Continuity of Care Document"),
	}
	if custodianOrgID != "" {
		compMap["custodian"] = map[string]any{"reference": "Organization/" + custodianOrgID}
	}
	if headerEncID != "" {
		compMap["encounter"] = map[string]any{"reference": "Encounter/" + headerEncID}
	}
	if len(compSections) > 0 {
		compMap["section"] = compSections
	}
	if b.isDocument {
		b.entries[0] = map[string]any{
			"fullUrl":  "https://flint.fhir/r4/Composition/" + compID,
			"resource": compMap,
		}
		b.counts["Composition"]++
		b.targetRefs = append(b.targetRefs, "Composition/"+compID)
	} else {
		b.upsert("Composition", compID, compMap)
	}

	// 7. Optional Source DocumentReference carrying the original C-CDA R2.1 XML
	var docRefID string
	if includeDocRef && len(rawXML) > 0 && !b.isDocument {
		docRefID = deterministicID("docref", docIDKey)
		docRef := map[string]any{
			"resourceType": "DocumentReference",
			"id":           docRefID,
			"status":       "current",
			"type":         compCode,
			"subject":      map[string]any{"reference": "Patient/" + patID},
			"date":         docInstant,
			"author":       authorRefs,
			"content": []any{
				map[string]any{
					"attachment": map[string]any{
						"contentType": "application/cda+xml",
						"data":        base64.StdEncoding.EncodeToString(rawXML),
						"title":       firstStr(strings.TrimSpace(doc.Title), "Continuity of Care Document"),
					},
					"format": map[string]any{
						"system":  "http://ihe.net/fhir/ihe.formatcode.fhir/CodeSystem/formatcode",
						"code":    "urn:hl7-org:sdwg:ccda-structuredBody:2.1",
						"display": "For documents following C-CDA 2.1 constraints using a structured body",
					},
				},
			},
		}
		if custodianOrgID != "" {
			docRef["custodian"] = map[string]any{"reference": "Organization/" + custodianOrgID}
		}
		b.upsert("DocumentReference", docRefID, docRef)
	}

	// 8. Provenance resource (in transaction mode) linking imported clinical targets
	if !b.isDocument && len(b.targetRefs) > 0 {
		provID := deterministicID("prov", docIDKey)
		targets := make([]any, 0, len(b.targetRefs))
		for _, r := range b.targetRefs {
			targets = append(targets, map[string]any{"reference": r})
		}
		agentWho := authorRefs[0]
		prov := map[string]any{
			"resourceType": "Provenance",
			"id":           provID,
			"target":       targets,
			"recorded":     docInstant,
			"activity": map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://terminology.hl7.org/CodeSystem/v3-DataOperation",
						"code":    "CREATE",
						"display": "C-CDA R2.1 Document Import",
					},
				},
			},
			"agent": []any{
				map[string]any{
					"type": map[string]any{
						"coding": []any{
							map[string]any{
								"system": "http://terminology.hl7.org/CodeSystem/provenance-participant-type",
								"code":   "assembler",
							},
						},
					},
					"who": agentWho,
				},
			},
		}
		b.upsertNoTarget("Provenance", provID, prov)
	}

	bundleType := "transaction"
	if b.isDocument {
		bundleType = "document"
	}
	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           deterministicID("bundle", mode, docIDKey),
		"type":         bundleType,
		"timestamp":    docInstant,
		"entry":        b.entries,
	}
	if b.isDocument {
		bundle["identifier"] = map[string]any{
			"system": "urn:flint:ccda:document",
			"value":  docIDKey,
		}
	}

	return &ImportResult{
		Bundle:              bundle,
		PatientID:           patID,
		CompositionID:       compID,
		DocumentReferenceID: docRefID,
		ResourceCounts:      b.counts,
		SectionsParsed:      parsedSectionNames,
	}, nil
}

type fhirBuilder struct {
	entries    []any
	seenIDs    map[string]int
	targetRefs []string
	counts     map[string]int
	isDocument bool
}

func (b *fhirBuilder) upsert(resType, id string, res map[string]any) {
	b.upsertInternal(resType, id, res, true)
}

func (b *fhirBuilder) upsertNoTarget(resType, id string, res map[string]any) {
	b.upsertInternal(resType, id, res, false)
}

func (b *fhirBuilder) upsertInternal(resType, id string, res map[string]any, track bool) {
	ref := resType + "/" + id
	entry := map[string]any{
		"fullUrl":  "https://flint.fhir/r4/" + ref,
		"resource": res,
	}
	if !b.isDocument {
		entry["request"] = map[string]any{
			"method": "PUT",
			"url":    ref,
		}
	}
	if idx, exists := b.seenIDs[ref]; exists {
		b.entries[idx] = entry
		return
	}
	b.seenIDs[ref] = len(b.entries)
	b.entries = append(b.entries, entry)
	b.counts[resType]++
	if track {
		b.targetRefs = append(b.targetRefs, ref)
	}
}

func (b *fhirBuilder) addOrganization(org *Organization, prefix string) (string, map[string]any) {
	id, m := mapOrganization(org, prefix)
	if m != nil {
		b.upsert("Organization", id, m)
	}
	return id, m
}

func classifySection(sec *Section) string {
	for _, tpl := range sec.TemplateIDs {
		switch tpl.Root {
		case SectionProblems, SectionProblemsEntries:
			return "problems"
		case SectionAllergies, SectionAllergiesEntries:
			return "allergies"
		case SectionMeds, SectionMedsEntries:
			return "medications"
		case SectionImmunizations, SectionImmunEntries:
			return "immunizations"
		case SectionResults, SectionResultsEntries:
			return "results"
		case SectionVitals, SectionVitalsEntries:
			return "vitals"
		case SectionProcedures, SectionProcEntries:
			return "procedures"
		case SectionEncounters, SectionEncEntries:
			return "encounters"
		}
	}
	switch strings.TrimSpace(sec.Code.Code) {
	case "11450-4":
		return "problems"
	case "48765-2":
		return "allergies"
	case "10160-0":
		return "medications"
	case "11369-6":
		return "immunizations"
	case "30954-2":
		return "results"
	case "8716-3":
		return "vitals"
	case "47519-4":
		return "procedures"
	case "46240-8":
		return "encounters"
	default:
		return "other"
	}
}

func sectionDefaultTitle(kind string) string {
	switch kind {
	case "problems":
		return "Problems"
	case "allergies":
		return "Allergies and Intolerances"
	case "medications":
		return "Medications"
	case "immunizations":
		return "Immunizations"
	case "results":
		return "Results"
	case "vitals":
		return "Vital Signs"
	case "procedures":
		return "Procedures"
	case "encounters":
		return "Encounters"
	default:
		return "Clinical Section"
	}
}

func (b *fhirBuilder) mapSectionEntries(
	sec *Section,
	kind string,
	patID string,
	headerEncID string,
	custodianOrgID string,
	docInstant string,
	authorRef string,
	secSeq int,
) []any {
	var refs []any
	for eIdx, entry := range sec.Entries {
		seqKey := fmt.Sprintf("%d-%d", secSeq, eIdx+1)
		switch kind {
		case "problems":
			if entry.Act != nil && entry.Act.NullFlavor == "" {
				for rIdx, er := range entry.Act.EntryRelationships {
					if er.Observation != nil && er.Observation.NullFlavor == "" && !strings.EqualFold(er.Observation.NegationInd, "true") {
						cID, cMap := mapProblemObservation(er.Observation, patID, headerEncID, seqKey+fmt.Sprintf("-%d", rIdx+1))
						if cMap != nil {
							b.upsert("Condition", cID, cMap)
							refs = append(refs, map[string]any{"reference": "Condition/" + cID})
						}
					}
				}
			} else if entry.Observation != nil && entry.Observation.NullFlavor == "" && !strings.EqualFold(entry.Observation.NegationInd, "true") {
				cID, cMap := mapProblemObservation(entry.Observation, patID, headerEncID, seqKey)
				if cMap != nil {
					b.upsert("Condition", cID, cMap)
					refs = append(refs, map[string]any{"reference": "Condition/" + cID})
				}
			}
		case "allergies":
			if entry.Act != nil && entry.Act.NullFlavor == "" {
				for rIdx, er := range entry.Act.EntryRelationships {
					if er.Observation != nil && er.Observation.NullFlavor == "" {
						aID, aMap := mapAllergyObservation(er.Observation, patID, seqKey+fmt.Sprintf("-%d", rIdx+1))
						if aMap != nil {
							b.upsert("AllergyIntolerance", aID, aMap)
							refs = append(refs, map[string]any{"reference": "AllergyIntolerance/" + aID})
						}
					}
				}
			} else if entry.Observation != nil && entry.Observation.NullFlavor == "" {
				aID, aMap := mapAllergyObservation(entry.Observation, patID, seqKey)
				if aMap != nil {
					b.upsert("AllergyIntolerance", aID, aMap)
					refs = append(refs, map[string]any{"reference": "AllergyIntolerance/" + aID})
				}
			}
		case "medications":
			if entry.SubstanceAdministration != nil && entry.SubstanceAdministration.NullFlavor == "" {
				mID, mMap := mapMedicationActivity(entry.SubstanceAdministration, patID, headerEncID, authorRef, docInstant, seqKey)
				if mMap != nil {
					b.upsert("MedicationRequest", mID, mMap)
					refs = append(refs, map[string]any{"reference": "MedicationRequest/" + mID})
				}
			}
		case "immunizations":
			if entry.SubstanceAdministration != nil && entry.SubstanceAdministration.NullFlavor == "" {
				iID, iMap, mfgID, mfgMap := mapImmunizationActivity(entry.SubstanceAdministration, patID, headerEncID, docInstant, seqKey)
				if mfgMap != nil {
					b.upsert("Organization", mfgID, mfgMap)
				}
				if iMap != nil {
					b.upsert("Immunization", iID, iMap)
					refs = append(refs, map[string]any{"reference": "Immunization/" + iID})
				}
			}
		case "results":
			if entry.Organizer != nil && entry.Organizer.NullFlavor == "" {
				var obsRefs []any
				var effDT string
				for cIdx, comp := range entry.Organizer.Components {
					if comp.Observation != nil && comp.Observation.NullFlavor == "" {
						oID, oMap := mapObservation(comp.Observation, patID, headerEncID, "laboratory", seqKey+fmt.Sprintf("-c%d", cIdx+1))
						if oMap != nil {
							b.upsert("Observation", oID, oMap)
							obsRefs = append(obsRefs, map[string]any{"reference": "Observation/" + oID})
							if effDT == "" {
								effDT, _ = oMap["effectiveDateTime"].(string)
							}
						}
					}
				}
				if len(obsRefs) > 0 || entry.Organizer.Code != nil {
					drID, drMap := mapResultOrganizer(entry.Organizer, patID, headerEncID, obsRefs, effDT, docInstant, seqKey)
					b.upsert("DiagnosticReport", drID, drMap)
					refs = append(refs, map[string]any{"reference": "DiagnosticReport/" + drID})
				}
			} else if entry.Observation != nil && entry.Observation.NullFlavor == "" {
				oID, oMap := mapObservation(entry.Observation, patID, headerEncID, "laboratory", seqKey)
				if oMap != nil {
					b.upsert("Observation", oID, oMap)
					refs = append(refs, map[string]any{"reference": "Observation/" + oID})
				}
			}
		case "vitals":
			if entry.Organizer != nil && entry.Organizer.NullFlavor == "" {
				orgEff := ""
				if entry.Organizer.EffectiveTime != nil {
					if dt, ok := ParseCDATimestamp(entry.Organizer.EffectiveTime.Value, false); ok {
						orgEff = dt
					}
				}
				refs = append(refs, b.mapVitalOrganizerComponents(entry.Organizer, patID, headerEncID, orgEff, seqKey)...)
			} else if entry.Observation != nil && entry.Observation.NullFlavor == "" {
				oID, oMap := mapObservation(entry.Observation, patID, headerEncID, "vital-signs", seqKey)
				if oMap != nil {
					b.upsert("Observation", oID, oMap)
					refs = append(refs, map[string]any{"reference": "Observation/" + oID})
				}
			}
		case "procedures":
			if entry.Procedure != nil && entry.Procedure.NullFlavor == "" {
				pID, pMap := mapProcedureAct(entry.Procedure, patID, headerEncID, seqKey)
				if pMap != nil {
					b.upsert("Procedure", pID, pMap)
					refs = append(refs, map[string]any{"reference": "Procedure/" + pID})
				}
			} else if entry.Act != nil && entry.Act.NullFlavor == "" {
				pID, pMap := mapGenericActAsProcedure(entry.Act, patID, headerEncID, seqKey)
				if pMap != nil {
					b.upsert("Procedure", pID, pMap)
					refs = append(refs, map[string]any{"reference": "Procedure/" + pID})
				}
			}
		case "encounters":
			if entry.Encounter != nil && entry.Encounter.NullFlavor == "" {
				eID, eMap := mapEncounterActivity(entry.Encounter, patID, custodianOrgID, seqKey)
				if eMap != nil {
					b.upsert("Encounter", eID, eMap)
					refs = append(refs, map[string]any{"reference": "Encounter/" + eID})
				}
			}
		}
	}
	return refs
}
