package httpapi

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAViewerZoneIsLoadedOnceAndReused(t *testing.T) {
	first, ok := viewerZoneNamed("Asia/Tokyo")
	require.True(t, ok)
	second, ok := viewerZoneNamed("Asia/Tokyo")
	require.True(t, ok)

	assert.Same(t, first, second)
}

func TestAnUnknownViewerZoneIsRefusedEveryTime(t *testing.T) {
	for range 2 {
		_, ok := viewerZoneNamed("Mars/Olympus_Mons")
		assert.False(t, ok)
	}
}
