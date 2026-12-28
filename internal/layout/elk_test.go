//go:build elk

package layout_test

import (
	"github.com/0xnyn/gocasso/internal/layout"
	"github.com/0xnyn/gocasso/internal/layout/elk"
)

func elkEngine() []layout.Engine { return []layout.Engine{elk.Engine{}} }
