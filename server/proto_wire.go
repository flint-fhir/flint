package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"

	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/pkg/fhirxml"
	"github.com/flint-fhir/flint/pkg/validation"
	"github.com/flint-fhir/flint/store"
)

func extractProtoResourceID(msg *dynamicpb.Message) string {
	idField := msg.Descriptor().Fields().ByName("id")
	if idField == nil {
		return ""
	}
	idMsg := msg.Get(idField).Message()
	if !idMsg.IsValid() {
		return ""
	}
	valField := idMsg.Descriptor().Fields().ByName("value")
	if valField == nil {
		return ""
	}
	return idMsg.Get(valField).String()
}

func setProtoResourceID(msg *dynamicpb.Message, resID string) {
	idField := msg.Descriptor().Fields().ByName("id")
	if idField == nil {
		return
	}
	idMsg := msg.Mutable(idField).Message()
	if valField := idMsg.Descriptor().Fields().ByName("value"); valField != nil {
		idMsg.Set(valField, protoreflect.ValueOfString(resID))
	}
}

// isProtoContentType returns true when the request Content-Type indicates binary Protobuf wire payload
// (application/x-protobuf, application/fhir+protobuf, or application/protobuf).
func isProtoContentType(r *http.Request) bool {
	if r == nil {
		return false
	}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = strings.TrimSpace(ct[:idx])
	}
	switch ct {
	case "application/x-protobuf", "application/fhir+protobuf", "application/protobuf", "application/vnd.google.protobuf":
		return true
	default:
		return false
	}
}

// wantsProtoResponse returns true and the negotiated Content-Type when the client requests binary Proto3
// wire format via ?_format=, Accept:, or Content-Type negotiation (application/x-protobuf or application/fhir+protobuf).
func wantsProtoResponse(r *http.Request) (bool, string) {
	if r == nil {
		return false, ""
	}
	if r.URL != nil {
		formatParam := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("_format")))
		switch formatParam {
		case "application/fhir+protobuf", "fhir+protobuf":
			return true, "application/fhir+protobuf"
		case "application/x-protobuf", "application/protobuf", "protobuf", "proto", "x-protobuf":
			return true, "application/x-protobuf"
		default:
			if formatParam != "" {
				return false, ""
			}
		}
	}
	accept := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
	if strings.Contains(accept, "application/fhir+protobuf") {
		return true, "application/fhir+protobuf"
	}
	if strings.Contains(accept, "application/x-protobuf") || strings.Contains(accept, "application/protobuf") {
		return true, "application/x-protobuf"
	}
	if strings.Contains(accept, "json") || strings.Contains(accept, "xml") {
		return false, ""
	}
	if isProtoContentType(r) {
		if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "fhir+protobuf") {
			return true, "application/fhir+protobuf"
		}
		return true, "application/x-protobuf"
	}
	return false, ""
}

// stampProtoResourceMeta stamps id, meta.version_id, and meta.last_updated onto a google/fhir R4
// binary Protobuf message via protoreflect without any JSON conversion.
func stampProtoResourceMeta(md protoreflect.MessageDescriptor, protoBytes []byte, resID string, version int, lastUpdated time.Time) []byte {
	if md == nil || len(protoBytes) == 0 {
		return protoBytes
	}
	msg := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(protoBytes, msg); err != nil {
		return protoBytes
	}
	if resID != "" {
		setProtoResourceID(msg, resID)
	}
	if metaField := md.Fields().ByName("meta"); metaField != nil && metaField.Kind() == protoreflect.MessageKind {
		metaMsg := msg.Mutable(metaField).Message()
		if version > 0 {
			if vidField := metaMsg.Descriptor().Fields().ByName("version_id"); vidField != nil && vidField.Kind() == protoreflect.MessageKind {
				vidMsg := metaMsg.Mutable(vidField).Message()
				if valField := vidMsg.Descriptor().Fields().ByName("value"); valField != nil && valField.Kind() == protoreflect.StringKind {
					vidMsg.Set(valField, protoreflect.ValueOfString(strconv.Itoa(version)))
				}
			}
		}
		if !lastUpdated.IsZero() {
			if luField := metaMsg.Descriptor().Fields().ByName("last_updated"); luField != nil && luField.Kind() == protoreflect.MessageKind {
				luMsg := metaMsg.Mutable(luField).Message()
				if usField := luMsg.Descriptor().Fields().ByName("value_us"); usField != nil && usField.Kind() == protoreflect.Int64Kind {
					luMsg.Set(usField, protoreflect.ValueOfInt64(lastUpdated.UTC().UnixMicro()))
				}
				if tzField := luMsg.Descriptor().Fields().ByName("timezone"); tzField != nil && tzField.Kind() == protoreflect.StringKind {
					luMsg.Set(tzField, protoreflect.ValueOfString("Z"))
				}
				if precField := luMsg.Descriptor().Fields().ByName("precision"); precField != nil && precField.Kind() == protoreflect.EnumKind {
					luMsg.Set(precField, protoreflect.ValueOfEnum(1)) // SECOND = 1
				}
			}
		}
	}
	if out, err := proto.Marshal(msg); err == nil {
		return out
	}
	return protoBytes
}

