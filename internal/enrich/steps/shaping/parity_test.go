package shaping_test

import (
	"testing"

	"github.com/0xnyn/gocasso/internal/enrich/paritytest"
	"github.com/0xnyn/gocasso/internal/enrich/steps/shaping"
)

func TestConsolidateNodesParity(t *testing.T) {
	paritytest.RunStepParity(t, "consolidate_nodes", paritytest.WithStep(shaping.ConsolidateNodes))
}

func TestHandleVariantsParity(t *testing.T) {
	paritytest.RunStepParity(t, "handle_variants", paritytest.WithStep(shaping.HandleVariants))
}

func TestGroupRepeatedTypesParity(t *testing.T) {
	paritytest.RunStepParity(t, "group_repeated_types", paritytest.WithStep(shaping.GroupRepeatedTypes))
}

func TestPlaceAnnotationGroupsParity(t *testing.T) {
	paritytest.RunStepParity(t, "place_annotation_groups", paritytest.WithStep(shaping.PlaceAnnotationGroups))
}
