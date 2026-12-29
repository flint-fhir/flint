package store

import (
	"strings"
	"sync"
	"sync/atomic"
)

// atomicParamSet stores an immutable copy-on-write map[string]bool snapshot
// published via atomic.Pointer so hot-path readers stay lock-free and race-free
// during runtime RegisterCustomSearchParam calls.
type atomicParamSet struct {
	p atomic.Pointer[map[string]bool]
}

func newAtomicParamSet(initial map[string]bool) *atomicParamSet {
	s := &atomicParamSet{}
	s.p.Store(&initial)
	return s
}

func (s *atomicParamSet) has(code string) bool {
	m := s.p.Load()
	return m != nil && (*m)[code]
}

// add publishes a copy of the map containing code. Callers must hold customSearchParamMu.
func (s *atomicParamSet) add(code string) {
	cur := *s.p.Load()
	if cur[code] {
		return
	}
	next := cloneBoolMapWithKey(cur, code)
	s.p.Store(&next)
}

var (
	knownStringSearchParams = newAtomicParamSet(map[string]bool{
		"family": true, "given": true, "name": true,
		"address": true, "address-city": true, "address-state": true,
		"address-postalcode": true, "address-country": true,
		"phonetic": true, "lot-number": true, "series": true,
		"title": true, "description": true, "udi-carrier": true, "device-name": true,
		"value-string": true, "drug-name": true,
	})
	knownTokenSearchParams = newAtomicParamSet(map[string]bool{
		"identifier": true, "gender": true, "active": true,
		"email": true, "phone": true, "telecom": true, "language": true,
		"deceased": true, "status": true, "code": true,
		"component-code": true, "combo-code": true,
		"category": true, "type": true, "class": true,
		"plan-type": true, "coverage-type": true,
		"service-category": true, "service-type": true,
		"doseform": true, "dose-form": true,
		"pharmacy-benefit-type": true, "drug-tier": true,
		"clinical-status": true, "verification-status": true,
		"lifecycle-status": true, "docstatus": true, "mode": true,
		"intent": true, "priority": true, "criticality": true,
		"severity": true, "manifestation": true, "route": true,
		"reason-code": true, "conclusion": true, "vaccine-code": true,
		"status-reason": true, "target-disease": true,
		"intended-performertype": true, "performer-type": true,
		"address-use": true, "telecom-use": true,
		"accession": true, "bodysite": true, "specialty": true,
		"role": true, "relationship": true, "subscriber-id": true,
		"value-concept": true, "component-value-concept": true, "combo-value-concept": true,
		"race": true, "ethnicity": true, "birthsex": true, "marital-status": true,
		"indigenous-status": true, "gender-identity": true,
		"do-not-perform": true, "event": true, "topic": true,
		"contenttype": true,
		"_tag":        true, "_security": true,
	})
	knownRefSearchParams = newAtomicParamSet(map[string]bool{
		"organization": true, "general-practitioner": true,
		"subject": true, "patient": true, "beneficiary": true, "encounter": true,
		"performer": true, "asserter": true, "recorder": true,
		"participant": true, "requester": true, "medication": true,
		"intended-dispenser": true, "intended-performer": true,
		"based-on": true, "location": true, "part-of": true, "partof": true,
		"reason-reference": true, "result": true, "results-interpreter": true,
		"specimen": true, "collector": true, "media": true, "manufacturer": true,
		"reaction": true, "endpoint": true, "instantiates-canonical": true,
		"target": true, "agent": true, "author": true, "custodian": true,
		"authenticator": true, "relates-to": true,
		"payor": true, "subscriber": true, "practitioner": true, "device": true,
		"questionnaire": true, "source": true, "care-team": true, "goal": true,
		"focus": true, "owner": true, "for": true, "actor": true,
		"item": true, "member": true, "entity": true, "service-provider": true,
		"administered-by": true, "owned-by": true, "coverage-area": true,
		"primary-organization": true, "participating-organization": true,
		"service": true, "healthcare-service": true, "network": true,
		"formulary": true, "formulary-coverage": true,
		"provider": true, "insurer": true, "payee": true, "coverage": true,
		"enterer": true, "facility": true, "claim": true, "request": true, "requestor": true,
	})
	knownDateSearchParams = newAtomicParamSet(map[string]bool{
		"birthdate": true, "death-date": true, "date": true, "onset-date": true, "abatement-date": true,
		"authoredon": true, "authored": true, "issued": true, "last-date": true,
		"collected": true, "period": true, "recorded": true, "created": true,
		"indexed": true, "target-date": true, "start-date": true,
		"occurrence": true, "whenhandedover": true, "whenprepared": true,
		"value-date":   true,
		"service-date": true, "service-start-date": true, "billable-period-start": true,
		"recorded-date": true, "effective-time": true, "effective": true,
	})
	knownQuantitySearchParams = newAtomicParamSet(map[string]bool{
		"value-quantity":           true,
		"component-value-quantity": true,
		"combo-value-quantity":     true,
	})
	knownCompositeTokenQuantityParams = map[string]bool{
		"code-value-quantity":           true,
		"component-code-value-quantity": true,
		"combo-code-value-quantity":     true,
	}
	knownCompositeTokenTokenParams = map[string]bool{
		"code-value-concept":           true,
		"component-code-value-concept": true,
		"combo-code-value-concept":     true,
	}
	knownCompositeTokenDateParams = map[string]bool{
		"code-value-date": true,
	}
	knownCompositeTokenStringParams = map[string]bool{
		"code-value-string": true,
	}
	knownURISearchParams = newAtomicParamSet(map[string]bool{
		"url":              true,
		"system":           true,
		"source-uri":       true,
		"target-uri":       true,
		"instantiates-uri": true,
		"definition":       true,
		"_profile":         true,
		"_source":          true,
	})
	knownControlUnderscoreParams = map[string]bool{
		"_id": true, "_lastUpdated": true, "_tag": true, "_profile": true,
		"_security": true, "_source": true, "_text": true, "_content": true,
		"_list": true, "_has": true, "_type": true, "_sort": true,
		"_count": true, "_offset": true, "_include": true, "_revinclude": true,
		"_summary": true, "_total": true, "_elements": true, "_contained": true,
		"_containedType": true, "_format": true, "_pretty": true, "_filter": true,
		"_cascade": true,
	}
)

