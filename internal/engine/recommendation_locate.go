package engine

// LocateRecommendations sets each recommendation's URN and Location from the
// one overview row its ResourceID names. ResourceID is whatever the plugin
// reported: an exact URN match wins, then a cloud ID that exactly one row
// carries. Anything else, including an empty ID or a cloud ID two rows share,
// leaves both fields empty; nothing is inferred from names or types.
//
// The rows are the stack's overview rows, so the location rule is Overview's:
// the preview's current declaration wins over the deployed one. A row being
// deleted keeps its URN but gets no location, because its code is gone.
func LocateRecommendations(recs []Recommendation, rows []OverviewRow) {
	index := newResourceIndex(len(rows), func(i int) (string, string) { return rows[i].URN, rows[i].ResourceID })

	for i := range recs {
		recs[i].URN = ""
		recs[i].Location = nil
		row, ok := index.match(recs[i].ResourceID)
		if !ok {
			continue
		}
		recs[i].URN = rows[row].URN
		if rows[row].Status != StatusDeleting {
			recs[i].Location = cloneLocation(rows[row].Location)
		}
	}
}

// resourceIndex finds the one stack resource a plugin's resource ID names.
type resourceIndex struct {
	byURN, byCloudID map[string]int
	sharedCloudIDs   map[string]bool
}

// newResourceIndex indexes n resources; ids returns the URN and cloud ID of
// the i-th one, either of which may be empty.
func newResourceIndex(n int, ids func(i int) (urn, cloudID string)) resourceIndex {
	x := resourceIndex{
		byURN: make(map[string]int, n), byCloudID: make(map[string]int, n), sharedCloudIDs: make(map[string]bool),
	}
	for i := range n {
		urn, cloudID := ids(i)
		if urn != "" {
			x.byURN[urn] = i
		}
		if cloudID == "" {
			continue
		}
		if _, seen := x.byCloudID[cloudID]; seen {
			x.sharedCloudIDs[cloudID] = true
			continue
		}
		x.byCloudID[cloudID] = i
	}
	return x
}

func (x resourceIndex) match(id string) (int, bool) {
	if id == "" {
		return 0, false
	}
	if i, ok := x.byURN[id]; ok {
		return i, true
	}
	if x.sharedCloudIDs[id] {
		return 0, false
	}
	i, ok := x.byCloudID[id]
	return i, ok
}
