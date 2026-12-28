//go:build graphvizwasm

package layout_test

import (
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/graphviz"
)

func graphvizEngine() []layout.Engine { return []layout.Engine{graphviz.Engine{}} }
