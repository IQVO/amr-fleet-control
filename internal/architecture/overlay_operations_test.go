package architecture

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// The interactions overlay (system/interactions.overlay.yaml) names the REST operation that triggers a fact by
// operationId. An id the contract does not have is a trigger that can never fire, and the release builder refuses
// the overlay. Every REST trigger resolves to an operation of apis/openapi.yaml, and the contract's POST operations
// are exactly the four the overlay and the clients know.
func TestEveryRESTTriggerOfTheOverlayIsAnOperationOfTheContract(t *testing.T) {
	var spec struct {
		Paths map[string]map[string]struct {
			OperationID string `yaml:"operationId"`
		} `yaml:"paths"`
	}
	readYAML(t, filepath.Join("..", "..", "apis", "openapi.yaml"), &spec)
	ids, posts := map[string]bool{}, []string{}
	for _, item := range spec.Paths {
		for method, op := range item {
			ids[op.OperationID] = true
			if method == "post" {
				posts = append(posts, op.OperationID)
			}
		}
	}
	slices.Sort(posts)
	if want := []string{"cancelLeg", "reopenAreaClosure", "requestAreaClosure", "requestLeg"}; !slices.Equal(posts, want) {
		t.Fatalf("the contract's POST operations = %v, want %v", posts, want)
	}
	var overlay struct {
		Interactions []struct {
			ID       string `yaml:"id"`
			Business struct {
				Triggers []struct {
					Kind string `yaml:"kind"`
					Via  string `yaml:"via"`
					Ref  string `yaml:"ref"`
				} `yaml:"triggers"`
			} `yaml:"business"`
		} `yaml:"interactions"`
	}
	readYAML(t, filepath.Join("..", "..", "system", "interactions.overlay.yaml"), &overlay)
	seen := 0
	for _, in := range overlay.Interactions {
		for _, tr := range in.Business.Triggers {
			if tr.Kind != "api" || tr.Via != "rest" {
				continue
			}
			seen++
			if !ids[tr.Ref] {
				t.Errorf("%s: the REST trigger %q is no operationId of apis/openapi.yaml", in.ID, tr.Ref)
			}
		}
	}
	if seen == 0 {
		t.Fatal("the overlay has no REST trigger: the check read nothing")
	}
}

func readYAML(t *testing.T, path string, into any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}
