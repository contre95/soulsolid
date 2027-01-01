package importing

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/contre95/soulsolid/src/infra/queue"
	"github.com/contre95/soulsolid/src/music"
	"github.com/gofiber/fiber/v3"
	"github.com/stretchr/testify/require"
)

// queuedItems returns count queue items of the given types, one second apart,
// with IDs prefix-00, prefix-01 and so on.
func queuedItems(prefix string, count int, types ...music.QueueItemType) []music.QueueItem {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	items := make([]music.QueueItem, count)
	for i := range items {
		id := fmt.Sprintf("%s-%02d", prefix, i)
		items[i] = music.QueueItem{
			ID:        id,
			Types:     types,
			Track:     &music.Track{ID: id, Path: "/downloads/" + id + ".mp3"},
			Timestamp: start.Add(time.Duration(i) * time.Second),
		}
	}
	return items
}

// itemIDs returns the IDs of the items, in order.
func itemIDs(items []music.QueueItem) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

// requestQueueItems queues givenItems and returns the IDs GET givenPath lists.
func requestQueueItems(t *testing.T, givenPath string, givenItems []music.QueueItem) []string {
	t.Helper()

	service := &Service{queue: queue.NewInMemoryQueue()}
	for _, item := range givenItems {
		require.NoError(t, service.queue.Add(item))
	}

	app := fiber.New()
	app.Get("/import/queue/items", (&Handler{service: service}).RenderQueueItems)
	response, err := app.Test(httptest.NewRequest(http.MethodGet, givenPath, nil))
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)

	var body struct{ QueueItems []music.QueueItem }
	require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
	return itemIDs(body.QueueItems)
}

// ?type= lists every queued item of that type, oldest first; without it the
// list stops at 10 items.
func TestRenderQueueItems_TypeFilter(t *testing.T) {
	duplicates := queuedItems("duplicate", 11, music.Duplicate)
	reviews := queuedItems("review", 11, music.ManualReview)
	incompleteDuplicate := queuedItems("both", 1, music.MissingMetadata, music.Duplicate)

	tests := []struct {
		name        string
		givenPath   string
		givenItems  []music.QueueItem
		expectedIDs []string
	}{
		{
			name:        "success: no filter on an empty queue lists nothing",
			givenPath:   "/import/queue/items",
			expectedIDs: []string{},
		},
		{
			name:        "success: no filter lists 10 items whole",
			givenPath:   "/import/queue/items",
			givenItems:  reviews[:10],
			expectedIDs: itemIDs(reviews[:10]),
		},
		{
			name:        "success: no filter cuts 11 items to the 10 oldest",
			givenPath:   "/import/queue/items",
			givenItems:  reviews,
			expectedIDs: itemIDs(reviews[:10]),
		},
		{
			name:        "success: duplicate filter lists 11 items whole",
			givenPath:   "/import/queue/items?type=duplicate",
			givenItems:  duplicates,
			expectedIDs: itemIDs(duplicates),
		},
		{
			name:        "success: duplicate filter leaves out other types",
			givenPath:   "/import/queue/items?type=duplicate",
			givenItems:  append(queuedItems("review", 2, music.ManualReview), duplicates[:1]...),
			expectedIDs: itemIDs(duplicates[:1]),
		},
		{
			name:        "success: duplicate filter keeps a duplicate that also misses metadata",
			givenPath:   "/import/queue/items?type=duplicate",
			givenItems:  incompleteDuplicate,
			expectedIDs: itemIDs(incompleteDuplicate),
		},
		{
			name:        "success: duplicate filter without duplicates lists nothing",
			givenPath:   "/import/queue/items?type=duplicate",
			givenItems:  reviews,
			expectedIDs: []string{},
		},
		{
			name:        "success: unknown type lists nothing",
			givenPath:   "/import/queue/items?type=duplicates",
			givenItems:  duplicates,
			expectedIDs: []string{},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			actualIDs := requestQueueItems(t, test.givenPath, test.givenItems)
			require.Equal(t, test.expectedIDs, actualIDs)
		})
	}
}