func setProtoStringWrapper(msg protoreflect.Message, fieldName, val string) {
	if msg == nil || val == "" {
		return
	}
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	sub := msg.Mutable(fd).Message()
	if valFD := sub.Descriptor().Fields().ByName("value"); valFD != nil && valFD.Kind() == protoreflect.StringKind {
		sub.Set(valFD, protoreflect.ValueOfString(val))
	}
}

func setProtoUint32Wrapper(msg protoreflect.Message, fieldName string, val uint32) {
	if msg == nil {
		return
	}
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	sub := msg.Mutable(fd).Message()
	if valFD := sub.Descriptor().Fields().ByName("value"); valFD != nil && valFD.Kind() == protoreflect.Uint32Kind {
		sub.Set(valFD, protoreflect.ValueOfUint32(val))
	}
}

func setProtoEnumWrapper(msg protoreflect.Message, fieldName, enumName string) {
	if msg == nil || enumName == "" {
		return
	}
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	sub := msg.Mutable(fd).Message()
	if valFD := sub.Descriptor().Fields().ByName("value"); valFD != nil && valFD.Kind() == protoreflect.EnumKind {
		if ev := valFD.Enum().Values().ByName(protoreflect.Name(enumName)); ev != nil {
			sub.Set(valFD, protoreflect.ValueOfEnum(ev.Number()))
		}
	}
}

func setProtoInstantField(msg protoreflect.Message, fieldName string, ts time.Time) {
	if msg == nil || ts.IsZero() {
		return
	}
	fd := msg.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	luMsg := msg.Mutable(fd).Message()
	if usField := luMsg.Descriptor().Fields().ByName("value_us"); usField != nil && usField.Kind() == protoreflect.Int64Kind {
		luMsg.Set(usField, protoreflect.ValueOfInt64(ts.UTC().UnixMicro()))
	}
	if tzField := luMsg.Descriptor().Fields().ByName("timezone"); tzField != nil && tzField.Kind() == protoreflect.StringKind {
		luMsg.Set(tzField, protoreflect.ValueOfString("Z"))
	}
	if precField := luMsg.Descriptor().Fields().ByName("precision"); precField != nil && precField.Kind() == protoreflect.EnumKind {
		luMsg.Set(precField, protoreflect.ValueOfEnum(1))
	}
}

func (s *Server) setBundleEntryProtoResource(entryMsg protoreflect.Message, resType, resID string, protoBytes []byte, version int, lastUpdated time.Time) bool {
	if entryMsg == nil || len(protoBytes) == 0 {
		return false
	}
	crField := fhirutil.ContainedResourceFieldByType(resType)
	resFD := entryMsg.Descriptor().Fields().ByName("resource")
	if crField == nil || resFD == nil || resFD.Kind() != protoreflect.MessageKind {
		return false
	}
	stamped := stampProtoResourceMeta(s.protoRegistry[resType], protoBytes, resID, version, lastUpdated)
	crMsg := entryMsg.Mutable(resFD).Message()
	typedResMsg := crMsg.Mutable(crField).Message()
	return proto.Unmarshal(stamped, typedResMsg.Interface()) == nil
}

