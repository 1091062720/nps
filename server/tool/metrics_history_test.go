package tool

import (
	"testing"
	"time"
)

func TestQueryMetricsPeriodsAndSummary(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	at := func(day, hour, min int) int64 {
		return time.Date(2026, 12, day, hour, min, 0, 0, loc).Unix()
	}
	samples := []MetricSample{
		{T: at(1, 9, 0), CPU: 90, Mem: 90, Load1: 9, TCP: 100, InletFlow: 10, ExportFlow: 20},
		{T: at(20, 23, 0), CPU: 80, Mem: 80, Load1: 8, TCP: 80, InletFlow: 100, ExportFlow: 200},
		{T: at(21, 9, 0), CPU: 50, Mem: 50, Load1: 5, TCP: 50, InletFlow: 200, ExportFlow: 300},
		{T: at(22, 23, 0), CPU: 60, Mem: 60, Load1: 6, TCP: 60, InletFlow: 300, ExportFlow: 400},
		{T: at(23, 0, 0), CPU: 10, Mem: 30, Load1: 1, IORecv: 0, IOSend: 100, TCP: 10, InletFlow: 1000, ExportFlow: 2000},
		{T: at(23, 0, 5), CPU: 20, Mem: 40, Load1: 2, IOSend: 200, TCP: 20, InletFlow: 1300, ExportFlow: 2500},
		{T: at(23, 0, 10), CPU: 30, Mem: 50, Load1: 3, IOSend: 300, TCP: 30, InletFlow: 1900, ExportFlow: 3200},
	}
	now := time.Date(2026, 12, 23, 10, 30, 0, 0, loc)

	today := queryMetrics(samples, "today", loc, now)
	if today.StartAt != at(23, 0, 0) || today.Summary.Samples != 3 {
		t.Fatalf("today period/samples wrong: start=%d count=%d", today.StartAt, today.Summary.Samples)
	}
	if today.Summary.CPUAvg != 20 || today.Summary.CPUMax != 30 {
		t.Fatalf("today CPU summary wrong: %+v", today.Summary)
	}
	if today.Summary.TrafficIn != 900 || today.Summary.TrafficOut != 1200 {
		t.Fatalf("today traffic delta wrong: in=%d out=%d", today.Summary.TrafficIn, today.Summary.TrafficOut)
	}
	if len(today.Points) == 0 || len(today.Points) > metricsMaxPoints {
		t.Fatalf("unexpected today points length %d", len(today.Points))
	}
	if today.Points[len(today.Points)-1].Label != "00:10" {
		t.Fatalf("today label = %q, want 00:10", today.Points[len(today.Points)-1].Label)
	}

	week := queryMetrics(samples, "week", loc, now)
	if week.StartAt != at(21, 0, 0) || week.Summary.Samples != 5 {
		t.Fatalf("week period/samples wrong: start=%d count=%d", week.StartAt, week.Summary.Samples)
	}
	if week.Summary.CPUMax != 60 || week.Summary.TrafficIn != 1700 {
		t.Fatalf("week summary wrong: %+v", week.Summary)
	}

	month := queryMetrics(samples, "month", loc, now)
	if month.StartAt != at(1, 0, 0) || month.Summary.Samples != 7 {
		t.Fatalf("month period/samples wrong: start=%d count=%d", month.StartAt, month.Summary.Samples)
	}
	if month.Summary.CPUMax != 90 || month.Summary.TrafficIn != 1890 {
		t.Fatalf("month summary wrong: %+v", month.Summary)
	}
	if month.DataSince != samples[0].T {
		t.Fatalf("data since = %d, want %d", month.DataSince, samples[0].T)
	}
}

func TestChooseBucketSecondsBoundsPoints(t *testing.T) {
	for _, span := range []int64{10, 3600, 86400, 7 * 86400, 31 * 86400} {
		b := chooseBucketSeconds(span)
		if b < 1 {
			t.Fatalf("span %d produced invalid bucket %d", span, b)
		}
		if got := span/b + 1; got > metricsMaxPoints+2 {
			t.Fatalf("span %d bucket %d yields too many points %d", span, b, got)
		}
	}
}
