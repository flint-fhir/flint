package automq_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/automq"
	"github.com/flint-fhir/flint/pkg/telemetry"
)

func TestProducer_BuildRecord(t *testing.T) {
	p := &automq.Producer{
		TopicPrefix: "fhir.",
	}

	tests := []struct {
		name         string
		msg          automq.Message
		wantTopic    string
		wantKey      string
		wantOp       string
		wantTenantID string
	}{
		{
			name: "Patient upsert with tenant",
			msg: automq.Message{
				TenantID:  "tenant_a",
				ResType:   "Patient",
				ResID:     "pat-100",
				ProtoData: []byte("proto-payload-bytes"),
				Op:        "U",
			},
			wantTopic:    "fhir.Patient",
			wantKey:      "tenant_a/pat-100",
			wantOp:       "U",
			wantTenantID: "tenant_a",
		},
		{
			name: "Observation delete tombstone with tenant",
			msg: automq.Message{
				TenantID:  "tenant_b",
				ResType:   "Observation",
				ResID:     "obs-555",
				ProtoData: nil,
				Op:        "D",
			},
			wantTopic:    "fhir.Observation",
			wantKey:      "tenant_b/obs-555",
			wantOp:       "D",
			wantTenantID: "tenant_b",
		},
		{
			name: "Resource without tenant falls back to bare ResID",
			msg: automq.Message{
				TenantID:  "",
				ResType:   "Condition",
				ResID:     "cond-999",
				ProtoData: []byte("proto"),
				Op:        "U",
			},
			wantTopic:    "fhir.Condition",
			wantKey:      "cond-999",
			wantOp:       "U",
			wantTenantID: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			record := p.BuildRecord(tt.msg)
			require.NotNil(t, record)

			assert.Equal(t, tt.wantTopic, record.Topic)
			assert.Equal(t, tt.wantKey, string(record.Key))
			assert.Equal(t, tt.msg.ProtoData, record.Value)

			headerMap := make(map[string]string)
			for _, h := range record.Headers {
				headerMap[h.Key] = string(h.Value)
			}

			assert.Equal(t, tt.wantTenantID, headerMap["tenant_id"])
			assert.Equal(t, tt.msg.ResType, headerMap["res_type"])
			assert.Equal(t, tt.msg.ResID, headerMap["res_id"])
			assert.Equal(t, tt.wantOp, headerMap["op"])
		})
	}
}

func TestProducer_ApicurioSchemaRegistryAndFraming(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/apis/ccompat/v7/subjects/fhir.Patient-value/versions", r.URL.Path)
		assert.Equal(t, "application/vnd.schemaregistry.v1+json", r.Header.Get("Content-Type"))

		var reqBody map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&reqBody))
		assert.Equal(t, "PROTOBUF", reqBody["schemaType"])
		assert.Equal(t, automq.ResourceEnvelopeProtoSchema, reqBody["schema"])

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":7}`))
	}))
	defer srv.Close()

	p := &automq.Producer{
		TopicPrefix:       "fhir.",
		SchemaRegistryURL: srv.URL + "/apis/ccompat/v7",
	}

	id1, err := p.EnsureSchemaID(context.Background(), "fhir.Patient")
	require.NoError(t, err)
	assert.Equal(t, uint32(7), id1)

	// Second call hits in-memory cache without another HTTP request
	id2, err := p.EnsureSchemaID(context.Background(), "fhir.Patient")
	require.NoError(t, err)
	assert.Equal(t, uint32(7), id2)
	assert.Equal(t, int32(1), calls.Load())

	msg := automq.Message{
		TenantID:  "tenant_a",
		ResType:   "Patient",
		ResID:     "pat-001",
		ProtoData: []byte(`{"resourceType":"Patient","id":"pat-001"}`),
		Op:        "U",
	}
	rec := p.BuildRecord(msg)
	gotID, rawProto, err := automq.UnwrapConfluentProtobuf(rec.Value)
	require.NoError(t, err)
	assert.Equal(t, uint32(7), gotID)
	assert.Equal(t, automq.EncodeResourceEnvelopeProto(msg), rawProto)
}