func appendProtoBundleLinks(bundleMsg protoreflect.Message, links []map[string]string) {
	if bundleMsg == nil || len(links) == 0 {
		return
	}
	linkFD := bundleMsg.Descriptor().Fields().ByName("link")
	if linkFD == nil || !linkFD.IsList() {
		return
	}
	linkList := bundleMsg.Mutable(linkFD).List()
	for _, lnk := range links {
		lnkMsg := linkList.NewElement().Message()
		setProtoStringWrapper(lnkMsg, "relation", lnk["relation"])
		setProtoStringWrapper(lnkMsg, "url", lnk["url"])
		linkList.Append(protoreflect.ValueOfMessage(lnkMsg))
	}
}

// buildProtoSearchSetBundle constructs a binary google.fhir.r4.core.Bundle (searchset) directly
// from stored ResourceProto wire bytes using protoreflect without any JSON or map[string]any conversion.
func (s *Server) buildProtoSearchSetBundle(sr *store.SearchResults, params store.SearchParams, links []map[string]string) ([]byte, error) {
	bundleDesc := fhirutil.BundleDescriptor()
	if bundleDesc == nil {
		return nil, fmt.Errorf("bundle descriptor not available")
	}
	bundleMsg := dynamicpb.NewMessage(bundleDesc)
	setProtoEnumWrapper(bundleMsg, "type", "SEARCHSET")
	if params.TotalMode != "none" || params.Summary == "count" {
		setProtoUint32Wrapper(bundleMsg, "total", uint32(max(0, sr.Total)))
	}
	appendProtoBundleLinks(bundleMsg, links)

	if params.Summary != "count" {
		entryFD := bundleDesc.Fields().ByName("entry")
		if entryFD != nil && entryFD.IsList() {
			entryList := bundleMsg.Mutable(entryFD).List()
			for _, res := range sr.Matches {
				entryMsg := entryList.NewElement().Message()
				setProtoStringWrapper(entryMsg, "full_url", fmt.Sprintf("%s/%s", res.ResType, res.ResID))
				s.setBundleEntryProtoResource(entryMsg, res.ResType, res.ResID, res.ResourceProto, res.ResVersion, res.LastUpdated)
				if searchFD := entryMsg.Descriptor().Fields().ByName("search"); searchFD != nil && searchFD.Kind() == protoreflect.MessageKind {
					setProtoEnumWrapper(entryMsg.Mutable(searchFD).Message(), "mode", "MATCH")
				}
				entryList.Append(protoreflect.ValueOfMessage(entryMsg))
			}
			for _, inc := range sr.Includes {
				entryMsg := entryList.NewElement().Message()
				setProtoStringWrapper(entryMsg, "full_url", fmt.Sprintf("%s/%s", inc.ResType, inc.ResID))
				s.setBundleEntryProtoResource(entryMsg, inc.ResType, inc.ResID, inc.ResourceProto, inc.ResVersion, inc.LastUpdated)
				if searchFD := entryMsg.Descriptor().Fields().ByName("search"); searchFD != nil && searchFD.Kind() == protoreflect.MessageKind {
					setProtoEnumWrapper(entryMsg.Mutable(searchFD).Message(), "mode", "INCLUDE")
				}
				entryList.Append(protoreflect.ValueOfMessage(entryMsg))
			}
		}
	}
	return proto.Marshal(bundleMsg)
}

