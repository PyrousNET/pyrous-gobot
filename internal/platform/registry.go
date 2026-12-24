package platform

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Registry is the composition point for one or more chat adapters.
type Registry struct {
	byID    map[string]Adapter
	ordered []Adapter
}

func NewRegistry(adapters ...Adapter) (*Registry, error) {
	if len(adapters) == 0 {
		return nil, fmt.Errorf("register adapters: at least one adapter is required")
	}
	r := &Registry{byID: make(map[string]Adapter, len(adapters))}
	for _, adapter := range adapters {
		if adapter == nil || (reflect.ValueOf(adapter).Kind() == reflect.Ptr && reflect.ValueOf(adapter).IsNil()) {
			return nil, fmt.Errorf("register adapter: adapter is nil")
		}
		id := strings.TrimSpace(adapter.ID())
		if id == "" {
			return nil, fmt.Errorf("register adapter: ID is empty")
		}
		if id != adapter.ID() {
			return nil, fmt.Errorf("register adapter: ID %q must not contain surrounding whitespace", adapter.ID())
		}
		if strings.IndexFunc(id, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-')
		}) >= 0 {
			return nil, fmt.Errorf("register adapter %q: ID may contain only letters, digits, '_' and '-'", id)
		}
		if _, exists := r.byID[id]; exists {
			return nil, fmt.Errorf("register adapter %q: duplicate ID", id)
		}
		r.byID[id] = adapter
		r.ordered = append(r.ordered, adapter)
	}
	sort.Slice(r.ordered, func(i, j int) bool { return r.ordered[i].ID() < r.ordered[j].ID() })
	return r, nil
}

func (r *Registry) Get(id string) (Adapter, bool) {
	adapter, ok := r.byID[id]
	return adapter, ok
}

func (r *Registry) Adapters() []Adapter {
	return append([]Adapter(nil), r.ordered...)
}

func (r *Registry) Send(ctx context.Context, response Response) error {
	adapter, ok := r.Get(response.AdapterID)
	if !ok {
		return fmt.Errorf("send response: adapter %q is not registered", response.AdapterID)
	}
	return adapter.Send(ctx, response)
}

// Run starts all registered adapters and routes each incoming event to the
// handler registered for that adapter. It stops the remaining adapters when
// the context is cancelled or one adapter exits with an error.
func (r *Registry) Run(ctx context.Context, handlers map[string]Handler) error {
	for _, adapter := range r.ordered {
		if handlers[adapter.ID()] == nil {
			return fmt.Errorf("run adapters: no handler registered for %q", adapter.ID())
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	type runResult struct {
		id  string
		err error
	}
	results := make(chan runResult, len(r.ordered))
	for _, adapter := range r.ordered {
		adapter := adapter
		handler := handlers[adapter.ID()]
		go func() {
			err := adapter.Run(runCtx, func(eventCtx context.Context, message Message) error {
				if message.AdapterID != adapter.ID() {
					return fmt.Errorf("adapter %q emitted message tagged for %q", adapter.ID(), message.AdapterID)
				}
				return handler(eventCtx, message)
			})
			results <- runResult{id: adapter.ID(), err: err}
		}()
	}

	completed := 0
	for completed < len(r.ordered) {
		select {
		case <-ctx.Done():
			cancel()
			for completed < len(r.ordered) {
				<-results
				completed++
			}
			return nil
		case result := <-results:
			completed++
			if result.err != nil && !errors.Is(result.err, context.Canceled) {
				cancel()
				for completed < len(r.ordered) {
					<-results
					completed++
				}
				return fmt.Errorf("adapter %q stopped: %w", result.id, result.err)
			}
			if ctx.Err() == nil {
				cancel()
				for completed < len(r.ordered) {
					<-results
					completed++
				}
				return fmt.Errorf("adapter %q stopped unexpectedly", result.id)
			}
		}
	}
	return nil
}