// CustomSearchParamDef describes a runtime-registered FHIR R4 SearchParameter.
type CustomSearchParamDef struct {
	ID          string   // Resource ID of the SearchParameter
	URL         string   // Canonical URL
	Code        string   // Query parameter name (e.g., "race", "ethnicity", "birthsex", "eye-color")
	Base        []string // Target resource types (e.g., ["Patient"])
	Type        string   // "string", "token", "date", "quantity", "reference", "uri"
	Expression  string   // FHIRPath expression (e.g., "Patient.extension.where(url='...')" or "Patient.maritalStatus")
	Description string
}

var (
	customSearchParamMu     sync.RWMutex
	customSearchParamsByID  = map[string]CustomSearchParamDef{}
	builtinUSCoreExtensions = []CustomSearchParamDef{
		{
			ID:          "us-core-race",
			URL:         "http://hl7.org/fhir/us/core/SearchParameter/us-core-race",
			Code:        "race",
			Base:        []string{"Patient"},
			Type:        "token",
			Expression:  "Patient.extension.where(url = 'http://hl7.org/fhir/us/core/StructureDefinition/us-core-race')",
			Description: "Returns patients with a race extension matching the specified code.",
		},
		{
			ID:          "us-core-ethnicity",
			URL:         "http://hl7.org/fhir/us/core/SearchParameter/us-core-ethnicity",
			Code:        "ethnicity",
			Base:        []string{"Patient"},
			Type:        "token",
			Expression:  "Patient.extension.where(url = 'http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity')",
			Description: "Returns patients with an ethnicity extension matching the specified code.",
		},
		{
			ID:          "us-core-birthsex",
			URL:         "http://hl7.org/fhir/us/core/SearchParameter/us-core-birthsex",
			Code:        "birthsex",
			Base:        []string{"Patient"},
			Type:        "token",
			Expression:  "Patient.extension.where(url = 'http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex')",
			Description: "Returns patients with a birthsex extension matching the specified code.",
		},
		{
			ID:          "plannet-practitionerrole-network",
			URL:         "http://hl7.org/fhir/us/davinci-pdex-plan-net/SearchParameter/practitionerrole-network",
			Code:        "network",
			Base:        []string{"PractitionerRole"},
			Type:        "reference",
			Expression:  "PractitionerRole.extension.where(url='http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/network-reference')",
			Description: "Select PractitionerRoles where the practitioner is a member of the specified health insurance network.",
		},
		{
			ID:          "plannet-organization-coverage-area",
			URL:         "http://hl7.org/fhir/us/davinci-pdex-plan-net/SearchParameter/organization-coverage-area",
			Code:        "coverage-area",
			Base:        []string{"Organization"},
			Type:        "reference",
			Expression:  "Organization.extension.where(url='http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/location-reference')",
			Description: "Select health insurance provider networks available in a region described by the specified location.",
		},
		{
			ID:          "usdf-insuranceplan-formulary-coverage",
			URL:         "http://hl7.org/fhir/us/davinci-drug-formulary/SearchParameter/InsurancePlan-formulary-coverage",
			Code:        "formulary-coverage",
			Base:        []string{"InsurancePlan"},
			Type:        "reference",
			Expression:  "InsurancePlan.coverage.extension.where(url='http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyReference-extension')",
			Description: "Select Payer InsurancePlans referencing a Drug Formulary InsurancePlan.",
		},
		{
			ID:          "usdf-basic-formulary",
			URL:         "http://hl7.org/fhir/us/davinci-drug-formulary/SearchParameter/Basic-formulary",
			Code:        "formulary",
			Base:        []string{"Basic"},
			Type:        "reference",
			Expression:  "Basic.extension.where(url='http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyReference-extension')",
			Description: "Select FormularyItem Basic resources belonging to a Drug Formulary InsurancePlan.",
		},
		{
			ID:          "usdf-basic-status",
			URL:         "http://hl7.org/fhir/us/davinci-drug-formulary/SearchParameter/Basic-status",
			Code:        "status",
			Base:        []string{"Basic"},
			Type:        "token",
			Expression:  "Basic.extension.where(url='http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-AvailabilityStatus-extension')",
			Description: "Select FormularyItem Basic resources by availability status.",
		},
		{
			ID:          "usdf-basic-period",
			URL:         "http://hl7.org/fhir/us/davinci-drug-formulary/SearchParameter/Basic-period",
			Code:        "period",
			Base:        []string{"Basic"},
			Type:        "date",
			Expression:  "Basic.extension.where(url='http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-AvailabilityPeriod-extension')",
			Description: "Select FormularyItem Basic resources by availability period.",
		},
		{
			ID:          "usdf-basic-pharmacy-benefit-type",
			URL:         "http://hl7.org/fhir/us/davinci-drug-formulary/SearchParameter/Basic-pharmacy-benefit-type",
			Code:        "pharmacy-benefit-type",
			Base:        []string{"Basic"},
			Type:        "token",
			Expression:  "Basic.extension.where(url='http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-PharmacyBenefitType-extension')",
			Description: "Select FormularyItem Basic resources by pharmacy benefit type.",
		},
		{
			ID:          "usdf-basic-drug-tier",
			URL:         "http://hl7.org/fhir/us/davinci-drug-formulary/SearchParameter/Basic-drug-tier",
			Code:        "drug-tier",
			Base:        []string{"Basic"},
			Type:        "token",
			Expression:  "Basic.extension.where(url='http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-DrugTierID-extension')",
			Description: "Select FormularyItem Basic resources by drug tier.",
		},
		{
			ID:          "usdf-medicationknowledge-drug-name",
			URL:         "http://hl7.org/fhir/us/davinci-drug-formulary/SearchParameter/MedicationKnowledge-drug-name",
			Code:        "drug-name",
			Base:        []string{"MedicationKnowledge"},
			Type:        "string",
			Expression:  "MedicationKnowledge.code.coding.display | MedicationKnowledge.synonym",
			Description: "Select FormularyDrug MedicationKnowledge resources by display name or synonym.",
		},
		{
			ID:          "us-quality-core-devicerequest-do-not-perform",
			URL:         "http://hl7.org/fhir/us/qicore/SearchParameter/devicerequest-do-not-perform",
			Code:        "do-not-perform",
			Base:        []string{"DeviceRequest"},
			Type:        "token",
			Expression:  "DeviceRequest.modifierExtension.where(url='http://hl7.org/fhir/5.0/StructureDefinition/extension-DeviceRequest.doNotPerform')",
			Description: "Select DeviceRequest resources by R5 backport doNotPerform modifierExtension.",
		},
		{
			ID:          "au-core-patient-indigenous-status",
			URL:         "http://hl7.org.au/fhir/core/SearchParameter/au-core-patient-indigenous-status",
			Code:        "indigenous-status",
			Base:        []string{"Patient"},
			Type:        "token",
			Expression:  "Patient.extension.where(url='http://hl7.org.au/fhir/StructureDefinition/indigenous-status')",
			Description: "Select patients with an Australian indigenous-status extension matching the specified coding.",
		},
		{
			ID:          "au-core-patient-gender-identity",
			URL:         "http://hl7.org.au/fhir/core/SearchParameter/au-core-patient-gender-identity",
			Code:        "gender-identity",
			Base:        []string{"Patient"},
			Type:        "token",
			Expression:  "Patient.extension.where(url='http://hl7.org/fhir/StructureDefinition/individual-genderIdentity')",
			Description: "Select patients with a gender-identity extension matching the specified coding.",
		},
	}
)