func TestTopicSet(t *testing.T) {
	topics := automq.TopicSet([]automq.Message{
		{ResType: "Patient"},
		{ResType: "Observation"},
		{ResType: "Patient"},
		{ResType: "Encounter"},
	})
	assert.Equal(t, []string{"Patient", "Observation", "Encounter"}, topics)
}

func TestMemoryPublisher(t *testing.T) {
	pub := automq.NewMemoryPublisher()
	require.Empty(t, pub.Messages())

	err := pub.Publish(context.Background(), []automq.Message{
		{
			TenantID:  "tenant_1",
			ResType:   "Patient",
			ResID:     "pat-1",
			ProtoData: []byte{1, 2, 3},
			Op:        "U",
		},
		{
			TenantID: "tenant_1",
			ResType:  "Patient",
			ResID:    "pat-1",
			Op:       "D",
		},
	})
	require.NoError(t, err)

	msgs := pub.Messages()
	require.Len(t, msgs, 2)
	assert.Equal(t, "U", msgs[0].Op)
	assert.Equal(t, "D", msgs[1].Op)

	pub.Reset()
	assert.Empty(t, pub.Messages())
}

func TestNewProducer(t *testing.T) {
	_, err := automq.NewProducer(automq.Config{})
	require.Error(t, err)

	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	prod, err := automq.NewProducer(automq.Config{
		Brokers:     []string{"127.0.0.1:19092"},
		TopicPrefix: "fhir.",
		Logger:      logger,
	})
	require.NoError(t, err)
	require.NotNil(t, prod)
	assert.Equal(t, "fhir.", prod.TopicPrefix)
	require.NoError(t, prod.Publish(context.Background(), nil))
	prod.Close()
}

