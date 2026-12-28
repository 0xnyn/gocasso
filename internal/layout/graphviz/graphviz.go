//go:build graphvizwasm

package graphviz

import (
	"bytes"
	"context"
	"fmt"
	"sync"

	"github.com/goccy/go-graphviz"

	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/dot"
	"github.com/0xnyn/gocasso/internal/scene"
)

// Engine lays scenes out with Graphviz's dot, compiled to WebAssembly. The
// module is one for the whole process and cannot do two things at a time, so
// concurrent calls wait for each other.
type Engine struct{}

// Name is graphviz.
func (Engine) Name() string { return "graphviz" }

// turn is held by whoever uses the module.
var turn = sync.OnceValue(func() chan struct{} { //nolint:gochecknoglobals // guards the library's own global state
	return make(chan struct{}, 1)
})

// Layout implements [layout.Engine]. When ctx ends it stops waiting for its
// turn, but a layout that has begun runs to its end: the module cannot be
// interrupted.
func (Engine) Layout(ctx context.Context, s *scene.Scene) (*layout.Geometry, error) {
	select {
	case turn() <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("graphviz: %w", ctx.Err())
	}
	defer func() { <-turn() }()
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("graphviz: %w", err)
	}
	data, err := run(context.WithoutCancel(ctx), dot.Write(s))
	if err != nil {
		return nil, fmt.Errorf("graphviz: %w", err)
	}
	// The module can fail without an error; Read notices an empty result.
	return dot.Read(s, data, "graphviz")
}

func run(ctx context.Context, source string) (data []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the module failed: %v", r)
		}
	}()
	gv, err := graphviz.New(ctx)
	if err != nil {
		return nil, err
	}
	defer gv.Close()
	g, err := graphviz.ParseBytes([]byte(source))
	if err != nil {
		return nil, err
	}
	defer g.Close()
	var out bytes.Buffer
	if err := gv.Render(ctx, g, "json0", &out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
