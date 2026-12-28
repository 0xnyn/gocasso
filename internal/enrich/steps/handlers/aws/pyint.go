package awshandlers

import (
	"math"
	"math/big"

	"github.com/0xnyn/gocasso/internal/graph"
)

// pyInt is int(v).
func pyInt(v graph.Value) (graph.Value, bool) {
	n := &big.Int{}
	switch v := v.(type) {
	case graph.Bool:
		if v {
			return graph.Int(1), true
		}
		return graph.Int(0), true
	case graph.Int, *graph.BigInt:
		return v, true
	case graph.Float:
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return nil, false
		}
		big.NewFloat(float64(v)).Int(n)
	case graph.Str:
		parsed, ok := graph.PyInt(string(v))
		if !ok {
			return nil, false
		}
		n = parsed
	default:
		return nil, false
	}
	if n.IsInt64() {
		return graph.Int(n.Int64()), true
	}
	b := &graph.BigInt{}
	b.Set(n)
	return b, true
}

// greater is a > b for the results of pyInt.
func greater(a, b graph.Value) bool { return bigOf(a).Cmp(bigOf(b)) > 0 }

func bigOf(v graph.Value) *big.Int {
	switch v := v.(type) {
	case graph.Int:
		return big.NewInt(int64(v))
	case *graph.BigInt:
		return &v.Int
	default:
		return &big.Int{}
	}
}