func cloneBoolMapWithKey(src map[string]bool, key string) map[string]bool {
	dst := make(map[string]bool, len(src)+1)
	for k, v := range src {
		dst[k] = v
	}
	dst[key] = true
	return dst
}

// RegisterCustomSearchParam registers a custom FHIR R4 SearchParameter definition at runtime,
// making its code searchable, validated, and dynamically extracted across its base resource types.
func RegisterCustomSearchParam(def CustomSearchParamDef) {
	def.Code = strings.TrimSpace(def.Code)
	def.Type = strings.ToLower(strings.TrimSpace(def.Type))
	def.Expression = strings.TrimSpace(def.Expression)
	if def.Code == "" || def.Type == "" {
		return
	}
	key := strings.TrimSpace(def.ID)
	if key == "" {
		key = strings.Join(def.Base, ",") + ":" + def.Code
	}

	customSearchParamMu.Lock()
	defer customSearchParamMu.Unlock()
	customSearchParamsByID[key] = def

	switch def.Type {
	case "string":
		knownStringSearchParams.add(def.Code)
	case "token":
		knownTokenSearchParams.add(def.Code)
	case "date":
		knownDateSearchParams.add(def.Code)
	case "quantity":
		knownQuantitySearchParams.add(def.Code)
	case "reference":
		knownRefSearchParams.add(def.Code)
	case "uri":
		knownURISearchParams.add(def.Code)
	}
}

