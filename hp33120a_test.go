//go:build windows

package hp33120a

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// Every value DATA VOLATILE carries must land within a fraction of a DAC
// step of the value asked for, since the 33120A maps ±1 onto ±2047.
// With 3 decimals (up to v0.1.1) the worst case was ~1 step.
func TestVolatileDataPrecision(t *testing.T) {
	data := make([]float64, 16000)
	for i := range data {
		data[i] = math.Sin(2*math.Pi*float64(i)/997) * 0.99999
	}
	data[0], data[1] = 1, -1
	cmd, err := volatileDataCommand(data)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Split(strings.TrimPrefix(cmd, "DATA VOLATILE, "), ", ")
	if len(fields) != len(data) {
		t.Fatalf("%d values sent, want %d", len(fields), len(data))
	}
	worst := 0.0
	for i, f := range fields {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil {
			t.Fatalf("value %d %q: %v", i, f, err)
		}
		worst = math.Max(worst, math.Abs(v-data[i])*2047)
	}
	if worst > 0.11 {
		t.Errorf("worst error %.3f DAC steps, want ≤ 0.1", worst)
	}
}

func TestVolatileDataLimits(t *testing.T) {
	for _, c := range []struct {
		name string
		data []float64
	}{
		{"7 points", make([]float64, 7)},
		{"16001 points", make([]float64, 16001)},
		{"above +1", append(make([]float64, 8), 1.0001)},
		{"NaN", append(make([]float64, 8), math.NaN())},
	} {
		if _, err := volatileDataCommand(c.data); err == nil {
			t.Errorf("%s: accepted", c.name)
		}
	}
}
