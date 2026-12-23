package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

func (s *Server) parseBulkImportBlocks(ctx context.Context, contentType string, body []byte) ([]importSourceBlock, error) {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	var root map[string]any
	if strings.Contains(ct, "protobuf") || strings.Contains(ct, "fhir+proto") {
		if pm, err := s.protoToFHIRMap("Parameters", body); err == nil {
			if params, ok := pm["parameter"].([]any); ok && len(params) > 0 {
				for _, p := range params {
					if item, ok := p.(map[string]any); ok {
						if n, _ := item["name"].(string); (n == "input" || n == "inputFormat") && len(item) >= 2 {
							root = pm
							break
						}
					}
				}
			}
		}
		if root == nil {
			bundleMap, err := fhirutil.ProtoBytesToFHIRMap(fhirutil.BundleDescriptor(), "Bundle", body, 0, time.Time{})
			if err != nil {
				return nil, fmt.Errorf("invalid Bundle protobuf in $import request: %w", err)
			}
			entries, _ := bundleMap["entry"].([]any)
			var blocks []importSourceBlock
			for _, rawE := range entries {
				em, ok := rawE.(map[string]any)
				if !ok {
					continue
				}
				resMap, ok := em["resource"].(map[string]any)
				if !ok || resMap == nil {
					continue
				}
				rt, _ := resMap["resourceType"].(string)
				lineBytes, err := json.Marshal(resMap)
				if err != nil {
					continue
				}
				blocks = append(blocks, importSourceBlock{
					ResourceType: rt,
					NDJSON:       string(lineBytes),
				})
			}
			return blocks, nil
		}
	}
	if strings.Contains(ct, "ndjson") {
		return []importSourceBlock{{NDJSON: string(body)}}, nil
	}

	if root == nil {
		if err := json.Unmarshal(body, &root); err != nil {
			// Fallback: treat multi-line JSON objects as raw NDJSON stream
			if bytes.Contains(body, []byte("\n")) {
				return []importSourceBlock{{NDJSON: string(body)}}, nil
			}
			return nil, fmt.Errorf("invalid JSON in $import request: %w", err)
		}
	}

	rt, _ := root["resourceType"].(string)
	if rt != "Parameters" {
		// Single FHIR resource or NDJSON with 1 line
		if rt != "" {
			return []importSourceBlock{{ResourceType: rt, NDJSON: string(body)}}, nil
		}
		return nil, fmt.Errorf("$import JSON body must be a FHIR Parameters resource or NDJSON stream")
	}

	params, _ := root["parameter"].([]any)
	var blocks []importSourceBlock
	for _, p := range params {
		pm, ok := p.(map[string]any)
		if !ok {
			continue
		}
		name, _ := pm["name"].(string)
		switch name {
		case "inputFormat":
			fmtVal := strings.TrimSpace(extractParameterString(pm))
			if fmtVal != "" && !isSupportedNDJSONFormat(fmtVal) {
				return nil, fmt.Errorf("unsupported $import inputFormat %q (must be application/fhir+ndjson)", fmtVal)
			}
		case "input":
			var expectedType, rawURL, rawContent string
			if parts, ok := pm["part"].([]any); ok {
				for _, rawPart := range parts {
					partMap, ok := rawPart.(map[string]any)
					if !ok {
						continue
					}
					pName, _ := partMap["name"].(string)
					switch pName {
					case "type":
						expectedType = strings.TrimSpace(extractParameterString(partMap))
					case "url":
						rawURL = strings.TrimSpace(extractParameterString(partMap))
					case "content", "data":
						rawContent = extractParameterString(partMap)
					}
				}
			}
			if rawContent == "" {
				rawContent = extractParameterString(pm)
			}
			if rawContent != "" && rawURL == "" {
				blocks = append(blocks, importSourceBlock{
					ResourceType: expectedType,
					NDJSON:       rawContent,
				})
				continue
			}
			if rawURL != "" {
				ndjson, err := s.resolveImportInputURL(ctx, rawURL)
				if err != nil {
					return nil, err
				}
				blocks = append(blocks, importSourceBlock{
					ResourceType: expectedType,
					NDJSON:       ndjson,
					SourceURL:    rawURL,
				})
			}
		}
	}
	return blocks, nil
}

