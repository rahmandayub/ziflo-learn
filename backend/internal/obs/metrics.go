// Prometheus metrics for the backend. Hand-rolled exposition rather than
// client_golang: the repo has two dependencies, and the interface is
// vendor-free by design (DEC-6), so swapping the implementation later is a
// single-file change.
package obs

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Metric is the minimal surface business code depends on (DEC-6).
type Metric interface {
	Inc(labels ...string)
	Add(v float64, labels ...string)
	Observe(v float64, labels ...string)
}

// Registry owns every metric and renders the scrape endpoint.
type Registry struct {
	mu      sync.RWMutex
	metrics map[string]*metricEntry
	noop    bool
}

type metricEntry struct {
	mu     sync.Mutex
	name   string
	help   string
	kind   string // counter | gauge | histogram
	bounds []float64
	series map[string]*series
}

type series struct {
	labelKeys   []string
	labelValues []string
	// counter/gauge value, or histogram accumulator.
	value  float64
	counts []uint64
	sum    float64
	total  uint64
}

// NewRegistry builds a registry that renders Prometheus text format.
func NewRegistry() *Registry {
	return &Registry{metrics: map[string]*metricEntry{}}
}

// NoopRegistry renders nothing. Tests inject it so behavior assertions are not
// coupled to metric state (DEC-5).
func NoopRegistry() *Registry {
	return &Registry{metrics: map[string]*metricEntry{}, noop: true}
}

// NewCounter registers a monotonically increasing counter.
func (r *Registry) NewCounter(name, help string) Metric {
	return r.register(name, help, "counter", nil)
}

// NewGauge registers a value that can go up and down.
func (r *Registry) NewGauge(name, help string) Metric {
	return r.register(name, help, "gauge", nil)
}

// NewHistogram registers a histogram. Bounds must be sorted ascending.
func (r *Registry) NewHistogram(name, help string, bounds []float64) Metric {
	sorted := append([]float64(nil), bounds...)
	sort.Float64s(sorted)
	return r.register(name, help, "histogram", sorted)
}

func (r *Registry) register(name, help, kind string, bounds []float64) Metric {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.metrics[name]; ok {
		return &metricHandle{entry: e, noop: r.noop}
	}
	e := &metricEntry{name: name, help: help, kind: kind, bounds: bounds, series: map[string]*series{}}
	r.metrics[name] = e
	return &metricHandle{entry: e, noop: r.noop}
}

// metricHandle binds one metric so call sites do not repeat the registry.
type metricHandle struct {
	entry *metricEntry
	noop  bool
}

func (m *metricHandle) Inc(labels ...string) { m.Add(1, labels...) }
func (m *metricHandle) Add(v float64, labels ...string) {
	if m.noop {
		return
	}
	m.entry.add(v, labels)
}
func (m *metricHandle) Observe(v float64, labels ...string) {
	if m.noop {
		return
	}
	m.entry.observe(v, labels)
}

// add applies a delta to a counter or gauge series. The mutation happens under
// the entry lock: seriesFor only guarantees creation, not ownership.
func (e *metricEntry) add(v float64, labels []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seriesForLocked(labels).value += v
}

// observe records one histogram sample.
func (e *metricEntry) observe(v float64, labels []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.seriesForLocked(labels)
	s.sum += v
	s.total++
	// Record the observation in the FIRST bucket that contains it only; the
	// renderer accumulates, so incrementing every larger bucket too would
	// double-count.
	for i, b := range e.bounds {
		if v <= b {
			s.counts[i]++
			return
		}
	}
}

// seriesForLocked returns the series for a label set, creating it once. The
// caller MUST hold e.mu. Labels are alternating key/value pairs; an odd
// trailing key is ignored.
func (e *metricEntry) seriesForLocked(labels []string) *series {
	key := strings.Join(labels, "\x00")
	if s, ok := e.series[key]; ok {
		return s
	}
	s := &series{
		labelKeys:   make([]string, 0, len(labels)/2),
		labelValues: make([]string, 0, len(labels)/2),
		counts:      make([]uint64, len(e.bounds)),
	}
	for i := 0; i+1 < len(labels); i += 2 {
		s.labelKeys = append(s.labelKeys, labels[i])
		s.labelValues = append(s.labelValues, labels[i+1])
	}
	e.series[key] = s
	return s
}

// Render writes every metric in Prometheus text exposition format.
func (r *Registry) Render(w io.Writer) error {
	if r.noop {
		return nil
	}
	r.mu.RLock()
	names := make([]string, 0, len(r.metrics))
	for name := range r.metrics {
		names = append(names, name)
	}
	r.mu.RUnlock()
	sort.Strings(names)

	for _, name := range names {
		r.mu.RLock()
		e := r.metrics[name]
		r.mu.RUnlock()
		if err := e.render(w); err != nil {
			return err
		}
	}
	return nil
}

func (e *metricEntry) render(w io.Writer) error {
	e.mu.Lock()
	keys := make([]string, 0, len(e.series))
	for k := range e.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	type snap struct {
		labels []string
		s      series
	}
	snaps := make([]snap, 0, len(keys))
	for _, k := range keys {
		s := e.series[k]
		labels := make([]string, 0, len(s.labelKeys))
		for i := range s.labelKeys {
			labels = append(labels, s.labelKeys[i], s.labelValues[i])
		}
		snaps = append(snaps, snap{labels: labels, s: *s})
	}
	e.mu.Unlock()

	if _, err := fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", e.name, e.help, e.name, e.kind); err != nil {
		return err
	}
	for _, sn := range snaps {
		switch e.kind {
		case "counter", "gauge":
			if _, err := fmt.Fprintf(w, "%s%s %s\n", e.name, formatLabels(sn.labels), formatFloat(sn.s.value)); err != nil {
				return err
			}
		case "histogram":
			cumulative := uint64(0)
			for i, b := range e.bounds {
				cumulative += sn.s.counts[i]
				labels := append(append([]string{}, sn.labels...), "le", formatFloat(b))
				if _, err := fmt.Fprintf(w, "%s_bucket%s %d\n", e.name, formatLabels(labels), cumulative); err != nil {
					return err
				}
			}
			inf := append(append([]string{}, sn.labels...), "le", "+Inf")
			if _, err := fmt.Fprintf(w, "%s_bucket%s %d\n", e.name, formatLabels(inf), sn.s.total); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "%s_sum%s %s\n", e.name, formatLabels(sn.labels), formatFloat(sn.s.sum)); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "%s_count%s %d\n", e.name, formatLabels(sn.labels), sn.s.total); err != nil {
				return err
			}
		}
	}
	return nil
}

// formatLabels renders {k="v",...} with quotes and backslashes escaped.
func formatLabels(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i+1 < len(labels); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(labels[i])
		b.WriteString(`="`)
		b.WriteString(escapeLabel(labels[i+1]))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

func escapeLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return strings.ReplaceAll(v, "\n", `\n`)
}

// formatFloat avoids exponent notation for ordinary values so the output is
// stable and readable.
func formatFloat(v float64) string {
	if math.IsInf(v, 1) {
		return "+Inf"
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
