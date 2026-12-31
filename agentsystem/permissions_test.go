package agentsystem

import (
	"strings"
	"testing"
)

func TestReviewRoutes(t *testing.T) {
	a := &ToolReview{Mode: "learn", Reviewer: "b", ReviewTool: "lookup"}
	b := &ToolReview{Mode: "learn"}
	agent := func(r *ToolReview) Agent { return Agent{Permissions: map[string]PermissionSet{"weather": {Review: r}}} }
	s := System{Agents: map[string]Agent{"a": agent(a), "b": agent(b)}}
	if err := s.validateReviewers(); err != nil {
		t.Fatal(err)
	}
	b.Reviewer, b.ReviewTool = "a", "lookup"
	if s.validateReviewers() == nil {
		t.Fatal("cycle")
	}
	b.Reviewer = "b"
	if s.validateReviewers() == nil {
		t.Fatal("self review")
	}
	b.Reviewer, b.ReviewTool = "", ""
	b.Remembered = []RememberedCall{{Tool: "lookup", Approval: "id", Binding: strings.Repeat("a", 64), Expires: "yesterday"}}
	if s.validateReviewers() == nil {
		t.Fatal("bad expiry")
	}
}
