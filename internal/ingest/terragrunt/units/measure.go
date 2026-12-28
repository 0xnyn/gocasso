package units

import "slices"

// Traceability counts what became of the inputs that units set.
type Traceability struct {
	// Inputs is how many inputs are written out. Of those, Constant take nothing
	// from another unit, and Traced take outputs that are all known by name, of
	// units that are all known. For Unplaced the outputs are known, but the path of
	// a dependency block could not be evaluated; Terragrunt may tell it.
	// Partial and Open have something that could not be followed, with and
	// without outputs that could.
	Inputs, Constant, Traced, Unplaced, Partial, Open int
}

// Measure counts how well the inputs of units can be traced in the files
// alone.
func Measure(found []Unit) Traceability {
	var t Traceability
	for _, u := range found {
		if u.Config == nil {
			continue
		}
		for _, in := range u.Config.Inputs() {
			t.Inputs++
			unclear := len(in.Fed.Open)+len(in.Fed.Unnamed) > 0
			switch {
			case unclear && len(in.Fed.Outputs) > 0:
				t.Partial++
			case unclear:
				t.Open++
			case slices.ContainsFunc(in.Fed.Outputs, func(o Output) bool {
				d, ok := u.Config.Dependency(o.Dependency)
				return !ok || d.Dir == ""
			}):
				t.Unplaced++
			case len(in.Fed.Outputs) > 0:
				t.Traced++
			default:
				t.Constant++
			}
		}
	}
	return t
}
