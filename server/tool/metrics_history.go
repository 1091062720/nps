package tool

import (
	"bufio"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"ehang.io/nps/lib/common"
)

const (
	metricsRetention  = 40 * 24 * time.Hour
	metricsFileMode   = 0644
	metricsMaxPoints  = 160
	metricsFileName   = "sys_metrics.jsonl"
)

// MetricSample is one persisted raw system sample (normally one per minute).
// Short JSON keys keep the append-only history small (~150 bytes per minute).
type MetricSample struct {
	T          int64   `json:"t"`
	CPU        float64 `json:"cpu"`
	Mem        float64 `json:"mem"`
	Swap       float64 `json:"swap"`
	Load1      float64 `json:"l1"`
	Load5      float64 `json:"l5"`
	Load15     float64 `json:"l15"`
	TCP        uint64  `json:"tcp"`
	UDP        uint64  `json:"udp"`
	IOSend     uint64  `json:"os"`
	IORecv     uint64  `json:"or"`
	InletFlow  int64   `json:"in"`
	ExportFlow int64   `json:"out"`
}

// MetricsPoint is one aggregated chart point returned by the metrics API.
type MetricsPoint struct {
	T      int64   `json:"t"`
	Label  string  `json:"label"`
	CPU    float64 `json:"cpu"`
	Mem    float64 `json:"mem"`
	Swap   float64 `json:"swap"`
	Load1  float64 `json:"l1"`
	Load5  float64 `json:"l5"`
	Load15 float64 `json:"l15"`
	TCP    float64 `json:"tcp"`
	UDP    float64 `json:"udp"`
	IOSend float64 `json:"io_send"`
	IORecv float64 `json:"io_recv"`
}

// MetricsSummary contains period-level averages, peaks and traffic deltas.
type MetricsSummary struct {
	Samples     int     `json:"samples"`
	CPUAvg      float64 `json:"cpu_avg"`
	CPUMax      float64 `json:"cpu_max"`
	MemAvg      float64 `json:"mem_avg"`
	MemMax      float64 `json:"mem_max"`
	SwapAvg     float64 `json:"swap_avg"`
	Load1Avg    float64 `json:"load1_avg"`
	Load1Max    float64 `json:"load1_max"`
	TCPAvg      float64 `json:"tcp_avg"`
	TCPMax      float64 `json:"tcp_max"`
	UDPAvg      float64 `json:"udp_avg"`
	UDPMax      float64 `json:"udp_max"`
	IOSendAvg   float64 `json:"io_send_avg"`
	IOSendMax   float64 `json:"io_send_max"`
	IORecvAvg   float64 `json:"io_recv_avg"`
	IORecvMax   float64 `json:"io_recv_max"`
	TrafficIn   int64   `json:"traffic_in"`
	TrafficOut  int64   `json:"traffic_out"`
}

// MetricsResponse is the payload for /index/metrics.
type MetricsResponse struct {
	Range         string        `json:"range"`
	TimeZone      string        `json:"timezone"`
	StartAt       int64         `json:"start_at"`
	EndAt         int64         `json:"end_at"`
	DataSince     int64         `json:"data_since"`
	BucketSeconds int64         `json:"bucket_seconds"`
	Points        []MetricsPoint `json:"points"`
	Summary       MetricsSummary `json:"summary"`
	Current       MetricsPoint  `json:"current"`
}

var (
	metricsHistoryMu sync.RWMutex
	metricsHistory   []MetricSample
	metricsLoaded    bool
)

func metricsHistoryPath() string {
	return filepath.Join(common.GetRunPath(), "conf", metricsFileName)
}

// initMetricsHistory loads recent samples from the persistent /conf directory.
// The file is compacted on load; while running, new samples are appended.
func initMetricsHistory() {
	metricsHistoryMu.Lock()
	defer metricsHistoryMu.Unlock()
	if metricsLoaded {
		return
	}
	metricsLoaded = true
	path := metricsHistoryPath()
	cutoff := time.Now().Add(-metricsRetention).Unix()
	f, err := os.Open(path)
	if err != nil {
		return
	}
	samples := make([]MetricSample, 0, 1024)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var s MetricSample
		if json.Unmarshal(sc.Bytes(), &s) != nil || s.T < cutoff {
			continue
		}
		samples = append(samples, s)
	}
	_ = f.Close()
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].T < samples[j].T })
	metricsHistory = samples
	compactMetricsFile(path, samples)
}