func TestProducer_TraceContextHeadersAndErrorBranches(t *testing.T) {
	sc, ok := telemetry.ParseTraceParent("00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	require.True(t, ok)
	sc.TraceState = "flint=node-a"
	ctx := telemetry.ContextWithSpanContext(context.Background(), sc)

	p := &automq.Producer{
		TopicPrefix:     "fhir.",
		DefaultSchemaID: 42,
	}
	defID, err := p.EnsureSchemaID(ctx, "fhir.Patient")
	require.NoError(t, err)
	assert.Equal(t, uint32(42), defID)

	rec := p.BuildRecordWithContext(ctx, automq.Message{
		TenantID:  "demo",
		ResType:   "Patient",
		ResID:     "pat-trace-1",
		ProtoData: []byte{0x0a, 0x02, 0x69, 0x64},
		Op:        "U",
	})
	hdrs := make(map[string]string, len(rec.Headers))
	for _, h := range rec.Headers {
		hdrs[h.Key] = string(h.Value)
	}
	assert.Equal(t, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", hdrs["traceparent"])
	assert.Equal(t, "flint=node-a", hdrs["tracestate"])

	// Confluent framing error cases
	_, _, err = automq.UnwrapConfluentProtobuf([]byte{0x00, 0x01})
	require.Error(t, err)
	_, _, err = automq.UnwrapConfluentProtobuf([]byte{0x01, 0, 0, 0, 1, 0})
	require.Error(t, err)
	_, _, err = automq.UnwrapConfluentProtobuf([]byte{0x00, 0, 0, 0, 1, 0x01})
	require.Error(t, err)

	// Nil client Publish error + Schema Registry HTTP error & bad JSON + cancelled ProduceSync
	require.Error(t, p.Publish(ctx, []automq.Message{{ResType: "Patient", ResID: "p1"}}))

	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01", r.Header.Get("Traceparent"))
		if r.URL.Path == "/subjects/fhir.BadJSON-value/versions" {
			_, _ = w.Write([]byte(`{"id":0}`))
			return
		}
		if r.URL.Path == "/subjects/fhir.MalformedJSON-value/versions" {
			_, _ = w.Write([]byte(`{not-json`))
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	prod, err := automq.NewProducer(automq.Config{
		Brokers:           []string{"127.0.0.1:1"},
		TopicPrefix:       "fhir.",
		SchemaRegistryURL: errSrv.URL,
	})
	require.NoError(t, err)
	defer prod.Close()

	_, err = prod.EnsureSchemaID(ctx, "fhir.Observation")
	require.Error(t, err)
	_, err = prod.EnsureSchemaID(ctx, "fhir.BadJSON")
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "%!w")
	_, err = prod.EnsureSchemaID(ctx, "fhir.MalformedJSON")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid response")
	require.Error(t, prod.Publish(ctx, []automq.Message{{ResType: "Observation", ResID: "o1"}}))

	// Cancelled context immediately terminates ProduceSync without waiting on unreachable broker
	prodNoReg, err := automq.NewProducer(automq.Config{
		Brokers:     []string{"127.0.0.1:1"},
		TopicPrefix: "fhir.",
	})
	require.NoError(t, err)
	defer prodNoReg.Close()
	cCtx, cancel := context.WithCancel(ctx)
	cancel()
	require.Error(t, prodNoReg.Publish(cCtx, []automq.Message{{TenantID: "demo", ResType: "Patient", ResID: "p1", Op: "U"}}))
}

func TestProducer_EnsureSchemaID_NonBlockingCachedLookupAndEscaping(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var gotEscapedPath atomic.Value

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/subjects/fhir.Patient-value/versions":
			_, _ = w.Write([]byte(`{"id":11}`))
		case "/subjects/fhir.Observation-value/versions":
			close(started)
			<-release
			_, _ = w.Write([]byte(`{"id":12}`))
		case "/subjects/fhir.Custom%2FType-value/versions":
			gotEscapedPath.Store(r.URL.EscapedPath())
			_, _ = w.Write([]byte(`{"id":13}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	prod, err := automq.NewProducer(automq.Config{
		Brokers:           []string{"127.0.0.1:1"},
		TopicPrefix:       "fhir.",
		SchemaRegistryURL: srv.URL,
	})
	require.NoError(t, err)
	defer prod.Close()

	// Seed cache for fhir.Patient.
	id, err := prod.EnsureSchemaID(context.Background(), "fhir.Patient")
	require.NoError(t, err)
	assert.Equal(t, uint32(11), id)

	// Start a slow registration for fhir.Observation.
	errCh := make(chan error, 1)
	go func() {
		obsID, regErr := prod.EnsureSchemaID(context.Background(), "fhir.Observation")
		if regErr == nil && obsID != 12 {
			errCh <- assert.AnError
			return
		}
		errCh <- regErr
	}()

	<-started

	// Cached lookups and record building must not block while fhir.Observation is registering.
	done := make(chan struct{})
	go func() {
		defer close(done)
		gotID, lookupErr := prod.EnsureSchemaID(context.Background(), "fhir.Patient")
		assert.NoError(t, lookupErr)
		assert.Equal(t, uint32(11), gotID)

		rec := prod.BuildRecord(automq.Message{
			TenantID:  "demo",
			ResType:   "Patient",
			ResID:     "p-1",
			ProtoData: []byte("p"),
			Op:        "U",
		})
		wrappedID, _, unwrapErr := automq.UnwrapConfluentProtobuf(rec.Value)
		assert.NoError(t, unwrapErr)
		assert.Equal(t, uint32(11), wrappedID)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("cached EnsureSchemaID/BuildRecord blocked on slow registration")
	}

	close(release)
	require.NoError(t, <-errCh)

	// Subject names with reserved path characters must be escaped.
	customID, err := prod.EnsureSchemaID(context.Background(), "fhir.Custom/Type")
	require.NoError(t, err)
	assert.Equal(t, uint32(13), customID)
	assert.Equal(t, "/subjects/fhir.Custom%2FType-value/versions", gotEscapedPath.Load())
}
