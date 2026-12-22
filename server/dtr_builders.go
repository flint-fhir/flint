package server

import (
	"encoding/base64"
	"fmt"

	"github.com/google/uuid"
)

// =============================================================================
// HL7 Da Vinci DTR v2.0.1 & v2.2.0 Operations:
//   - POST /fhir/r4/{tenant}/Questionnaire/$questionnaire-package
//   - POST /fhir/r4/{tenant}/Questionnaire/$next-question
//   - POST /fhir/r4/{tenant}/Questionnaire/$log-questionnaire-errors
// =============================================================================

func buildCQLExpressionWithELM(name, cqlExpr string) map[string]any {
	elmJSON := fmt.Sprintf(`{"library":{"identifier":{"id":"DTRLogic","version":"2.2.0"},"statements":{"def":[{"name":%q,"expression":{"type":"ExpressionRef","name":%q}}]}}}`, name, name)
	return map[string]any{
		"name":       name,
		"language":   "text/cql",
		"expression": cqlExpr,
		"extension": []any{
			map[string]any{
				"url": dtrAltExprExtURL,
				"valueExpression": map[string]any{
					"language":   "application/elm+json",
					"expression": elmJSON,
				},
			},
		},
	}
}

func buildCQLTextExpressionWithELM(cqlExpr string) map[string]any {
	elmJSON := fmt.Sprintf(`{"type":"ExpressionRef","name":%q}`, cqlExpr)
	return map[string]any{
		"language":   "text/cql",
		"expression": cqlExpr,
		"extension": []any{
			map[string]any{
				"url": dtrAltExprExtURL,
				"valueExpression": map[string]any{
					"language":   "application/elm+json",
					"expression": elmJSON,
				},
			},
		},
	}
}

func buildDTRLogicLibrary(fhirBase, ver string) (map[string]any, string) {
	libURL := "http://flint.health/fhir/Library/DTRLogic"
	cqlSrc := fmt.Sprintf("library DTRLogic version '%s'\nusing FHIR version '4.0.1'\ncontext Patient\ndefine \"PatientName\": 'Alice Wonderland'\ndefine \"OxygenDiagnosis\": true\ndefine \"CandidateOrders\": [DeviceRequest]\ndefine \"CalculatedFlowRate\": 2\n", ver)
	elmSrc := fmt.Sprintf(`{"library":{"identifier":{"id":"DTRLogic","version":%q},"schemaIdentifier":{"id":"urn:hl7-org:elm","version":"r1"},"statements":{"def":[{"name":"PatientName","context":"Patient","expression":{"type":"Literal","valueType":"{urn:hl7-org:elm-types:r1}String","value":"Alice Wonderland"}}]}}}`, ver)
	libMap := map[string]any{
		"resourceType": "Library",
		"id":           "dtr-logic-lib",
		"url":          libURL,
		"version":      ver,
		"name":         "DTRLogic",
		"title":        "Flint DTR Clinical Prepopulation Logic",
		"status":       "active",
		"type": map[string]any{
			"coding": []any{
				map[string]any{
					"system":  "http://terminology.hl7.org/CodeSystem/library-type",
					"code":    "logic-library",
					"display": "Logic Library",
				},
			},
		},
		"content": []any{
			map[string]any{
				"contentType": "text/cql",
				"data":        base64.StdEncoding.EncodeToString([]byte(cqlSrc)),
			},
			map[string]any{
				"contentType": "application/elm+json",
				"data":        base64.StdEncoding.EncodeToString([]byte(elmSrc)),
			},
		},
	}
	_ = fhirBase
	if ver == "2.2.0" {
		return libMap, libURL + "|" + ver
	}
	return libMap, libURL
}

