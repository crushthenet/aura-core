package wailskit

import "context"

const (
	// EventToast is the standard frontend event name for toast notifications.
	EventToast = "aura:toast"
	// EventError is the standard frontend event name for structured error notifications.
	EventError = "aura:error"
)

// EventEmitter abstracts Go-to-frontend event emission so downstream apps can
// wire Wails v2 (runtime.EventsEmit) or Wails v3 without coupling aura-core to the Wails SDK.
type EventEmitter interface {
	Emit(ctx context.Context, eventName string, data ...any)
}

// EmitterFunc adapts a plain function to EventEmitter.
type EmitterFunc func(ctx context.Context, eventName string, data ...any)

// Emit calls f(ctx, eventName, data...).
func (f EmitterFunc) Emit(ctx context.Context, eventName string, data ...any) {
	f(ctx, eventName, data...)
}

// ToastLevel classifies the severity of a frontend toast notification.
type ToastLevel string

const (
	ToastInfo    ToastLevel = "info"
	ToastSuccess ToastLevel = "success"
	ToastWarning ToastLevel = "warning"
	ToastError   ToastLevel = "error"
)

// ToastPayload is the JSON payload emitted for EventToast.
type ToastPayload struct {
	Level   ToastLevel `json:"level"`
	Title   string     `json:"title"`
	Message string     `json:"message"`
}

// ErrorPayload is the JSON payload emitted for EventError.
type ErrorPayload struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

// Notifier emits standard toast and error events through an EventEmitter.
// A Notifier with a nil emitter safely acts as a no-op.
type Notifier struct {
	emitter EventEmitter
}

// NewNotifier creates a Notifier backed by emitter.
func NewNotifier(emitter EventEmitter) *Notifier {
	return &Notifier{emitter: emitter}
}

// Toast emits an EventToast notification.
func (n *Notifier) Toast(ctx context.Context, level ToastLevel, title, message string) {
	if n == nil || n.emitter == nil {
		return
	}
	n.emitter.Emit(ctx, EventToast, ToastPayload{
		Level:   level,
		Title:   title,
		Message: message,
	})
}

// Info emits an informational toast notification.
func (n *Notifier) Info(ctx context.Context, title, message string) {
	n.Toast(ctx, ToastInfo, title, message)
}

// Success emits a success toast notification.
func (n *Notifier) Success(ctx context.Context, title, message string) {
	n.Toast(ctx, ToastSuccess, title, message)
}

// Warning emits a warning toast notification.
func (n *Notifier) Warning(ctx context.Context, title, message string) {
	n.Toast(ctx, ToastWarning, title, message)
}

// Error emits an EventError notification with an optional machine-readable code.
func (n *Notifier) Error(ctx context.Context, code, message string) {
	if n == nil || n.emitter == nil {
		return
	}
	n.emitter.Emit(ctx, EventError, ErrorPayload{
		Code:    code,
		Message: message,
	})
}
