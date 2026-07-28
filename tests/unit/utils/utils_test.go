package utils

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func TestMapFilterCoalesce(t *testing.T) {
	doubled := utils.Map([]int{1, 2, 3}, func(value int) int { return value * 2 })
	require.Equal(t, []int{2, 4, 6}, doubled)

	evens := utils.Filter([]int{1, 2, 3, 4}, func(value int) bool { return value%2 == 0 })
	require.Equal(t, []int{2, 4}, evens)

	require.Equal(t, "fallback", utils.Coalesce("", "fallback", "later"))
	require.Equal(t, 7, utils.Coalesce(0, 0, 7))
	require.Equal(t, "", utils.Coalesce("", ""))
}

func TestCacheStoresRetrievesAndEvictsLRU(t *testing.T) {
	cache := utils.NewCache[int](2)

	_, exists := cache.Get("missing")
	require.False(t, exists, "absent key reports no hit")

	cache.Set("a", 1)
	cache.Set("b", 2)
	value, exists := cache.Get("a")
	require.True(t, exists)
	require.Equal(t, 1, value)

	// Overwriting keeps a single entry with the new value.
	cache.Set("a", 11)
	value, _ = cache.Get("a")
	require.Equal(t, 11, value)

	// "a" was just used, so inserting "c" at capacity evicts the LRU entry "b".
	cache.Set("c", 3)
	_, exists = cache.Get("b")
	require.False(t, exists, "least-recently-used entry is evicted")
	_, exists = cache.Get("a")
	require.True(t, exists)
	_, exists = cache.Get("c")
	require.True(t, exists)
}

// BLAKE2b-256 of the empty input is a published test vector.
func TestComputeContentHashKnownVector(t *testing.T) {
	hash, err := utils.ComputeContentHash(strings.NewReader(""))
	require.NoError(t, err)
	require.Equal(t, "0e5751c026e543b2e8ab2eb06099daa1d1e5df47778f7787faab45cdf12fe3a8", hash)

	first, err := utils.ComputeContentHash(strings.NewReader("hindsight"))
	require.NoError(t, err)
	second, err := utils.ComputeContentHash(strings.NewReader("hindsight"))
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Len(t, first, 64)
}

func TestBase64RoundTrip(t *testing.T) {
	encoded := utils.Base64Encode([]byte("payload"))
	decoded, err := utils.Base64Decode(encoded)
	require.NoError(t, err)
	require.Equal(t, []byte("payload"), decoded)

	_, err = utils.Base64Decode("!!!")
	require.Error(t, err)
}

func TestDecodeParamsRejectsUnknownFields(t *testing.T) {
	var target struct {
		Path string `json:"path"`
	}
	err := utils.DecodeParams(json.RawMessage(`{"path":"/tmp","typo":true}`), &target)
	require.Error(t, err)

	err = utils.DecodeParams(json.RawMessage(`{"path":"/tmp"}`), &target)
	require.NoError(t, err)
	require.Equal(t, "/tmp", target.Path)
}

func TestDecodeParamsAcceptsAbsentParams(t *testing.T) {
	var target struct{}
	require.NoError(t, utils.DecodeParams(nil, &target))
	require.NoError(t, utils.DecodeParams(json.RawMessage("null"), &target))
	require.NoError(t, utils.DecodeParams(json.RawMessage("  "), &target))
}

func TestParseCursorLimitParams(t *testing.T) {
	limit, cursor := utils.ParseCursorLimitParams(0, "abc", 20, 50)
	require.Equal(t, 20, limit, "absent limit falls back to the default")
	require.Equal(t, "abc", cursor, "cursor passes through untouched")

	limit, _ = utils.ParseCursorLimitParams(999, "", 20, 50)
	require.Equal(t, 50, limit, "over-limit is clamped to the hard limit")

	limit, _ = utils.ParseCursorLimitParams(30, "", 20, 50)
	require.Equal(t, 30, limit, "in-range limit is kept")

	// Overriding only the default leaves the hard limit at the config bound.
	limit, _ = utils.ParseCursorLimitParams(0, "", 30)
	require.Equal(t, 30, limit, "single override sets the default only")

	// Without overrides the generic config bounds apply.
	limit, _ = utils.ParseCursorLimitParams(0, "")
	require.Equal(t, config.PaginationLimitDefault(), limit)
	limit, _ = utils.ParseCursorLimitParams(100000, "")
	require.Equal(t, config.PaginationLimitMax(), limit)
}

