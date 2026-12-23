package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.temporal.io/sdk/client"
	"google.golang.org/protobuf/proto"

	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"

	"github.com/flint-fhir/flint/ingest/workflow"
)

func runHTTPLoad(ctx context.Context, cfg Config, m *Metrics) {
	transport := &http.Transport{
		MaxIdleConns:        500,
		MaxIdleConnsPerHost: cfg.Workers * 2,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   10 * time.Second,
	}

	// Pre-generate raw bundle or binary Proto3 wire templates
	isProtoWire := strings.EqualFold(cfg.Wire, "proto") || strings.EqualFold(cfg.Wire, "protobuf") || strings.EqualFold(cfg.Wire, "x-protobuf")
	var templates [][]byte
	targetURL := cfg.URL
	contentType := "application/fhir+json"
	if isProtoWire {
		templates = generateProtoPayloads(100)
		contentType = "application/x-protobuf"
		if !strings.HasSuffix(strings.TrimRight(targetURL, "/"), "/Patient") {
			targetURL = strings.TrimRight(targetURL, "/") + "/Patient"
		}
	} else {
		templates = generateBundlePayloads(100, cfg.BundleSize)
	}

	jobs := make(chan []byte, cfg.Workers*4)
	var wg sync.WaitGroup

	// Workers
	for w := 0; w < cfg.Workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case payload, ok := <-jobs:
					if !ok {
						return
					}
					t0 := time.Now()
					req, err := http.NewRequestWithContext(ctx, "POST", targetURL, bytes.NewReader(payload))
					if err != nil {
						m.totalErrors.Add(1)
						continue
					}
					req.Header.Set("Content-Type", contentType)
					if isProtoWire {
						req.Header.Set("Accept", "application/x-protobuf")
					}

					resp, err := client.Do(req)
					lat := time.Since(t0)
					if err != nil {
						if ctx.Err() == nil {
							m.totalErrors.Add(1)
						}
						continue
					}
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()

					m.recordLatency(lat)
					m.totalBundles.Add(1)
					m.totalResources.Add(int64(cfg.BundleSize))

					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						m.status2xx.Add(1)
					} else if resp.StatusCode >= 400 && resp.StatusCode < 500 {
						m.status4xx.Add(1)
					} else {
						m.status5xx.Add(1)
					}
				}
			}
		}(w)
	}

	// Rate limiter generator
	go func() {
		defer close(jobs)
		var limiter *time.Ticker
		if cfg.Rate > 0 {
			limiter = time.NewTicker(time.Second / time.Duration(cfg.Rate))
			defer limiter.Stop()
		}

		idx := 0
		for {
			select {
			case <-ctx.Done():
				return
			default:
				if limiter != nil {
					select {
					case <-ctx.Done():
						return
					case <-limiter.C:
					}
				}
				payload := templates[idx%len(templates)]
				idx++
				select {
				case <-ctx.Done():
					return
				case jobs <- payload:
				}
			}
		}
	}()

	// Periodic reporter
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	lastBundles := int64(0)
	lastTime := time.Now()

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case now := <-ticker.C:
			cur := m.totalBundles.Load()
			delta := cur - lastBundles
			dt := now.Sub(lastTime).Seconds()
			bps := float64(delta) / dt
			rps := bps * float64(cfg.BundleSize)
			fmt.Printf("   [%s] Current: %6.1f bundles/s (%7.1f res/s) | Total: %d bundles | 2xx: %d | 4xx: %d | 5xx: %d | Err: %d\n",
				now.Format("15:04:05"), bps, rps, cur, m.status2xx.Load(), m.status4xx.Load(), m.status5xx.Load(), m.totalErrors.Load())
			lastBundles = cur
			lastTime = now
		}
	}
}

func runTemporalLoad(ctx context.Context, cfg Config, m *Metrics) {
	runner := cfg.WorkflowRunner
	if runner == nil {
		c, err := client.Dial(client.Options{HostPort: cfg.TemporalAddr})
		if err != nil {
			fmt.Printf("Failed to connect to Temporal: %v\n", err)
			return
		}
		defer c.Close()
		runner = func(wCtx context.Context, bundleID string, input workflow.IngestInput) error {
			we, err := c.ExecuteWorkflow(wCtx, client.StartWorkflowOptions{
				ID:        bundleID,
				TaskQueue: workflow.TaskQueue,
			}, workflow.IngestFHIRBundle, input)
			if err != nil {
				return err
			}
			return we.Get(wCtx, nil)
		}
	}

	jobs := make(chan int64, cfg.Workers*4)
	var wg sync.WaitGroup

	patProto, _ := proto.Marshal(&patpb.Patient{})

	for w := 0; w < cfg.Workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for seq := range jobs {
				bundleID := fmt.Sprintf("bench-wf-%d-%d", workerID, seq)
				input := workflow.IngestInput{
					TenantID:       cfg.Tenant,
					BundleID:       bundleID,
					ResourceProtos: [][]byte{patProto},
					ResourceTypes:  []string{"Patient"},
					ResourceIDs:    []string{fmt.Sprintf("bench-pat-%d", seq)},
				}

				t0 := time.Now()
				err := runner(ctx, bundleID, input)
				lat := time.Since(t0)
				m.recordLatency(lat)
				m.totalBundles.Add(1)
				m.totalResources.Add(1)
				if err != nil {
					m.totalErrors.Add(1)
				} else {
					m.status2xx.Add(1)
				}
			}
		}(w)
	}

	go func() {
		defer close(jobs)
		var seq int64
		var limiter *time.Ticker
		if cfg.Rate > 0 {
			limiter = time.NewTicker(time.Second / time.Duration(cfg.Rate))
			defer limiter.Stop()
		}
		for {
			select {
			case <-ctx.Done():
				return
			default:
				if limiter != nil {
					select {
					case <-ctx.Done():
						return
					case <-limiter.C:
					}
				}
				seq++
				select {
				case <-ctx.Done():
					return
				case jobs <- seq:
				}
			}
		}
	}()

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	lastBundles := int64(0)
	lastTime := time.Now()

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case now := <-ticker.C:
			cur := m.totalBundles.Load()
			delta := cur - lastBundles
			dt := now.Sub(lastTime).Seconds()
			bps := float64(delta) / dt
			fmt.Printf("   [%s] Current: %6.1f wf/s | Total: %d | Success: %d | Err: %d\n",
				now.Format("15:04:05"), bps, cur, m.status2xx.Load(), m.totalErrors.Load())
			lastBundles = cur
			lastTime = now
		}
	}
}

