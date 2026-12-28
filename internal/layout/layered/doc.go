// Package layered is gocasso's own layout engine, in plain Go and without any
// library. It draws what the usual layered engines do: boxes in rows by the
// direction of their lines, sorted so that few lines cross, and moved so that
// lines are straight.
//
// It works on one container at a time, the innermost first. To a container, what
// is in it are boxes of a known size, but a line is still aligned at the resource
// it ends at, however deep that is. What a container cannot know at first is
// where the other ends of the lines that leave it will be; so everything is laid
// out a few times, each time with the positions of the time before.
//
// Whether two subnets are tiers or neighbours, or whether a long chain should be
// folded, cannot be told from the graph. The engine makes the pictures that could
// be meant, lets package adjust route their lines, and returns the best.
//
// Allowed imports from this module: scene, layout, layout/adjust.
package layered
