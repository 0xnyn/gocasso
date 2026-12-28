package icons

import "testing"

// An extra icon must exist, and give way to one that the tables get later.
func TestExtraIcons(t *testing.T) {
	t.Parallel()
	set := NewSet(nil)
	for _, provider := range []string{"aws", "azure", "gcp"} {
		table, err := Reference(provider)
		if err != nil {
			t.Fatal(err)
		}
		for kind := range extraIcons(provider) {
			for _, i := range table.Icons {
				if i.Type == kind {
					t.Errorf("%s has an icon in the tables now", kind)
				}
			}
			if !HasEmbedded() {
				continue
			}
			if _, meta, ok := set.Open(provider, kind); !ok || meta.Resolution != ResolvedOwn && meta.Resolution != ResolvedUnique {
				t.Errorf("%s: %+v", kind, meta)
			}
		}
	}
}
