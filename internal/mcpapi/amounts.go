package mcpapi

import (
	"strings"

	"github.com/eleven-am/golem/go/golem"
)

const amountScale = 3

func formatAmount(amount golem.Decimal) string {
	text := amount.String()
	whole, fraction, _ := strings.Cut(text, ".")
	return whole + "." + fraction + strings.Repeat("0", amountScale-len(fraction))
}
