//go:build !graphvizwasm

package engine

import "github.com/0xnyn/gocasso/internal/layout"

func graphvizEngine() layout.Engine { return nil }
