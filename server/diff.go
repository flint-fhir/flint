package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/flint-fhir/flint/store"
)

// handleDiff handles GET/POST /fhir/r4/{tenant}/{resourceType}/{id}/$diff,
// POST /fhir/r4/{tenant}/{resourceType}/$diff, and POST /fhir/r4/{tenant}/$diff.
// Compares two versions of a FHIR resource (or two inline resources passed via a Parameters body)
// and returns a FHIR Parameters patch resource detailing add, delete, and replace operations.
func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()

	fromVerStr := strings.TrimSpace(q.Get("fromVersion"))
	toVerStr := strings.TrimSpace(q.Get("version"))
	if toVerStr == "" {
		toVerStr = strings.TrimSpace(q.Get("toVersion"))
	}
	includeMeta := strings.EqualFold(strings.TrimSpace(q.Get("includeMeta")), "true")

	var fromMap, toMap map[string]any
	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read $diff request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			root, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid body in $diff request: %v", err))
				return
			}
			if rt, _ := root["resourceType"].(string); rt != "" && rt != "Parameters" {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("$diff POST body must be a FHIR Parameters resource (got %q)", rt))
				return
			}
			if paramList, ok := root["parameter"].([]any); ok {
				for _, p := range paramList {
					pm, ok := p.(map[string]any)
					if !ok {
						continue
					}
					name, _ := pm["name"].(string)
					switch name {
					case "fromVersion":
						if v := strings.TrimSpace(extractParameterString(pm)); v != "" && fromVerStr == "" {
							fromVerStr = v
						}
					case "version", "toVersion":
						if v := strings.TrimSpace(extractParameterString(pm)); v != "" && toVerStr == "" {
							toVerStr = v
						}
					case "includeMeta":
						if bVal, ok := pm["valueBoolean"].(bool); ok {
							includeMeta = bVal
						}
					case "from", "fromResource", "left":
						if res, ok := pm["resource"].(map[string]any); ok {
							fromMap = res
						}
					case "to", "toResource", "right":
						if res, ok := pm["resource"].(map[string]any); ok {
							toMap = res
						}
					}
				}
			}
		}
	}

	if fromMap != nil && toMap != nil {
		fromType, _ := fromMap["resourceType"].(string)
		toType, _ := toMap["resourceType"].(string)
		if fromType == "" || toType == "" {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "both 'from' and 'to' resources in $diff must have resourceType")
			return
		}
		if fromType != toType {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("cannot $diff resources of different types (%s vs %s)", fromType, toType))
			return
		}
		if resType != "" && !strings.EqualFold(resType, fromType) {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("resourceType %q in body does not match endpoint type %q", fromType, resType))
			return
		}
		diffParams := computeFHIRParametersDiff(fromType, fromMap, toMap, includeMeta)
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", diffParams)
		return
	}

	if resType == "" || resID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"system or type-level $diff requires 'from' and 'to' resources in a FHIR Parameters body")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	curRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("%s/%s not found", resType, resID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) && toVerStr == "" {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("%s/%s has been deleted", resType, resID))
		return
	}
	if err != nil && !errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read resource for $diff")
		return
	}

	toVer := curRec.ResVersion
	if toVerStr != "" {
		v, err := strconv.Atoi(toVerStr)
		if err != nil || v <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid target version %q", toVerStr))
			return
		}
		toVer = v
	}
	fromVer := max(1, toVer-1)
	if fromVerStr != "" {
		v, err := strconv.Atoi(fromVerStr)
		if err != nil || v <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid fromVersion %q", fromVerStr))
			return
		}
		fromVer = v
	}

	fromRec, err := s.store.ReadResourceVersion(r.Context(), tenant, resType, resID, fromVer)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("%s/%s/_history/%d not found", resType, resID, fromVer))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s/_history/%d was a deletion", resType, resID, fromVer))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read fromVersion for $diff")
		return
	}

	toRec, err := s.store.ReadResourceVersion(r.Context(), tenant, resType, resID, toVer)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("%s/%s/_history/%d not found", resType, resID, toVer))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s/_history/%d was a deletion", resType, resID, toVer))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read target version for $diff")
		return
	}

	fromMap, err = s.protoToFHIRMapWithMeta(resType, fromRec.ResourceProto, fromRec.ResVersion, fromRec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to serialize fromVersion")
		return
	}
	toMap, err = s.protoToFHIRMapWithMeta(resType, toRec.ResourceProto, toRec.ResVersion, toRec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to serialize target version")
		return
	}

	diffParams := computeFHIRParametersDiff(resType, fromMap, toMap, includeMeta)
	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", diffParams)
}

