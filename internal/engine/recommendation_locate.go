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
	byURN := make(map[string]int, len(rows))
	byCloudID := make(map[string]int, len(rows))
	sharedCloudIDs := make(map[string]bool)
	for i, row := range rows {
		if row.URN != "" {
			byURN[row.URN] = i
		}
		if row.ResourceID == "" {
			continue
		}
		if _, seen := byCloudID[row.ResourceID]; seen {
			sharedCloudIDs[row.ResourceID] = true
			continue
		}
		byCloudID[row.ResourceID] = i
	}

	for i := range recs {
		recs[i].URN = ""
		recs[i].Location = nil
		row, ok := matchRecommendationRow(recs[i].ResourceID, byURN, byCloudID, sharedCloudIDs)
		if !ok {
			continue
		}
		recs[i].URN = rows[row].URN
		if rows[row].Status != StatusDeleting {
			recs[i].Location = cloneLocation(rows[row].Location)
		}
	}
}

func matchRecommendationRow(
	id string,
	byURN, byCloudID map[string]int,
	sharedCloudIDs map[string]bool,
) (int, bool) {
	if id == "" {
		return 0, false
	}
	if row, ok := byURN[id]; ok {
		return row, true
	}
	if sharedCloudIDs[id] {
		return 0, false
	}
	row, ok := byCloudID[id]
	return row, ok
}
