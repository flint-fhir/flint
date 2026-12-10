package server_test

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	codespb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/codes_go_proto"
	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	obspb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/observation_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/fhirkit/stream"
	"github.com/flint-fhir/flint/pkg/validation"
	"github.com/flint-fhir/flint/server"
)

func TestBulkImport_DelimitedProto3(t *testing.T) {
	sqStore := openMemorySQLiteStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(sqStore, logger)
	srv.SetValidator(validation.NewEngine(validation.DefaultOptions()))
	server.RegisterDefaultResourceTypes(srv)
	handler := srv.Handler()
	tenant := "t-delim"

	mintToken := func(scopes string) string {
		rec, tokMap := doReq(t, handler, http.MethodPost, "/oauth2/token",
			"grant_type=client_credentials&client_id=delim-client&scope="+url.QueryEscape(scopes),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
		require.Equal(t, http.StatusOK, rec.Code)
		tok, _ := tokMap["access_token"].(string)
		require.NotEmpty(t, tok)
		return tok
	}

	sysToken := mintToken("system/*.cruds user/*.cruds")
	readOnlyToken := mintToken("user/Patient.rs")

	pat := &patpb.Patient{
		Id:     &dtpb.Id{Value: "delim-pat-1"},
		Active: &dtpb.Boolean{Value: true},
		Gender: &patpb.Patient_GenderCode{Value: codespb.AdministrativeGenderCode_FEMALE},
		Name: []*dtpb.HumanName{{
			Family: &dtpb.String{Value: "Hamilton"},
			Given:  []*dtpb.String{{Value: "Margaret"}},
		}},
		Identifier: []*dtpb.Identifier{{
			System: &dtpb.Uri{Value: "urn:azra:apid"},
			Value:  &dtpb.String{Value: "apid-delim-1"},
		}},
	}
	obs := &obspb.Observation{
		Id:     &dtpb.Id{Value: "delim-obs-1"},
		Status: &obspb.Observation_StatusCode{Value: codespb.ObservationStatusCode_FINAL},
		Code: &dtpb.CodeableConcept{
			Coding: []*dtpb.Coding{{
				System: &dtpb.Uri{Value: "http://loinc.org"},
				Code:   &dtpb.Code{Value: "8867-4"},
			}},
		},
		Subject: &dtpb.Reference{
			Reference: &dtpb.Reference_PatientId{
				PatientId: &dtpb.ReferenceId{Value: "delim-pat-1"},
			},
		},
	}

	var payload bytes.Buffer
	pw := stream.NewProtoDelimWriter(&payload)
	require.NoError(t, pw.WriteResource("Patient", pat))
	require.NoError(t, pw.WriteResource("Observation", obs))

	t.Run("Synchronous delimited import persists and serves resources", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$import", bytes.NewReader(payload.Bytes()))
		req.Header.Set("Authorization", "Bearer "+sysToken)
		req.Header.Set("Content-Type", stream.ContentTypeProtoDelimited)
		req.Header.Set("Accept", "application/fhir+json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "Successfully imported 2 FHIR resource(s) via $import")

		// Verify Patient and Observation were persisted cleanly.
		getPat, patMap := doReq(t, handler, http.MethodGet, "/fhir/r4/"+tenant+"/Patient/delim-pat-1", "", map[string]string{
			"Authorization": "Bearer " + sysToken,
		})
		require.Equal(t, http.StatusOK, getPat.Code)
		assert.Equal(t, "female", patMap["gender"])

		getObs, obsMap := doReq(t, handler, http.MethodGet, "/fhir/r4/"+tenant+"/Observation/delim-obs-1", "", map[string]string{
			"Authorization": "Bearer " + sysToken,
		})
		require.Equal(t, http.StatusOK, getObs.Code)
		assert.Equal(t, "final", obsMap["status"])
	})

	t.Run("Asynchronous Prefer respond-async returns 202 and completes poll", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$import", bytes.NewReader(payload.Bytes()))
		req.Header.Set("Authorization", "Bearer "+sysToken)
		req.Header.Set("Content-Type", "application/x-protobuf-delimited")
		req.Header.Set("Prefer", "respond-async")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
		loc := rec.Header().Get("Content-Location")
		require.NotEmpty(t, loc)
		u, err := url.Parse(loc)
		require.NoError(t, err)

		pollRec, _ := doReq(t, handler, http.MethodGet, u.Path, "", map[string]string{
			"Authorization": "Bearer " + sysToken,
		})
		require.Equal(t, http.StatusOK, pollRec.Code, pollRec.Body.String())
		var pollOut map[string]any
		require.NoError(t, json.Unmarshal(pollRec.Body.Bytes(), &pollOut))
		assert.Contains(t, pollRec.Body.String(), `"output"`)
	})

	t.Run("SMART scope enforcement rejects write-unauthorized token", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$import", bytes.NewReader(payload.Bytes()))
		req.Header.Set("Authorization", "Bearer "+readOnlyToken)
		req.Header.Set("Content-Type", stream.ContentTypeProtoDelimited)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		assert.Contains(t, strings.ToLower(rec.Body.String()), "smart scope")
	})

	t.Run("Truncated or oversized frame returns 400 Bad Request", func(t *testing.T) {
		var trunc bytes.Buffer
		var lenBuf [binary.MaxVarintLen64]byte
		n := binary.PutUvarint(lenBuf[:], 64)
		trunc.Write(lenBuf[:n])
		trunc.WriteString("partial")

		req := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$import", &trunc)
		req.Header.Set("Authorization", "Bearer "+sysToken)
		req.Header.Set("Content-Type", stream.ContentTypeProtoDelimited)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

		// Empty body returns 400 Bad Request.
		emptyReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$import", nil)
		emptyReq.Header.Set("Authorization", "Bearer "+sysToken)
		emptyReq.Header.Set("Content-Type", stream.ContentTypeProtoDelimited)
		emptyRec := httptest.NewRecorder()
		handler.ServeHTTP(emptyRec, emptyReq)
		require.Equal(t, http.StatusBadRequest, emptyRec.Code, emptyRec.Body.String())
	})
}