func (s *Server) resolveImportInputURL(ctx context.Context, rawURL string) (string, error) {
	if strings.HasPrefix(rawURL, "data:") {
		commaIdx := strings.IndexByte(rawURL, ',')
		if commaIdx == -1 {
			return "", fmt.Errorf("invalid data: URI in $import input.url")
		}
		meta := rawURL[5:commaIdx]
		payload := rawURL[commaIdx+1:]
		if strings.Contains(strings.ToLower(meta), ";base64") {
			decoded, err := base64.StdEncoding.DecodeString(payload)
			if err != nil {
				return "", fmt.Errorf("invalid base64 data: URI in $import input.url: %w", err)
			}
			return string(decoded), nil
		}
		unescaped, err := url.PathUnescape(payload)
		if err != nil {
			return payload, nil
		}
		return unescaped, nil
	}

	if strings.HasPrefix(rawURL, "{") {
		return rawURL, nil
	}

	if err := ValidateSubscriptionEndpoint(rawURL, s.disallowPrivateWebhooks.Load()); err != nil {
		return "", fmt.Errorf("invalid $import input.url %q: %w", rawURL, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("build request for $import input.url %q: %w", rawURL, err)
	}
	req.Header.Set("Accept", "application/fhir+ndjson, application/x-ndjson, application/json")
	client, closeTransport := s.newSafeOutboundHTTPClient(15*time.Second, 3)
	defer closeTransport()
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch $import input.url %q: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fetch $import input.url %q returned HTTP %d", rawURL, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 50*1024*1024))
	if err != nil {
		return "", fmt.Errorf("read $import input.url %q: %w", rawURL, err)
	}
	return string(b), nil
}

func (s *Server) importSingleNDJSONResource(ctx context.Context, tenant, expectedType string, rawJSON []byte, secCtx *auth.SecurityContext) (string, string, error) {
	var root map[string]any
	if err := json.Unmarshal(rawJSON, &root); err != nil {
		return "", "", fmt.Errorf("malformed JSON: %w", err)
	}
	resType, _ := root["resourceType"].(string)
	resType = strings.TrimSpace(resType)
	if resType == "" {
		return "", "", fmt.Errorf("missing resourceType")
	}
	if expectedType != "" && !strings.EqualFold(expectedType, resType) {
		return "", "", fmt.Errorf("resourceType %q does not match input block type %q", resType, expectedType)
	}

	md, ok := s.protoRegistry[resType]
	if !ok {
		return "", "", fmt.Errorf("unsupported resourceType %q", resType)
	}

	if secCtx == nil {
		if sc, ok := auth.FromContext(ctx); ok {
			secCtx = sc
		}
	}
	if secCtx != nil {
		if !auth.Allows(secCtx, resType, auth.ActionCreate) && !auth.Allows(secCtx, resType, auth.ActionUpdate) {
			return "", "", fmt.Errorf("insufficient SMART scope to import %s", resType)
		}
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			return "", "", wbErr
		}
	}

	if s.validator != nil {
		outcome := s.validator.ValidateJSON(resType, rawJSON)
		if !outcome.IsValid() {
			if len(outcome.Issues) > 0 {
				return "", "", fmt.Errorf("validation failed for %s: %s", resType, outcome.Issues[0].Diagnostics)
			}
			return "", "", fmt.Errorf("validation failed for %s", resType)
		}
	}

	if err := s.validateSubscriptionResourceJSON(resType, rawJSON); err != nil {
		return "", "", err
	}
	rawJSON = normalizeSubscriptionOnWrite(resType, rawJSON)

	normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	if err != nil {
		return "", "", fmt.Errorf("normalize %s JSON: %w", resType, err)
	}

	msg := dynamicpb.NewMessage(md)
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
		return "", "", fmt.Errorf("unmarshal %s proto: %w", resType, err)
	}

	resID := extractProtoResourceID(msg)
	if resID == "" {
		resID = generateID()
		setProtoResourceID(msg, resID)
	}

	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		return "", "", fmt.Errorf("marshal %s proto: %w", resType, err)
	}

	if wbErr := s.enforceWriteBoundary(ctx, secCtx, tenant, resType, msg, protoBytes, nil, nil); wbErr != nil {
		return "", "", wbErr
	}

	if err := s.persistImportedProtoResource(ctx, tenant, resType, resID, protoBytes); err != nil {
		return "", "", err
	}
	return resType, resID, nil
}