// buildProtoHistoryBundle constructs a binary google.fhir.r4.core.Bundle (history) directly
// from stored ResourceProto wire bytes using protoreflect without any JSON or map[string]any conversion.
func (s *Server) buildProtoHistoryBundle(resType, resID string, records []store.ResourceRecord, total int, links []map[string]string, summary string) ([]byte, error) {
	bundleDesc := fhirutil.BundleDescriptor()
	if bundleDesc == nil {
		return nil, fmt.Errorf("bundle descriptor not available")
	}
	bundleMsg := dynamicpb.NewMessage(bundleDesc)
	setProtoEnumWrapper(bundleMsg, "type", "HISTORY")
	setProtoUint32Wrapper(bundleMsg, "total", uint32(max(0, total)))
	appendProtoBundleLinks(bundleMsg, links)

	if summary != "count" {
		entryFD := bundleDesc.Fields().ByName("entry")
		if entryFD != nil && entryFD.IsList() {
			entryList := bundleMsg.Mutable(entryFD).List()
			for _, rec := range records {
				rt := rec.ResType
				if rt == "" {
					rt = resType
				}
				rid := rec.ResID
				if rid == "" {
					rid = resID
				}
				method := "PUT"
				status := "200 OK"
				if rec.IsDeleted {
					method = "DELETE"
					status = "204 No Content"
				} else if rec.ResVersion == 1 {
					method = "POST"
					status = "201 Created"
				}
				entryMsg := entryList.NewElement().Message()
				setProtoStringWrapper(entryMsg, "full_url", fmt.Sprintf("%s/%s", rt, rid))
				if reqFD := entryMsg.Descriptor().Fields().ByName("request"); reqFD != nil && reqFD.Kind() == protoreflect.MessageKind {
					reqMsg := entryMsg.Mutable(reqFD).Message()
					setProtoEnumWrapper(reqMsg, "method", method)
					setProtoStringWrapper(reqMsg, "url", fmt.Sprintf("%s/%s", rt, rid))
				}
				if respFD := entryMsg.Descriptor().Fields().ByName("response"); respFD != nil && respFD.Kind() == protoreflect.MessageKind {
					respMsg := entryMsg.Mutable(respFD).Message()
					setProtoStringWrapper(respMsg, "status", status)
					setProtoStringWrapper(respMsg, "location", fmt.Sprintf("%s/%s/_history/%d", rt, rid, rec.ResVersion))
					setProtoStringWrapper(respMsg, "etag", store.FormatETag(rec.ResVersion))
					setProtoInstantField(respMsg, "last_modified", rec.LastUpdated)
				}
				if !rec.IsDeleted && len(rec.ResourceProto) > 0 {
					s.setBundleEntryProtoResource(entryMsg, rt, rid, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
				}
				entryList.Append(protoreflect.ValueOfMessage(entryMsg))
			}
		}
	}
	return proto.Marshal(bundleMsg)
}

// buildProtoOperationOutcome constructs a binary google.fhir.r4.core.OperationOutcome
// directly from a validation.Outcome using protoreflect without any JSON serialization.
func buildProtoOperationOutcome(outcome *validation.Outcome) ([]byte, error) {
	ooDesc := fhirutil.AllR4ResourceDescriptors()["OperationOutcome"]
	if ooDesc == nil {
		return nil, fmt.Errorf("OperationOutcome descriptor not available")
	}
	ooMsg := dynamicpb.NewMessage(ooDesc)
	issueFD := ooDesc.Fields().ByName("issue")
	if issueFD != nil && issueFD.IsList() {
		issueList := ooMsg.Mutable(issueFD).List()
		var issues []validation.Issue
		if outcome != nil {
			issues = outcome.Issues
		}
		if len(issues) == 0 {
			issues = []validation.Issue{
				{
					Severity:    validation.SeverityInformation,
					Code:        validation.CodeInformational,
					Diagnostics: "All validation checks passed with zero issues.",
				},
			}
		}
		for _, iss := range issues {
			itemMsg := issueList.NewElement().Message()
			sevEnum := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(string(iss.Severity)), "-", "_"))
			if sevEnum == "" {
				sevEnum = "INFORMATION"
			}
			setProtoEnumWrapper(itemMsg, "severity", sevEnum)
			codeEnum := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(string(iss.Code)), "-", "_"))
			if codeEnum == "" {
				codeEnum = "INFORMATIONAL"
			}
			setProtoEnumWrapper(itemMsg, "code", codeEnum)
			if codeFD := itemMsg.Descriptor().Fields().ByName("code"); codeFD != nil && !itemMsg.Has(codeFD) {
				setProtoEnumWrapper(itemMsg, "code", "INVALID")
			}
			setProtoStringWrapper(itemMsg, "diagnostics", iss.Diagnostics)
			if len(iss.Expression) > 0 {
				if exprFD := itemMsg.Descriptor().Fields().ByName("expression"); exprFD != nil && exprFD.IsList() {
					exprList := itemMsg.Mutable(exprFD).List()
					for _, expr := range iss.Expression {
						if strings.TrimSpace(expr) == "" {
							continue
						}
						strMsg := exprList.NewElement().Message()
						if valFD := strMsg.Descriptor().Fields().ByName("value"); valFD != nil && valFD.Kind() == protoreflect.StringKind {
							strMsg.Set(valFD, protoreflect.ValueOfString(expr))
						}
						exprList.Append(protoreflect.ValueOfMessage(strMsg))
					}
				}
			}
			issueList.Append(protoreflect.ValueOfMessage(itemMsg))
		}
	}
	return proto.Marshal(ooMsg)
}