func buildDTRValueSets(ver, nowISO string) (smallVS, unitVS, largeVS map[string]any) {
	smallComposeConcepts := []any{
		map[string]any{"code": "371825009", "display": "Patient continues on home oxygen"},
		map[string]any{"code": "238131007", "display": "Chronic hypoxemic respiratory failure"},
		map[string]any{"code": "13645005", "display": "Chronic obstructive lung disease"},
	}
	smallExpansionContains := []any{
		map[string]any{"system": "http://snomed.info/sct", "code": "371825009", "display": "Patient continues on home oxygen"},
		map[string]any{"system": "http://snomed.info/sct", "code": "238131007", "display": "Chronic hypoxemic respiratory failure"},
		map[string]any{"system": "http://snomed.info/sct", "code": "13645005", "display": "Chronic obstructive lung disease"},
	}
	smallVS = map[string]any{
		"resourceType": "ValueSet",
		"id":           "dtr-small-vs",
		"url":          "http://flint.health/fhir/ValueSet/dtr-small-vs",
		"version":      ver,
		"name":         "DTRHomeOxygenIndications",
		"title":        "DTR Home Oxygen Clinical Indications",
		"status":       "active",
		"compose": map[string]any{
			"include": []any{
				map[string]any{
					"system":  "http://snomed.info/sct",
					"concept": smallComposeConcepts,
				},
			},
		},
		"expansion": map[string]any{
			"identifier": "urn:uuid:" + uuid.NewString(),
			"timestamp":  nowISO,
			"total":      len(smallExpansionContains),
			"contains":   smallExpansionContains,
		},
	}

	unitComposeConcepts := []any{
		map[string]any{"code": "L/min", "display": "Liters per minute"},
		map[string]any{"code": "%", "display": "Percent"},
	}
	unitExpansionContains := []any{
		map[string]any{"system": "http://unitsofmeasure.org", "code": "L/min", "display": "Liters per minute"},
		map[string]any{"system": "http://unitsofmeasure.org", "code": "%", "display": "Percent"},
	}
	unitVS = map[string]any{
		"resourceType": "ValueSet",
		"id":           "dtr-oxygen-units",
		"url":          "http://flint.health/fhir/ValueSet/dtr-oxygen-units",
		"version":      ver,
		"name":         "DTROxygenUnits",
		"title":        "DTR Oxygen Flow Units",
		"status":       "active",
		"compose": map[string]any{
			"include": []any{
				map[string]any{
					"system":  "http://unitsofmeasure.org",
					"concept": unitComposeConcepts,
				},
			},
		},
		"expansion": map[string]any{
			"identifier": "urn:uuid:" + uuid.NewString(),
			"timestamp":  nowISO,
			"total":      len(unitExpansionContains),
			"contains":   unitExpansionContains,
		},
	}

	largeConcepts := make([]any, 0, 42)
	for i := 1; i <= 42; i++ {
		largeConcepts = append(largeConcepts, map[string]any{
			"code":    fmt.Sprintf("E%04d", 1350+i),
			"display": fmt.Sprintf("Durable Medical Equipment Oxygen Component %d", i),
		})
	}
	largeVS = map[string]any{
		"resourceType": "ValueSet",
		"id":           "dtr-large-vs",
		"url":          "http://flint.health/fhir/ValueSet/dtr-large-vs",
		"version":      ver,
		"name":         "DTRLargeDMEAccessoryCodes",
		"title":        "DTR Large DME Accessory ValueSet (Server Expandable)",
		"status":       "active",
		"compose": map[string]any{
			"include": []any{
				map[string]any{
					"system":  "https://www.cms.gov/Medicare/Coding/HCPCSReleaseCodeSets",
					"concept": largeConcepts,
				},
			},
		},
	}
	return smallVS, unitVS, largeVS
}

func buildDTRBaseRootExtensions(fhirBase, libCanon string, includePopAndVar bool) []any {
	exts := []any{
		map[string]any{
			"url":      "http://hl7.org/fhir/StructureDefinition/preferredTerminologyServer",
			"valueUrl": fhirBase,
		},
		map[string]any{
			"url":         "http://hl7.org/fhir/StructureDefinition/artifact-versionAlgorithm",
			"valueString": "semver",
		},
		map[string]any{
			"url":       "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-performerType",
			"valueCode": "Practitioner",
		},
		map[string]any{
			"url": "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/estimated-completion-time",
			"extension": []any{
				map[string]any{"url": "totalTime", "valueCode": "under-5min"},
				map[string]any{"url": "clinicalTime", "valueCode": "under-3min"},
			},
		},
		map[string]any{
			"url":       "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/questionnaireAudience",
			"valueCode": "clinical",
		},
		map[string]any{
			"url":          "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/request-specific",
			"valueBoolean": true,
		},
		map[string]any{
			"url": "http://hl7.org/fhir/StructureDefinition/questionnaire-signatureRequired",
			"valueCodeableConcept": map[string]any{
				"coding": []any{
					map[string]any{"system": "urn:iso-astm:E1762-95:2013", "code": "1.2.840.10065.1.12.1.1"},
				},
			},
		},
		map[string]any{
			"url":            "http://hl7.org/fhir/StructureDefinition/cqf-library",
			"valueCanonical": libCanon,
		},
		map[string]any{
			"url":       "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-entryMode",
			"valueCode": "random",
		},
	}
	if includePopAndVar {
		exts = append(exts,
			map[string]any{
				"url": "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-launchContext",
				"extension": []any{
					map[string]any{
						"url": "name",
						"valueCoding": map[string]any{
							"system": "http://hl7.org/fhir/uv/sdc/CodeSystem/launchContext",
							"code":   "patient",
						},
					},
					map[string]any{
						"url":       "type",
						"valueCode": "Patient",
					},
				},
			},
			map[string]any{
				"url":             "http://hl7.org/fhir/StructureDefinition/variable",
				"valueExpression": buildCQLExpressionWithELM("PatVar", "\"DTRLogic\".\"PatientName\""),
			},
			map[string]any{
				"url":             "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-itemPopulationContext",
				"valueExpression": buildCQLExpressionWithELM("OrderCtx", "\"DTRLogic\".\"CandidateOrders\""),
			},
		)
	}
	return exts
}

