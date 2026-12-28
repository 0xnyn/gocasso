//go:build !elk

package engine

import "github.com/0xnyn/gocasso/internal/layout"

func elkEngine() layout.Engine { return nil }
