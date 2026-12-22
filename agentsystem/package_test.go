package agentsystem

import (
	"reflect"
	"strings"
	"testing"
)

const packageDoc = `apiVersion: agentsystem/v1alpha1
kind: Project
system:
  apiVersion: agentsystem/v1alpha1
  kind: System
  name: Purchases
  agents:
    lead: {instructions: Review purchases., memory: notes}
apps:
  processes: {version: 0.36.0, settings: {limit: 3}, data: {procedures: [{name: Weekly review, steps: []}]}}
connections: [{name: Office, service: slack}]
dashboard: {home: []}
`

func TestPackageRoundTrip(t *testing.T) {
	v, e := ParsePackage([]byte(packageDoc))
	if e != nil {
		t.Fatal(e)
	}
	body, e := v.YAML()
	if e != nil {
		t.Fatal(e)
	}
	again, e := ParsePackage([]byte(body))
	if e != nil || !reflect.DeepEqual(v, again) {
		t.Fatal(e, body)
	}
	for old, bad := range map[string]string{
		"kind: Project":          "kind: System",
		"service: slack":         "service: slack, token: x",
		"memory: notes":          "memory: everything",
		"version: 0.36.0":        "version: 3",
		"connections: [{name: ":  "connections: [{title: ",
		"instructions: Review p": "template: missing, instructions: p",
	} {
		if _, e := ParsePackage([]byte(strings.Replace(packageDoc, old, bad, 1))); e == nil {
			t.Error("accepted", bad)
		}
	}
}