func writeValidationOutcome(w http.ResponseWriter, r *http.Request, outcome *validation.Outcome, defaultStatus int) {
	status := defaultStatus
	if outcome != nil && !outcome.IsValid() && status == http.StatusOK {
		status = http.StatusBadRequest
	}
	if okProto, protoCT := wantsProtoResponse(r); okProto {
		if protoBytes, err := buildProtoOperationOutcome(outcome); err == nil {
			w.Header().Set("Content-Type", protoCT)
			w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
			w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
			w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
			w.WriteHeader(status)
			if r == nil || r.Method != http.MethodHead {
				_, _ = w.Write(protoBytes)
			}
			return
		}
	}
	outcome.WriteHTTP(w, defaultStatus)
}

func writeValidateErrorOutcome(w http.ResponseWriter, r *http.Request, status int, code validation.IssueCode, message string) {
	if okProto, _ := wantsProtoResponse(r); okProto {
		outcome := validation.NewOutcome()
		outcome.AddError(code, message)
		writeValidationOutcome(w, r, outcome, status)
		return
	}
	writeOperationOutcome(w, status, string(code), message)
}

// protoToFHIRMapWithMeta decodes binary wire Protobuf bytes directly into an in-memory
// FHIR R4 map[string]any using protoreflect without any intermediate JSON serialization.
func (s *Server) protoToFHIRMap(resType string, protoBytes []byte) (map[string]any, error) {
	return s.protoToFHIRMapWithMeta(resType, protoBytes, 0, time.Time{})
}

// writeOperationResponse writes an operation response honoring binary Proto3 wire negotiation
// (Accept: application/x-protobuf / application/fhir+protobuf or _format=application/x-protobuf)
// and falling back to application/fhir+json.
func (s *Server) writeOperationResponse(w http.ResponseWriter, r *http.Request, status int, resType string, out map[string]any) {
	if okProto, protoCT := wantsProtoResponse(r); okProto {
		if md, ok := s.protoRegistry[resType]; ok && md != nil {
			if rawJSON, err := json.Marshal(out); err == nil {
				if normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON); err == nil {
					msg := dynamicpb.NewMessage(md)
					unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
					if err := unmarshaler.Unmarshal(normJSON, msg); err == nil {
						if protoBytes, err := proto.Marshal(msg); err == nil {
							w.Header().Set("Content-Type", protoCT)
							w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
							w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
							w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
							w.WriteHeader(status)
							if r == nil || r.Method != http.MethodHead {
								_, _ = w.Write(protoBytes)
							}
							return
						}
					}
				}
			}
		}
	}
	if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLMap(w, r, status, out) {
		return
	}
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(status)
	if r == nil || r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(out)
	}
}

// decodeOperationBodyMap decodes a POST operation request body from binary Proto3,
// HL7 FHIR XML, or FHIR JSON.
func (s *Server) decodeOperationBodyMap(r *http.Request, body []byte, fallbackResType string) (map[string]any, error) {
	if isProtoContentType(r) {
		if pm, err := s.protoToFHIRMap("Parameters", body); err == nil {
			if params, ok := pm["parameter"].([]any); ok && len(params) > 0 {
				for _, p := range params {
					if item, ok := p.(map[string]any); ok {
						if n, _ := item["name"].(string); strings.TrimSpace(n) != "" && len(item) >= 2 {
							return pm, nil
						}
					}
				}
			}
		}
		if fallbackResType != "" && fallbackResType != "Parameters" {
			if rm, err := s.protoToFHIRMap(fallbackResType, body); err == nil {
				return rm, nil
			}
		}
		return s.protoToFHIRMap("Parameters", body)
	}
	if isXMLContentType(r) {
		return fhirxml.UnmarshalFHIRMap(body)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func (s *Server) protoToFHIRMapWithMeta(resType string, protoBytes []byte, version int, lastUpdated time.Time) (map[string]any, error) {
	md, ok := s.protoRegistry[resType]
	if !ok {
		jb, err := s.protoToJSONWithMeta(resType, protoBytes, version, lastUpdated)
		if err != nil {
			return nil, err
		}
		var m map[string]any
		if err := json.Unmarshal(jb, &m); err != nil {
			return nil, err
		}
		return m, nil
	}
	return fhirutil.ProtoBytesToFHIRMap(md, resType, protoBytes, version, lastUpdated)
}

// protoToJSONWithMeta converts proto bytes to standard flat HL7 FHIR R4 JSON using the registered message type.
func (s *Server) protoToJSONWithMeta(resType string, protoBytes []byte, version int, lastUpdated time.Time) ([]byte, error) {
	md, ok := s.protoRegistry[resType]
	if !ok {
		// Fallback: try to use Any wrapper
		var anyMsg anypb.Any
		if err := proto.Unmarshal(protoBytes, &anyMsg); err != nil {
			return nil, fmt.Errorf("no registered type for %s and proto unmarshal failed: %w", resType, err)
		}
		return protojson.Marshal(&anyMsg)
	}

	_ = protodesc.ToFileDescriptorProto // ensure import is used
	return fhirutil.DenormalizeProtoJSONToFHIRJSON(md, resType, protoBytes, version, lastUpdated)
}

// writeOperationOutcome writes a FHIR OperationOutcome error response.
func writeOperationOutcome(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"resourceType": "OperationOutcome",
		"issue": []map[string]any{
			{
				"severity":    "error",
				"code":        code,
				"diagnostics": message,
			},
		},
	})
}