func TestCustomErrorCodeToRPCCode(t *testing.T) {
	require.Equal(t, 1001, utils.CustomErrorCodeToRPCCode(config.GetErrCodeBadRequest()))
	require.Equal(t, 1002, utils.CustomErrorCodeToRPCCode(config.GetErrCodeRecordNotFound()))
	require.Equal(t, 1003, utils.CustomErrorCodeToRPCCode(config.GetErrCodeConflict()))
	require.Equal(t, 1004, utils.CustomErrorCodeToRPCCode(config.GetErrCodeUnavailable()))
	require.Equal(t, 1005, utils.CustomErrorCodeToRPCCode(config.GetErrCodePayloadTooLarge()))
	require.Equal(t, 1006, utils.CustomErrorCodeToRPCCode(config.GetErrCodeRequestTimeout()))
	require.Equal(t, 1000, utils.CustomErrorCodeToRPCCode(config.GetErrCodeInternalServerError()))
	require.Equal(t, 1000, utils.CustomErrorCodeToRPCCode(config.CustomErrorCode("SOMETHING_ELSE")))
}

func TestTimeConversions(t *testing.T) {
	moment := time.Date(2026, time.May, 1, 12, 0, 0, 0, time.UTC)

	// Nullable millis column round-trips to an optional UTC time.
	fromColumn := utils.NullInt64ToTime(sql.NullInt64{Int64: moment.UnixMilli(), Valid: true})
	require.NotNil(t, fromColumn)
	require.True(t, fromColumn.Equal(moment))
	require.Nil(t, utils.NullInt64ToTime(sql.NullInt64{Valid: false}))

	// Optional time renders back to millis for storage / transport.
	require.Equal(t, moment.UnixMilli(), *utils.TimePointerToMillis(&moment))
	require.Nil(t, utils.TimePointerToMillis(nil))
	require.Equal(t, moment.UnixMilli(), utils.TimePointerToMillisAny(&moment))
	require.Nil(t, utils.TimePointerToMillisAny(nil))

	taken := utils.ComputeTimeTaken(time.Now().Add(-100 * time.Millisecond))
	require.GreaterOrEqual(t, taken, 100.0)
}

// capturingHandler records every slog record so masking behavior is observable.
type capturingHandler struct {
	mutex   sync.Mutex
	records []map[string]any
}

func (handler *capturingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (handler *capturingHandler) Handle(ctx context.Context, record slog.Record) error {
	attributes := map[string]any{}
	record.Attrs(func(attribute slog.Attr) bool {
		attributes[attribute.Key] = attribute.Value.Resolve().Any()
		return true
	})
	handler.mutex.Lock()
	defer handler.mutex.Unlock()
	handler.records = append(handler.records, attributes)
	return nil
}

func (handler *capturingHandler) WithAttrs([]slog.Attr) slog.Handler { return handler }

func (handler *capturingHandler) WithGroup(string) slog.Handler { return handler }

func TestLogWithMaskingHidesSensitiveKeys(t *testing.T) {
	handler := &capturingHandler{}
	ctx := utils.WithRequestID(utils.WithLogger(context.Background(), slog.New(handler)), "req-1")

	utils.LogWithMasking(ctx, "search executed", map[string]any{
		"query":   "wifi password",
		"nested":  map[string]any{"snippet": "secret snippet", "count": 3},
		"results": []any{map[string]any{"path": "/Users/x/secret.png", "score": 0.9}},
	})

	require.Len(t, handler.records, 1)
	data, ok := handler.records[0]["data"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "***", data["query"])
	nested := data["nested"].(map[string]any)
	require.Equal(t, "***", nested["snippet"])
	require.Equal(t, float64(3), nested["count"])
	result := data["results"].([]any)[0].(map[string]any)
	require.Equal(t, "***", result["path"])
	require.Equal(t, 0.9, result["score"])
}

func TestContextLoggerAccessorsFallBackSafely(t *testing.T) {
	ctx := context.Background()
	require.NotNil(t, utils.GetLogger(ctx))
	require.Equal(t, "unknown", utils.GetRequestID(ctx))
	require.NotPanics(t, func() { utils.LogInfo(ctx, "no logger attached") })

	enriched := utils.WithRequestID(ctx, "req-42")
	require.Equal(t, "req-42", utils.GetRequestID(enriched))
}
