package testrates

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPreciseMicroRates(t *testing.T) {
	for s, want := range map[string]int64{"1": 1000000, "123.4": 123400000, "0.000001": 1, "0.075": 75000, "0.000010": 10} {
		v, ok := micros(s)
		require.True(t, ok, s)
		require.Equal(t, want, v, s)
	}
	for _, s := range []string{"", "01", "0", "0.000000", "-1", "+0.1", " 2", ".1", "1.", "1e3", "1,000", "0.0000001", "10000000000000000000", "9223372036854.775808"} {
		_, ok := micros(s)
		require.False(t, ok, s)
	}
}
