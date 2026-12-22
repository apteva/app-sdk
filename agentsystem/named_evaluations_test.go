package agentsystem

import (
	"reflect"
	"strings"
	"testing"
)

func TestNamedEvaluationRoundTrip(t *testing.T) {
	doc := `apiVersion: agentsystem/v1alpha1
kind: System
name: Purchases
agents:
  lead: {instructions: Review purchases.}
scenarios:
  mouse: {input: {agent: lead, message: Mouse}, expect: [{response_received: {from: lead}}]}
  laptop: {input: {agent: lead, message: Laptop}, expect: [{response_received: {from: lead}}]}
evaluation_access: {architects: [lead]}
evaluations:
  buy: {name: Purchases, mode: simulated, scenarios: [mouse, laptop]}
evolution: {mode: approval, verification: {evaluations: [buy]}}
`
	v, e := Parse([]byte(doc))
	if e != nil {
		t.Fatal(e)
	}
	body, e := v.YAML()
	if e != nil {
		t.Fatal(e)
	}
	again, e := Parse([]byte(body))
	if e != nil || !reflect.DeepEqual(v, again) {
		t.Fatal(e, body)
	}
	for _, bad := range []string{"[]", "[mouse, missing]", "[mouse, mouse]", "[mouse, all]", "[mouse], archived: true", "[mouse], architects: [lead]"} {
		if _, e = Parse([]byte(strings.Replace(doc, "[mouse, laptop]", bad, 1))); e == nil {
			t.Fatal(bad)
		}
	}
	if _, e = Parse([]byte(doc + "evaluation: {schedule: daily}")); e == nil {
		t.Fatal("accepted the removed single evaluation")
	}
}

func TestQualityPolicy(t *testing.T) {
	const base = `apiVersion: agentsystem/v1alpha1
kind: System
name: Purchases
agents: {}
bindings: {models: {review: {provider: local}}}
quality: {model: review, criteria: [correctness], rubric: Project}
evaluations:
  test: {name: Test, mode: simulated, quality: {minimum_score: 0, rubric: Extra}}
`
	d, e := Parse([]byte(base))
	if e != nil {
		t.Fatal(e)
	}
	q := d.ReviewPolicy(d.Evaluations["test"], Scenario{})
	if q.Model != "review" || *q.MinimumScore != 0 || len(q.Criteria) != 1 || q.Rubric != "Project\nExtra" {
		t.Fatal(q)
	}
	for _, pair := range [][2]string{{"minimum_score: 0", "minimum_score: 101"}, {"correctness", "other"}, {"correctness", "relevance, relevance"}, {"model: review", "model: missing"}, {"mode: simulated", "mode: scripted"}} {
		if _, e := Parse([]byte(strings.Replace(base, pair[0], pair[1], 1))); e == nil {
			t.Fatal(pair)
		}
	}
}
