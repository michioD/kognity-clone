package drills

import "testing"

func TestAllCourseDrillGenerators(t *testing.T) {
	courses := []string{"computer-hardware", "sf2863", "el2805", "id1200"}
	total := 0
	for _, slug := range courses {
		starter := GenerateStarterDrillsForCourse(slug)
		if len(starter) == 0 {
			t.Fatalf("Expected starter drills for %s", slug)
		}
		total += len(starter)
		for _, d := range starter {
			if d.FinalAnswer == "" || d.SourceHash == "" || len(d.Steps) == 0 {
				t.Fatalf("Incomplete drill %s in %s", d.Title, slug)
			}
			variant, ok := GenerateDrillVariant(d.DrillFamily, 9999)
			if !ok || variant.FinalAnswer == "" {
				t.Fatalf("Failed to generate variant for %s", d.DrillFamily)
			}
		}
	}
	if total != 13 {
		t.Fatalf("Expected 13 starter drills across 4 courses, got %d", total)
	}
}
