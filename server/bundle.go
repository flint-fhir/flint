package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	authv1 "github.com/flint-fhir/flint/gen/go/flint/auth/v1"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// bundleRequest is the JSON structure of a FHIR Bundle.
type bundleRequest struct {
	ResourceType string        `json:"resourceType"`
	Type         string        `json:"type"` // "transaction" or "batch"
	Entry        []bundleEntry `json:"entry"`
}

// bundleEntry is a single entry in a FHIR Bundle.
type bundleEntry struct {
	FullURL  string              `json:"fullUrl,omitempty"`
	Resource json.RawMessage     `json:"resource"`
	Request  *bundleEntryRequest `json:"request,omitempty"`
}

// bundleEntryRequest is the request part of a Bundle entry.
type bundleEntryRequest struct {
	Method          string `json:"method"`                    // PUT, POST, PATCH, DELETE, GET, HEAD
	URL             string `json:"url"`                       // e.g. "Patient/123"
	IfMatch         string `json:"ifMatch,omitempty"`         // Optional ETag for optimistic concurrency (e.g. W/"1")
	IfNoneMatch     string `json:"ifNoneMatch,omitempty"`     // Optional ETag for conditional read (e.g. W/"1" or *)
	IfModifiedSince string `json:"ifModifiedSince,omitempty"` // Optional timestamp for conditional read
	IfNoneExist     string `json:"ifNoneExist,omitempty"`     // Optional search query for conditional create (e.g. "identifier=http://mrn|123")
}

type bundleExecState struct {
	w                  http.ResponseWriter
	r                  *http.Request
	tenant             string
	secCtx             *authv1.SecurityContext
	hasSecCtx          bool
	bundle             bundleRequest
	isTransaction      bool
	preferReturn       string
	refMode            ReferentialIntegrityMode
	ops                []store.BundleOperation
	opEntryIdx         []int
	opCascade          map[int]bool
	txGetIndices       []int
	responseEntries    []map[string]any
	inBundleIndexed    []inBundleIndexedResource
	urnMap             map[string]string
	preAssignedIDs     []string
	txWrites           map[string]bool
	txDeletes          map[string]bool
	txPatientsWithAPID map[string]bool
}

type bundleEntryCtx struct {
	index              int
	entry              bundleEntry
	method             string
	resType            string
	resID              string
	expectedVersion    int
	entryCascadeDelete bool
	entryCondParams    *store.SearchParams
}

// handleBundle handles POST /{tenant} — process a FHIR transaction/batch Bundle.
func (s *Server) handleBundle(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	if isReservedFHIRTenantSegment(tenant) {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported",
			fmt.Sprintf("POST is not allowed on reserved discovery/operational path /fhir/r4/%s", tenant))
		return
	}
	secCtx, hasSecCtx := auth.FromContext(r.Context())

	maxBundleBytes := s.effectiveMaxBundleBytes()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBundleBytes+1))
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read body")
		return
	}
	if int64(len(body)) > maxBundleBytes {
		writeOperationOutcome(w, http.StatusRequestEntityTooLarge, "too-costly",
			fmt.Sprintf("bundle size exceeds configured limit of %d bytes", maxBundleBytes))
		return
	}
	if isProtoContentType(r) {
		decodedJSON, err := fhirutil.DenormalizeProtoJSONToFHIRJSON(fhirutil.BundleDescriptor(), "Bundle", body, 0, time.Time{})
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid Bundle protobuf payload: %v", err))
			return
		}
		body = decodedJSON
	} else if isXMLContentType(r) {
		decodedJSON, err := decodeXMLBodyToFHIRJSON(body, "Bundle")
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid Bundle XML payload: %v", err))
			return
		}
		body = decodedJSON
	}

	var bundle bundleRequest
	if err := json.Unmarshal(body, &bundle); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "structure",
			fmt.Sprintf("invalid Bundle JSON: %v", err))
		return
	}

	if bundle.ResourceType != "Bundle" {
		writeOperationOutcome(w, http.StatusBadRequest, "structure",
			fmt.Sprintf("expected resourceType Bundle, got %s", bundle.ResourceType))
		return
	}

	if bundle.Type != "transaction" && bundle.Type != "batch" {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
			fmt.Sprintf("unsupported bundle type: %s (expected transaction or batch)", bundle.Type))
		return
	}

	if maxEntries := s.SecurityPolicy().MaxBundleEntries; maxEntries > 0 && len(bundle.Entry) > maxEntries {
		writeOperationOutcome(w, http.StatusRequestEntityTooLarge, "too-costly",
			fmt.Sprintf("bundle contains %d entries, exceeding limit of %d", len(bundle.Entry), maxEntries))
		return
	}

	st := &bundleExecState{
		w:                  w,
		r:                  r,
		tenant:             tenant,
		secCtx:             secCtx,
		hasSecCtx:          hasSecCtx,
		bundle:             bundle,
		isTransaction:      bundle.Type == "transaction",
		preferReturn:       parsePreferReturn(r),
		refMode:            s.effectiveReferentialIntegrity(r),
		ops:                make([]store.BundleOperation, 0, len(bundle.Entry)),
		opEntryIdx:         make([]int, 0, len(bundle.Entry)),
		opCascade:          make(map[int]bool),
		txGetIndices:       make([]int, 0),
		responseEntries:    make([]map[string]any, len(bundle.Entry)),
		inBundleIndexed:    make([]inBundleIndexedResource, 0, len(bundle.Entry)),
		urnMap:             make(map[string]string),
		preAssignedIDs:     make([]string, len(bundle.Entry)),
		txWrites:           make(map[string]bool),
		txDeletes:          make(map[string]bool),
		txPatientsWithAPID: make(map[string]bool),
	}

	s.preAssignBundleURNIDs(st)

	// Per FHIR R4 §3.1.0.10.1, transaction Bundles execute in order:
	// 1. DELETE -> 2. POST -> 3. PUT/PATCH -> 4. GET/HEAD,
	// while preserving the original entry order in the returned Bundle.entry array.
	order := make([]int, len(bundle.Entry))
	for i := range bundle.Entry {
		order[i] = i
	}
	if st.isTransaction {
		slices.SortStableFunc(order, func(a, b int) int {
			return bundleEntryMethodPriority(bundle.Entry[a]) - bundleEntryMethodPriority(bundle.Entry[b])
		})
	}

	for _, i := range order {
		if s.processBundleEntry(st, i) {
			return
		}
	}

	if s.executeTransactionBundleOps(st) {
		return
	}

	// Execute GET/HEAD entries in transaction Bundles last (FHIR R4 DELETE -> POST -> PUT/PATCH -> GET/HEAD)
	for _, i := range st.txGetIndices {
		getResp, _ := s.executeBundleGetEntry(r, tenant, bundle.Entry[i].Request, st.urnMap)
		st.responseEntries[i] = getResp
	}

	// Filter out any nil entries if s.store == nil in unit tests
	finalEntries := make([]map[string]any, 0, len(st.responseEntries))
	for _, re := range st.responseEntries {
		if re != nil {
			finalEntries = append(finalEntries, re)
		}
	}

	if okProto, protoCT := wantsProtoResponse(r); okProto {
		if protoWire, err := s.buildProtoBundleResponse(bundle.Type, finalEntries); err == nil {
			w.Header().Set("Content-Type", protoCT)
			w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
			w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
			w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(protoWire)
			return
		}
	}

	// Build response Bundle
	responseBundle := map[string]any{
		"resourceType": "Bundle",
		"type":         bundle.Type + "-response",
		"entry":        finalEntries,
	}

	if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLMap(w, r, http.StatusOK, responseBundle) {
		return
	}

	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(responseBundle)
}

