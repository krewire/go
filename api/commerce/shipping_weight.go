package commerce

import (
	"fmt"
	"strings"
)

// WeightRule is a courier's weight rounding: the chargeable weight is the
// larger of actual and volumetric weight, rounded up to whole StepGrams once
// the remainder exceeds ToleranceGrams, and never below MinGrams.
//
// For example {StepGrams: 1000, ToleranceGrams: 300, MinGrams: 1000} charges
// 1300 g as 1 kg and 1301 g as 2 kg. Couriers publish and change their own
// rules; configure them from the courier, never from this comment.
type WeightRule struct {
	StepGrams      int64 `json:"step_grams"`
	ToleranceGrams int64 `json:"tolerance_grams,omitempty"`
	MinGrams       int64 `json:"min_grams,omitempty"`
	// VolumetricDivisor converts dimensions to weight: grams =
	// length×width×height in mm³ / divisor, rounded up. 6000 matches the
	// common "cm³ / 6000 = kg" formula. Zero ignores dimensions.
	VolumetricDivisor int64 `json:"volumetric_divisor,omitempty"`
}

// Validate checks the rule's bounds.
func (w WeightRule) Validate() error {
	var f fieldErrs
	if w.StepGrams <= 0 || w.StepGrams > maxParcelGrams {
		f.add("step_grams", "out_of_range", fmt.Sprintf("must be 1-%d", maxParcelGrams))
	}
	if w.ToleranceGrams < 0 || w.StepGrams > 0 && w.ToleranceGrams >= w.StepGrams {
		f.add("tolerance_grams", "out_of_range", "must be at least 0 and below step_grams")
	}
	if w.MinGrams < 0 || w.MinGrams > maxParcelGrams {
		f.add("min_grams", "out_of_range", fmt.Sprintf("must be 0-%d", maxParcelGrams))
	}
	if w.VolumetricDivisor < 0 {
		f.add("volumetric_divisor", "out_of_range", "must not be negative")
	}
	return f.err()
}

// String describes the rule for RateInputs.WeightRule.
func (w WeightRule) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "step=%dg", w.StepGrams)
	if w.ToleranceGrams > 0 {
		fmt.Fprintf(&b, " tolerance=%dg", w.ToleranceGrams)
	}
	if w.MinGrams > 0 {
		fmt.Fprintf(&b, " min=%dg", w.MinGrams)
	}
	if w.VolumetricDivisor > 0 {
		fmt.Fprintf(&b, " volumetric=mm3/%d", w.VolumetricDivisor)
	}
	return b.String()
}

// VolumetricGrams returns the volumetric weight of p under the rule, or 0.
func (w WeightRule) VolumetricGrams(p Parcel) int64 {
	if w.VolumetricDivisor <= 0 || p.LengthMM <= 0 || p.WidthMM <= 0 || p.HeightMM <= 0 {
		return 0
	}
	mm3 := min(p.LengthMM, maxParcelMM) * min(p.WidthMM, maxParcelMM) * min(p.HeightMM, maxParcelMM)
	return (mm3 + w.VolumetricDivisor - 1) / w.VolumetricDivisor
}

// Chargeable returns the rounded weight of p. The rule must be valid.
func (w WeightRule) Chargeable(p Parcel) int64 {
	g := max(p.WeightGrams, w.VolumetricGrams(p))
	units, rem := g/w.StepGrams, g%w.StepGrams
	if rem > w.ToleranceGrams || units == 0 && rem > 0 {
		units++
	}
	return max(units*w.StepGrams, w.MinGrams)
}

// WeightRules configures rounding per courier code, falling back to Default.
// A nil Default with no courier entry sends the actual weight unrounded.
type WeightRules struct {
	Default   *WeightRule           `json:"default,omitempty"`
	ByCourier map[string]WeightRule `json:"by_courier,omitempty"`
}

// Validate checks every configured rule.
func (r WeightRules) Validate() error {
	var f fieldErrs
	if r.Default != nil {
		f.nest("default", r.Default.Validate())
	}
	for _, c := range sortedKeys(r.ByCourier) {
		f.nest("by_courier."+c, r.ByCourier[c].Validate())
	}
	return f.err()
}

// For returns the rule for courier and whether one is configured.
func (r WeightRules) For(courier string) (WeightRule, bool) {
	if w, ok := r.ByCourier[strings.ToLower(courier)]; ok {
		return w, true
	}
	if r.Default != nil {
		return *r.Default, true
	}
	return WeightRule{}, false
}
