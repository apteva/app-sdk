package agentsystem

import (
	"strings"
	"testing"
)

func TestSilentSubstitute(t *testing.T) {
	const system = `apiVersion: agentsystem/v1alpha1
kind: System
name: Office
agents:
  lead: {name: Lead, instructions: Delegate, communication: {delegate: [files]}}
  files: {name: Files, instructions: Read}
policies: {communication: deny}
scenarios:
  case:
    input: {agent: lead, message: Check}
    scope: {agents: [lead], substitutes: {files: SUB}}
    expect: [{observed: {after_input: 1, action: notice, agent: lead}}]
`
	for sub, valid := range map[string]bool{"{silent: true}": true, "{replies: [Done]}": true, "{}": false, "{silent: true, replies: [Done]}": false} {
		_, e := Parse([]byte(strings.Replace(system, "SUB", sub, 1)))
		if (e == nil) != valid {
			t.Errorf("%s: %v", sub, e)
		}
	}
}
