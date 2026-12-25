package repository

import (
	"testing"
)

func TestMemStorage_SetGauge(t *testing.T) {
	s := NewMemStorage()
	if err := s.SetGauge(t.Context(), "Temperature", 12.5); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGauge(t.Context(), "Temperature", 3.5); err != nil {
		t.Fatal(err)
	}
	if got := s.gauges["Temperature"]; got != 3.5 {
		t.Errorf("Temperature = %g, want %g", got, 3.5)
	}
}

func TestMemStorage_AddCounter(t *testing.T) {
	s := NewMemStorage()
	if total, err := s.AddCounter(t.Context(), "Requests", 5); err != nil || total != 5 {
		t.Fatalf("AddCounter = (%d, %v), want (5, nil)", total, err)
	}
	if total, err := s.AddCounter(t.Context(), "Requests", 3); err != nil || total != 8 {
		t.Fatalf("AddCounter = (%d, %v), want (8, nil)", total, err)
	}
	if got := s.counters["Requests"]; got != 8 {
		t.Errorf("Requests = %d, want %d", got, 8)
	}
}
