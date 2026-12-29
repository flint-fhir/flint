package mpi

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWave1ZitadelTokenSourceLeaderHonorsCallerContext(t *testing.T) {
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	keyJSON, err := json.Marshal(map[string]any{
		"type":   "serviceaccount",
		"keyId":  "kid-1",
		"key":    keyPEM,
		"userId": "usr-1",
	})
	if err != nil {
		t.Fatalf("marshal key json: %v", err)
	}

	release := make(chan struct{})
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()
	defer close(release)

	ts, err := NewZitadelTokenSource(ZitadelTokenSourceConfig{
		Issuer:     slowSrv.URL,
		Audience:   "aud-1",
		KeyJSON:    string(keyJSON),
		HTTPClient: &http.Client{Timeout: 5 * time.Second},
	})
	if err != nil {
		t.Fatalf("NewZitadelTokenSource: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := ts.TenantToken(ctx, "12345", 0); err == nil {
		t.Fatal("expected context deadline exceeded")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("leader blocked past caller context deadline: %s", elapsed)
	}
}