// UnregisterCustomSearchParam removes a custom SearchParameter by its resource ID or code.
func UnregisterCustomSearchParam(idOrCode string) {
	idOrCode = strings.TrimSpace(idOrCode)
	if idOrCode == "" {
		return
	}
	customSearchParamMu.Lock()
	defer customSearchParamMu.Unlock()
	delete(customSearchParamsByID, idOrCode)
	for k, def := range customSearchParamsByID {
		if def.ID == idOrCode || def.Code == idOrCode {
			delete(customSearchParamsByID, k)
		}
	}
}

// CustomSearchParamsForType returns all built-in US Core extension SearchParameters and
// runtime-registered custom SearchParameters applicable to resType.
func CustomSearchParamsForType(resType string) []CustomSearchParamDef {
	var out []CustomSearchParamDef
	seenCode := make(map[string]bool)
	for _, b := range builtinUSCoreExtensions {
		for _, base := range b.Base {
			if strings.EqualFold(base, resType) || base == "Resource" || base == "DomainResource" {
				out = append(out, b)
				seenCode[b.Code] = true
				break
			}
		}
	}
	customSearchParamMu.RLock()
	defer customSearchParamMu.RUnlock()
	for _, def := range customSearchParamsByID {
		for _, base := range def.Base {
			if strings.EqualFold(base, resType) || base == "Resource" || base == "DomainResource" {
				if seenCode[def.Code] {
					for i := range out {
						if out[i].Code == def.Code {
							out[i] = def
							break
						}
					}
				} else {
					out = append(out, def)
					seenCode[def.Code] = true
				}
				break
			}
		}
	}
	return out
}
