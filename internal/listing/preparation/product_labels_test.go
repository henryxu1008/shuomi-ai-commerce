package preparation

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProductLabelOmitsOnlyUnrepresentableFields(t *testing.T) {
	longSKU := strings.Repeat("A", 201)
	longTitle := strings.Repeat("蓝", 667)
	require.Equal(t, &ProductLabel{Title: "蓝杯"}, productLabel("蓝杯", longSKU))
	require.Equal(t, &ProductLabel{SKU: "BLUE"}, productLabel(longTitle, "BLUE"))
	require.Nil(t, productLabel(longTitle, longSKU))
	require.Equal(t, &ProductLabel{Title: "蓝杯", SKU: "BLUE"}, productLabel("蓝杯", "BLUE"))
}
