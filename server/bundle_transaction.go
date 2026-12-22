package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/store"
)

func (s *Server) executeTransactionBundleOps(st *bundleExecState) (aborted bool) {
	w := st.w
	r := st.r
	tenant := st.tenant
	secCtx := st.secCtx
	hasSecCtx := st.hasSecCtx
	bundle := st.bundle
	urnMap := st.urnMap
	isTransaction := st.isTransaction
	preferReturn := st.preferReturn
	refMode := st.refMode
	opCascade := st.opCascade
	responseEntries := st.responseEntries
	txWrites := st.txWrites
	txDeletes := st.txDeletes
	txPatientsWithAPID := st.txPatientsWithAPID
	// Enforce write boundary & canonical APID patient-reference checks for transaction write ops
	// even if s.store is nil in unit tests, aware of Patients created/updated/deleted in this transaction.
	if isTransaction && len(st.ops) > 0 && hasSecCtx && s.SecurityPolicy().RequireCanonicalAPID {
		for _, op := range st.ops {
			if op.Method == "DELETE" {
				delID := op.Input.ResID
				if delID == "" && op.ConditionalParams != nil && s.store != nil && strings.EqualFold(op.Input.ResType, "Patient") {
					condCopy := *op.ConditionalParams
					condCopy.Count = 2
					condCopy.Offset = 0
					if sr, sErr := s.store.Search(r.Context(), condCopy); sErr == nil && sr != nil && sr.Total == 1 && len(sr.Matches) == 1 {
						delID = sr.Matches[0].ResID
					}
				}
				if delID != "" {
					txDeletes[op.Input.ResType+"/"+delID] = true
				}
				continue
			}
			if op.Method == "PUT" && op.ConditionalParams != nil && s.store != nil && strings.EqualFold(op.Input.ResType, "Patient") {
				condCopy := *op.ConditionalParams
				condCopy.Count = 2
				condCopy.Offset = 0
				if sr, sErr := s.store.Search(r.Context(), condCopy); sErr == nil && sr != nil && sr.Total == 1 && len(sr.Matches) == 1 {
					txPatientsWithAPID[sr.Matches[0].ResID] = true
				}
			}
		}
		for idxOp, op := range st.ops {
			if op.Method == "DELETE" {
				continue
			}
			if wbErr := s.enforceWriteBoundary(r.Context(), secCtx, tenant, op.Input.ResType, nil, op.Input.ResourceProto, txPatientsWithAPID, txDeletes); wbErr != nil {
				origIdx := st.opEntryIdx[idxOp]
				statusCode, issueCode := writeBoundaryOutcome(wbErr)
				writeOperationOutcome(w, statusCode, issueCode, fmt.Sprintf("entry[%d]: %v", origIdx, wbErr))
				return true
			}
		}
	}

	// Execute all operations atomically in a single SQL transaction for transaction Bundles
	if isTransaction && len(st.ops) > 0 && s.store != nil {
		// Build transaction-wide write and delete target sets for intra-Bundle referential integrity
		txWriteRefs := make(map[string][]localRefTarget)
		resolvedCondDelID := make(map[int]string)
		resolvedCondPutID := make(map[int]string)
		for idxOp, op := range st.ops {
			if op.Method == "DELETE" {
				delID := op.Input.ResID
				if delID == "" && op.ConditionalParams != nil && (opCascade[idxOp] || refMode == ReferentialIntegrityStrict) {
					condCopy := *op.ConditionalParams
					condCopy.Count = 2
					condCopy.Offset = 0
					if sr, sErr := s.store.Search(r.Context(), condCopy); sErr == nil && sr != nil && sr.Total == 1 && len(sr.Matches) == 1 {
						delID = sr.Matches[0].ResID
						resolvedCondDelID[idxOp] = delID
					}
				}
				if delID != "" {
					txDeletes[op.Input.ResType+"/"+delID] = true
				}
			} else {
				writeID := op.Input.ResID
				if op.Method == "PUT" && op.ConditionalParams != nil && refMode == ReferentialIntegrityStrict {
					condCopy := *op.ConditionalParams
					condCopy.Count = 2
					condCopy.Offset = 0
					if sr, sErr := s.store.Search(r.Context(), condCopy); sErr == nil && sr != nil && sr.Total == 1 && len(sr.Matches) == 1 {
						writeID = sr.Matches[0].ResID
						resolvedCondPutID[idxOp] = writeID
					}
				}
				if writeID != "" {
					key := op.Input.ResType + "/" + writeID
					txWrites[key] = true
					txWriteRefs[key] = s.extractOutboundLocalReferences(op.Input.ResType, writeID, nil, op.Input.ResourceProto, op.Input.SearchIndexes)
				}
			}
		}

		// Evaluate inbound reference checks / ?_cascade=delete on DELETE ops
		for idxOp, op := range st.ops {
			if op.Method != "DELETE" {
				continue
			}
			delID := op.Input.ResID
			if delID == "" {
				delID = resolvedCondDelID[idxOp]
			}
			if delID == "" {
				continue
			}
			cascade := opCascade[idxOp]
			if !cascade && refMode != ReferentialIntegrityStrict {
				continue
			}
			delKey := op.Input.ResType + "/" + delID
			exemptSet := make(map[string]bool, len(txDeletes)+len(txWriteRefs))
			for k := range txDeletes {
				exemptSet[k] = true
			}
			for wKey, refs := range txWriteRefs {
				stillRefs := false
				for _, rTarget := range refs {
					if rTarget.key() == delKey {
						stillRefs = true
						break
					}
				}
				if !stillRefs {
					exemptSet[wKey] = true
				}
			}
			if _, refErr := s.enforceInboundDeleteOrCascade(r.Context(), tenant, op.Input.ResType, delID, refMode, cascade, exemptSet); refErr != nil {
				if errors.Is(refErr, errReferentialIntegrityDeleteBlocked) {
					writeOperationOutcome(w, http.StatusConflict, "conflict", refErr.Error())
					return true
				}
				if errors.Is(refErr, errForbiddenCompartment) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", refErr.Error())
					return true
				}
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", refErr.Error())
				return true
			}
		}

		// Evaluate outbound reference confinement and existence checks on write ops
		if s.SecurityPolicy().EnforceLocalReferencesOnly || refMode == ReferentialIntegrityStrict {
			for idxOp, op := range st.ops {
				if op.Method == "DELETE" {
					continue
				}
				writeID := op.Input.ResID
				if cid, ok := resolvedCondPutID[idxOp]; ok && cid != "" {
					writeID = cid
				}
				if refErr := s.verifyWriteReferences(r, tenant, op.Input.ResType, writeID, nil, op.Input.ResourceProto, op.Input.SearchIndexes, txWrites, txDeletes); refErr != nil {
					origIdx := st.opEntryIdx[idxOp]
					msg := fmt.Sprintf("entry[%d]: %v", origIdx, refErr)
					statusCode, issueCode := referenceCheckOutcome(refErr)
					writeOperationOutcome(w, statusCode, issueCode, msg)
					return true
				}
			}
		}

		results, err := s.store.ExecuteTransactionBundle(r.Context(), st.ops)
		if errors.Is(err, store.ErrVersionConflict) || errors.Is(err, store.ErrPreconditionFailed) {
			writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
			return true
		}
		if errors.Is(err, store.ErrResourceAlreadyExists) {
			writeOperationOutcome(w, http.StatusConflict, "duplicate", err.Error())
			return true
		}
		if errors.Is(err, errConditionalIDMismatch) {
			writeOperationOutcome(w, http.StatusBadRequest, "invariant", err.Error())
			return true
		}
		if errors.Is(err, errForbiddenCompartment) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
			return true
		}
		if errors.Is(err, errReferentialIntegrityTargetMissing) {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "not-found", err.Error())
			return true
		}
		if errors.Is(err, errReferentialIntegrityDeleteBlocked) {
			writeOperationOutcome(w, http.StatusConflict, "conflict", err.Error())
			return true
		}
		if err != nil {
			s.logger.Error("bundle transaction failed", "error", err, "st.ops", len(st.ops))
			writeOperationOutcome(w, http.StatusInternalServerError, "exception",
				fmt.Sprintf("transaction bundle failed: %v", err))
			return true
		}

		for idxOp, res := range results {
			op := st.ops[idxOp]
			origIdx := st.opEntryIdx[idxOp]
			if op.Method == "DELETE" {
				respMap := map[string]any{
					"status": "204 No Content",
				}
				if res.Record != nil && res.Record.ResVersion > 0 {
					respMap["etag"] = store.FormatETag(res.Record.ResVersion)
					delID := res.ResID
					if delID == "" {
						delID = op.Input.ResID
					}
					s.publishCDC(r.Context(), automq.Message{
						TenantID: tenant,
						ResType:  op.Input.ResType,
						ResID:    delID,
						Op:       "D",
					})
					s.dispatchSubscriptionDelete(r.Context(), tenant, op.Input.ResType, delID, res.Record.ResVersion, res.Record.LastUpdated)
				}
				responseEntries[origIdx] = map[string]any{
					"response": respMap,
				}
				continue
			}

			rec := res.Record
			if origEntry := bundle.Entry[origIdx]; strings.HasPrefix(origEntry.FullURL, "urn:uuid:") && rec != nil {
				urnMap[origEntry.FullURL] = rec.ResType + "/" + rec.ResID
			}
			if res.Created || op.IfNoneExist == nil {
				s.publishCDC(r.Context(), automq.Message{
					TenantID:  tenant,
					ResType:   rec.ResType,
					ResID:     rec.ResID,
					ProtoData: rec.ResourceProto,
					Op:        "U",
				})
				s.dispatchSubscriptions(r.Context(), tenant, rec.ResType, rec.ResID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, op.Input.SearchIndexes)
			}
			status := res.Status
			if status == "" {
				status = "200 OK"
				if op.Method == "POST" && res.Created {
					status = "201 Created"
				}
			}
			responseEntries[origIdx] = s.buildBundleWriteEntry(preferReturn, tenant, rec.ResType, rec.ResID, rec.ResVersion, rec.LastUpdated, rec.ResourceProto, status)
		}
	}
	return false
}