func computeFHIRParametersDiff(resType string, fromMap, toMap map[string]any, includeMeta bool) map[string]any {
	cleanFrom := cloneMapForDiff(fromMap, includeMeta)
	cleanTo := cloneMapForDiff(toMap, includeMeta)

	var ops []any
	diffMapsRecursive(resType, cleanFrom, cleanTo, &ops)

	return map[string]any{
		"resourceType": "Parameters",
		"parameter":    ops,
	}
}

func cloneMapForDiff(m map[string]any, includeMeta bool) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		if k == "resourceType" {
			continue
		}
		if k == "meta" && !includeMeta {
			if metaMap, ok := v.(map[string]any); ok {
				filteredMeta := make(map[string]any)
				for mk, mv := range metaMap {
					if mk == "versionId" || mk == "lastUpdated" {
						continue
					}
					filteredMeta[mk] = mv
				}
				if len(filteredMeta) > 0 {
					out["meta"] = filteredMeta
				}
				continue
			}
		}
		out[k] = v
	}
	return out
}

func diffMapsRecursive(parentPath string, fromMap, toMap map[string]any, ops *[]any) {
	keysMap := make(map[string]bool, len(fromMap)+len(toMap))
	for k := range fromMap {
		keysMap[k] = true
	}
	for k := range toMap {
		keysMap[k] = true
	}
	keys := make([]string, 0, len(keysMap))
	for k := range keysMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		oldVal, hasOld := fromMap[k]
		newVal, hasNew := toMap[k]
		elemPath := parentPath + "." + k

		if !hasOld && hasNew {
			*ops = append(*ops, buildDiffOperation("add", parentPath, k, nil, newVal))
			continue
		}
		if hasOld && !hasNew {
			*ops = append(*ops, buildDiffOperation("delete", elemPath, k, oldVal, nil))
			continue
		}
		if reflect.DeepEqual(oldVal, newVal) {
			continue
		}

		oldSub, oldIsMap := oldVal.(map[string]any)
		newSub, newIsMap := newVal.(map[string]any)
		if oldIsMap && newIsMap {
			diffMapsRecursive(elemPath, oldSub, newSub, ops)
			continue
		}

		*ops = append(*ops, buildDiffOperation("replace", elemPath, k, oldVal, newVal))
	}
}

func buildDiffOperation(opType, path, name string, oldVal, newVal any) map[string]any {
	parts := []map[string]any{
		{"name": "type", "valueCode": opType},
		{"name": "path", "valueString": path},
	}
	if opType == "add" {
		parts = append(parts, map[string]any{"name": "name", "valueString": name})
	}
	if oldVal != nil {
		parts = append(parts, buildDiffValuePart("previousValue", oldVal))
	}
	if newVal != nil {
		parts = append(parts, buildDiffValuePart("value", newVal))
	}
	return map[string]any{
		"name": "operation",
		"part": parts,
	}
}

func buildDiffValuePart(partName string, val any) map[string]any {
	switch v := val.(type) {
	case string:
		return map[string]any{"name": partName, "valueString": v}
	case bool:
		return map[string]any{"name": partName, "valueBoolean": v}
	case float64:
		if float64(int64(v)) == v {
			return map[string]any{"name": partName, "valueInteger": int64(v)}
		}
		return map[string]any{"name": partName, "valueDecimal": v}
	default:
		b, _ := json.Marshal(v)
		return map[string]any{"name": partName, "valueString": string(b)}
	}
}
