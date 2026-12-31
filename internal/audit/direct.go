package audit

import "context"

// NewDirectLogger writes every entry at once, for a process that ends right after.
func NewDirectLogger(store AuditBatchWriter) *Logger {
	return NewLogger(directSink{store})
}

type directSink struct{ store AuditBatchWriter }

func (s directSink) WriteEvent(ctx context.Context, ev AuditEvent) error {
	return s.store.Create(ctx, toAuditLog(ev))
}
