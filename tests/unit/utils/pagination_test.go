package utils

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/utils"
)

func TestPaginationCursorRoundTrip(t *testing.T) {
	original := utils.NewPaginationCursor(42, 0.987654321)
	decoded, err := utils.DecodePaginationCursor(original.Encode())
	require.NoError(t, err)
	require.Equal(t, original.LastID, decoded.LastID)
	require.InDelta(t, original.LastScore, decoded.LastScore, 1e-12)
}

func TestPaginationCursorEmptyDecodesToZero(t *testing.T) {
	decoded, err := utils.DecodePaginationCursor("")
	require.NoError(t, err)
	require.Zero(t, decoded.LastID)
	require.Zero(t, decoded.LastScore)
}

func TestPaginationCursorRejectsMalformedInput(t *testing.T) {
	for name, encoded := range map[string]string{
		"not base64":        "!!!not-base64!!!",
		"missing separator": "bm9zZXBhcmF0b3I",
		"non-numeric id":    "YWJjfDEuMA",
		"non-numeric score": "MXxhYmM",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := utils.DecodePaginationCursor(encoded)
			require.Error(t, err)
		})
	}
}
