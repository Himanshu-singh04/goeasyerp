package system

import (
	"math"

	"github.com/shopspring/decimal"

	"github.com/hansjlachmann/goeasyerp/backend/foundation/codeunits"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/i18n"
	"github.com/hansjlachmann/goeasyerp/backend/foundation/types"
)

// Round rounds a decimal to a precision (default 0.01) in a direction: "=" to the nearest
// (half away from zero, default), "<" down, ">" up — Round(x, 0.01), Round(x, 1, ">").
func Round(d types.Decimal, args ...any) types.Decimal {
	precision := decimal.New(1, -2)
	direction := "="
	for _, a := range args {
		switch v := a.(type) {
		case types.Decimal:
			precision = v.Decimal
		case float64:
			precision = decimal.NewFromFloat(v)
		case int:
			precision = decimal.NewFromInt(int64(v))
		case string:
			direction = v
		}
	}
	if precision.IsZero() || precision.IsNegative() {
		precision = decimal.New(1, -2)
	}
	q := d.Decimal.Div(precision)
	switch direction {
	case "<":
		q = q.Floor()
	case ">":
		q = q.Ceil()
	default:
		if q.IsNegative() {
			q = q.Neg().Add(decimal.New(5, -1)).Floor().Neg()
		} else {
			q = q.Add(decimal.New(5, -1)).Floor()
		}
	}
	return types.Decimal{Decimal: q.Mul(precision)}
}

// Abs returns the absolute value of a decimal
func Abs(d types.Decimal) types.Decimal { return d.Abs() }

// maxPowerDigits: a power whose exact result could have more digits is calculated through
// float64 (about 15 digits are right); beyond float64 there is no result
const maxPowerDigits = 10000

// TryPower raises a number to a power; false when the result is too large to calculate or is not
// a number (a negative number to a broken power). The numbers of a formula a user enters go
// through here: an exact power of a large exponent would take all memory
func TryPower(base, exponent types.Decimal) (types.Decimal, bool) {
	whole := exponent.Equal(types.Decimal{Decimal: exponent.Truncate(0)})
	times := math.Abs(exponent.Float64())
	if whole && times*float64(Digits(base)) <= maxPowerDigits {
		return types.Decimal{Decimal: base.Pow(exponent.Decimal)}, true
	}
	result := math.Pow(base.Float64(), exponent.Float64())
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return types.Decimal{}, false
	}
	return types.NewDecimal(result), true
}

// Digits is how many digits a decimal takes written out, at most (before and after the point)
func Digits(d types.Decimal) int {
	exponent := int(d.Exponent())
	if exponent < 0 {
		exponent = -exponent
	}
	return d.NumDigits() + exponent
}

// Power raises a number to a power: exact for whole exponents, through float64 otherwise and
// where the exact result would have more than 10,000 digits. A result that cannot be calculated
// is a run-time error (it stops the run); TryPower tells instead
func Power(base, exponent types.Decimal) types.Decimal {
	result, ok := TryPower(base, exponent)
	if !ok {
		panic(i18n.GetInstance().Message("ERR_POWER_OUT_OF_RANGE", codeunits.CurrentLanguage()))
	}
	return result
}
