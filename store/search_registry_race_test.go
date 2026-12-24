package store

import (
	"fmt"
	"net/url"
	"sync"
	"testing"
)

func TestRegisterCustomSearchParam_ConcurrentReadWriteRaceFree(t *testing.T) {
	t.Parallel()

	const writers = 4
	const readers = 4
	const iterations = 60

	paramTypes := []string{"string", "token", "date", "quantity", "reference", "uri"}
	var wg sync.WaitGroup
	var ids []string
	var idsMu sync.Mutex

	for w := range writers {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for i := range iterations {
				code := fmt.Sprintf("race-custom-%d-%d", workerID, i)
				id := "sp-" + code
				idsMu.Lock()
				ids = append(ids, id)
				idsMu.Unlock()
				RegisterCustomSearchParam(CustomSearchParamDef{
					ID:         id,
					URL:        "http://example.org/SearchParameter/" + id,
					Code:       code,
					Base:       []string{"Patient"},
					Type:       paramTypes[(workerID+i)%len(paramTypes)],
					Expression: "Patient.identifier",
				})
			}
		}(w)
	}

	q := url.Values{
		"name":      []string{"Alice"},
		"status":    []string{"active"},
		"birthdate": []string{"ge2000-01-01"},
		"patient":   []string{"Patient/p1"},
		"url":       []string{"http://example.org"},
	}
	for r := range readers {
		wg.Add(1)
		go func(readerID int) {
			defer wg.Done()
			for i := range iterations * 2 {
				_ = BuildSearchParamsFromQuery("t-race", "Patient", q)
				_ = IsKnownSearchParam(fmt.Sprintf("race-custom-%d-%d", readerID%writers, i%iterations))
				_ = IsKnownSearchParam("status")
			}
		}(r)
	}

	wg.Wait()
	for _, id := range ids {
		UnregisterCustomSearchParam(id)
	}
}