func compactMetricsFile(path string, samples []MetricSample) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, metricsFileMode)
	if err != nil {
		return
	}
	w := bufio.NewWriter(f)
	for _, s := range samples {
		if b, err := json.Marshal(s); err == nil {
			_, _ = w.Write(b)
			_ = w.WriteByte('\n')
		}
	}
	_ = w.Flush()
	_ = f.Close()
	_ = os.Rename(tmp, path)
}

// recordMetricSample appends one sample in memory and on disk.
func recordMetricSample(s MetricSample) {
	if s.T == 0 {
		s.T = time.Now().Unix()
	}
	line, err := json.Marshal(s)
	if err != nil {
		return
	}
	metricsHistoryMu.Lock()
	metricsHistory = append(metricsHistory, s)
	cutoff := s.T - int64(metricsRetention/time.Second)
	drop := 0
	for drop < len(metricsHistory) && metricsHistory[drop].T < cutoff {
		drop++
	}
	if drop > 0 {
		metricsHistory = append([]MetricSample(nil), metricsHistory[drop:]...)
	}
	metricsHistoryMu.Unlock()

	path := metricsHistoryPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, metricsFileMode)
	if err != nil {
		return
	}
	_, _ = f.Write(append(line, '\n'))
	_ = f.Close()
}

func roundTo(v float64, digits int) float64 {
	p := math.Pow(10, float64(digits))
	return math.Round(v*p) / p
}

func periodStart(rangeKey string, now time.Time) time.Time {
	y, m, d := now.Date()
	day := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch rangeKey {
	case "week":
		offset := (int(now.Weekday()) + 6) % 7 // Monday = 0
		return day.AddDate(0, 0, -offset)
	case "month":
		return time.Date(y, m, 1, 0, 0, 0, 0, now.Location())
	default:
		return day
	}
}

func normalizeRange(rangeKey string) string {
	switch rangeKey {
	case "week", "month":
		return rangeKey
	default:
		return "today"
	}
}

func chooseBucketSeconds(span int64) int64 {
	target := span / metricsMaxPoints
	if target < 1 {
		target = 1
	}
	nice := []int64{1, 5, 10, 30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 14400, 21600, 43200, 86400, 172800}
	for _, n := range nice {
		if n >= target {
			return n
		}
	}
	return nice[len(nice)-1]
}

func metricLabel(t time.Time, rangeKey string, bucket int64) string {
	if rangeKey == "today" {
		if bucket < 60 {
			return t.Format("15:04:05")
		}
		return t.Format("15:04")
	}
	if bucket >= 86400 {
		return t.Format("01-02")
	}
	return t.Format("01-02 15:04")
}

type metricAgg struct {
	n                                    int
	cpu, mem, swap, l1, l5, l15          float64
	tcp, udp, ioOut, ioIn                float64
}

func sampleToPoint(s MetricSample, loc *time.Location) MetricsPoint {
	t := time.Unix(s.T, 0).In(loc)
	return MetricsPoint{T: s.T, Label: t.Format("15:04:05"), CPU: s.CPU, Mem: s.Mem, Swap: s.Swap,
		Load1: s.Load1, Load5: s.Load5, Load15: s.Load15, TCP: float64(s.TCP), UDP: float64(s.UDP),
		IOSend: float64(s.IOSend), IORecv: float64(s.IORecv)}
}

