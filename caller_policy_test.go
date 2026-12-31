package sdk

import "testing"

func TestToolEffect(t *testing.T) {
	send := MCPToolSpec{Name: "mail_send", Requires: "mail.send", ResourceFrom: "box/{arg.box}"}
	list := MCPToolSpec{Name: "mail_list", ReadOnly: true}
	purge := MCPToolSpec{Name: "mail_purge"}
	rule := func(effect, permission, resource string) Grant { return Grant{effect, permission, resource} }
	for _, x := range []struct {
		name     string
		tool     MCPToolSpec
		fallback string
		rules    []Grant
		want     string
	}{
		{"open by default", send, "allow", nil, "allow"},
		{"ask by default", send, "ask", nil, "ask"},
		{"reading needs no question", list, "ask", nil, "allow"},
		{"allow rule beats the default", send, "ask", []Grant{rule("allow", "mail.send", "box/team")}, "allow"},
		{"other resource still asks", send, "ask", []Grant{rule("allow", "mail.send", "box/other")}, "ask"},
		{"tool rule without a permission", purge, "allow", []Grant{rule("ask", "tool", "*_purge")}, "ask"},
		{"ask beats allow", send, "allow", []Grant{rule("allow", "mail.send", "*"), rule("ask", "tool", "mail_send")}, "ask"},
		{"deny beats ask", send, "ask", []Grant{rule("ask", "tool", "*"), rule("deny", "mail.send", "*")}, "deny"},
		{"default deny", send, "deny", nil, "deny"},
		{"default deny keeps open tools", purge, "deny", nil, "allow"},
	} {
		c := &Caller{DefaultEffect: x.fallback, Grants: x.rules}
		got, err := c.ToolEffect(x.tool, map[string]any{"box": "team"})
		if err != nil || got != x.want {
			t.Errorf("%s: %s %v", x.name, got, err)
		}
	}
	if _, err := (&Caller{}).ToolEffect(send, nil); err == nil {
		t.Error("a missing resource argument must not pass")
	}
	var nobody *Caller
	if got, _ := nobody.ToolEffect(send, nil); got != "allow" {
		t.Error(got)
	}
}

func TestMandatoryApprovalPrecedence(t *testing.T) {
	tool := MCPToolSpec{Name: "release", HumanApproval: true, ReadOnly: true, Requires: "publish"}
	for _, v := range []struct{ effect, want string }{{"allow", "ask"}, {"ask", "ask"}, {"deny", "deny"}} {
		caller := Caller{DefaultEffect: v.effect}
		if got, e := caller.ToolEffect(tool, nil); e != nil || got != v.want {
			t.Fatal(v, got, e)
		}
		caller = Caller{DefaultEffect: "allow", Grants: []Grant{{Permission: "tool", Resource: "*", Effect: v.effect}}}
		if got, e := caller.ToolEffect(tool, nil); e != nil || got != v.want {
			t.Fatal(v, got, e)
		}
	}
}
