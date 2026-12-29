package store

import (
	"testing"
	"time"
)

func TestWave1SearchRegistryIncludesDeathAndAbatementDates(t *testing.T) {
	for _, p := range []string{"death-date", "abatement-date"} {
		if cat := SearchParamCategory(p); cat != "date" {
			t.Fatalf("expected %q to have category date, got %q", p, cat)
		}
	}
}

func TestWave1SortDescKeepsMissingValuesLast(t *testing.T) {
	t1 := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)
	idxMap := map[string]*SearchIndexes{
		"p-old":     {Dates: []SpidxDate{{SpName: "birthdate", SpLow: t1}}},
		"p-new":     {Dates: []SpidxDate{{SpName: "birthdate", SpLow: t2}}},
		"p-missing": {},
	}
	lookup := func(_, _, id string) (IndexedResourceView, bool) {
		return IndexedResourceView{Indexes: idxMap[id]}, true
	}
	matches := []SearchResult{
		{ResType: "Patient", ResID: "p-missing"},
		{ResType: "Patient", ResID: "p-old"},
		{ResType: "Patient", ResID: "p-new"},
	}
	SortSearchResults("t1", matches, []SortSpec{{Param: "birthdate", Desc: true}}, lookup)
	if matches[0].ResID != "p-new" || matches[1].ResID != "p-old" || matches[2].ResID != "p-missing" {
		t.Fatalf("expected [p-new, p-old, p-missing], got [%s, %s, %s]", matches[0].ResID, matches[1].ResID, matches[2].ResID)
	}
}