func buildDTRStandardQuestionnaireItems(fhirBase, ver string) []any {
	smallVSCanon := "http://flint.health/fhir/ValueSet/dtr-small-vs|" + ver
	largeVSCanon := "http://flint.health/fhir/ValueSet/dtr-large-vs|" + ver
	unitVSCanon := "http://flint.health/fhir/ValueSet/dtr-oxygen-units|" + ver
	lookupQCanon := "http://flint.health/fhir/Questionnaire/dtr-lookup|" + ver

	return []any{
		map[string]any{
			"linkId":   "grp-1",
			"prefix":   "1",
			"text":     "Home Oxygen Therapy Clinical Documentation",
			"_text":    map[string]any{"extension": []any{map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/rendering-xhtml", "valueString": "<b>Home Oxygen Therapy Clinical Documentation</b>"}}},
			"type":     "group",
			"required": true,
			"repeats":  false,
			"readOnly": false,
			"extension": []any{
				map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/questionnaire-hidden", "valueBoolean": false},
				map[string]any{
					"url": "http://hl7.org/fhir/StructureDefinition/questionnaire-itemControl",
					"valueCodeableConcept": map[string]any{
						"coding": []any{map[string]any{"system": "http://hl7.org/fhir/questionnaire-item-control", "code": "gtable"}},
					},
				},
				map[string]any{
					"url": "http://hl7.org/fhir/StructureDefinition/questionnaire-supportHyperlink",
					"extension": []any{
						map[string]any{"url": "label", "valueString": "Flint DTR Documentation"},
						map[string]any{"url": "link", "valueUri": fhirBase + "/$docs"},
					},
				},
				map[string]any{
					"url": "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-contextExpression",
					"extension": []any{
						map[string]any{
							"url":         "label",
							"valueString": "Candidate Orders",
						},
						map[string]any{
							"url":             "expression",
							"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"CandidateOrders\""),
						},
					},
				},
			},
			"item": []any{
				map[string]any{
					"linkId":   "q-patient-name",
					"prefix":   "1.1",
					"text":     "Patient Full Name",
					"type":     "string",
					"required": true,
					"repeats":  false,
					"readOnly": true,
					"extension": []any{
						map[string]any{
							"url":             "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-initialExpression",
							"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"PatientName\""),
						},
						map[string]any{
							"url":             "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-candidateExpression",
							"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"CandidateOrders\""),
						},
					},
				},
				map[string]any{
					"linkId":         "q-indication",
					"prefix":         "1.2",
					"text":           "Primary Clinical Indication for Home Oxygen",
					"type":           "choice",
					"required":       true,
					"repeats":        false,
					"readOnly":       false,
					"answerValueSet": smallVSCanon,
				},
				map[string]any{
					"linkId":         "q-dme-accessory",
					"prefix":         "1.3",
					"text":           "Supplemental Oxygen Delivery Accessory Code",
					"type":           "choice",
					"required":       false,
					"repeats":        false,
					"readOnly":       false,
					"answerValueSet": largeVSCanon,
				},
				map[string]any{
					"linkId":         "q-flow-rate",
					"prefix":         "1.4",
					"text":           "Prescribed Oxygen Flow Rate",
					"type":           "quantity",
					"enableBehavior": "all",
					"enableWhen": []any{
						map[string]any{
							"question":      "q-patient-name",
							"operator":      "exists",
							"answerBoolean": true,
						},
					},
					"required": false,
					"repeats":  false,
					"readOnly": false,
					"extension": []any{
						map[string]any{
							"url":         "http://hl7.org/fhir/StructureDefinition/questionnaire-unitOption",
							"valueCoding": map[string]any{"system": "http://unitsofmeasure.org", "code": "L/min", "display": "L/min"},
						},
						map[string]any{
							"url":            "http://hl7.org/fhir/StructureDefinition/questionnaire-unitValueSet",
							"valueCanonical": unitVSCanon,
						},
						map[string]any{
							"url":             "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-calculatedExpression",
							"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"CalculatedFlowRate\""),
						},
						map[string]any{
							"url":             "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-enableWhenExpression",
							"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"OxygenDiagnosis\""),
						},
					},
				},
				map[string]any{
					"linkId":   "q-delivery-modality",
					"prefix":   "1.5",
					"text":     "Delivery Modality Selection",
					"type":     "choice",
					"required": false,
					"repeats":  false,
					"readOnly": false,
					"answerOption": []any{
						map[string]any{
							"extension": []any{
								map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/questionnaire-optionExclusive", "valueBoolean": true},
							},
							"valueCoding": map[string]any{
								"system":  "http://snomed.info/sct",
								"code":    "336623009",
								"display": "Oxygen nasal cannula",
								"_display": map[string]any{
									"extension": []any{
										map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/rendering-xhtml", "valueString": "<span>Oxygen nasal cannula</span>"},
									},
								},
							},
						},
					},
				},
				map[string]any{
					"linkId":   "q-ordering-practitioner",
					"prefix":   "1.6",
					"text":     "Ordering Practitioner Reference",
					"type":     "reference",
					"required": false,
					"repeats":  false,
					"readOnly": false,
					"extension": []any{
						map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/questionnaire-referenceResource", "valueCode": "Practitioner"},
						map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/questionnaire-referenceProfile", "valueCanonical": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitioner|6.1.0"},
						map[string]any{"url": "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-lookupQuestionnaire", "valueCanonical": lookupQCanon},
					},
					"initial": []any{
						map[string]any{"valueReference": map[string]any{"reference": "Practitioner/prac-alice-001", "display": "Dr. Gregory House"}},
					},
				},
				map[string]any{
					"linkId":   "q-preferred-provider",
					"prefix":   "1.6a",
					"text":     "Preferred Ordering Practitioner Option",
					"type":     "choice",
					"required": false,
					"repeats":  false,
					"readOnly": false,
					"answerOption": []any{
						map[string]any{
							"valueReference": map[string]any{"reference": "Practitioner/prac-alice-001", "display": "Dr. Gregory House"},
						},
					},
				},
				map[string]any{
					"linkId":   "q-oxygen-delivery-note",
					"prefix":   "1.6b",
					"text":     "Formatted Delivery Option",
					"type":     "choice",
					"required": false,
					"repeats":  false,
					"readOnly": false,
					"answerOption": []any{
						map[string]any{
							"valueString": "Standard nasal cannula",
							"_valueString": map[string]any{
								"extension": []any{
									map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/rendering-xhtml", "valueString": "<span>Standard nasal cannula</span>"},
								},
							},
						},
					},
				},
				map[string]any{
					"linkId":   "q-supporting-pdf",
					"prefix":   "1.7",
					"text":     "Attach Arterial Blood Gas Report",
					"type":     "attachment",
					"required": false,
					"repeats":  false,
					"readOnly": false,
					"extension": []any{
						map[string]any{"url": "http://hl7.org/fhir/StructureDefinition/mimeType", "valueCode": "application/pdf"},
					},
				},
				map[string]any{
					"linkId":   "q-clinical-guide",
					"prefix":   "1.8",
					"text":     "Embedded Home Oxygen Clinical Coverage Guide",
					"type":     "reference",
					"required": false,
					"repeats":  false,
					"readOnly": true,
				},
			},
		},
	}
}

func buildDTRAdaptiveStepItem(linkID, prefix, text string, withEnableWhen bool) map[string]any {
	item := map[string]any{
		"linkId":   linkID,
		"prefix":   prefix,
		"text":     text,
		"type":     "string",
		"required": true,
		"repeats":  false,
		"readOnly": false,
		"extension": []any{
			map[string]any{
				"url":             "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-initialExpression",
				"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"PatientName\""),
			},
			map[string]any{
				"url":             "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-candidateExpression",
				"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"CandidateOrders\""),
			},
			map[string]any{
				"url": "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-contextExpression",
				"extension": []any{
					map[string]any{
						"url":         "label",
						"valueString": "Candidate Orders",
					},
					map[string]any{
						"url":             "expression",
						"valueExpression": buildCQLTextExpressionWithELM("\"DTRLogic\".\"CandidateOrders\""),
					},
				},
			},
		},
	}
	if withEnableWhen {
		item["enableBehavior"] = "all"
		item["enableWhen"] = []any{
			map[string]any{
				"question":      "q1",
				"operator":      "exists",
				"answerBoolean": true,
			},
		}
	}
	return item
}
