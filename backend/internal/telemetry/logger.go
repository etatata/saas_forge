package telemetry

import (
	"context"
	"io"
	"log/slog"
	"sync"
)

type RequestLog struct {
	Service, API, RequestID, TraceID, Method, Route, ErrorCode, Outcome string
	Status                                                              int
	DurationMS                                                          int64
	Fields                                                              map[string]string
}
type Logger interface {
	Log(context.Context, RequestLog)
}

type LifecycleEvent struct {
	Service, Event, Outcome string
	Fields                  map[string]string
}

type LifecycleLogger interface {
	LogLifecycle(context.Context, LifecycleEvent)
}

func EmitLifecycle(ctx context.Context, logger Logger, event LifecycleEvent) {
	if logger == nil {
		return
	}
	if lifecycle, ok := logger.(LifecycleLogger); ok {
		lifecycle.LogLifecycle(ctx, event)
		return
	}
	logger.Log(ctx, RequestLog{Service: event.Service, Route: event.Event, Outcome: event.Outcome, Fields: event.Fields})
}

type Ports struct {
	Logger  Logger
	Metrics Metrics
	Tracer  Tracer
}

type slogLogger struct{ logger *slog.Logger }

func NewSlogLogger(w io.Writer) Logger {
	return slogLogger{logger: slog.New(slog.NewJSONHandler(w, nil))}
}
func (l slogLogger) Log(ctx context.Context, r RequestLog) {
	l.logger.InfoContext(ctx, "http.request", "service", r.Service, "api_domain", r.API, "request_id", r.RequestID, "trace_id", r.TraceID, "method", r.Method, "route_template", r.Route, "status", r.Status, "duration_ms", r.DurationMS, "error_code", r.ErrorCode, "outcome", r.Outcome)
}
func (l slogLogger) LogLifecycle(ctx context.Context, event LifecycleEvent) {
	args := []any{"service", event.Service, "event", event.Event, "outcome", event.Outcome}
	for key, value := range event.Fields {
		if key == "batch_count" || key == "error_kind" {
			args = append(args, key, value)
		}
	}
	l.logger.InfoContext(ctx, "process.lifecycle", args...)
}

type Record struct {
	RequestLog
	Fields map[string]string
}
type RecordSink struct {
	mu      sync.Mutex
	max     int
	records []Record
	events  []LifecycleEvent
}

func NewRecordSink(max int) *RecordSink {
	if max < 1 {
		max = 1
	}
	return &RecordSink{max: max}
}
func (s *RecordSink) add(r Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) >= s.max {
		copy(s.records, s.records[1:])
		s.records = s.records[:s.max-1]
	}
	s.records = append(s.records, r)
}
func (s *RecordSink) Records() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Record, len(s.records))
	copy(out, s.records)
	return out
}
func (s *RecordSink) Events() []LifecycleEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LifecycleEvent, len(s.events))
	copy(out, s.events)
	return out
}

type sinkLogger struct{ sink *RecordSink }

func NewSinkLogger(s *RecordSink) Logger { return sinkLogger{sink: s} }
func (l sinkLogger) Log(_ context.Context, r RequestLog) {
	fields := map[string]string{}
	for k, v := range r.Fields {
		if k == "outcome" || k == "error_code" {
			fields[k] = v
		}
	}
	l.sink.add(Record{RequestLog: r, Fields: fields})
}
func (l sinkLogger) LogLifecycle(_ context.Context, event LifecycleEvent) {
	fields := map[string]string{}
	for key, value := range event.Fields {
		if key == "batch_count" || key == "error_kind" {
			fields[key] = value
		}
	}
	l.sink.mu.Lock()
	defer l.sink.mu.Unlock()
	if len(l.sink.events) >= l.sink.max {
		copy(l.sink.events, l.sink.events[1:])
		l.sink.events = l.sink.events[:l.sink.max-1]
	}
	l.sink.events = append(l.sink.events, LifecycleEvent{Service: event.Service, Event: event.Event, Outcome: event.Outcome, Fields: fields})
}