func generateBundlePayloads(count, bundleSize int) [][]byte {
	payloads := make([][]byte, count)
	for i := 0; i < count; i++ {
		entries := make([]map[string]any, 0, bundleSize)
		// 1. Patient
		entries = append(entries, map[string]any{
			"resource": map[string]any{
				"resourceType": "Patient",
				"id":           map[string]string{"value": fmt.Sprintf("pat-%d", i)},
				"name": []map[string]any{{
					"family": map[string]string{"value": fmt.Sprintf("Smith%d", i)},
					"given":  []map[string]string{{"value": "Jane"}},
				}},
				"gender": map[string]string{"value": "female"},
			},
			"request": map[string]string{"method": "PUT", "url": fmt.Sprintf("Patient/pat-%d", i)},
		})

		// 2. Practitioner
		if bundleSize >= 2 {
			entries = append(entries, map[string]any{
				"resource": map[string]any{
					"resourceType": "Practitioner",
					"id":           map[string]string{"value": fmt.Sprintf("prac-%d", i)},
					"name": []map[string]any{{
						"family": map[string]string{"value": "House"},
						"given":  []map[string]string{{"value": "Gregory"}},
					}},
				},
				"request": map[string]string{"method": "PUT", "url": fmt.Sprintf("Practitioner/prac-%d", i)},
			})
		}

		// 3. Encounter
		if bundleSize >= 3 {
			entries = append(entries, map[string]any{
				"resource": map[string]any{
					"resourceType": "Encounter",
					"id":           map[string]string{"value": fmt.Sprintf("enc-%d", i)},
					"status":       map[string]string{"value": "finished"},
					"class": map[string]any{
						"code": map[string]string{"value": "AMB"},
					},
					"subject": map[string]any{
						"patientId": map[string]string{"value": fmt.Sprintf("pat-%d", i)},
					},
				},
				"request": map[string]string{"method": "PUT", "url": fmt.Sprintf("Encounter/enc-%d", i)},
			})
		}

		// 4. Condition
		if bundleSize >= 4 {
			entries = append(entries, map[string]any{
				"resource": map[string]any{
					"resourceType": "Condition",
					"id":           map[string]string{"value": fmt.Sprintf("cond-%d", i)},
					"subject": map[string]any{
						"patientId": map[string]string{"value": fmt.Sprintf("pat-%d", i)},
					},
					"code": map[string]any{
						"coding": []map[string]any{{
							"system": map[string]string{"value": "http://hl7.org/fhir/sid/icd-10"},
							"code":   map[string]string{"value": "I10"},
						}},
					},
				},
				"request": map[string]string{"method": "PUT", "url": fmt.Sprintf("Condition/cond-%d", i)},
			})
		}

		// 5. Observation
		if bundleSize >= 5 {
			entries = append(entries, map[string]any{
				"resource": map[string]any{
					"resourceType": "Observation",
					"id":           map[string]string{"value": fmt.Sprintf("obs-%d", i)},
					"status":       map[string]string{"value": "final"},
					"subject": map[string]any{
						"patientId": map[string]string{"value": fmt.Sprintf("pat-%d", i)},
					},
					"code": map[string]any{
						"coding": []map[string]any{{
							"system": map[string]string{"value": "http://loinc.org"},
							"code":   map[string]string{"value": "8867-4"},
						}},
					},
				},
				"request": map[string]string{"method": "PUT", "url": fmt.Sprintf("Observation/obs-%d", i)},
			})
		}

		bundle := map[string]any{
			"resourceType": "Bundle",
			"type":         "transaction",
			"entry":        entries,
		}
		b, _ := json.Marshal(bundle)
		payloads[i] = b
	}
	return payloads
}

func generateProtoPayloads(count int) [][]byte {
	payloads := make([][]byte, count)
	for i := 0; i < count; i++ {
		b, _ := proto.Marshal(&patpb.Patient{})
		payloads[i] = b
	}
	return payloads
}
