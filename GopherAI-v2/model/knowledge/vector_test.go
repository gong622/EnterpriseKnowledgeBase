package knowledge

import (
	"testing"
)

func TestVectorValueAndScan(t *testing.T) {
	v := Vector{0.5, 1.25, -2}
	lit, err := v.Value()
	if err != nil {
		t.Fatal(err)
	}
	if lit.(string) != "[0.5,1.25,-2]" {
		t.Fatalf("unexpected literal: %v", lit)
	}

	var out Vector
	if err := out.Scan(lit.(string)); err != nil {
		t.Fatal(err)
	}
	if len(out) != 3 || out[0] != 0.5 || out[1] != 1.25 || out[2] != -2 {
		t.Fatalf("round-trip mismatch: %v", out)
	}
}

func TestVectorScanFloat32(t *testing.T) {
	var out Vector
	if err := out.Scan([]float32{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if out[2] != 3 {
		t.Fatalf("unexpected: %v", out)
	}
	// nil 值
	out2 := Vector{1}
	if err := out2.Scan(nil); err != nil {
		t.Fatal(err)
	}
	if out2 != nil {
		t.Fatalf("expected nil, got %v", out2)
	}
}

func TestFromFloat64(t *testing.T) {
	v := FromFloat64([]float64{1.5, 2.5})
	if v[0] != 1.5 || v[1] != 2.5 || len(v) != 2 {
		t.Fatalf("unexpected: %v", v)
	}
	if FromFloat64(nil) != nil {
		t.Fatal("nil input should return nil")
	}
}

func TestVectorLiteral(t *testing.T) {
	if VectorLiteral(nil) != "" {
		t.Fatal("nil vector should produce empty literal")
	}
	if got := VectorLiteral(Vector{}); got != "[]" {
		t.Fatalf("unexpected: %q", got)
	}
}
