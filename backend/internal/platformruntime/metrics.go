package platformruntime

import "sync/atomic"

type Metrics struct{ requests atomic.Uint64 }

func (m *Metrics) ObserveRequest()      { m.requests.Add(1) }
func (m *Metrics) RequestCount() uint64 { return m.requests.Load() }
