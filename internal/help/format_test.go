package help

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestShortNumbers(t *testing.T) {
	assert.Equal(t, "9,999", Short(9999))
	assert.Equal(t, "40k", Short(40000))
	assert.Equal(t, "800k", Short(800000))
	assert.Equal(t, "1.2M", Short(1200000))
	assert.Equal(t, "3.1Q", Short(3.1e15))
}
