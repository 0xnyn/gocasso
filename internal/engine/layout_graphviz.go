//go:build graphvizwasm

package engine

import (
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/graphviz"
)

func graphvizEngine() layout.Engine { return graphviz.Engine{} }
