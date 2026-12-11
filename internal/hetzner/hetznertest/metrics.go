package hetznertest

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hetznercloud/hcloud-go/v2/hcloud/schema"
)

// MetricsQuery records one GET /servers/{id}/metrics call.
type MetricsQuery struct {
	ServerID int64
	Types    []string
	Start    time.Time
	End      time.Time
	Step     int
}

// MetricsRecorder captures metrics API queries for assertions.
type MetricsRecorder struct {
	mu      sync.Mutex
	queries []MetricsQuery
}

// MetricsQueries returns a snapshot of recorded metrics requests.
func (s *Server) MetricsQueries() []MetricsQuery {
	if s.metrics == nil {
		return nil
	}
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	out := make([]MetricsQuery, len(s.metrics.queries))
	copy(out, s.metrics.queries)
	return out
}

// ClearMetricsQueries drops recorded metrics calls.
func (s *Server) ClearMetricsQueries() {
	if s.metrics == nil {
		return
	}
	s.metrics.mu.Lock()
	s.metrics.queries = nil
	s.metrics.mu.Unlock()
}

func (s *Server) ensureMetrics() {
	if s.metrics == nil {
		s.metrics = &MetricsRecorder{}
	}
}

func (s *Server) recordMetricsQuery(q MetricsQuery) {
	s.ensureMetrics()
	s.metrics.mu.Lock()
	s.metrics.queries = append(s.metrics.queries, q)
	s.metrics.mu.Unlock()
}

func (s *Server) serveServerMetrics(w http.ResponseWriter, r *http.Request, serverID int64, _ *ComputeServer) {
	types := r.URL.Query()["type"]
	if len(types) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_input", "type is required")
		return
	}
	start, err := time.Parse(time.RFC3339, r.URL.Query().Get("start"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "invalid start")
		return
	}
	end, err := time.Parse(time.RFC3339, r.URL.Query().Get("end"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_input", "invalid end")
		return
	}
	step := 0
	if v := r.URL.Query().Get("step"); v != "" {
		step, _ = strconv.Atoi(v)
	}
	s.recordMetricsQuery(MetricsQuery{
		ServerID: serverID,
		Types:    append([]string(nil), types...),
		Start:    start.UTC(),
		End:      end.UTC(),
		Step:     step,
	})

	tsStart := start.UTC().Unix()
	resp := schema.ServerGetMetricsResponse{}
	resp.Metrics.Start = start.UTC()
	resp.Metrics.End = end.UTC()
	resp.Metrics.Step = float64(step)
	resp.Metrics.TimeSeries = make(map[string]schema.ServerTimeSeriesVals)

	for _, typ := range types {
		switch typ {
		case "cpu":
			resp.Metrics.TimeSeries["cpu"] = schema.ServerTimeSeriesVals{
				Values: []any{
					[]any{float64(tsStart), "12.5"},
					[]any{float64(tsStart + int64(step)), "18.0"},
				},
			}
		case "disk":
			resp.Metrics.TimeSeries["disk.0.iops.read"] = schema.ServerTimeSeriesVals{
				Values: []any{[]any{float64(tsStart), "100"}},
			}
			resp.Metrics.TimeSeries["disk.0.iops.write"] = schema.ServerTimeSeriesVals{
				Values: []any{[]any{float64(tsStart), "40"}},
			}
		case "network":
			resp.Metrics.TimeSeries["network.0.bandwidth.in"] = schema.ServerTimeSeriesVals{
				Values: []any{[]any{float64(tsStart), "1.2e+08"}},
			}
			resp.Metrics.TimeSeries["network.0.bandwidth.out"] = schema.ServerTimeSeriesVals{
				Values: []any{[]any{float64(tsStart), "9.5e+07"}},
			}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// LastMetricsQueryFor returns the most recent metrics query for serverID.
func (s *Server) LastMetricsQueryFor(serverID int64) (MetricsQuery, bool) {
	if s.metrics == nil {
		return MetricsQuery{}, false
	}
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	for i := len(s.metrics.queries) - 1; i >= 0; i-- {
		if s.metrics.queries[i].ServerID == serverID {
			return s.metrics.queries[i], true
		}
	}
	return MetricsQuery{}, false
}

// MetricsTypesSet reports whether types contain cpu, disk, and network.
func MetricsTypesSet(types []string) bool {
	has := map[string]bool{}
	for _, t := range types {
		has[strings.TrimSpace(t)] = true
	}
	return has["cpu"] && has["disk"] && has["network"]
}
