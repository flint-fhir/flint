package server

func capabilityRestOperations() []map[string]any {
	return []map[string]any{
		{
			"name":       "validate",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-validate",
		},
		{
			"name":       "graph",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-graph",
		},
		{
			"name":       "everything",
			"definition": "http://hl7.org/fhir/OperationDefinition/Patient-everything",
		},
		{
			"name":       "summary",
			"definition": "http://hl7.org/fhir/uv/ips/OperationDefinition/summary",
		},
		{
			"name":       "docref",
			"definition": "http://hl7.org/fhir/us/core/OperationDefinition/docref",
		},
		{
			"name":       "provenance",
			"definition": "http://flint.fhir.org/OperationDefinition/Resource-provenance",
		},
		{
			"name":       "document",
			"definition": "http://hl7.org/fhir/OperationDefinition/Composition-document",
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
			"name":       "submit",
			"definition": "http://hl7.org/fhir/OperationDefinition/Claim-submit",
		},
		{
			"name":       "populate",
			"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/Questionnaire-populate",
		},
		{
			"name":       "extract",
			"definition": "http://hl7.org/fhir/uv/sdc/OperationDefinition/QuestionnaireResponse-extract",
		},
		{
			"name":       "evaluate-measure",
			"definition": "http://hl7.org/fhir/OperationDefinition/Measure-evaluate-measure",
		},
		{
			"name":       "care-gaps",
			"definition": "http://hl7.org/fhir/us/davinci-deqm/OperationDefinition/care-gaps",
		},
		{
			"name":       "meta",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-meta",
		},
		{
			"name":       "meta-add",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-meta-add",
		},
		{
			"name":       "meta-delete",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-meta-delete",
		},
		{
			"name":       "export",
			"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/export",
		},
		{
			"name":       "import",
			"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/import",
		},
		{
			"name":       "purge",
			"definition": "http://hl7.org/fhir/OperationDefinition/Patient-purge",
		},
		{
			"name":       "expunge",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-expunge",
		},
		{
			"name":       "reindex",
			"definition": "http://flint.fhir.org/OperationDefinition/Resource-reindex",
		},
		{
			"name":       "apply",
			"definition": "http://hl7.org/fhir/OperationDefinition/PlanDefinition-apply",
		},
		{
			"name":       "diff",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-diff",
		},
		{
			"name":       "expand",
			"definition": "http://hl7.org/fhir/OperationDefinition/ValueSet-expand",
		},
		{
			"name":       "validate-code",
			"definition": "http://hl7.org/fhir/OperationDefinition/ValueSet-validate-code",
		},
		{
			"name":       "lookup",
			"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-lookup",
		},
		{
			"name":       "subsumes",
			"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-subsumes",
		},
		{
			"name":       "translate",
			"definition": "http://hl7.org/fhir/OperationDefinition/ConceptMap-translate",
		},
		{
			"name":       "closure",
			"definition": "http://hl7.org/fhir/OperationDefinition/ConceptMap-closure",
		},
		{
			"name":       "versions",
			"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-versions",
		},
		{
			"name":       "data-requirements",
			"definition": "http://hl7.org/fhir/OperationDefinition/Library-data-requirements",
		},
		{
			"name":       "fhirpath",
			"definition": "http://flint.fhir.org/OperationDefinition/Resource-fhirpath",
		},
		{
			"name":       "events",
			"definition": "http://hl7.org/fhir/uv/subscriptions-backport/OperationDefinition/backport-subscription-events",
		},
		{
			"name":       "bind-ws",
			"definition": "http://hl7.org/fhir/uv/subscriptions-backport/OperationDefinition/backport-subscription-get-ws-binding-token",
		},
		{
			"name":       "subscriptions-ws",
			"definition": "http://flint.fhir.org/OperationDefinition/Subscription-websocket",
		},
		{
			"name":       "collect-data",
			"definition": "http://hl7.org/fhir/OperationDefinition/Measure-collect-data",
		},
		{
			"name":       "submit-data",
			"definition": "http://hl7.org/fhir/OperationDefinition/Measure-submit-data",
		},
		{
			"name":       "add",
			"definition": "http://hl7.org/fhir/OperationDefinition/Group-add",
		},
		{
			"name":       "remove",
			"definition": "http://hl7.org/fhir/OperationDefinition/Group-remove",
		},
		{
			"name":       "lastn",
			"definition": "http://hl7.org/fhir/OperationDefinition/Observation-lastn",
		},
		{
			"name":       "stats",
			"definition": "http://hl7.org/fhir/OperationDefinition/Observation-stats",
		},
		{
			"name":       "merge",
			"definition": "http://hl7.org/fhir/OperationDefinition/Patient-merge",
		},
		{
			"name":       "find",
			"definition": "http://fhir.org/guides/argonaut/scheduling/OperationDefinition/appointment-find",
		},
		{
			"name":       "hold",
			"definition": "http://fhir.org/guides/argonaut/scheduling/OperationDefinition/appointment-hold",
		},
		{
			"name":       "book",
			"definition": "http://fhir.org/guides/argonaut/scheduling/OperationDefinition/appointment-book",
		},
		{
			"name":       "subset",
			"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-subset",
		},
		{
			"name":       "implements",
			"definition": "http://hl7.org/fhir/OperationDefinition/CapabilityStatement-implements",
		},
		{
			"name":       "snapshot",
			"definition": "http://hl7.org/fhir/OperationDefinition/StructureDefinition-snapshot",
		},
		{
			"name":       "process-message",
			"definition": "http://hl7.org/fhir/OperationDefinition/MessageHeader-process-message",
		},
		{
			"name":       "transform",
			"definition": "http://hl7.org/fhir/OperationDefinition/StructureMap-transform",
		},
		{
			"name":       "preferred-id",
			"definition": "http://hl7.org/fhir/OperationDefinition/NamingSystem-preferred-id",
		},
		{
			"name":       "inquire",
			"definition": "http://hl7.org/fhir/us/davinci-pas/OperationDefinition/Claim-inquiry",
		},
		{
			"name":       "package",
			"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/questionnaire-package",
		},
		{
			"name":       "find-matches",
			"definition": "http://hl7.org/fhir/OperationDefinition/CodeSystem-find-matches",
		},
		{
			"name":       "convert",
			"definition": "http://hl7.org/fhir/OperationDefinition/Resource-convert",
		},
		{
			"name":       "submit-attachment",
			"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/submit-attachment",
		},
		{
			"name":       "evaluate",
			"definition": "http://hl7.org/fhir/uv/cpg/OperationDefinition/cpg-library-evaluate",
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
			"name":       "evaluate-eligibility",
			"definition": "http://flint.fhir.org/OperationDefinition/ResearchStudy-evaluate-eligibility",
		},
		{
			"name":       "predetermine",
			"definition": "http://hl7.org/fhir/OperationDefinition/Claim-predetermine",
		},
		{
			"name":       "evaluate-risk-condition-category",
			"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/evaluate-risk-condition-category",
		},
		{
			"name":       "crd",
			"definition": "http://hl7.org/fhir/us/davinci-crd/OperationDefinition/crd",
		},
		{
			"name":       "immds-forecast",
			"definition": "http://hl7.org/fhir/us/immds/OperationDefinition/immds-forecast",
		},
		{
			"name":       "gfe-submit",
			"definition": "http://hl7.org/fhir/us/davinci-pct/OperationDefinition/gfe-submit",
		},
		{
			"name":       "member-add",
			"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-add",
		},
		{
			"name":       "member-remove",
			"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-remove",
		},
		{
			"name":       "confirm-attribution-list",
			"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/confirm-attribution-list",
		},
		{
			"name":       "check-interactions",
			"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-check-interactions",
		},
		{
			"name":       "process-notification",
			"definition": "http://hl7.org/fhir/us/davinci-notifications/OperationDefinition/process-notification",
		},
		{
			"name":       "ihe-pix",
			"definition": "https://profiles.ihe.net/ITI/PIXm/OperationDefinition/IHE.PIXm.pix",
		},
		{
			"name":       "collect-specimen",
			"definition": "http://flint.fhir.org/OperationDefinition/ServiceRequest-collect-specimen",
		},
		{
			"name":       "bulk-member-match",
			"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/BulkMemberMatch",
		},
		{
			"name":       "davinci-data-export",
			"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/DavinciDataExport",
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
			"name":       "dispense",
			"definition": "http://flint.fhir.org/OperationDefinition/MedicationRequest-dispense",
		},
		{
			"name":       "find-providers",
			"definition": "http://hl7.org/fhir/us/davinci-pdex-plan-net/OperationDefinition/find-providers",
		},
		{
			"name":       "find-services",
			"definition": "http://hl7.org/fhir/us/davinci-pdex-plan-net/OperationDefinition/find-services",
		},
		{
			"name":       "sdoh-referral",
			"definition": "http://hl7.org/fhir/us/sdoh-clinicalcare/OperationDefinition/sdoh-referral",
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
			"name":       "carin-bb-summary",
			"definition": "http://hl7.org/fhir/us/carin-bb/OperationDefinition/carin-bb-summary",
		},
		{
			"name":       "ecr-report",
			"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/Encounter-ecr-report",
		},
		{
			"name":       "ersd-lookup",
			"definition": "http://hl7.org/fhir/us/ecr/OperationDefinition/ersd-lookup",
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
			"name":       "stage-cancer",
			"definition": "http://hl7.org/fhir/us/mcode/OperationDefinition/Condition-stage-cancer",
		},
		{
			"name":       "formulary-lookup",
			"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/MedicationKnowledge-formulary-lookup",
		},
		{
			"name":       "formulary-coverage",
			"definition": "http://hl7.org/fhir/us/davinci-drug-formulary/OperationDefinition/Coverage-formulary-coverage",
		},
		{
			"name":       "iti-65",
			"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.ProvideBundle",
		},
		{
			"name":       "iti-67",
			"definition": "https://profiles.ihe.net/ITI/MHD/OperationDefinition/IHE.MHD.FindDocumentReferences",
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
			"name":       "pacio-assess",
			"definition": "http://hl7.org/fhir/us/pacio-fs/OperationDefinition/pacio-assess",
		},
		{
			"name":       "nhsn-hai-report",
			"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Encounter-nhsn-hai-report",
		},
		{
			"name":       "nhsn-acute-care",
			"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Measure-nhsn-acute-care",
		},
		{
			"name":       "ra-evaluate-risk",
			"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/MeasureReport-ra-evaluate-risk",
		},
		{
			"name":       "ra-coding-gap-report",
			"definition": "http://hl7.org/fhir/us/davinci-ra/OperationDefinition/Patient-ra-coding-gap-report",
		},
		{
			"name":       "cdex-submit-attachment",
			"definition": "http://hl7.org/fhir/us/davinci-cdex/OperationDefinition/Task-cdex-submit-attachment",
		},
		{
			"name":       "nhsn-dqm-evaluate",
			"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Measure-nhsn-dqm-evaluate",
		},
		{
			"name":       "nhsn-ach-summary",
			"definition": "http://hl7.org/fhir/us/nhsn-dqm/OperationDefinition/Patient-nhsn-ach-summary",
		},
		{
			"name":       "dtr-questionnaire-package",
			"definition": "http://hl7.org/fhir/us/davinci-dtr/OperationDefinition/Questionnaire-dtr-questionnaire-package",
		},
		{
			"name":       "pas-inquire",
			"definition": "http://hl7.org/fhir/us/davinci-pas/OperationDefinition/Claim-pas-inquire",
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
			"name":       "ndh-verify",
			"definition": "http://hl7.org/fhir/us/ndh/OperationDefinition/VerificationResult-ndh-verify",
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
		{
			"name":       "pdex-provider-member-match",
			"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Group-pdex-provider-member-match",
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
			"name":       "run",
			"definition": "http://hl7.org/fhir/uv/sql-on-fhir/OperationDefinition/ViewDefinition-run",
		},
		{
			"name":       "sql",
			"definition": "http://flint.fhir.org/OperationDefinition/ViewDefinition-sql",
		},
		{
			"name":       "sync-analytics",
			"definition": "http://flint.fhir.org/OperationDefinition/System-sync-analytics",
		},
		{
			"name":       "install-ig",
			"definition": "http://flint.fhir.org/OperationDefinition/System-install-ig",
		},
		{
			"name":       "igs",
			"definition": "http://flint.fhir.org/OperationDefinition/System-igs",
		},
		{
			"name":       "ingest-hl7v2",
			"definition": "http://flint.fhir.org/OperationDefinition/System-ingest-hl7v2",
		},
		{
			"name":       "import-ccda",
			"definition": "http://flint.fhir.org/OperationDefinition/System-import-ccda",
		},
		{
			"name":       "ccda",
			"definition": "http://flint.fhir.org/OperationDefinition/Patient-ccda",
		},
	}
}
