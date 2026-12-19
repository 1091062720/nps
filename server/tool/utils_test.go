package tool

import (
	"testing"
	"time"
)

func TestFormatStatusTimeUsesLocalZoneAndPadding(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	utc := time.Date(2026, 12, 19, 17, 8, 5, 0, time.UTC)
	got := formatStatusTime(utc.In(loc))
	if got != "01:08:05" {
		t.Fatalf("formatStatusTime = %q, want 01:08:05", got)
	}
}
