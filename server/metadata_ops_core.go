package server

func applyUSCoreResourceOperations(rt string, entry map[string]any) {
	switch rt {
	case "Patient":
		entry["operation"] = []map[string]string{
			{
				"name":       "everything",
				"definition": "http://hl7.org/fhir/OperationDefinition/Patient-everything",
			},
			{
				"name":       "summary",
				"definition": "http://hl7.org/fhir/uv/ips/OperationDefinition/summary",
			},
			{
				"name":       "match",
				"definition": "http://hl7.org/fhir/OperationDefinition/Patient-match",
			},
			{
				"name":       "member-match",
				"definition": "http://hl7.org/fhir/us/davinci-hrex/OperationDefinition/member-match",
			},
			{
				"name":       "export",
				"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/patient-export",
			},
			{
				"name":       "purge",
				"definition": "http://hl7.org/fhir/OperationDefinition/Patient-purge",
			},
			{
				"name":       "merge",
				"definition": "http://hl7.org/fhir/OperationDefinition/Patient-merge",
			},
			{
				"name":       "health-cards-issue",
				"definition": "http://hl7.org/fhir/uv/shc-vaccination/OperationDefinition/Patient-i-health-cards-issue",
			},
			{
				"name":       "pcde",
				"definition": "http://hl7.org/fhir/us/davinci-pcde/OperationDefinition/PCDE",
			},
			{
				"name":       "immds-forecast",
				"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/immds-forecast",
			},
			{
				"name":       "gfe",
				"definition": "http://hl7.org/fhir/us/davinci-pct/OperationDefinition/gfe-submit",
			},
			{
				"name":       "ihe-pix",
				"definition": "https://profiles.ihe.net/ITI/PIXm/OperationDefinition/IHE.PIXm.pix",
			},
			{
				"name":       "bulk-member-match",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/BulkMemberMatch",
			},
			{
				"name":       "sdoh-summary",
				"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/sdoh-summary",
			},
			{
				"name":       "carin-bb",
				"definition": "http://hl7.org/fhir/us/carin-bb/OperationDefinition/carin-bb",
			},
			{
				"name":       "decease",
				"definition": "http://hl7.org/fhir/us/vrdr/OperationDefinition/Patient-decease",
			},
			{
				"name":       "mcode-summary",
				"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Patient-mcode-summary",
			},
			{
				"name":       "find-subject-variants",
				"definition": "http://hl7.org/fhir/uv/genomics-reporting/OperationDefinition/find-subject-variants",
			},
			{
				"name":       "find-subject-tx-implications",
				"definition": "http://hl7.org/fhir/uv/genomics-reporting/OperationDefinition/find-subject-tx-implications",
			},
			{
				"name":       "pacio-summary",
				"definition": "http://hl7.org/fhir/us/pacio-fs/OperationDefinition/pacio-summary",
			},
			{
				"name":       "birth-report",
				"definition": "http://hl7.org/fhir/us/bfdr/OperationDefinition/Patient-birth-report",
			},
			{
				"name":       "ihe-pdqm",
				"definition": "https://profiles.ihe.net/ITI/PDQm/OperationDefinition/IHE.PDQm.match",
			},
			{
				"name":       "physical-activity-summary",
				"definition": "http://hl7.org/fhir/us/physical-activity/OperationDefinition/Patient-physical-activity-summary",
			},
			{
				"name":       "adi-record",
				"definition": "http://hl7.org/fhir/us/pacio-adi/OperationDefinition/Patient-adi-record",
			},
			{
				"name":       "ra-coding-gaps",
				"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/Patient-coding-gaps",
			},
			{
				"name":       "pdex-WriteData",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-WriteData",
			},
			{
				"name":       "record-occupation",
				"definition": "http://hl7.org/fhir/us/odh/OperationDefinition/Patient-record-occupation",
			},
			{
				"name":       "odh-summary",
				"definition": "http://hl7.org/fhir/us/odh/OperationDefinition/Patient-odh-summary",
			},
			{
				"name":       "cancer-registry-report",
				"definition": "http://hl7.org/fhir/us/central-cancer-registry-reporting/OperationDefinition/Patient-cancer-registry-report",
			},
			{
				"name":       "pacio-cognitive-assess",
				"definition": "http://hl7.org/fhir/us/pacio-cs/OperationDefinition/Patient-pacio-cognitive-assess",
			},
			{
				"name":       "pacio-cognitive-summary",
				"definition": "http://hl7.org/fhir/us/pacio-cs/OperationDefinition/Patient-pacio-cognitive-summary",
			},
			{
				"name":       "idi-match",
				"definition": "http://hl7.org/fhir/us/identity-matching/OperationDefinition/Patient-idi-match",
			},
			{
				"name":       "pacio-pfe-record",
				"definition": "http://hl7.org/fhir/us/pacio-pfe/OperationDefinition/Patient-pacio-pfe-record",
			},
			{
				"name":       "pacio-pfe-summary",
				"definition": "http://hl7.org/fhir/us/pacio-pfe/OperationDefinition/Patient-pacio-pfe-summary",
			},
			{
				"name":       "mcode-radiotherapy-summary",
				"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Patient-mcode-radiotherapy-summary",
			},
			{
				"name":       "iis-history",
				"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/Patient-iis-history",
			},
			{
				"name":       "mcode-genomics-summary",
				"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Patient-mcode-genomics-summary",
			},
			{
				"name":       "nbs-summary",
				"definition": "http://hl7.org/fhir/us/newborn-screening/OperationDefinition/Patient-nbs-summary",
			},
			{
				"name":       "ecr-summary",
				"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Patient-ecr-summary",
			},
			{
				"name":       "elr-summary",
				"definition": "http://hl7.org/fhir/us/elr/OperationDefinition/Patient-elr-summary",
			},
			{
				"name":       "rtpbc-summary",
				"definition": "http://hl7.org/fhir/us/carin-rtpbc/OperationDefinition/Patient-rtpbc-summary",
			},
			{
				"name":       "nhsn-hai-summary",
				"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Patient-nhsn-hai-summary",
			},
			{
				"name":       "mcode-trial-match",
				"definition": "http://hl7.org/fhir/us/codex-clinical-trial-matching/OperationDefinition/Patient-mcode-trial-match",
			},
			{
				"name":       "ra-coding-gap-report",
				"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/Patient-ra-coding-gap-report",
			},
			{
				"name":       "nhsn-ach-summary",
				"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Patient-nhsn-ach-summary",
			},
			{
				"name":       "burden-reduction-summary",
				"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/Patient-burden-reduction-summary",
			},
			{
				"name":       "mcode-trial-summary",
				"definition": "http://hl7.org/fhir/us/codex-clinical-trial-matching/OperationDefinition/Patient-mcode-trial-summary",
			},
			{
				"name":       "pacio-splasch-summary",
				"definition": "http://hl7.org/fhir/us/pacio-splasch/OperationDefinition/Patient-pacio-splasch-summary",
			},
			{
				"name":       "vulcan-rwd-summary",
				"definition": "http://hl7.org/fhir/uv/vulcan-rwd/OperationDefinition/Patient-vulcan-rwd-summary",
			},
			{
				"name":       "codex-rttd-summary",
				"definition": "http://hl7.org/fhir/us/codex-radiation-therapy/OperationDefinition/Patient-codex-rttd-summary",
			},
			{
				"name":       "sdoh-care-bundle",
				"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/Patient-sdoh-care-bundle",
			},
			{
				"name":       "pdex-provider-everything",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-provider-everything",
			},
			{
				"name":       "pdex-payer-exchange",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-payer-exchange",
			},
			{
				"name":       "pdex-payer-summary",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Patient-pdex-payer-summary",
			},
			{
				"name":       "ccda",
				"definition": "http://flint.fhir.org/OperationDefinition/Patient-ccda",
			},
		}
	case "Location":
		entry["operation"] = []map[string]string{
			{
				"name":       "saner-capacity-summary",
				"definition": "http://hl7.org/fhir/uv/saner/OperationDefinition/Location-saner-capacity-summary",
			},
		}
	case "Immunization":
		entry["operation"] = []map[string]string{
			{
				"name":       "iis-submit",
				"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/Immunization-iis-submit",
			},
		}
	case "Procedure":
		entry["operation"] = []map[string]string{
			{
				"name":       "mcode-radiotherapy-record",
				"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Procedure-mcode-radiotherapy-record",
			},
		}
	case "Organization":
		entry["operation"] = []map[string]string{
			{
				"name":       "fast-verify",
				"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/Organization-fast-verify",
			},
			{
				"name":       "ndh-directory-summary",
				"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/Organization-ndh-directory-summary",
			},
			{
				"name":       "udap-register",
				"definition": "http://hl7.org/fhir/us/udap-security/OperationDefinition/Organization-udap-register",
			},
			{
				"name":       "udap-trust-summary",
				"definition": "http://hl7.org/fhir/us/udap-security/OperationDefinition/Organization-udap-trust-summary",
			},
		}
	case "Condition":
		entry["operation"] = []map[string]string{
			{
				"name":       "stage-cancer",
				"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Condition-stage-cancer",
			},
		}
	case "Coverage":
		entry["operation"] = []map[string]string{
			{
				"name":       "formulary-coverage",
				"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/Coverage-formulary-coverage",
			},
		}
	case "PractitionerRole":
		entry["operation"] = []map[string]string{
			{
				"name":       "find-providers",
				"definition": "http://hl7.org/fhir/us/davinci-pdex-plan-net/OperationDefinition/find-providers",
			},
		}
	case "DiagnosticReport":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate",
				"definition": "http://flint.fhir.org/OperationDefinition/DiagnosticReport-evaluate",
			},
			{
				"name":       "elr-submit",
				"definition": "http://hl7.org/fhir/us/elr/OperationDefinition/DiagnosticReport-elr-submit",
			},
			{
				"name":       "mcode-genomics-report",
				"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/DiagnosticReport-mcode-genomics-report",
			},
			{
				"name":       "nbs-submit",
				"definition": "http://hl7.org/fhir/us/newborn-screening/OperationDefinition/DiagnosticReport-nbs-submit",
			},
		}
	case "Observation":
		entry["operation"] = []map[string]string{
			{
				"name":       "lastn",
				"definition": "http://hl7.org/fhir/OperationDefinition/Observation-lastn",
			},
			{
				"name":       "stats",
				"definition": "http://hl7.org/fhir/OperationDefinition/Observation-stats",
			},
			{
				"name":       "reportable-labs",
				"definition": "http://hl7.org/fhir/us/elr/OperationDefinition/Observation-reportable-labs",
			},
			{
				"name":       "mcode-disease-status",
				"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Observation-mcode-disease-status",
			},
			{
				"name":       "pacio-splasch-record",
				"definition": "http://hl7.org/fhir/us/pacio-splasch/OperationDefinition/Observation-pacio-splasch-record",
			},
		}
	case "Encounter":
		entry["operation"] = []map[string]string{
			{
				"name":       "everything",
				"definition": "http://hl7.org/fhir/OperationDefinition/Encounter-everything",
			},
			{
				"name":       "admit",
				"definition": "http://flint.fhir.org/OperationDefinition/Encounter-admit",
			},
			{
				"name":       "transfer",
				"definition": "http://flint.fhir.org/OperationDefinition/Encounter-transfer",
			},
			{
				"name":       "discharge",
				"definition": "http://flint.fhir.org/OperationDefinition/Encounter-discharge",
			},
			{
				"name":       "ecr-report",
				"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Encounter-ecr-report",
			},
			{
				"name":       "nhsn-hai-report",
				"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Encounter-nhsn-hai-report",
			},
			{
				"name":       "pacio-timepoint",
				"definition": "http://hl7.org/fhir/us/pacio-rt/OperationDefinition/Encounter-pacio-timepoint",
			},
			{
				"name":       "pacio-timepoints",
				"definition": "http://hl7.org/fhir/us/pacio-rt/OperationDefinition/Encounter-pacio-timepoints",
			},
		}
	case "Composition":
		entry["operation"] = []map[string]string{
			{
				"name":       "document",
				"definition": "http://hl7.org/fhir/OperationDefinition/Composition-document",
			},
			{
				"name":       "bfdr-summary",
				"definition": "http://hl7.org/fhir/us/bfdr/OperationDefinition/Composition-bfdr-summary",
			},
			{
				"name":       "adi-document",
				"definition": "http://hl7.org/fhir/us/pacio-adi/OperationDefinition/Composition-adi-document",
			},
			{
				"name":       "eicr-document",
				"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Composition-eicr-document",
			},
			{
				"name":       "vrdr-document",
				"definition": "http://hl7.org/fhir/us/vrdr/OperationDefinition/Composition-vrdr-document",
			},
			{
				"name":       "bfdr-document",
				"definition": "http://hl7.org/fhir/us/bfdr/OperationDefinition/Composition-bfdr-document",
			},
			{
				"name":       "pacio-toc-bundle",
				"definition": "http://hl7.org/fhir/us/pacio-toc/OperationDefinition/Composition-pacio-toc-bundle",
			},
		}
	case "DocumentReference":
		entry["operation"] = []map[string]string{
			{
				"name":       "docref",
				"definition": "http://hl7.org/fhir/us/core/OperationDefinition/docref",
			},
			{
				"name":       "iti-67",
				"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.FindDocumentReferences",
			},
			{
				"name":       "ihe-iti-68",
				"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.RetrieveDocument",
			},
		}
	case "QuestionnaireResponse":
		entry["operation"] = []map[string]string{
			{
				"name":       "extract",
				"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/QuestionnaireResponse-extract",
			},
			{
				"name":       "pacio-assess",
				"definition": "http://hl7.org/fhir/us/pacio-fs/OperationDefinition/pacio-assess",
			},
			{
				"name":       "sdoh-assess",
				"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/QuestionnaireResponse-sdoh-assess",
			},
		}
	case "ServiceRequest":
		entry["operation"] = []map[string]string{
			{
				"name":       "crd",
				"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/crd",
			},
			{
				"name":       "collect-specimen",
				"definition": "http://flint.fhir.org/OperationDefinition/ServiceRequest-collect-specimen",
			},
			{
				"name":       "sdoh-referral",
				"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/sdoh-referral",
			},
			{
				"name":       "physical-activity-referral",
				"definition": "http://hl7.org/fhir/us/physical-activity/OperationDefinition/ServiceRequest-physical-activity-referral",
			},
			{
				"name":       "codex-rttd-plan",
				"definition": "http://hl7.org/fhir/us/codex-radiation-therapy/OperationDefinition/ServiceRequest-codex-rttd-plan",
			},
		}
	case "MedicationRequest":
		entry["operation"] = []map[string]string{
			{
				"name":       "crd",
				"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/crd",
			},
			{
				"name":       "check-interactions",
				"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-check-interactions",
			},
			{
				"name":       "dispense",
				"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-dispense",
			},
		}
	case "CarePlan":
		entry["operation"] = []map[string]string{
			{
				"name":       "evaluate",
				"definition": "http://flint.fhir.org/OperationDefinition/CarePlan-evaluate",
			},
		}
	}
}
