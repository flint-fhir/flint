package main

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	"google.golang.org/protobuf/proto"

	condpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/condition_go_proto"
	encpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/encounter_go_proto"
	obspb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/observation_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
	pracpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/practitioner_go_proto"

	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
	"github.com/flint-fhir/flint/store/postgres"
	"github.com/flint-fhir/flint/store/sqlite"
)

func openStoreForLoadTest(ctx context.Context, cfg Config) (store.Store, func(), error) {
	backend := cfg.Backend
	if backend == "" {
		backend = "postgres"
	}
	switch backend {
	case "postgres":
		drv := cfg.DBDriver
		if drv == "" {
			drv = "postgres"
		}
		db, err := sql.Open(drv, cfg.PGDSN)
		if err != nil {
			return nil, nil, err
		}
		db.SetMaxOpenConns(cfg.Workers * 2)
		db.SetMaxIdleConns(cfg.Workers)
		return postgres.New(db), func() { _ = db.Close() }, nil

	case "sqlite":
		path := cfg.SQLitePath
		if path == "" {
			path = ":memory:"
		}
		var sqDB *sql.DB
		if path != ":memory:" && cfg.DBDriver != "" {
			var err error
			sqDB, err = sql.Open(cfg.DBDriver, path)
			if err != nil {
				return nil, nil, err
			}
		}
		st := sqlite.New(sqDB, sqlite.WithDSN(path))
		return st, func() {
			if sqDB != nil {
				_ = sqDB.Close()
			}
		}, nil

	case "doris":
		var dorisDB *sql.DB
		if cfg.DorisDSN != "" && cfg.DBDriver != "" {
			var err error
			dorisDB, err = sql.Open(cfg.DBDriver, cfg.DorisDSN)
			if err != nil {
				return nil, nil, err
			}
			dorisDB.SetMaxOpenConns(cfg.Workers * 2)
			dorisDB.SetMaxIdleConns(cfg.Workers)
		}
		return doris.New(dorisDB), func() {
			if dorisDB != nil {
				_ = dorisDB.Close()
			}
		}, nil

	case "postgres+doris":
		pgDrv := cfg.DBDriver
		if pgDrv == "" {
			pgDrv = "postgres"
		}
		pgDB, err := sql.Open(pgDrv, cfg.PGDSN)
		if err != nil {
			return nil, nil, err
		}
		var dorisDB *sql.DB
		if cfg.DorisDSN != "" && cfg.DBDriver != "" {
			dorisDB, err = sql.Open(cfg.DBDriver, cfg.DorisDSN)
			if err != nil {
				_ = pgDB.Close()
				return nil, nil, err
			}
		}
		hs := store.NewHybridStore(postgres.New(pgDB), doris.New(dorisDB))
		return hs, func() {
			_ = pgDB.Close()
			if dorisDB != nil {
				_ = dorisDB.Close()
			}
		}, nil

	case "sqlite+doris":
		path := cfg.SQLitePath
		if path == "" {
			path = ":memory:"
		}
		sqSt := sqlite.New(nil, sqlite.WithDSN(path))
		var dorisDB *sql.DB
		if cfg.DorisDSN != "" && cfg.DBDriver != "" {
			var err error
			dorisDB, err = sql.Open(cfg.DBDriver, cfg.DorisDSN)
			if err != nil {
				return nil, nil, err
			}
		}
		hs := store.NewHybridStore(sqSt, doris.New(dorisDB))
		return hs, func() {
			if dorisDB != nil {
				_ = dorisDB.Close()
			}
		}, nil

	default:
		return nil, nil, fmt.Errorf("unsupported store backend: %s", backend)
	}
}

func runStoreLoad(ctx context.Context, cfg Config, m *Metrics) {
	st, cleanup, err := openStoreForLoadTest(ctx, cfg)
	if err != nil {
		fmt.Printf("Failed to open store (%s): %v\n", cfg.Backend, err)
		return
	}
	defer cleanup()

	extractors := store.DefaultIndexExtractors()

	// Pre-create protos
	patProto, _ := proto.Marshal(&patpb.Patient{})
	condProto, _ := proto.Marshal(&condpb.Condition{})
	encProto, _ := proto.Marshal(&encpb.Encounter{})
	obsProto, _ := proto.Marshal(&obspb.Observation{})
	pracProto, _ := proto.Marshal(&pracpb.Practitioner{})

	types := []string{"Patient", "Condition", "Encounter", "Observation", "Practitioner"}
	protos := [][]byte{patProto, condProto, encProto, obsProto, pracProto}

	jobs := make(chan int64, cfg.Workers*4)
	var wg sync.WaitGroup

	for w := 0; w < cfg.Workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for seq := range jobs {
				bundleID := fmt.Sprintf("bench-b-%d", seq)
				inputs := make([]store.ResourceInput, cfg.BundleSize)
				for i := 0; i < cfg.BundleSize; i++ {
					rt := types[i%len(types)]
					resID := fmt.Sprintf("bench-%s-%d-%d", rt, seq, i)
					pBytes := protos[i%len(protos)]
					var idx *store.SearchIndexes
					if ext, ok := extractors[rt]; ok {
						idx, _ = ext(cfg.Tenant, resID, pBytes)
					}
					inputs[i] = store.ResourceInput{
						TenantID:       cfg.Tenant,
						ResType:        rt,
						ResID:          resID,
						ResourceProto:  pBytes,
						SearchIndexes:  idx,
						IdempotencyKey: bundleID,
					}
				}

				t0 := time.Now()
				err := st.WriteBatch(ctx, inputs)
				lat := time.Since(t0)

				if err != nil {
					if ctx.Err() == nil {
						m.totalErrors.Add(1)
					}
				} else {
					m.recordLatency(lat)
					m.totalBundles.Add(1)
					m.totalResources.Add(int64(cfg.BundleSize))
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
			rps := bps * float64(cfg.BundleSize)
			fmt.Printf("   [%s] Current: %6.1f bundles/s (%7.1f res/s) | Total: %d bundles | Success: %d | Err: %d\n",
				now.Format("15:04:05"), bps, rps, cur, m.status2xx.Load(), m.totalErrors.Load())
			lastBundles = cur
			lastTime = now
		}
	}
}
