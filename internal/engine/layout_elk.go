//go:build elk

package engine

import (
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/elk"
)

func elkEngine() layout.Engine { return elk.Engine{} }
