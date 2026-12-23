package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

func cleanExportPatientRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if idx := strings.LastIndex(ref, "Patient/"); idx != -1 {
		return strings.TrimSpace(ref[idx+len("Patient/"):])
	}
	return cleanID(ref)
}

func (s *Server) resolveExportGroupCohort(
	ctx context.Context,
	tenant, groupID string,
	depth int,
	visited map[string]bool,
) ([]string, bool, error) {
	if depth > 4 || visited[groupID] {
		return nil, false, nil
	}
	visited[groupID] = true

	res, err := s.store.ReadResourceWithMeta(ctx, tenant, "Group", groupID)
	if errors.Is(err, store.ErrNotFound) {
		if depth == 0 && (strings.EqualFold(groupID, "all") || strings.EqualFold(groupID, "all-patients")) {
			return nil, true, nil
		}
		return nil, false, err
	}
	if err != nil {
		return nil, false, err
	}

	groupMap, err := s.protoToFHIRMapWithMeta("Group", res.ResourceProto, res.ResVersion, res.LastUpdated)
	if err != nil {
		return nil, false, err
	}

	now := time.Now().UTC()
	var patientIDs []string
	seen := make(map[string]bool)

	members, _ := groupMap["member"].([]any)
	for _, rawMember := range members {
		m, ok := rawMember.(map[string]any)
		if !ok {
			continue
		}
		if inactive, _ := m["inactive"].(bool); inactive {
			continue
		}
		if periodMap, ok := m["period"].(map[string]any); ok {
			if endStr, _ := periodMap["end"].(string); strings.TrimSpace(endStr) != "" {
				if dOp, err := store.ParseDateOp(strings.TrimSpace(endStr)); err == nil {
					if dOp.Value.Before(now) {
						continue
					}
				}
			}
		}
		entityMap, _ := m["entity"].(map[string]any)
		ref, _ := entityMap["reference"].(string)
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		if idx := strings.LastIndex(ref, "Patient/"); idx != -1 {
			pid := strings.TrimSpace(ref[idx+len("Patient/"):])
			if pid != "" && !seen[pid] {
				seen[pid] = true
				patientIDs = append(patientIDs, pid)
			}
			continue
		}
		if idx := strings.LastIndex(ref, "Group/"); idx != -1 {
			subGroupID := strings.TrimSpace(ref[idx+len("Group/"):])
			if subGroupID != "" {
				subPats, _, subErr := s.resolveExportGroupCohort(ctx, tenant, subGroupID, depth+1, visited)
				if subErr == nil {
					for _, pid := range subPats {
						if !seen[pid] {
							seen[pid] = true
							patientIDs = append(patientIDs, pid)
						}
					}
				}
			}
			continue
		}
		entityType, _ := entityMap["type"].(string)
		if strings.EqualFold(entityType, "Patient") && !strings.Contains(ref, "/") {
			if !seen[ref] {
				seen[ref] = true
				patientIDs = append(patientIDs, ref)
			}
		}
	}

	return patientIDs, false, nil
}