func queryMetrics(samples []MetricSample, rangeKey string, loc *time.Location, now time.Time) MetricsResponse {
	if loc == nil {
		loc = time.Local
	}
	rangeKey = normalizeRange(rangeKey)
	now = now.In(loc)
	start := periodStart(rangeKey, now)
	resp := MetricsResponse{
		Range: rangeKey, TimeZone: loc.String(), StartAt: start.Unix(), EndAt: now.Unix(),
		Points: make([]MetricsPoint, 0),
	}
	startUnix, endUnix := start.Unix(), now.Unix()
	filtered := make([]MetricSample, 0, len(samples))
	for _, s := range samples {
		if s.T >= startUnix && s.T <= endUnix {
			filtered = append(filtered, s)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool { return filtered[i].T < filtered[j].T })
	if len(filtered) == 0 {
		return resp
	}
	resp.DataSince = filtered[0].T
	resp.Current = sampleToPoint(filtered[len(filtered)-1], loc)

	// Period summary from raw samples.
	sum := MetricsSummary{Samples: len(filtered)}
	var cpuSum, memSum, swapSum, l1Sum, tcpSum, udpSum, outSum, inSum float64
	var tcpMax, udpMax uint64
	for _, s := range filtered {
		cpuSum += s.CPU
		memSum += s.Mem
		swapSum += s.Swap
		l1Sum += s.Load1
		tcpSum += float64(s.TCP)
		udpSum += float64(s.UDP)
		outSum += float64(s.IOSend)
		inSum += float64(s.IORecv)
		sum.CPUMax = math.Max(sum.CPUMax, s.CPU)
		sum.MemMax = math.Max(sum.MemMax, s.Mem)
		sum.Load1Max = math.Max(sum.Load1Max, s.Load1)
		sum.IOSendMax = math.Max(sum.IOSendMax, float64(s.IOSend))
		sum.IORecvMax = math.Max(sum.IORecvMax, float64(s.IORecv))
		if s.TCP > tcpMax {
			tcpMax = s.TCP
		}
		if s.UDP > udpMax {
			udpMax = s.UDP
		}
	}
	n := float64(len(filtered))
	sum.CPUAvg = roundTo(cpuSum/n, 2)
	sum.MemAvg = roundTo(memSum/n, 2)
	sum.SwapAvg = roundTo(swapSum/n, 2)
	sum.Load1Avg = roundTo(l1Sum/n, 3)
	sum.TCPAvg = roundTo(tcpSum/n, 1)
	sum.TCPMax = float64(tcpMax)
	sum.UDPAvg = roundTo(udpSum/n, 1)
	sum.UDPMax = float64(udpMax)
	sum.IOSendAvg = roundTo(outSum/n, 1)
	sum.IOSendMax = roundTo(sum.IOSendMax, 1)
	sum.IORecvAvg = roundTo(inSum/n, 1)
	sum.IORecvMax = roundTo(sum.IORecvMax, 1)
	// Sum positive counter increments. This survives counter resets/restarts
	// (where the next sample may be smaller) without producing negative traffic.
	for i := 1; i < len(filtered); i++ {
		if d := filtered[i].InletFlow - filtered[i-1].InletFlow; d > 0 {
			sum.TrafficIn += d
		}
		if d := filtered[i].ExportFlow - filtered[i-1].ExportFlow; d > 0 {
			sum.TrafficOut += d
		}
	}
	resp.Summary = sum

	// Downsample to a readable number of chart points.
	span := endUnix - startUnix
	if span < 1 {
		span = 1
	}
	bucket := chooseBucketSeconds(span)
	resp.BucketSeconds = bucket
	groups := make(map[int64]*metricAgg)
	for _, s := range filtered {
		idx := (s.T - startUnix) / bucket
		if idx < 0 {
			idx = 0
		}
		a := groups[idx]
		if a == nil {
			a = &metricAgg{}
			groups[idx] = a
		}
		a.n++
		a.cpu += s.CPU
		a.mem += s.Mem
		a.swap += s.Swap
		a.l1 += s.Load1
		a.l5 += s.Load5
		a.l15 += s.Load15
		a.tcp += float64(s.TCP)
		a.udp += float64(s.UDP)
		a.ioOut += float64(s.IOSend)
		a.ioIn += float64(s.IORecv)
	}
	keys := make([]int64, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		a := groups[k]
		bt := startUnix + k*bucket
		p := MetricsPoint{
			T: bt, Label: metricLabel(time.Unix(bt, 0).In(loc), rangeKey, bucket),
			CPU: roundTo(a.cpu/float64(a.n), 1), Mem: roundTo(a.mem/float64(a.n), 1),
			Swap: roundTo(a.swap/float64(a.n), 1), Load1: roundTo(a.l1/float64(a.n), 3),
			Load5: roundTo(a.l5/float64(a.n), 3), Load15: roundTo(a.l15/float64(a.n), 3),
			TCP: roundTo(a.tcp/float64(a.n), 1), UDP: roundTo(a.udp/float64(a.n), 1),
			IOSend: roundTo(a.ioOut/float64(a.n), 1), IORecv: roundTo(a.ioIn/float64(a.n), 1),
		}
		resp.Points = append(resp.Points, p)
	}
	return resp
}

// QueryMetrics returns aggregated metrics for today, this week or this month.
func QueryMetrics(rangeKey string, loc *time.Location, now time.Time) MetricsResponse {
	metricsHistoryMu.RLock()
	copied := append([]MetricSample(nil), metricsHistory...)
	metricsHistoryMu.RUnlock()
	return queryMetrics(copied, rangeKey, loc, now)
}