// preAssignBundleURNIDs assigns server IDs for urn:uuid: fullUrl entries so intra-bundle
// (including forward) urn:uuid: references can be rewritten before validation and indexing.
func (s *Server) preAssignBundleURNIDs(st *bundleExecState) {
	r := st.r
	tenant := st.tenant
	bundle := st.bundle
	urnMap := st.urnMap
	preAssignedIDs := st.preAssignedIDs
	for i, entry := range bundle.Entry {
		if !strings.HasPrefix(entry.FullURL, "urn:uuid:") {
			continue
		}
		method := "PUT"
		resType := ""
		resID := ""
		if entry.Request != nil {
			if entry.Request.Method != "" {
				method = strings.ToUpper(strings.TrimSpace(entry.Request.Method))
			}
			cleanURL := strings.Trim(entry.Request.URL, "/")
			cleanURL = strings.TrimPrefix(cleanURL, "fhir/r4/"+tenant+"/")
			if cleanURL != "" {
				pathPart, _, _ := strings.Cut(cleanURL, "?")
				parts := strings.SplitN(strings.Trim(pathPart, "/"), "/", 2)
				resType = parts[0]
				if len(parts) == 2 {
					resID = parts[1]
				}
			}
		}
		if method != "POST" && method != "PUT" {
			continue
		}
		bodyID := ""
		if len(entry.Resource) > 0 && string(entry.Resource) != "null" {
			var rawMap map[string]any
			if err := json.Unmarshal(entry.Resource, &rawMap); err == nil {
				if rt, ok := rawMap["resourceType"].(string); ok && rt != "" {
					resType = rt
				}
				switch idVal := rawMap["id"].(type) {
				case string:
					bodyID = idVal
				case map[string]any:
					if v, ok := idVal["value"].(string); ok {
						bodyID = v
					}
				}
			}
		}
		if resType == "" {
			continue
		}
		if strings.HasPrefix(resID, "urn:uuid:") {
			resID = ""
		}
		if strings.HasPrefix(bodyID, "urn:uuid:") {
			bodyID = ""
		}
		if resID == "" {
			if existingID := s.conditionalMatchID(r, tenant, resType, method, entry.Request); existingID != "" {
				resID = existingID
			}
		}
		if resID == "" {
			resID = bodyID
		}
		if resID == "" {
			resID = generateID()
		}
		preAssignedIDs[i] = resID
		urnMap[entry.FullURL] = resType + "/" + resID
	}
}