func (s *Server) resolveExportTypeFilterAllowedIDs(
	ctx context.Context,
	filters []exportTypeFilter,
) (map[string]map[string]bool, error) {
	if len(filters) == 0 {
		return nil, nil
	}
	allowed := make(map[string]map[string]bool)
	for _, f := range filters {
		if _, exists := allowed[f.resType]; !exists {
			allowed[f.resType] = make(map[string]bool)
		}
		params := f.params
		if err := s.expandTerminologySearchParams(ctx, params.TenantID, &params); err != nil {
			return nil, err
		}
		sr, err := s.store.Search(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, match := range sr.Matches {
			allowed[f.resType][match.ResID] = true
		}
	}
	return allowed, nil
}

func matchesExportTypeFilter(allowed map[string]map[string]bool, resType, resID string) bool {
	if len(allowed) == 0 {
		return true
	}
	idSet, hasFilterForType := allowed[resType]
	if !hasFilterForType {
		return true
	}
	return idSet[resID]
}

func (s *Server) formatExportNDJSONLine(res store.SearchResult, elements []string) ([]byte, bool) {
	resource, err := s.protoToFHIRMapWithMeta(res.ResType, res.ResourceProto, res.ResVersion, res.LastUpdated)
	if err != nil {
		s.logger.Error("proto to map in export", "error", err, "type", res.ResType, "id", res.ResID)
		return nil, false
	}
	if len(elements) > 0 {
		resource = applySummaryOrElements(resource, "", elements)
	}
	jsonBytes, err := json.Marshal(resource)
	if err != nil {
		s.logger.Error("marshal json in export", "error", err, "type", res.ResType, "id", res.ResID)
		return nil, false
	}
	var compactLine bytes.Buffer
	if err := json.Compact(&compactLine, jsonBytes); err != nil {
		compactLine.Reset()
		compactLine.Write(bytes.ReplaceAll(jsonBytes, []byte("\n"), []byte(" ")))
	}
	compactLine.WriteByte('\n')
	return compactLine.Bytes(), true
}

func (s *Server) streamExportResources(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	if s.analyticalStore != nil {
		return s.analyticalStore.StreamAnalyticalExport(ctx, params, emit)
	}
	return s.store.StreamExportResources(ctx, params, emit)
}

func isProtoExportJob(job *exportJob) bool {
	if job == nil {
		return false
	}
	u := strings.ToLower(job.RequestURL)
	return strings.Contains(u, "x-protobuf") || strings.Contains(u, "fhir+protobuf") || strings.Contains(u, "fhir%2bprotobuf") || strings.Contains(u, "application/protobuf")
}

func (s *Server) populateExportJob(
	ctx context.Context,
	job *exportJob,
	exportParams store.ExportParams,
	typeFilterAllowed map[string]map[string]bool,
	elements []string,
	hasSecCtx bool,
	secCtx *auth.SecurityContext,
	patientID string,
) {
	defer func() {
		if job.done != nil {
			close(job.done)
		}
	}()

	artifactStore := s.ExportArtifactStore()
	isProto := isProtoExportJob(job)
	files := make(map[string]*bytes.Buffer)
	artifactWriters := make(map[string]io.WriteCloser)
	protoBundles := make(map[string]*dynamicpb.Message)
	counts := make(map[string]int)
	var typesOrder []string
	bundleDesc := fhirutil.BundleDescriptor()

	patientRestricted := hasSecCtx && auth.IsPatientRestricted(secCtx)
	allowedPat := ""
	if patientRestricted {
		allowedPat = cleanID(secCtx.GetPatientId())
	}

	err := s.streamExportResources(ctx, exportParams, func(res store.SearchResult) error {
		if cErr := ctx.Err(); cErr != nil {
			return cErr
		}
		if !matchesExportTypeFilter(typeFilterAllowed, res.ResType, res.ResID) {
			return nil
		}
		if hasSecCtx {
			if patientRestricted && patientID != "" && strings.EqualFold(res.ResType, "Patient") && cleanID(res.ResID) != allowedPat {
				return nil
			}
			if !s.resourceAllowedByGranularScope(secCtx, exportParams.TenantID, res.ResType, res.ResID, res.ResourceProto) {
				return nil
			}
		}
		if isProto && bundleDesc != nil {
			bMsg, exists := protoBundles[res.ResType]
			if !exists {
				bMsg = dynamicpb.NewMessage(bundleDesc)
				setProtoEnumWrapper(bMsg, "type", "COLLECTION")
				protoBundles[res.ResType] = bMsg
				typesOrder = append(typesOrder, res.ResType)
			}
			if entryFD := bundleDesc.Fields().ByName("entry"); entryFD != nil && entryFD.IsList() && len(res.ResourceProto) > 0 {
				entryList := bMsg.Mutable(entryFD).List()
				entryMsg := entryList.NewElement().Message()
				setProtoStringWrapper(entryMsg, "full_url", fmt.Sprintf("%s/%s", res.ResType, res.ResID))
				if s.setBundleEntryProtoResource(entryMsg, res.ResType, res.ResID, res.ResourceProto, res.ResVersion, res.LastUpdated) {
					entryList.Append(protoreflect.ValueOfMessage(entryMsg))
					counts[res.ResType]++
				}
			}
			return nil
		}
		line, ok := s.formatExportNDJSONLine(res, elements)
		if !ok {
			return nil
		}
		if artifactStore != nil {
			aw, exists := artifactWriters[res.ResType]
			if !exists {
				var oErr error
				aw, oErr = artifactStore.OpenWriter(ctx, job.TenantID, job.ID, res.ResType)
				if oErr != nil {
					return fmt.Errorf("open export artifact for %s: %w", res.ResType, oErr)
				}
				artifactWriters[res.ResType] = aw
				typesOrder = append(typesOrder, res.ResType)
			}
			if _, wErr := aw.Write(line); wErr != nil {
				return fmt.Errorf("write export artifact for %s: %w", res.ResType, wErr)
			}
			counts[res.ResType]++
			return nil
		}
		buf, exists := files[res.ResType]
		if !exists {
			buf = &bytes.Buffer{}
			files[res.ResType] = buf
			typesOrder = append(typesOrder, res.ResType)
		}
		buf.Write(line)
		counts[res.ResType]++
		return nil
	})

	for rt, aw := range artifactWriters {
		if cErr := aw.Close(); cErr != nil && err == nil {
			err = fmt.Errorf("close export artifact for %s: %w", rt, cErr)
		}
	}

	var fileBytes map[string][]byte
	if artifactStore != nil {
		if isProto && len(protoBundles) > 0 && err == nil {
			for rt, bMsg := range protoBundles {
				setProtoUint32Wrapper(bMsg, "total", uint32(counts[rt]))
				wire, mErr := proto.Marshal(bMsg)
				if mErr != nil {
					err = fmt.Errorf("marshal proto export bundle for %s: %w", rt, mErr)
					break
				}
				aw, oErr := artifactStore.OpenWriter(ctx, job.TenantID, job.ID, rt)
				if oErr != nil {
					err = fmt.Errorf("open proto export artifact for %s: %w", rt, oErr)
					break
				}
				if _, wErr := aw.Write(wire); wErr != nil {
					_ = aw.Close()
					err = fmt.Errorf("write proto export artifact for %s: %w", rt, wErr)
					break
				}
				if cErr := aw.Close(); cErr != nil {
					err = fmt.Errorf("close proto export artifact for %s: %w", rt, cErr)
					break
				}
			}
		}
		if err != nil || ctx.Err() != nil {
			_ = artifactStore.DeleteJob(context.Background(), job.TenantID, job.ID)
		}
	} else {
		fileBytes = make(map[string][]byte, len(files)+len(protoBundles))
		if isProto && len(protoBundles) > 0 {
			for rt, bMsg := range protoBundles {
				setProtoUint32Wrapper(bMsg, "total", uint32(counts[rt]))
				if wire, mErr := proto.Marshal(bMsg); mErr == nil {
					fileBytes[rt] = wire
				}
			}
		} else {
			for rt, buf := range files {
				fileBytes[rt] = buf.Bytes()
			}
		}
	}

	s.exportMu.Lock()
	job.TypesOrder = typesOrder
	job.Files = fileBytes
	job.Counts = counts
	if err != nil {
		job.Status = "failed"
		job.Err = err.Error()
	} else {
		job.Status = "completed"
	}
	s.exportMu.Unlock()

	if ctx.Err() == nil {
		// If job was cancelled/deleted on another replica while running, do not resurrect it.
		if s.store != nil {
			if existing, gErr := s.store.GetExportJob(context.Background(), job.TenantID, job.ID); gErr != nil || existing == nil {
				if artifactStore != nil {
					_ = artifactStore.DeleteJob(context.Background(), job.TenantID, job.ID)
				}
				return
			}
		}
		s.storeExportJob(job)
	}
}
