package hl7v2

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrUnsupportedMessageType indicates an HL7 v2 message type outside the supported clinical set.
var ErrUnsupportedMessageType = errors.New("hl7v2: unsupported message type")

// ErrMultiplePIDSegments indicates a single HL7 v2 message contained more than one PID segment.
var ErrMultiplePIDSegments = errors.New("hl7v2: multiple PID segments in a single message are not supported")

// MapOptions configures deterministic HL7 v2 -> FHIR R4 transaction Bundle mapping.
type MapOptions struct {
	Tenant              string
	DefaultSystemPrefix string
	Now                 time.Time
}

// MapResult contains the translated FHIR R4 transaction Bundle and extracted routing metadata.
type MapResult struct {
	Bundle         map[string]any
	MessageType    string
	TriggerEvent   string
	ControlID      string
	PatientID      string
	EncounterID    string
	ResourceCounts map[string]int
}

// MapToFHIRBundle translates a parsed HL7 v2.x message (ADT^A01/A03/A04/A08, ORU^R01, VXU^V04, ORM^O01)
// into an atomic, deterministic, idempotent HL7 FHIR R4 transaction Bundle with Provenance lineage.
func MapToFHIRBundle(msg *Message, opts MapOptions) (*MapResult, error) {
	if msg == nil || len(msg.Segments) == 0 {
		return nil, ErrEmptyMessage
	}
	code, trigger, _ := msg.MessageType()
	code = strings.ToUpper(strings.TrimSpace(code))
	trigger = strings.ToUpper(strings.TrimSpace(trigger))
	if code == "" {
		return nil, fmt.Errorf("%w: missing MSH-9 message code", ErrUnsupportedMessageType)
	}
	switch code {
	case "ADT", "ORU", "VXU", "ORM", "OMG", "OML":
	default:
		return nil, fmt.Errorf("%w: %s^%s", ErrUnsupportedMessageType, code, trigger)
	}

	now := opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	sysPrefix := strings.TrimRight(strings.TrimSpace(opts.DefaultSystemPrefix), "/")
	if sysPrefix == "" {
		sysPrefix = "urn:flint:hl7v2"
	}

	b := &bundleBuilder{
		sysPrefix: sysPrefix,
		now:       now,
		entries:   make([]any, 0, 16),
		seenIDs:   make(map[string]int),
		counts:    make(map[string]int),
	}

	msgKey := msg.ControlID()
	if msgKey == "" {
		msgKey = deterministicToken("msg", msg.Serialize())
	}

	// 1. Sending Facility Organization (MSH-4)
	var orgID string
	if facName := strings.TrimSpace(msg.ValFromMSH(4, 1)); facName != "" {
		facHD := strings.TrimSpace(msg.ValFromMSH(4, 2))
		orgID = deterministicID("org", facHD, facName)
		org := map[string]any{
			"resourceType": "Organization",
			"id":           orgID,
			"active":       true,
			"name":         facName,
		}
		if facHD != "" {
			org["identifier"] = []any{
				map[string]any{
					"system": normalizeAssigningAuthority(facHD, sysPrefix+"/facility"),
					"value":  facHD,
				},
			}
		}
		b.upsert("Organization", orgID, org)
	}

	// 2. Patient (PID + PD1 + NK1)
	pids := msg.SegmentsByName("PID")
	if len(pids) == 0 {
		return nil, errors.New("hl7v2: missing required PID segment")
	}
	if len(pids) > 1 {
		return nil, fmt.Errorf("%w: found %d PID segments", ErrMultiplePIDSegments, len(pids))
	}
	pid := pids[0]
	patID, patMap := b.mapPatient(pid, msg.SegmentsByName("NK1"), orgID, msgKey)
	b.upsert("Patient", patID, patMap)

	// Also emit RelatedPerson resources for NK1 segments with names
	for idx, nk1 := range msg.SegmentsByName("NK1") {
		if rpID, rpMap := b.mapRelatedPerson(nk1, patID, idx+1); rpMap != nil {
			b.upsert("RelatedPerson", rpID, rpMap)
		}
	}

	// 3. Encounter (PV1 + EVN)
	var encID string
	if pv1 := msg.Segment("PV1"); pv1 != nil {
		encID = b.mapVisit(pv1, msg.Segment("EVN"), code, trigger, patID, orgID, msgKey)
	} else if code == "ADT" {
		// Synthesize an Encounter even when PV1 is minimal/absent on ADT events
		encID = b.mapSyntheticADTEncounter(msg.Segment("EVN"), trigger, patID, orgID, msgKey)
	}

	// 4. Allergies (AL1)
	for idx, al1 := range msg.SegmentsByName("AL1") {
		if alID, alMap := b.mapAllergy(al1, patID, idx+1); alMap != nil {
			b.upsert("AllergyIntolerance", alID, alMap)
		}
	}

	// 5. Diagnoses / Problems (DG1)
	var condRefs []any
	for idx, dg1 := range msg.SegmentsByName("DG1") {
		if cID, cMap := b.mapCondition(dg1, patID, encID, idx+1); cMap != nil {
			b.upsert("Condition", cID, cMap)
			condRefs = append(condRefs, map[string]any{"reference": "Condition/" + cID})
		}
	}

	// 6. Message-family clinical payload
	msgTimestamp := formatHL7InstantOrFallback(msg.MessageDateTime(), now)
	switch code {
	case "ORU":
		b.mapORUGroups(msg, patID, encID, msgKey, msgTimestamp)
	case "VXU":
		b.mapVXUGroups(msg, patID, encID, msgKey)
	case "ORM", "OMG", "OML":
		b.mapORMOrders(msg, patID, encID, condRefs, msgKey, msgTimestamp)
	}

	// 7. Provenance lineage resource linking every clinical resource in this message
	provTargets := make([]any, 0, len(b.targetRefs))
	for _, ref := range b.targetRefs {
		provTargets = append(provTargets, map[string]any{"reference": ref})
	}
	if len(provTargets) > 0 {
		provID := deterministicID("prov", msg.SendingApplication(), msg.SendingFacility(), code, trigger, msgKey)
		agentWho := map[string]any{"display": firstNonEmptyStr(msg.SendingApplication(), msg.SendingFacility(), "HL7v2 Sender")}
		if orgID != "" {
			agentWho["reference"] = "Organization/" + orgID
		}
		msgTypeLabel := code
		if trigger != "" {
			msgTypeLabel = code + "^" + trigger
		}
		eventCode := firstNonEmptyStr(trigger, code)
		actCoding := map[string]any{
			"system": "http://terminology.hl7.org/CodeSystem/v2-0003",
			"code":   eventCode,
		}
		if disp := v2EventDisplay(eventCode); disp != "" {
			actCoding["display"] = disp
		}
		prov := map[string]any{
			"resourceType": "Provenance",
			"id":           provID,
			"target":       provTargets,
			"recorded":     msgTimestamp,
			"activity": map[string]any{
				"coding": []any{actCoding},
				"text":   fmt.Sprintf("HL7 v2 %s message (controlId=%s)", msgTypeLabel, msgKey),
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

	msgTypeDisplay := code
	if trigger != "" {
		msgTypeDisplay = code + "^" + trigger
	}
	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           deterministicID("bundle", code, trigger, msgKey),
		"type":         "transaction",
		"timestamp":    msgTimestamp,
		"entry":        b.entries,
	}
	return &MapResult{
		Bundle:         bundle,
		MessageType:    msgTypeDisplay,
		TriggerEvent:   trigger,
		ControlID:      msg.ControlID(),
		PatientID:      patID,
		EncounterID:    encID,
		ResourceCounts: b.counts,
	}, nil
}

// ValFromMSH safely reads 1-based field & component from MSH.
func (m *Message) ValFromMSH(fieldSeq, compIdx int) string {
	msh := m.Segment("MSH")
	if msh == nil {
		return ""
	}
	return msh.Val(fieldSeq, compIdx)
}

type bundleBuilder struct {
	sysPrefix  string
	now        time.Time
	entries    []any
	seenIDs    map[string]int
	targetRefs []string
	counts     map[string]int
}

func (b *bundleBuilder) upsert(resType, id string, resMap map[string]any) {
	b.upsertInternal(resType, id, resMap, true)
}

func (b *bundleBuilder) upsertNoTarget(resType, id string, resMap map[string]any) {
	b.upsertInternal(resType, id, resMap, false)
}

func (b *bundleBuilder) upsertInternal(resType, id string, resMap map[string]any, trackTarget bool) {
	ref := resType + "/" + id
	entry := map[string]any{
		"fullUrl":  ref,
		"resource": resMap,
		"request": map[string]any{
			"method": "PUT",
			"url":    ref,
		},
	}
	if existingIdx, exists := b.seenIDs[ref]; exists {
		b.entries[existingIdx] = entry
		return
	}
	b.seenIDs[ref] = len(b.entries)
	b.entries = append(b.entries, entry)
	b.counts[resType]++
	if trackTarget {
		b.targetRefs = append(b.targetRefs, ref)
	}
}