func (s *Server) importSingleProtoResource(ctx context.Context, tenant, resType string, protoBytes []byte, secCtx *auth.SecurityContext) (string, string, error) {
	resType = strings.TrimSpace(resType)
	if resType == "" {
		return "", "", fmt.Errorf("missing resourceType")
	}
	md, ok := s.protoRegistry[resType]
	if !ok {
		return "", "", fmt.Errorf("unsupported resourceType %q", resType)
	}
	if secCtx == nil {
		if sc, ok := auth.FromContext(ctx); ok {
			secCtx = sc
		}
	}
	if secCtx != nil {
		if !auth.Allows(secCtx, resType, auth.ActionCreate) && !auth.Allows(secCtx, resType, auth.ActionUpdate) {
			return "", "", fmt.Errorf("insufficient SMART scope to import %s", resType)
		}
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			return "", "", wbErr
		}
	}

	msg := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(protoBytes, msg); err != nil {
		return "", "", fmt.Errorf("unmarshal %s proto: %w", resType, err)
	}

	if s.validator != nil {
		resMap, err := fhirutil.ProtoBytesToFHIRMap(md, resType, protoBytes, 0, time.Time{})
		if err != nil {
			return "", "", fmt.Errorf("decode %s for validation: %w", resType, err)
		}
		outcome := s.validator.ValidateResource(resType, resMap)
		if !outcome.IsValid() {
			if len(outcome.Issues) > 0 {
				return "", "", fmt.Errorf("validation failed for %s: %s", resType, outcome.Issues[0].Diagnostics)
			}
			return "", "", fmt.Errorf("validation failed for %s", resType)
		}
	}
	if strings.EqualFold(resType, "Subscription") {
		rawJSON, err := fhirutil.DenormalizeProtoJSONToFHIRJSON(md, resType, protoBytes, 0, time.Time{})
		if err != nil {
			return "", "", fmt.Errorf("encode Subscription for validation: %w", err)
		}
		if err := s.validateSubscriptionResourceJSON(resType, rawJSON); err != nil {
			return "", "", err
		}
	}

	resID := extractProtoResourceID(msg)
	if resID == "" {
		resID = generateID()
		setProtoResourceID(msg, resID)
		var err error
		protoBytes, err = proto.Marshal(msg)
		if err != nil {
			return "", "", fmt.Errorf("marshal %s proto: %w", resType, err)
		}
	}

	if wbErr := s.enforceWriteBoundary(ctx, secCtx, tenant, resType, msg, protoBytes, nil, nil); wbErr != nil {
		return "", "", wbErr
	}

	if err := s.persistImportedProtoResource(ctx, tenant, resType, resID, protoBytes); err != nil {
		return "", "", err
	}
	return resType, resID, nil
}

func (s *Server) persistImportedProtoResource(ctx context.Context, tenant, resType, resID string, protoBytes []byte) error {
	var idx *store.SearchIndexes
	if extractor, ok := s.extractors[resType]; ok {
		idx, _ = extractor(tenant, resID, protoBytes)
	}
	if strings.EqualFold(resType, "Provenance") {
		s.enrichProvenancePatientIndex(ctx, tenant, resID, idx)
	}

	rec, err := s.store.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      tenant,
		ResType:       resType,
		ResID:         resID,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
	})
	if err != nil {
		return fmt.Errorf("store %s/%s: %w", resType, resID, err)
	}

	s.publishCDC(ctx, automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: protoBytes,
		Op:        "U",
	})
	s.dispatchSubscriptions(ctx, tenant, resType, resID, protoBytes, rec.ResVersion, rec.LastUpdated, idx)
	return nil
}