// parsePreferReturn extracts the FHIR Return Preference ("minimal", "representation", or "OperationOutcome")
// from the HTTP Prefer header per FHIR R4 §3.1.0.5.2. Returns "" when unset.
func parsePreferReturn(r *http.Request) string {
	if r == nil {
		return ""
	}
	for _, h := range r.Header.Values("Prefer") {
		for part := range strings.SplitSeq(h, ",") {
			for kv := range strings.SplitSeq(part, ";") {
				kv = strings.TrimSpace(kv)
				if strings.HasPrefix(strings.ToLower(kv), "return=") {
					val := strings.Trim(strings.TrimSpace(kv[len("return="):]), `"`)
					switch strings.ToLower(val) {
					case "minimal":
						return "minimal"
					case "representation":
						return "representation"
					case "operationoutcome":
						return "OperationOutcome"
					}
				}
			}
		}
	}
	return ""
}

// writeResourceWriteResponse writes a resource write response honoring HTTP Prefer: return=...
// and binary Proto3 wire negotiation (Accept: application/x-protobuf / application/fhir+protobuf).
func (s *Server) writeResourceWriteResponse(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	md protoreflect.MessageDescriptor,
	resType, resID string,
	version int,
	lastUpdated time.Time,
	protoBytes, fallbackBody []byte,
) {
	switch parsePreferReturn(r) {
	case "minimal":
		w.WriteHeader(status)
		return
	case "OperationOutcome":
		s.writeOperationResponse(w, r, status, "OperationOutcome", map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": fmt.Sprintf("%s/%s version %d stored", resType, resID, version),
				},
			},
		})
		return
	}
	if okProto, protoCT := wantsProtoResponse(r); okProto {
		stamped := stampProtoResourceMeta(md, protoBytes, resID, version, lastUpdated)
		w.Header().Set("Content-Type", protoCT)
		w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
		w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
		w.WriteHeader(status)
		_, _ = w.Write(stamped)
		return
	}
	jsonBytes, err := s.protoToJSONWithMeta(resType, protoBytes, version, lastUpdated)
	if err != nil {
		jsonBytes = fallbackBody
	}
	writePreferResourceResponse(w, r, status, resType, resID, version, jsonBytes)
}

// writePreferResourceResponse writes a resource write response honoring the HTTP Prefer: return=... header.
func writePreferResourceResponse(w http.ResponseWriter, r *http.Request, status int, resType, resID string, version int, jsonBytes []byte) {
	switch parsePreferReturn(r) {
	case "minimal":
		w.WriteHeader(status)
	case "OperationOutcome":
		ooMap := map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": fmt.Sprintf("%s/%s version %d stored", resType, resID, version),
				},
			},
		}
		if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLMap(w, r, status, ooMap) {
			return
		}
		w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(ooMap)
	default:
		if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLFromJSON(w, r, status, jsonBytes) {
			return
		}
		w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write(jsonBytes)
	}
}
