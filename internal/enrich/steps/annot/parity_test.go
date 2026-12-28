package annot_test

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/annot"
)

func TestInjectAgentcoreProjectParity(t *testing.T) {
	paritytest.RunStepParity(t, "inject_agentcore_project", paritytest.WithStep(annot.InjectAgentcoreProject))
}

func TestAddAnnotationsParity(t *testing.T) {
	paritytest.RunStepParity(t, "add_annotations", paritytest.WithStep(annot.AddAnnotations))
}
