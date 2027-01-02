package agentsystem

import (
	"context"
	"fmt"
	"slices"
)

// Attachment is safe to persist. Reconnect with the caller's own credentials
// and recheck the project, revision and required features before writing.
type Attachment struct {
	ProjectID string   `json:"project_id"`
	Revision  int      `json:"revision"`
	Required  []string `json:"required,omitempty"`
}

func (c Client) Attach(ctx context.Context, a Attachment) (Runtime, error) {
	r, err := c.Runtime(ctx, a.ProjectID)
	if err != nil {
		return Runtime{}, err
	}
	if r.Protocol != RuntimeProtocol || r.ProjectID != a.ProjectID || r.ServerVersion == "" {
		return Runtime{}, fmt.Errorf("incompatible agent system runtime")
	}
	if a.Revision != 0 && r.Revision != a.Revision {
		return Runtime{}, fmt.Errorf("project revision changed from %d to %d", a.Revision, r.Revision)
	}
	for _, feature := range a.Required {
		if !slices.Contains(r.Features, feature) {
			return Runtime{}, fmt.Errorf("runtime does not support %q", feature)
		}
	}
	return r, nil
}

// ApplyReviewed applies the exact plan returned by Diff. It never silently
// previews a different revision or replays an ambiguous write after a timeout.
func (c Client) ApplyReviewed(ctx context.Context, a Attachment, doc string, plan Plan) (Attachment, error) {
	if !plan.CanApply || plan.Plan == "" || doc == "" || plan.Base != a.Revision || len(plan.Problems) != 0 {
		return a, fmt.Errorf("a matching reviewed plan is required")
	}
	r, err := c.Attach(ctx, a)
	if err != nil {
		return a, err
	}
	if r.Revision != plan.Base {
		return a, fmt.Errorf("preview is stale")
	}
	next, err := c.Apply(ctx, a.ProjectID, Request{Document: doc, Plan: plan.Plan, Base: plan.Base})
	if err != nil {
		return a, err
	}
	a.Revision = next.Revision
	return a, nil
}
