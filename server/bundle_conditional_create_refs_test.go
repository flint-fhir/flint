package server_test

import (
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/sqlite"
)

func newConditionalBundleTestEnv(t *testing.T, strict bool) (*server.Server, *sqlite.Store, *httptest.Server) {
	t.Helper()
	open := func() *sqlite.Store {
		db, err := sql.Open("sqlite", ":memory:")
		require.NoError(t, err)
		t.Cleanup(func() { _ = db.Close() })
		db.SetMaxOpenConns(1)
		require.NoError(t, sqlite.RunMigrations(t.Context(), db, sqlite.JournalMemory))
		return sqlite.New(db, sqlite.WithJournalMode(sqlite.JournalMemory), sqlite.WithDSN(":memory:"))
	}
	replica := open()
	srv := server.New(open(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	t.Cleanup(func() { _ = srv.Close() })
	srv.SetAnalyticalStore(replica)
	if strict {
		srv.SetReferentialIntegrity(server.ReferentialIntegrityStrict)
	}
	server.RegisterDefaultResourceTypes(srv)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, replica, ts
}

// A transaction entry with a urn:uuid: fullUrl and ifNoneExist that matches a stored
// resource must resolve sibling references to the stored id, on the primary and on the replica.
func TestBundle_ConditionalCreateMatch_RewritesReferencesToExistingID(t *testing.T) {
	const tenant = "cond-ref"
	_, replica, ts := newConditionalBundleTestEnv(t, false)

	const practitioner = `{
		"fullUrl": "urn:uuid:11111111-1111-4111-8111-111111111111",
		"resource": {"resourceType": "Practitioner", "identifier": [{"system": "urn:test", "value": "prac-1"}]},
		"request": {"method": "POST", "url": "Practitioner", "ifNoneExist": "identifier=urn%3Atest%7Cprac-1"}
	}`
	observation := func(value string) string {
		return `{
		"fullUrl": "urn:uuid:22222222-2222-4222-8222-222222222222",
		"resource": {
			"resourceType": "Observation",
			"status": "final",
			"identifier": [{"system": "urn:test", "value": "` + value + `"}],
			"code": {"text": "note"},
			"performer": [{"reference": "urn:uuid:11111111-1111-4111-8111-111111111111"}]
		},
		"request": {"method": "POST", "url": "Observation", "ifNoneExist": "identifier=urn%3Atest%7C` + value + `"}
	}`
	}
	post := func(entries ...string) []string {
		t.Helper()
		body := `{"resourceType":"Bundle","type":"transaction","entry":[` + strings.Join(entries, ",") + `]}`
		resp, err := http.Post(ts.URL+"/fhir/r4/"+tenant, "application/fhir+json", strings.NewReader(body))
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var out struct {
			Entry []struct {
				Response struct {
					Location string `json:"location"`
				} `json:"response"`
			} `json:"entry"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
		refs := make([]string, len(out.Entry))
		for i, e := range out.Entry {
			refs[i] = strings.TrimPrefix(e.Response.Location, "/fhir/r4/"+tenant+"/")
			refs[i], _, _ = strings.Cut(refs[i], "/_history/")
		}
		return refs
	}
	performerOf := func(ref string) string {
		t.Helper()
		resp, err := http.Get(ts.URL + "/fhir/r4/" + tenant + "/" + ref)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var obs struct {
			Performer []struct {
				Reference string `json:"reference"`
			} `json:"performer"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&obs))
		require.Len(t, obs.Performer, 1)
		return obs.Performer[0].Reference
	}
	replicaFinds := func(performer string) int {
		t.Helper()
		params, err := store.ParseIfNoneExist(tenant, "Observation", "performer="+performer)
		require.NoError(t, err)
		found, err := replica.Search(t.Context(), params)
		require.NoError(t, err)
		return found.Total
	}

	existing := post(practitioner)[0]

	// The practitioner matches, the observation is new.
	created := post(practitioner, observation("obs-1"))
	require.Equal(t, existing, created[0])
	require.Equal(t, existing, performerOf(created[1]))
	require.Equal(t, 1, replicaFinds(existing))

	// Both match: nothing is written, and the replica must still point at the stored id without bumping version.
	again := post(practitioner, observation("obs-1"))
	require.Equal(t, created, again)
	require.Equal(t, existing, performerOf(again[1]))
	require.Equal(t, 1, replicaFinds(existing))

	// A matched entry whose body differs from the stored one leaves the replica on the stored content.
	other := post(strings.ReplaceAll(practitioner, "prac-1", "prac-2"), observation("obs-1"))
	require.NotEqual(t, existing, other[0])
	require.Equal(t, existing, performerOf(other[1]))
	require.Equal(t, 1, replicaFinds(existing))
	require.Zero(t, replicaFinds(other[0]))

	obsID := strings.TrimPrefix(created[1], "Observation/")
	repObs, err := replica.ReadResourceWithMeta(t.Context(), tenant, "Observation", obsID)
	require.NoError(t, err)
	require.Equal(t, 1, repObs.ResVersion)
}

// A conditional PUT entry with a urn:uuid: fullUrl that matches an existing stored resource
// must resolve sibling urn:uuid: references to the matched stored id (even under strict RI).
func TestBundle_ConditionalPutMatch_RewritesReferencesToExistingID(t *testing.T) {
	const tenant = "cond-put-ref"
	_, replica, ts := newConditionalBundleTestEnv(t, true)

	post := func(entries ...string) []string {
		t.Helper()
		body := `{"resourceType":"Bundle","type":"transaction","entry":[` + strings.Join(entries, ",") + `]}`
		resp, err := http.Post(ts.URL+"/fhir/r4/"+tenant, "application/fhir+json", strings.NewReader(body))
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var out struct {
			Entry []struct {
				Response struct {
					Location string `json:"location"`
				} `json:"response"`
			} `json:"entry"`
		}
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
		refs := make([]string, len(out.Entry))
		for i, e := range out.Entry {
			refs[i] = strings.TrimPrefix(e.Response.Location, "/fhir/r4/"+tenant+"/")
			refs[i], _, _ = strings.Cut(refs[i], "/_history/")
		}
		return refs
	}

	existing := post(`{
		"resource": {"resourceType": "Practitioner", "identifier": [{"system": "urn:test", "value": "prac-put-1"}]},
		"request": {"method": "POST", "url": "Practitioner"}
	}`)[0]

	result := post(
		`{
			"fullUrl": "urn:uuid:aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
			"resource": {
				"resourceType": "Practitioner",
				"identifier": [{"system": "urn:test", "value": "prac-put-1"}],
				"name": [{"family": "Updated"}]
			},
			"request": {"method": "PUT", "url": "Practitioner?identifier=urn%3Atest%7Cprac-put-1"}
		}`,
		`{
			"fullUrl": "urn:uuid:bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
			"resource": {
				"resourceType": "Observation",
				"status": "final",
				"code": {"text": "note"},
				"performer": [{"reference": "urn:uuid:aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}]
			},
			"request": {"method": "POST", "url": "Observation"}
		}`,
	)
	require.Equal(t, existing, result[0])

	resp, err := http.Get(ts.URL + "/fhir/r4/" + tenant + "/" + result[1])
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var obs struct {
		Performer []struct {
			Reference string `json:"reference"`
		} `json:"performer"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&obs))
	require.Len(t, obs.Performer, 1)
	require.Equal(t, existing, obs.Performer[0].Reference)

	params, err := store.ParseIfNoneExist(tenant, "Observation", "performer="+existing)
	require.NoError(t, err)
	found, err := replica.Search(t.Context(), params)
	require.NoError(t, err)
	require.Equal(t, 1, found.Total)
}
